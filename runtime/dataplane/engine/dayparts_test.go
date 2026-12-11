// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The day, then the time, of one date-and-time field (docs/architecture/design-reminder-day-then-time.md): a half that is valid on its
// own is kept in the payload member parts, and the other half completes the field.

// Thursday 2026-11-26 23:58 in Berlin, and Friday 00:02 four minutes later.
var (
	timeSaidAfterMid = time.Date(2026, 11, 26, 23, 2, 0, 0, time.UTC)
)

// partQuestion asks the moment of a reminder, in Berlin, with the days known from planning and the parts it keeps ("" for none).
func partQuestion(t *testing.T, days, parts string) Obligation {
	t.Helper()
	payload := `{"ask":[{"capability":"reminder.create","field":"at","reason":"MISSING","description":"when"}],"zone":"Europe/Berlin",` +
		`"schema":{"type":"object","properties":{"text":{"type":"string"},"at":{"type":"string","format":"local-date-time"}}}`
	if days != "" {
		payload += `,"days":` + days
	}
	if parts != "" {
		payload += `,"parts":` + parts
	}
	payload += `}`
	o := Obligation{ID: "obl_p", Version: 2}
	if err := o.readPayload(payload); err != nil {
		t.Fatal(err)
	}
	return o
}

func reminderDef(cheap bool) taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{ID: "reminder.create", WrongDateIsCheap: cheap, InputSchema: map[string]any{
		"type": "object", "properties": map[string]any{
			"text": map[string]any{"type": "string"},
			"at":   map[string]any{"type": "string", "format": "local-date-time"},
		},
	}}
}

const (
	keptTomorrow = `{"at":{"day":{"in_days":1},"at":"2026-11-26T22:58:00Z","trigger":"evt_day"}}`
	keptNine     = `{"at":{"time":"09:00","at":"2026-11-26T10:00:00Z","trigger":"evt_time"}}`
)

// takeAt answers the question with one value for "at" and returns the date the step is filled with.
func takeAt(t *testing.T, o Obligation, def taskplanner.CapabilityDef, value, words string, at time.Time) (string, bool, error) {
	t.Helper()
	a := ObligationAnswer{Values: map[string]json.RawMessage{"at": json.RawMessage(value)}, Words: words}
	filled, doubt, err := o.take(a, def, json.RawMessage(`{"text":"call the dentist","at":"2030-06-15T00:00:00"}`), at)
	if err != nil {
		return "", false, err
	}
	var input struct {
		At string `json:"at"`
	}
	if err := json.Unmarshal(filled, &input); err != nil {
		t.Fatal(err)
	}
	return input.At, doubt, nil
}

func TestAKeptDayIsCountedFromTheMessageThatSaidIt(t *testing.T) {
	// "tomorrow" said at 23:58 on Thursday is Friday, also when "at 9" comes after midnight.
	o := partQuestion(t, "", keptTomorrow)
	got, doubt, err := takeAt(t, o, reminderDef(true), `{"time":"09:00"}`, "at 9", timeSaidAfterMid)
	if err != nil || got != "2026-11-27T09:00:00" || doubt {
		t.Errorf("%s, doubt %v, %v; want 2026-11-27T09:00:00 without doubt", got, doubt, err)
	}
}

func TestAKeptTimeIsCompletedByTheDay(t *testing.T) {
	o := partQuestion(t, "", keptNine)
	got, doubt, err := takeAt(t, o, reminderDef(true), `{"day":{"in_days":1}}`, "tomorrow", timeAnsweredAt)
	if err != nil || got != "2026-11-27T09:00:00" || doubt {
		t.Errorf("%s, doubt %v, %v; want 2026-11-27T09:00:00 without doubt", got, doubt, err)
	}
}

func TestAKeptTimeTheWordsDidNotShowIsAskedBack(t *testing.T) {
	o := partQuestion(t, "", `{"at":{"time":"00:00","at":"2026-11-26T10:00:00Z","trigger":"evt_time","unshown":true}}`)
	if _, doubt, err := takeAt(t, o, reminderDef(true), `{"day":{"in_days":1}}`, "tomorrow", timeAnsweredAt); err != nil || !doubt {
		t.Errorf("doubt %v, %v; want doubt", doubt, err)
	}
}

// A kept day is a day the person said, not a known one: where a wrong date is not cheap the completed field asks for a yes.
func TestAKeptDayWhereAWrongDateIsNotCheapIsAskedBack(t *testing.T) {
	o := partQuestion(t, "", keptTomorrow)
	got, doubt, err := takeAt(t, o, reminderDef(false), `{"time":"09:00"}`, "at 9", timeSaidAfterMid)
	if err != nil || got != "2026-11-27T09:00:00" || !doubt {
		t.Errorf("%s, doubt %v, %v; want 2026-11-27T09:00:00 in doubt", got, doubt, err)
	}
}

// The day said last wins over the day known from planning (owner decision 1); it contradicts that day, so it is asked back as an
// answer's day is.
func TestAKeptDayWinsOverTheDayKnownFromPlanning(t *testing.T) {
	o := partQuestion(t, `{"at":"2026-11-30"}`, keptTomorrow)
	got, doubt, err := takeAt(t, o, reminderDef(true), `{"time":"09:00"}`, "at 9", timeSaidAfterMid)
	if err != nil || got != "2026-11-27T09:00:00" || !doubt {
		t.Errorf("%s, doubt %v, %v; want 2026-11-27T09:00:00 in doubt", got, doubt, err)
	}
}

// An answer that gives both halves is a complete answer: it wins over the kept half.
func TestAFullAnswerAfterAKeptHalfUsesTheAnswer(t *testing.T) {
	o := partQuestion(t, "", keptTomorrow)
	got, _, err := takeAt(t, o, reminderDef(true), `{"day":{"in_days":3},"time":"10:00"}`, "Sunday at 10", timeAnsweredAt)
	if err != nil || got != "2026-11-29T10:00:00" {
		t.Errorf("%s, %v; want 2026-11-29T10:00:00", got, err)
	}
}

// An invalid time beside a kept day is refused with its reason.
func TestAnInvalidTimeBesideAKeptDayIsRefusedWithItsReason(t *testing.T) {
	o := partQuestion(t, "", keptTomorrow)
	_, _, err := takeAt(t, o, reminderDef(true), `{"time":"25:00"}`, "at 25:00", timeAnsweredAt)
	var invalid *InputError
	if !errors.As(err, &invalid) || !strings.Contains(invalid.Faults[0].Constraint, "HH:MM") {
		t.Errorf("%v; want the reason HH:MM", err)
	}
}

func TestLeavesHalf(t *testing.T) {
	for _, tc := range []struct {
		name, days, parts, value string
		want                     bool
	}{
		{"a day alone", "", "", `{"day":{"in_days":1}}`, true},
		{"a time alone, no day known", "", "", `{"time":"09:00"}`, true},
		{"a time alone, the day known from planning", `{"at":"2026-11-27"}`, "", `{"time":"09:00"}`, false},
		{"a time beside a kept day", "", keptTomorrow, `{"time":"09:00"}`, false},
		{"a day beside a kept time", "", keptNine, `{"day":{"in_days":1}}`, false},
		{"a day again: it replaces the kept day", "", keptTomorrow, `{"day":{"in_days":2}}`, true},
		{"a time again: it replaces the kept time", "", keptNine, `{"time":"10:00"}`, true},
		{"an invalid time", "", "", `{"time":"25:00"}`, false},
		{"a time not HH:MM", "", "", `{"time":"9"}`, false},
		{"a day that is not real", "", "", `{"day":{"on_month":2,"on_day":30}}`, false},
		{"both halves", "", "", `{"day":{"in_days":1},"time":"09:00"}`, false},
		{"neither half", "", "", `{}`, false},
		{"written out", "", "", `"2026-11-27T09:00:00"`, false},
		{"an unknown member", "", "", `{"day":{"in_days":1},"note":"x"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := partQuestion(t, tc.days, tc.parts)
			if got := o.LeavesHalf(map[string]json.RawMessage{"at": json.RawMessage(tc.value)}, timeAnsweredAt); got != tc.want {
				t.Errorf("LeavesHalf = %v, want %v", got, tc.want)
			}
		})
	}
	// Only a field of the format local-date-time has halves.
	o := Obligation{
		ID: "obl_d", Version: 1, Zone: "UTC", Asks: []taskplanner.Ask{{Capability: "x", Field: "on", Reason: taskplanner.AskMissing}},
		Schema: map[string]any{"properties": map[string]any{"on": map[string]any{"type": "string", "format": "date"}}},
	}
	if o.LeavesHalf(map[string]json.RawMessage{"on": json.RawMessage(`{"day":{"in_days":1}}`)}, timeAnsweredAt) {
		t.Error("a day for a date field is a complete answer")
	}
}

// An engine from before parts reads the payload as it did: the field is still asked, and a half is refused as before.
func TestAnOlderEngineIgnoresTheParts(t *testing.T) {
	payload := `{"ask":[{"capability":"reminder.create","field":"at","reason":"MISSING"}],"zone":"Europe/Berlin","parts":` + keptTomorrow + `}`
	var old struct {
		Ask   []taskplanner.Ask          `json:"ask"`
		Zone  string                     `json:"zone"`
		Given map[string]json.RawMessage `json:"given"`
	}
	if err := json.Unmarshal([]byte(payload), &old); err != nil {
		t.Fatal(err)
	}
	if len(old.Ask) != 1 || old.Ask[0].Field != "at" || len(old.Given) != 0 {
		t.Errorf("an older engine reads %+v", old)
	}
	// Without the parts the time alone has no day to stand on, and is refused.
	o := partQuestion(t, "", "")
	if _, _, err := takeAt(t, o, reminderDef(true), `{"time":"09:00"}`, "at 9", timeAnsweredAt); !errors.Is(err, ErrAnswerInvalid) {
		t.Errorf("%v; want refused", err)
	}
}

// A refusal of the field drops its kept half, unless the refused answer gave only the other half: "tomorrow", then "at 25:00", then
// "at 9" keeps the day.
func TestARefusalKeepsTheDayWhenOnlyTheTimeWasRefused(t *testing.T) {
	for _, tc := range []struct {
		name, refusedValue string
		refused            []string
		keeps              bool
	}{
		{"the time alone was refused", `{"time":"25:00"}`, []string{"at"}, true},
		{"both halves were refused", `{"day":{"in_days":1},"time":"25:00"}`, []string{"at"}, false},
		{"a day was refused", `{"day":{"in_days":2}}`, []string{"at"}, false},
		{"no field of the question named", `{"time":"25:00"}`, []string{"other"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := partQuestion(t, "", keptTomorrow)
			_, parts, changed := keptAfterRefusal(o, tc.refused, map[string]json.RawMessage{"at": json.RawMessage(tc.refusedValue)})
			if _, kept := parts["at"]; kept != tc.keeps || changed == tc.keeps {
				t.Errorf("keeps %v, changed %v; want keeps %v", kept, changed, tc.keeps)
			}
		})
	}
}

// The parts are written beside the kept values, and an empty member is not written at all.
func TestRewritePayloadWritesTheParts(t *testing.T) {
	const payload = `{"ask":[{"field":"at"}],"given":{"x":{"value":"1"}},"parts":{"at":{"day":{"in_days":1}}}}`
	out, err := rewritePayload("obl_p", payload, nil, map[string]partValue{"at": {Time: "09:00", At: timeAnsweredAt, Trigger: "evt_1"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `"given"`) || !strings.Contains(out, `"parts":{"at":{"time":"09:00"`) || strings.Contains(out, "unshown") {
		t.Errorf("written %s", out)
	}
	out, err = rewritePayload("obl_p", payload, nil, nil)
	if err != nil || strings.Contains(out, `"parts"`) || !strings.Contains(out, `"ask"`) {
		t.Errorf("written %s, %v", out, err)
	}
}
