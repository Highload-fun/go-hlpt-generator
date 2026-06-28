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

// Package generator generates workload files for the hlpt HTTP load generator
// (https://github.com/Highload-fun/hlpt).
//
// hlpt replays a fixed list of HTTP requests against a server under test and
// validates every response. The workload is a JSON Lines file (one Task per
// line); this package builds that file.
//
// A Generator owns a set of weighted jobs. Each job knows when it is available
// and how to produce one Task. Generate draws jobs at random, weighted by their
// weight, and streams the resulting Tasks to a file.
//
// Tasks can declare dependencies (Task.DependsOn) so hlpt holds a request back
// until everything it depends on has completed. The Entity helper tracks
// read-after-write ordering between requests that touch the same resource, which
// is what makes a randomized workload deterministically checkable.
//
// The random helpers (RandUint32n, RandString, RandomName, ...) are backed by a
// buffered crypto/rand source so a generator can draw hundreds of millions of
// values without a getrandom syscall per value while staying a real CSPRNG. They
// share that one buffer with no locking and are therefore not safe for concurrent
// use: run a generator on a single goroutine, or serialize the calls yourself.
package generator
