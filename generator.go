// go-hlpt-generator - a Go library for generating hlpt task files
// Copyright (C) 2024-2026 Sergey Svistunov
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.
//
// SPDX-License-Identifier: GPL-3.0-or-later

package generator

import (
	"bufio"
	"encoding/json"
	"log"
	"os"
)

type job struct {
	Name        string
	Weight      uint32
	IsAvailable func() bool
	Do          func(taskId uint32) *Task
}

// Generator builds an hlpt workload by drawing from a set of weighted jobs.
type Generator struct {
	jobs                  []job
	jobsNames             map[string]struct{}
	maxDependencyDistance uint32
}

// New returns an empty Generator. Register jobs with RegisterJob, then
// call Generate.
func New() *Generator {
	return &Generator{
		jobsNames: map[string]struct{}{},
	}
}

// SetMaxDependencyDistance caps how far back a task may be deferred: every task
// whose id exceeds d gets an artificial dependency on (id - d), so it cannot be
// held back more than d positions. This bounds the size of hlpt's ready window.
// 0 (the default) disables the cap.
func (g *Generator) SetMaxDependencyDistance(d uint32) {
	g.maxDependencyDistance = d
}

// RegisterJob adds a weighted job. name must be unique. weight is the job's
// relative share of the draw among the jobs that are available. isAvailable is
// consulted before every draw - return false to exclude the job (e.g. a "read"
// job before anything has been written). do produces one Task for the given id.
func (g *Generator) RegisterJob(name string, weight uint32, isAvailable func() bool, do func(taskId uint32) *Task) {
	if _, exists := g.jobsNames[name]; exists {
		log.Fatalf("Job with name %s already exists", name)
	}
	if weight == 0 {
		log.Fatalf("Job %s registered with zero weight", name)
	}

	g.jobs = append(g.jobs, job{
		Name:        name,
		Weight:      weight,
		IsAvailable: isAvailable,
		Do:          do,
	})
	g.jobsNames[name] = struct{}{}
}

// Generate draws n tasks and streams them as JSON Lines to filename. Task ids run
// 1..n in emission order. Self-references are dropped and DependsOn is
// deduplicated. The job mix is logged at the end.
func (g *Generator) Generate(n int, filename string) {
	f, err := os.Create(filename)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()

	w := bufio.NewWriter(f)
	je := json.NewEncoder(w)

	// fail flushes the tasks generated so far before aborting; os.Exit (via
	// log.Fatal) would otherwise discard the buffer and truncate the file
	// mid-record.
	fail := func(format string, a ...any) {
		w.Flush()
		log.Fatalf(format, a...)
	}

	jobsStat := map[string]int{}

	var availableJobs []job // reused across iterations to avoid a per-task allocation

	log.Printf("Start generating tasks:")

	for i := 0; i < n; i++ {
		if i%1_000 == 0 {
			log.Printf("\t%d", i)
		}

		availableJobs = availableJobs[:0]
		totalWeight := uint64(0) // summed in uint64 so many/large weights can't overflow
		for _, j := range g.jobs {
			if j.IsAvailable() {
				availableJobs = append(availableJobs, j)
				totalWeight += uint64(j.Weight)
			}
		}

		if len(availableJobs) == 0 {
			fail("No available generators")
		}

		pick := randUint64n(totalWeight)
		curWeight := uint64(0)
		for _, j := range availableJobs {
			curWeight += uint64(j.Weight)
			if pick < curWeight {
				id := uint32(i + 1)
				task := j.Do(id)
				if task == nil {
					fail("Job %s returned a nil task", j.Name)
				}
				task.Id = id // ids run 1..n in emission order, regardless of what the job set
				if g.maxDependencyDistance > 0 && id > g.maxDependencyDistance {
					task.DependsOn = append(task.DependsOn, id-g.maxDependencyDistance)
				}

				task.DependsOn = uniq(id, task.DependsOn)
				if err := je.Encode(task); err != nil {
					fail("encode task %d: %v", id, err)
				}
				jobsStat[j.Name]++
				break
			}
		}
	}

	if err := w.Flush(); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil { // surface a close-time write error (e.g. ENOSPC on NFS)
		log.Fatal(err)
	}

	log.Printf("\tDone")

	log.Printf("Statistics:")
	for _, j := range g.jobs {
		log.Printf("\t%s: %d", j.Name, jobsStat[j.Name])
	}
}

// uniq drops the self-reference id and any duplicates from a, preserving order.
// DependsOn is short (a job's own deps plus at most one cap edge), so the 0-1
// element cases return without allocating; only multi-dependency tasks take the
// O(k^2) dedup path, where k is tiny.
func uniq(id uint32, a []uint32) []uint32 {
	if len(a) == 0 {
		return a
	}
	if len(a) == 1 {
		if a[0] == id {
			return nil
		}
		return a
	}

	res := make([]uint32, 0, len(a))
	for _, v := range a {
		if v == id {
			continue
		}
		seen := false
		for _, u := range res {
			if u == v {
				seen = true
				break
			}
		}
		if !seen {
			res = append(res, v)
		}
	}

	return res
}
