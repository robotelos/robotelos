//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"reflect"
	"testing"
)

// Issue 41: the report of a later round lists what its questions keep under kept, in the form of the contract; without anything kept
// it has no kept member.
func TestTheReportOfARoundListsWhatItsQuestionKeeps(t *testing.T) {
	const schema = `"schema":{"type":"object","properties":{"y":{"type":"string"},"z":{"type":"integer"}}}`
	for _, tc := range []struct {
		name, given string
		want        []map[string]any // nil: no kept member
	}{
		{
			"a kept value", `,"given":{"z":{"value":"4","at":"2030-01-01T00:00:00Z","trigger":"evt"}}`,
			[]map[string]any{{"field": "z", "description": "the z", "value": "4"}},
		},
		{"nothing kept", ``, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newStaleRig(t)
			r.wait("w_a", "a", "RESOLVED", `{"ask":[{"step":"a","capability":"shop.order","field":"x","reason":"MISSING"}],"round":1}`)
			r.wait("w_b", "b", "OPEN", `{"ask":[{"step":"b","capability":"shop.order","field":"y","reason":"MISSING","description":"the y"},`+
				`{"step":"b","capability":"shop.order","field":"z","reason":"MISSING","description":"the z"}],"round":2,`+schema+tc.given+`}`)
			st, err := r.e.load(r.ctx, r.runID)
			if err != nil {
				t.Fatal(err)
			}
			if done, err := r.e.openNextRound(r.ctx, &st); err != nil || !done {
				t.Fatalf("round 2 was not told: %v, %v", done, err)
			}
			var in struct {
				Facts []struct {
					Kind string                     `json:"kind"`
					Data map[string]json.RawMessage `json:"data"`
				} `json:"facts"`
			}
			raw := r.str(`SELECT input::text FROM robotelos_engine_operations WHERE run_id = $1`)
			if err := json.Unmarshal([]byte(raw), &in); err != nil {
				t.Fatalf("report %s: %v", raw, err)
			}
			for _, f := range in.Facts {
				if f.Kind != "plan.needs_input" {
					continue
				}
				kept, has := f.Data["kept"]
				var got []map[string]any
				if has {
					if err := json.Unmarshal(kept, &got); err != nil {
						t.Fatal(err)
					}
				}
				if has != (tc.want != nil) || !reflect.DeepEqual(got, tc.want) {
					t.Errorf("kept %s (member: %v), want %v", kept, has, tc.want)
				}
				return
			}
			t.Fatalf("no question in the report: %s", raw)
		})
	}
}
