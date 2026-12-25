// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"encoding/json"
	"testing"
)

// CanonicalInput is the form a store compares inputs in: sorted keys, numbers as written, and an absent, empty or
// null input is {} (a call without arguments).
func TestCanonicalInputSortsKeysKeepsNumbersAndMapsNoArgumentsToAnEmptyObject(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
	}{
		{"", "{}"},
		{"  ", "{}"},
		{"null", "{}"},
		{"{}", "{}"},
		{`{"b": 1.0, "a": [2, {"d": 1, "c": 0}]}`, `{"a":[2,{"c":0,"d":1}],"b":1.0}`},
		{`"text"`, `"text"`},
		{"1e0", "1e0"},
	} {
		got, err := CanonicalInput(json.RawMessage(c.in))
		if err != nil {
			t.Fatalf("CanonicalInput(%q): %v", c.in, err)
		}
		if string(got) != c.want {
			t.Errorf("CanonicalInput(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

func TestCanonicalInputRefusesWhatIsNotOneJSONValue(t *testing.T) {
	for _, in := range []string{"{", "{} {}", "nope"} {
		if got, err := CanonicalInput(json.RawMessage(in)); err == nil {
			t.Errorf("CanonicalInput(%q) = %s, want an error", in, got)
		}
	}
}
