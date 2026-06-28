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

// Entity tracks read-after-write ordering for a single resource so a randomized
// workload stays deterministically checkable. Embed it in your own resource type
// (a user, a record, ...) and call AddRead / AddWrite when a generated task reads
// or writes that resource; the returned ids become the task's DependsOn.
//
// Entity is not safe for concurrent use. A generator typically runs on a single
// goroutine.
type Entity struct {
	WriteRequestsIds []uint32 `json:"-"`
	ReadRequestsIds  []uint32 `json:"-"`
}

// AddRead records a read by taskId and returns the dependencies the read must
// declare: the last write to this entity. Concurrent reads need not be ordered
// against each other, so prior reads are not returned. The result is a full-slice
// view (cap == len) of the entity's storage, so a caller may append to it - the
// append reallocates instead of writing into the entity - without a per-read copy.
func (e *Entity) AddRead(taskId uint32) []uint32 {
	e.ReadRequestsIds = append(e.ReadRequestsIds, taskId)

	w := e.WriteRequestsIds
	return w[:len(w):len(w)]
}

// AddWrite records a write by taskId and returns the dependencies the write must
// declare: every read since the last write, plus that write. The write becomes
// the entity's new last writer and the read set is cleared, so subsequent reads
// and writes are ordered after it.
func (e *Entity) AddWrite(taskId uint32) []uint32 {
	res := append(e.ReadRequestsIds, e.WriteRequestsIds...)

	e.ReadRequestsIds = nil
	e.WriteRequestsIds = []uint32{taskId}

	return res
}
