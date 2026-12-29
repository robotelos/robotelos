// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goals

import (
	"encoding/json"
	"testing"
)

// at_least compares a number that was observed; what is no number does not hold, and what was not observed stays unknown.
func TestAtLeast(t *testing.T) {
	c := Criterion{Key: "found", Fact: "count", Op: OpAtLeast, Value: json.RawMessage(`1`)}
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	for fact, want := range map[string]Truth{"0": False, "1": True, "7": True, "0.5": False, "null": False, `"3"`: False, "": Unknown} {
		facts := map[string]json.RawMessage{}
		if fact != "" {
			facts["count"] = json.RawMessage(fact)
		}
		if got := Evaluate([]Criterion{c}, facts).Results[0].Truth; got != want {
			t.Errorf("%q is %s, want %s", fact, got, want)
		}
	}
	for _, bad := range []string{"", "null", `"1"`, "[]"} {
		c.Value = json.RawMessage(bad)
		if c.validate() == nil {
			t.Errorf("the value %q was taken", bad)
		}
	}
}
