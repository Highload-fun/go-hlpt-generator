# go-hlpt-generator

A small Go library for generating workload files for
[`hlpt`](https://github.com/Highload-fun/hlpt), the HTTP load generator used by
[highload.fun](https://highload.fun) server competitions.

`hlpt` replays a list of HTTP requests against a server under test, in a
randomized order across thousands of connections, and validates every response.
Its input is a JSON Lines file - one task per line (see `hlpt`'s
[Task format](https://github.com/Highload-fun/hlpt#task-format)). This library
builds that file: you register a set of weighted **jobs**, each of which produces
one request together with its expected response, and the generator streams the
tasks out.

- [Why this library exists](#why-this-library-exists)
- [Install](#install)
- [Quick start](#quick-start)
- [Concepts](#concepts)
  - [Generator and jobs](#generator-and-jobs)
  - [Tasks and checks](#tasks-and-checks)
  - [Dependencies and the Entity helper](#dependencies-and-the-entity-helper)
  - [Bounding the dependency window](#bounding-the-dependency-window)
  - [Random helpers](#random-helpers)
- [License](#license)

## Why this library exists

A load test is only useful if it is both *realistic* and *verifiable*, and those
two goals pull against each other.

**Realistic** means a mix: lots of reads, fewer writes, the occasional malformed
or unauthorized request, edge cases at low frequency - and a mix that shifts as
state builds up (you can only read a record once it has been created). Writing
that by hand as a static list does not scale to the millions of requests a
benchmark needs. A `Generator` of weighted, availability-gated jobs produces it
instead.

**Verifiable** is the hard part. `hlpt` does not just fire requests and measure
latency - it checks every response against an expected result, and the run only
counts if the server answered correctly. But because requests run concurrently in
a randomized order, two requests that touch the same resource have a correct
answer that *depends on their relative order*: a `GET` of a user returns 200 or
404 depending on whether it runs before or after the `PUT` that creates it.
Generated independently, neither request can pin down its own expected response.

This library reconciles the two by computing, at generation time, the ordering
constraints that make every response deterministic and emitting them as
[dependencies](#dependencies-and-the-entity-helper) on each task. The workload
stays random in the large (the order is not fixed, so a server cannot cheat by
memoizing a sequence) yet is exactly checkable in the small (each request's
expected response is pinned down by what it is guaranteed to observe).

## Install

```
go get github.com/Highload-fun/go-hlpt-generator
```

Requires Go 1.21+. The library is standard-library only - no external
dependencies.

## Quick start

```go
package main

import (
	"fmt"
	"net/http"

	"github.com/Highload-fun/go-hlpt-generator"
)

func main() {
	gen := generator.New()

	gen.RegisterJob("ping", 1, func() bool { return true }, func(taskId uint32) *generator.Task {
		return &generator.Task{
			Id:       taskId,
			Method:   "GET",
			Location: "/ping",
			Path:     "/ping",
			Checks: generator.TaskChecks{
				Code:     http.StatusOK,
				TextBody: "pong",
			},
		}
	})

	gen.Generate(1000, "tasks.jsonl") // writes 1000 tasks as JSON Lines
	fmt.Println("wrote tasks.jsonl")
}
```

For a fuller, runnable example that uses dependencies, see
[`examples/todo`](examples/todo/main.go):

```
go run ./examples/todo
```

## Concepts

### Generator and jobs

A `Generator` owns a set of jobs. Each job has:

- a unique **name** (used in the end-of-run statistics),
- a **weight** - its relative share of the random draw among the jobs that are
  currently available,
- an **`isAvailable`** predicate, consulted before every draw - return `false` to
  exclude the job (e.g. a read job before anything has been written),
- a **`do`** function that produces one `*Task` for a given id.

```go
gen := generator.New()
gen.RegisterJob(name, weight, isAvailable, do)
gen.Generate(n, "tasks.jsonl")
```

`Generate(n, filename)` draws `n` tasks. For each one it collects the available
jobs, picks one weighted by `weight`, calls its `do`, deduplicates the task's
`DependsOn` (dropping any self-reference), and writes the task as one JSON line.
Task ids run `1..n` in emission order, and the job mix is logged at the end.

### Tasks and checks

`Task` serializes to one line of the `hlpt` task file:

| Field | JSON | Meaning |
|-------|------|---------|
| `Id` | `id` | Unique task id (`1..n`). |
| `DependsOn` | `dependsOn` | Task ids that must complete before this one runs. |
| `Method` | `method` | HTTP method. |
| `Location` | `location` | Route template, used for reporting (e.g. `/todo/{id}`). |
| `Path` | `path` | Actual request path (e.g. `/todo/42`). |
| `Query` | `query` | Optional query string. |
| `Headers` | `headers` | Request headers. |
| `Body` | `body` | Request body (a string; use `ToJson` to build JSON bodies). |
| `Checks` | `checks` | Expected response. |

`Task.Checks` (type `TaskChecks`) is the expected response. Omitted fields are not
checked. Provide either `JsonBody` (compared structurally) or `TextBody` (compared
exactly):

| Field | JSON | Meaning |
|-------|------|---------|
| `Code` | `code` | Expected status code. |
| `Headers` | `headers` | Required response headers. |
| `JsonBody` | `jsonBody` | Expected body, compared structurally. |
| `TextBody` | `textBody` | Expected body, compared byte-for-byte. |

`ToJson(v)` marshals a value to a JSON string for use as a request `Body`.

### Dependencies and the Entity helper

A task's `DependsOn` lists other task ids; `hlpt` holds the task back until all of
them have completed. These edges are what keep a randomized, concurrent workload
checkable - they are added only where correctness requires an ordering:

- **Read-after-write** - a read depends on the most recent write to the resource,
  so it is replayed *after* that write and can assert the written value. Without
  the edge, the read might observe stale or missing state and its expected body
  would be wrong.
- **Write-after-read** - a write depends on every read since the previous write,
  so those reads run against the old value before the new one lands.
- **Write-after-write** - a write depends on the previous write, so the final
  state and every conflict/idempotency response along the way are deterministic.

Reads of the same resource are deliberately *not* ordered against each other:
none of them changes state, so they run concurrently. The workload stays as
parallel as correctness allows.

`Entity` does this bookkeeping for a single resource. Embed it in your own
resource type and call `AddRead` / `AddWrite` whenever a generated task reads or
writes that resource; the returned ids are the task's `DependsOn`.

| Call | Returns (the new task's dependencies) | Effect |
|------|----------------------------------------|--------|
| `AddRead(taskId)` | the resource's last write | records a concurrent read |
| `AddWrite(taskId)` | every read since the last write, plus that write | becomes the new last writer; clears the read set |

```go
type record struct {
	generator.Entity
	id uint32
}

task.DependsOn = rec.AddRead(taskId)  // a GET on the record
task.DependsOn = rec.AddWrite(taskId) // a PUT/PATCH/DELETE on the record
```

`Entity` is not safe for concurrent use; a generator typically runs on a single
goroutine.

### Bounding the dependency window

By default a task may depend on any earlier task, so `hlpt` may have to hold a
task across the entire run. `SetMaxDependencyDistance(d)` bounds that: every task
with id `> d` additionally depends on `id - d`, so no task is deferred more than
`d` positions and `hlpt`'s in-memory ready window stays bounded. `0` (the default)
disables the cap.

```go
gen.SetMaxDependencyDistance(10000)
```

### Random helpers

The package ships crypto-grade random helpers backed by a buffered `crypto/rand`
source. The buffer amortizes the `getrandom` syscall over 64 KB, so you can draw
hundreds of millions of values at speed while keeping a real CSPRNG - important
when the values seed test data a contestant's server must not be able to predict.
The integer helpers use rejection sampling, so their output is uniform (no modulo
bias).

| Function | Returns |
|----------|---------|
| `RandUint8n(n)` | unbiased random `uint8` in `[0, n)`; panics if `n == 0` |
| `RandUint32n(n)` | unbiased random `uint32` in `[0, n)`; panics if `n == 0` |
| `RandString(n)` | random length-`n` string over `[a-zA-Z0-9_]`; panics if `n < 0` |
| `RandomStringFt(from, to)` | random string of length in `[from, to)`; exactly `from` when `to <= from`; panics if `from < 0` |
| `RandomName()` | random 1-2 word name (occasionally Unicode) |
| `RandomPhone()` | `"+"` followed by 12 digits |
| `RandomIp(cidr)` | random IPv4 inside a `*net.IPNet` (whole range); panics if `cidr` is not IPv4 |
| `RandomCIDR(ip)` | random IPv4 subnet (mask 16..32) containing `ip`; panics if `ip` is not IPv4 |

These helpers share one entropy buffer with no locking, so they are not safe for
concurrent use - run a generator on a single goroutine, or serialize the calls.

## License

go-hlpt-generator is free software, licensed under the GNU General Public License
version 3. See [LICENSE](LICENSE) for the full text.
