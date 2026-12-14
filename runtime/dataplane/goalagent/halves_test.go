// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A half of a date-and-time field that is valid on its own goes to KeepPartial, not to AnswerObligation: recorded as an answer it would be
// refused and lost (design-reminder-day-then-time.md). An invalid half stays an answer, so that its refusal tells the reason.
func TestAHalfOfADateAndTimeIsKeptNotAnswered(t *testing.T) {
	at := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	question := func(days map[string]string) engine.Obligation {
		return engine.Obligation{
			ID: "obl_1", Version: 1, Zone: "Europe/Berlin", Days: days,
			Asks:   []taskplanner.Ask{{Capability: "reminder.create", Field: "at", Reason: taskplanner.AskMissing}},
			Schema: map[string]any{"properties": map[string]any{"at": map[string]any{"type": "string", "format": "local-date-time"}}},
		}
	}
	for _, tc := range []struct {
		name, value string
		days        map[string]string
		answers     bool
	}{
		{"a day alone is kept", `{"day":{"in_days":1}}`, nil, false},
		{"a time alone with no day is kept", `{"time":"09:00"}`, nil, false},
		{"a time alone with the day known is an answer", `{"time":"09:00"}`, map[string]string{"at": "2026-11-27"}, true},
		{"an invalid time is an answer, refused with its reason", `{"time":"25:00"}`, nil, true},
		{"both halves are an answer", `{"day":{"in_days":1},"time":"09:00"}`, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answer := map[string]json.RawMessage{"at": json.RawMessage(tc.value)}
			if got := answersWhole(question(tc.days), answer, true, at); got != tc.answers {
				t.Errorf("answersWhole = %v, want %v", got, tc.answers)
			}
		})
	}
	// An answer that does not give every asked field is never recorded as an answer.
	if answersWhole(question(nil), map[string]json.RawMessage{}, false, at) {
		t.Error("an incomplete answer was recorded")
	}
}
