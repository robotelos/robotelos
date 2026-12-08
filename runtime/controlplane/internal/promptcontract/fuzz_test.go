// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package promptcontract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// FuzzCheck: whatever contract is stated, Check answers (never panics, never hangs on a self-referencing schema),
// answers the same twice, and says something for every refusal.
func FuzzCheck(f *testing.F) {
	f.Add("object", `{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`, "", true)
	f.Add("array", `{"type":"array","items":{"type":"integer"}}`, "", false)
	f.Add("array", `{"type":"object"}`, "", true)
	f.Add("enum", "", "a,b", true)
	f.Add("enum", "", "", true)
	f.Add("object", `{"$ref":"#"}`, "", true)
	f.Add("object", `{"$ref":"#/$defs/a","$defs":{"a":{"$ref":"#/$defs/a"}}}`, "", true)
	f.Add("object", `{"$ref":"http://127.0.0.1:1/x.json"}`, "", true)
	f.Add("object", `{"type":"string","minLength":5,"maxLength":2}`, "", true)
	f.Add("object", `{"pattern":"("}`, "", false)
	f.Add("text", `[1,2,3]`, "x", true)
	f.Add("", `null`, "", true)
	f.Fuzz(func(t *testing.T, mode, schemaJSON, enum string, strict bool) {
		var schema any
		if json.Unmarshal([]byte(schemaJSON), &schema) != nil {
			schema = nil
		}
		in := Input{Mode: mode, Schema: schema, EnumValues: strings.Split(enum, ","), Strict: &strict}

		done := make(chan Result, 1)
		go func() { done <- Check(in) }()
		var res Result
		select {
		case res = <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("Check did not return for mode %q schema %q", mode, schemaJSON)
		}
		if again := Check(in); !equalResults(again, res) {
			t.Fatalf("Check answered differently twice:\n%+v\n%+v", res, again)
		}
		if len(res.Errors) > 0 {
			// The description of a refusal is text and names a node for every problem.
			if Describe(res.Errors, "") == "" {
				t.Fatal("a refusal that says nothing")
			}
		}
	})
}

// equalResults compares what a result says; an empty list and a nil list say the same.
func equalResults(a, b Result) bool {
	return len(a.Errors) == len(b.Errors) && len(a.Warnings) == len(b.Warnings) &&
		(len(a.Errors) == 0 || reflect.DeepEqual(a.Errors, b.Errors)) && (len(a.Warnings) == 0 || reflect.DeepEqual(a.Warnings, b.Warnings))
}
