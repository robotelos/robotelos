// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
	"testing"
)

// bookingDef has two required fields and one optional.
func bookingDef() CapabilityDef {
	return CapabilityDef{
		ID: "x.book", Version: "1", Description: "Books it.", Kind: KindAction, Approval: AskUnattended,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"party_size", "time"},
			"properties": map[string]any{
				"party_size": map[string]any{"type": "integer", "minimum": 1.0, "maximum": 12.0, "description": "How many people come."},
				"time":       map[string]any{"type": "string", "minLength": 5.0, "maxLength": 5.0},
				"note":       map[string]any{"type": "string", "maxLength": 50.0},
			},
		},
		Outputs: []string{"status"}, Outcome: &Outcome{Field: "status", Op: "exists"},
	}
}

func statuses(slots []Slot) map[string]SlotStatus {
	out := map[string]SlotStatus{}
	for _, s := range slots {
		out[s.Field] = s.Status
	}
	return out
}

// The model says where each value came from; code decides what that means. Only a value the
// person gave, or that was computed from what the person gave, is a value. A guess is not.
func TestOnlyWhatThePersonGaveOrWhatWasComputedFromItIsAFilledSlot(t *testing.T) {
	def := bookingDef()
	for name, tc := range map[string]struct {
		input string
		prov  map[string]FieldSource
		want  map[string]SlotStatus
	}{
		"both from the user": {
			`{"party_size":2,"time":"19:00"}`,
			map[string]FieldSource{"party_size": {Source: SourceUser}, "time": {Source: SourceUser}},
			map[string]SlotStatus{"party_size": SlotFilled, "time": SlotFilled},
		},
		"derived is as good as given": {
			`{"party_size":2,"time":"19:00"}`,
			map[string]FieldSource{"party_size": {Source: SourceUser}, "time": {Source: SourceDerived}},
			map[string]SlotStatus{"party_size": SlotFilled, "time": SlotFilled},
		},
		"a default is an invention": {
			`{"party_size":1,"time":"19:00"}`,
			map[string]FieldSource{"party_size": {Source: SourceDefault}, "time": {Source: SourceUser}},
			map[string]SlotStatus{"party_size": SlotMissing, "time": SlotFilled},
		},
		"an inference that is sure enough is taken": {
			`{"party_size":2,"time":"19:00"}`,
			map[string]FieldSource{"party_size": {Source: SourceInferred, Confidence: new(0.9)}, "time": {Source: SourceUser}},
			map[string]SlotStatus{"party_size": SlotFilled, "time": SlotFilled},
		},
		"an inference that is not sure is to be confirmed": {
			`{"party_size":2,"time":"19:00"}`,
			map[string]FieldSource{"party_size": {Source: SourceInferred, Confidence: new(0.4)}, "time": {Source: SourceUser}},
			map[string]SlotStatus{"party_size": SlotLowConfidence, "time": SlotFilled},
		},
		"an inference without a confidence is not sure": {
			`{"party_size":2,"time":"19:00"}`,
			map[string]FieldSource{"party_size": {Source: SourceInferred}, "time": {Source: SourceUser}},
			map[string]SlotStatus{"party_size": SlotLowConfidence, "time": SlotFilled},
		},
		"the threshold itself is sure enough": {
			`{"party_size":2,"time":"19:00"}`,
			map[string]FieldSource{"party_size": {Source: SourceInferred, Confidence: new(DefaultConfidenceThreshold)}, "time": {Source: SourceUser}},
			map[string]SlotStatus{"party_size": SlotFilled, "time": SlotFilled},
		},
		"no value at all is missing whatever it claims": {
			`{"time":"19:00"}`,
			map[string]FieldSource{"party_size": {Source: SourceUser}, "time": {Source: SourceUser}},
			map[string]SlotStatus{"party_size": SlotMissing, "time": SlotFilled},
		},
		"an empty text and a null are no value": {
			`{"party_size":null,"time":"  "}`,
			map[string]FieldSource{"party_size": {Source: SourceUser}, "time": {Source: SourceUser}},
			map[string]SlotStatus{"party_size": SlotMissing, "time": SlotMissing},
		},
		"a source nobody knows cannot be trusted": {
			`{"party_size":2,"time":"19:00"}`,
			map[string]FieldSource{"party_size": {Source: "guess"}, "time": {Source: SourceUser}},
			map[string]SlotStatus{"party_size": SlotMissing, "time": SlotFilled},
		},
		"an answer without labels is taken as before": {
			`{"party_size":2,"time":"19:00"}`,
			nil,
			map[string]SlotStatus{"party_size": SlotFilled, "time": SlotFilled},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := statuses(ClassifySlots(def, json.RawMessage(tc.input), tc.prov))
			if len(got) != len(tc.want) {
				t.Fatalf("only the required fields are slots: %v", got)
			}
			for f, w := range tc.want {
				if got[f] != w {
					t.Errorf("%s: %s, want %s", f, got[f], w)
				}
			}
		})
	}
}

func TestAnOptionalFieldIsNeverAsked(t *testing.T) {
	slots := ClassifySlots(bookingDef(), json.RawMessage(`{"party_size":2,"time":"19:00"}`), map[string]FieldSource{
		"party_size": {Source: SourceUser}, "time": {Source: SourceUser}, "note": {Source: SourceDefault},
	})
	for _, s := range slots {
		if s.Field == "note" {
			t.Errorf("an optional field is not a slot: %+v", s)
		}
	}
	if got := Asks("x.book", slots, json.RawMessage(`{}`)); len(got) != 0 {
		t.Errorf("nothing to ask: %v", got)
	}
}

// What has to be asked is listed in the order of the fields, with the reason, and with the value
// that was guessed when the person can be asked to confirm it, never with an invented default.
func TestWhatHasToBeAskedIsListedWithTheReasonAndTheGuessOnlyForAConfirmation(t *testing.T) {
	input := json.RawMessage(`{"party_size":6,"time":"19:30"}`)
	slots := ClassifySlots(bookingDef(), input, map[string]FieldSource{
		"party_size": {Source: SourceDefault}, "time": {Source: SourceInferred, Confidence: new(0.3)},
	})
	got := Asks("x.book", slots, input)
	if len(got) != 2 {
		t.Fatalf("%v", got)
	}
	if got[0].Field != "party_size" || got[0].Reason != AskMissing || len(got[0].Assumed) != 0 {
		t.Errorf("a default is asked for as if nothing was given, and its value is not shown: %+v", got[0])
	}
	if got[1].Field != "time" || got[1].Reason != AskConfirm || string(got[1].Assumed) != `"19:30"` || got[1].Capability != "x.book" {
		t.Errorf("a guess is offered for confirmation: %+v", got[1])
	}
	if !slices.IsSortedFunc(got, func(a, b Ask) int {
		switch {
		case a.Field < b.Field:
			return -1
		case a.Field > b.Field:
			return 1
		}
		return 0
	}) {
		t.Errorf("sorted by field: %v", got)
	}
}

func TestAValueOutsideItsCapabilityRangeIsInvalidAndAskedForCorrection(t *testing.T) {
	input := json.RawMessage(`{"party_size":99,"time":"19:00"}`)
	slots := ClassifySlots(bookingDef(), input, map[string]FieldSource{
		"party_size": {Source: SourceUser}, "time": {Source: SourceUser},
	})
	got := statuses(slots)
	if got["party_size"] != SlotStatus("INVALID") {
		t.Fatalf("party_size status = %q, want INVALID", got["party_size"])
	}
	asks := Asks("x.book", slots, input)
	if len(asks) != 1 {
		t.Fatalf("the invalid field is asked for correction: %+v", asks)
	}
	if asks[0].Field != "party_size" || asks[0].Reason != "INVALID" {
		t.Errorf("the invalid field is asked for correction, without showing its value: %+v", asks[0])
	}
	if len(asks[0].Assumed) != 0 {
		t.Errorf("an invalid value is not offered as an assumption: %+v", asks[0])
	}
}
