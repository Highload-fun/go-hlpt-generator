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

// Command todo is a minimal, self-contained example of generating an hlpt task
// file with go-hlpt-generator. It models a tiny todo API:
//
//	PUT    /todo/{id}   create a todo        (write)
//	GET    /todo/{id}   read a todo          (read)
//	PATCH  /todo/{id}   change a todo's text (write)
//
// Reads and updates only fire once at least one todo exists (the IsAvailable
// gate). Every request records a read or write on its todo's Entity so the
// emitted DependsOn keeps reads ordered after the writes they observe - which is
// what lets hlpt validate the randomized workload deterministically.
//
// Run it with:
//
//	go run ./examples/todo
//
// It writes ./tasks.jsonl (JSON Lines, one task per line).
package main

import (
	"fmt"
	"net/http"

	"github.com/Highload-fun/go-hlpt-generator"
)

// todo is one resource. It embeds Entity to get read-after-write dependency
// tracking, and remembers its current text so reads can assert the body.
type todo struct {
	generator.Entity
	id   uint32
	text string
}

var todos []*todo

func hasTodos() bool { return len(todos) > 0 }

func randomTodo() *todo { return todos[generator.RandUint32n(uint32(len(todos)))] }

// jobCreate adds a new todo. PUT is a write, so the create depends on any
// outstanding reads/writes of a fresh Entity (none) and becomes its first writer.
func jobCreate(taskId uint32) *generator.Task {
	t := &todo{id: taskId, text: generator.RandomStringFt(8, 16)}
	todos = append(todos, t)

	return &generator.Task{
		Id:        taskId,
		DependsOn: t.AddWrite(taskId),
		Method:    "PUT",
		Location:  "/todo/{id}",
		Path:      fmt.Sprintf("/todo/%d", t.id),
		Body:      generator.ToJson(map[string]string{"text": t.text}),
		Checks:    generator.TaskChecks{Code: http.StatusCreated},
	}
}

// jobGet reads a todo and asserts its current text. GET is a read, so it depends
// on the todo's last write.
func jobGet(taskId uint32) *generator.Task {
	t := randomTodo()

	return &generator.Task{
		Id:        taskId,
		DependsOn: t.AddRead(taskId),
		Method:    "GET",
		Location:  "/todo/{id}",
		Path:      fmt.Sprintf("/todo/%d", t.id),
		Checks: generator.TaskChecks{
			Code:     http.StatusOK,
			Headers:  map[string]string{"Content-Type": "application/json"},
			JsonBody: map[string]string{"text": t.text},
		},
	}
}

// jobUpdate changes a todo's text. PATCH is a write, so it depends on every read
// since the last write plus that write, and becomes the new writer.
func jobUpdate(taskId uint32) *generator.Task {
	t := randomTodo()
	t.text = generator.RandomStringFt(8, 16)

	return &generator.Task{
		Id:        taskId,
		DependsOn: t.AddWrite(taskId),
		Method:    "PATCH",
		Location:  "/todo/{id}",
		Path:      fmt.Sprintf("/todo/%d", t.id),
		Body:      generator.ToJson(map[string]string{"text": t.text}),
		Checks:    generator.TaskChecks{Code: http.StatusOK},
	}
}

func main() {
	gen := generator.New()

	// create is always available; get/update only once a todo exists.
	gen.RegisterJob("create", 20, func() bool { return true }, jobCreate)
	gen.RegisterJob("get", 60, hasTodos, jobGet)
	gen.RegisterJob("update", 20, hasTodos, jobUpdate)

	gen.Generate(10_000, "tasks.jsonl")
}
