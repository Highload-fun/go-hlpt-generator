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
	"encoding/json"
)

// Task is a single request in an hlpt workload. It serializes to one line of the
// JSON Lines task file. Location is the route template used for reporting; Path
// (plus the optional Query) is the actual request target.
type Task struct {
	Id        uint32            `json:"id"`
	DependsOn []uint32          `json:"dependsOn,omitempty"`
	Method    string            `json:"method"`
	Location  string            `json:"location"`
	Path      string            `json:"path"`
	Query     string            `json:"query,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      string            `json:"body,omitempty"`
	Checks    TaskChecks        `json:"checks"`
}

// TaskChecks is the expected response hlpt validates against. Omitted fields are
// not checked. Provide either JsonBody (compared structurally) or TextBody
// (compared exactly), not both.
type TaskChecks struct {
	Code     uint16            `json:"code,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	JsonBody any               `json:"jsonBody,omitempty"`
	TextBody string            `json:"textBody,omitempty"`
}

// ToJson marshals v to a JSON string. It is a convenience for building request
// bodies inline. It panics if v cannot be marshaled (a caller passing an
// unmarshalable value, e.g. a func or a cycle, is a programmer error).
func ToJson(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic("generator: ToJson: " + err.Error())
	}

	return string(data)
}
