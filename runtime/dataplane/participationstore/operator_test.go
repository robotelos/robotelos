// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"errors"
	"strings"
	"testing"
)

// The operator has no database here: a value that is refused never reaches it.
func TestTheOperatorRefusesWhatTheRecordWouldRefuse(t *testing.T) {
	if o, err := NewOperator(nil); o != nil || !errors.Is(err, ErrInvalid) {
		t.Errorf("no database: %v, %v", o, err)
	}
	good := WriteOff{Key: testKey, ActivationID: "one", Operator: "Jane Operator", Reason: "the media server is gone for good"}
	if err := good.Check(); err != nil {
		t.Fatalf("a good request: %v", err)
	}
	longest := good
	longest.Operator, longest.Reason = strings.Repeat("é", MostOperatorName), strings.Repeat("ü", MostReason)
	if err := longest.Check(); err != nil {
		t.Errorf("the longest name and reason are counted in characters: %v", err)
	}
	for name, change := range map[string]func(*WriteOff){
		"no account":                func(w *WriteOff) { w.Key.Account = "" },
		"no generation":             func(w *WriteOff) { w.Key.Generation = 0 },
		"no activation":             func(w *WriteOff) { w.ActivationID = "" },
		"no name":                   func(w *WriteOff) { w.Operator = "" },
		"a blank name":              func(w *WriteOff) { w.Operator = "   " },
		"a space before the name":   func(w *WriteOff) { w.Operator = " Jane" },
		"a space after the name":    func(w *WriteOff) { w.Operator = "Jane " },
		"a line break in the name":  func(w *WriteOff) { w.Operator = "Jane\nOperator" },
		"a control code in a name":  func(w *WriteOff) { w.Operator = "Jane\u0085" },
		"a name that is too long":   func(w *WriteOff) { w.Operator = strings.Repeat("x", MostOperatorName+1) },
		"a name that is no text":    func(w *WriteOff) { w.Operator = "Jane\xff" },
		"no reason":                 func(w *WriteOff) { w.Reason = "" },
		"a tab in the reason":       func(w *WriteOff) { w.Reason = "gone\tfor good" },
		"a space after the reason":  func(w *WriteOff) { w.Reason = "gone " },
		"a reason that is too long": func(w *WriteOff) { w.Reason = strings.Repeat("x", MostReason+1) },
	} {
		w := good
		change(&w)
		if rec, err := new(Operator).WriteOff(t.Context(), w); rec != (Record{}) || !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %+v, %v, want ErrInvalid", name, rec, err)
		}
	}
	for _, limit := range []int{0, -1, MostStuck + 1} {
		if got, err := new(Operator).Stuck(t.Context(), limit); got != nil || !errors.Is(err, ErrInvalid) {
			t.Errorf("limit %d: %v, %v, want ErrInvalid", limit, got, err)
		}
	}
	for name, c := range map[string]struct {
		key Key
		id  string
	}{"no call": {Key{Account: "a", Generation: 1}, "one"}, "no activation": {testKey, ""}} {
		if got, err := new(Operator).Find(t.Context(), c.key, c.id); got.ActivationID != "" || !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %+v, %v, want ErrInvalid", name, got, err)
		}
	}
}
