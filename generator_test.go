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
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// assertPanic fails the test unless f panics.
func assertPanic(t *testing.T, name string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatalf("%s: expected panic, got none", name)
		}
	}()
	f()
}

// TestUniqOrderPreservedAndDedup locks in the rewrite: uniq must drop duplicates
// while preserving first-seen order (the old map-based version randomized it).
func TestUniqOrderPreservedAndDedup(t *testing.T) {
	got := uniq(5, []uint32{3, 1, 3, 5, 2, 1})
	want := []uint32{3, 1, 2} // 5 is the self-ref, the second 3 and 1 are dups
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("uniq = %v, want %v", got, want)
	}
}

// TestUniqDeterministic guards against the map-iteration nondeterminism: the same
// input must always yield byte-identical output.
func TestUniqDeterministic(t *testing.T) {
	in := []uint32{9, 4, 7, 4, 1, 7, 8}
	first := uniq(100, append([]uint32(nil), in...))
	for i := 0; i < 50; i++ {
		got := uniq(100, append([]uint32(nil), in...))
		if !reflect.DeepEqual(got, first) {
			t.Fatalf("uniq nondeterministic: %v vs %v", got, first)
		}
	}
}

func TestUniqSelfAndEmpty(t *testing.T) {
	if got := uniq(7, []uint32{7}); len(got) != 0 {
		t.Fatalf("self-only should drop to empty, got %v", got)
	}
	if got := uniq(1, nil); got != nil {
		t.Fatalf("nil input should stay nil, got %v", got)
	}
	if got := uniq(1, []uint32{2}); !reflect.DeepEqual(got, []uint32{2}) {
		t.Fatalf("single non-self should pass through, got %v", got)
	}
}

// TestGenerateAssignsSequentialIds is the regression for Generate trusting the
// job's Task.Id: even when a job returns a bogus Id, emitted ids must be 1..n.
func TestGenerateAssignsSequentialIds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.jsonl")

	gen := New()
	gen.RegisterJob("x", 1, func() bool { return true }, func(taskId uint32) *Task {
		return &Task{Id: 999, Method: "GET", Location: "/", Path: "/"} // deliberately wrong Id
	})
	gen.Generate(5, path)

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	var ids []uint32
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var task Task
		if err := json.Unmarshal(sc.Bytes(), &task); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, task.Id)
	}
	if want := []uint32{1, 2, 3, 4, 5}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("emitted ids = %v, want %v", ids, want)
	}
}

// TestGenerateFlushesOnAbort is the regression for the buffered-writer corruption:
// when Generate aborts mid-run (here, a job returns nil at task 3), the tasks
// already produced must still reach disk as complete JSON lines. With the old
// unflushed bufio.Writer the buffer was discarded by os.Exit, leaving an empty or
// truncated file. Because Generate calls os.Exit on abort, the failing run is
// driven in a child process.
func TestGenerateFlushesOnAbort(t *testing.T) {
	const file = "GEN_ABORT_FILE"
	if path := os.Getenv(file); path != "" {
		// Child: abort on the 3rd task after two complete tasks are buffered.
		i := 0
		gen := New()
		gen.RegisterJob("x", 1, func() bool { return true }, func(uint32) *Task {
			i++
			if i == 3 {
				return nil // triggers the in-loop fail()
			}
			return &Task{Method: "GET", Location: "/", Path: "/"}
		})
		gen.Generate(10, path)
		return // unreachable: Generate os.Exits first
	}

	path := filepath.Join(t.TempDir(), "tasks.jsonl")
	cmd := exec.Command(os.Args[0], "-test.run=^TestGenerateFlushesOnAbort$")
	cmd.Env = append(os.Environ(), file+"="+path)
	if err := cmd.Run(); err == nil {
		t.Fatal("expected the child to exit non-zero (Generate aborts), but it succeeded")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 flushed tasks before the abort, got %d line(s): %q", len(lines), data)
	}
	for _, ln := range lines {
		var task Task
		if err := json.Unmarshal([]byte(ln), &task); err != nil {
			t.Fatalf("flushed line is not a complete task: %q (%v)", ln, err)
		}
	}
}
