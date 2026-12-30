// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// A schedule that was set up is told: a model may say so with its own assertion, and the fixed words, when no model can, give the end
// and say nothing was done yet.
func TestAStandingScheduleThatWasSetUpIsTold(t *testing.T) {
	f := Fact{ID: "f2", Kind: KindStandingCreated, Data: map[string]any{"task": "Brief me", "at": "07:00", "days": []any{"monday"}, "zone": "Europe/Berlin", "until": "2027-03-31 23:59"}}
	if got := AllowedAsserts([]Fact{f}); !slices.Equal(got, []string{AssertStandingCreated}) {
		t.Errorf("allowed %v, want only %s", got, AssertStandingCreated)
	}
	text, ok := Fallback(f)
	if !ok || !strings.Contains(text, "2027-03-31 23:59") {
		t.Errorf("fallback %q %v, want the end", text, ok)
	}
	if _, ok := Fallback(Fact{Kind: KindStandingCreated}); ok {
		t.Error("a fact without an end has fixed words")
	}
}

// What a person asked to be told about is told with its own assertion. Without a model the message is the time and what the person wrote
// for it, with no word of any language; a fact without values has no such message.
func TestAThingThatIsDueIsToldFromItsValues(t *testing.T) {
	f := Fact{ID: "f2", Kind: KindThingDue, Data: map[string]any{"type": "reminder", "at": "2027-03-01 09:00", "zone": "Europe/Berlin", "values": map[string]any{"text": "Call Anna"}}}
	if got := AllowedAsserts([]Fact{f}); !slices.Equal(got, []string{AssertThingDue}) {
		t.Errorf("allowed %v, want only %s", got, AssertThingDue)
	}
	if text, ok := Fallback(f); !ok || text != "2027-03-01 09:00: Call Anna" {
		t.Errorf("fallback %q %v, want the time and the text", text, ok)
	}
	if _, ok := Fallback(Fact{Kind: KindThingDue, Data: map[string]any{"at": "2027-03-01 09:00"}}); ok {
		t.Error("a fact without values has a message")
	}
	// Values are told in the order of their names, also when they arrive as stored JSON; one that is no text is left out.
	stored := Fact{Kind: KindThingDue, Data: map[string]any{"at": "2027-03-01 09:00", "values": map[string]any{
		"b": json.RawMessage(`"the blue parcel"`), "a": "Station", "c": json.RawMessage(`7`), "d": 3,
	}}}
	if text, ok := Fallback(stored); !ok || text != "2027-03-01 09:00: Station; the blue parcel" {
		t.Errorf("fallback %q %v, want the values in the order of their names", text, ok)
	}
	if text, ok := Fallback(Fact{Kind: KindThingDue, Data: map[string]any{"values": map[string]any{"text": "Call Anna"}}}); !ok || text != "Call Anna" {
		t.Errorf("fallback %q %v without a time, want the text alone", text, ok)
	}
	// A message that only replies does not tell it: the assertion is required, whatever else the facts allow.
	said := Fact{ID: "f1", Kind: KindUserMessage, Data: map[string]any{"text": "Remind me"}}
	if got := Required([]Fact{said, f}); !slices.Equal(got, []string{AssertThingDue}) {
		t.Errorf("required %v, want %s", got, AssertThingDue)
	}
	if got := Required([]Fact{said}); len(got) != 0 {
		t.Errorf("a message of the person alone requires %v", got)
	}
}
