// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import "testing"

// A time is asked only where a date is asked and something besides a plain date is open.
func TestATimeIsAskedOnlyBesideADateThatIsNotAlone(t *testing.T) {
	date := OpenField{Field: "date", Format: "date"}
	at := OpenField{Field: "at", Format: "local-date-time"}
	plain := OpenField{Field: "time"}
	for name, tc := range map[string]struct {
		fields      []OpenField
		date, askTm bool
	}{
		"nothing is open":              {nil, false, false},
		"only plain fields":            {[]OpenField{plain, {Field: "name"}}, false, false},
		"only a date":                  {[]OpenField{date}, true, false},
		"two dates":                    {[]OpenField{date, {Field: "to", Format: "date"}}, true, false},
		"a date beside a plain field":  {[]OpenField{date, plain}, true, true},
		"a local date-time":            {[]OpenField{at}, true, true},
		"a date and a local date-time": {[]OpenField{date, at}, true, true},
	} {
		r := Request{OpenFields: tc.fields}
		if r.AsksDate() != tc.date || r.AsksTime() != tc.askTm {
			t.Errorf("%s: AsksDate %v AsksTime %v, want %v %v", name, r.AsksDate(), r.AsksTime(), tc.date, tc.askTm)
		}
		if r.AsksTime() && !r.AsksDate() {
			t.Errorf("%s: a time is asked while no date is", name)
		}
	}
}
