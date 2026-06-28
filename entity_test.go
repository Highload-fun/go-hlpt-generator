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

import "testing"

// wantDeps asserts that got equals the given ids in order.
func wantDeps(t *testing.T, label string, got []uint32, want ...uint32) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
	}
}

// TestEntityReadAfterWrite: a read depends on the last write; concurrent reads
// are not ordered against each other, so each read returns only that last write.
func TestEntityReadAfterWrite(t *testing.T) {
	var e Entity

	wantDeps(t, "read before any write", e.AddRead(1)) // nothing to depend on yet

	wantDeps(t, "first write", e.AddWrite(2), 1) // depends on the prior read (1)

	wantDeps(t, "read after write", e.AddRead(3), 2) // depends on write 2
	wantDeps(t, "second read", e.AddRead(4), 2)      // still write 2, not read 3
	wantDeps(t, "third read", e.AddRead(5), 2)       // reads are mutually unordered
}

// TestEntityWriteAfterReads: a write depends on every read since the previous
// write plus that write, then becomes the new last writer.
func TestEntityWriteAfterReads(t *testing.T) {
	var e Entity
	e.AddWrite(1)
	e.AddRead(2)
	e.AddRead(3)

	wantDeps(t, "write after reads", e.AddWrite(4), 2, 3, 1) // reads 2,3 then prior write 1

	wantDeps(t, "read after new write", e.AddRead(5), 4) // ordered after write 4 only
}

// TestEntityWriteAfterWrite: consecutive writes are ordered; the second depends
// on the first.
func TestEntityWriteAfterWrite(t *testing.T) {
	var e Entity

	wantDeps(t, "first write", e.AddWrite(1))     // nothing prior
	wantDeps(t, "second write", e.AddWrite(2), 1) // depends on write 1
	wantDeps(t, "third write", e.AddWrite(3), 2)  // depends on write 2
}

// TestAddReadAppendSafe is the regression for the aliasing finding: appending to
// the slice AddRead returns must not corrupt the entity's recorded last write
// (the returned slice is capped so the append reallocates).
func TestAddReadAppendSafe(t *testing.T) {
	var e Entity
	e.AddWrite(1) // last write = [1]

	deps := e.AddRead(2)
	wantDeps(t, "AddRead", deps, 1)
	deps = append(deps, 777) // a caller extending the dependency list ...
	_ = deps

	// ... must not have reached into the entity's stored last write.
	wantDeps(t, "entity after caller appended to returned slice", e.AddRead(3), 1)
}
