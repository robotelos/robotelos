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

// The design is DESIGN-TYPED-DATE-ANSWERS.md: the model says which day and time were meant, code works out the date.

func dateDef(format string) taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{ID: "test.when", InputSchema: map[string]any{
		"type": "object", "additionalProperties": false, "required": []any{"at"},
		"properties": map[string]any{"at": map[string]any{"type": "string", "format": format}},
	}}
}

func dateObligation(reason, assumed, zone string, days map[string]string) Obligation {
	o := Obligation{ID: "obl_d", Version: 1, Zone: zone, Days: days, Asks: []taskplanner.Ask{{Capability: "test.when", Field: "at", Reason: reason}}}
	if assumed != "" {
		o.Asks[0].Assumed = json.RawMessage(`"` + assumed + `"`)
	}
	return o
}

func composeAt(t *testing.T, o Obligation, format, value, at string) (string, error) {
	t.Helper()
	var instant time.Time
	if at != "" {
		var err error
		if instant, err = time.Parse(time.RFC3339, at); err != nil {
			t.Fatal(err)
		}
	}
	a := ObligationAnswer{Values: map[string]json.RawMessage{"at": json.RawMessage(value)}}
	def := dateDef(format)
	composed, _, err := composeDates(o, a, def, instant)
	if err != nil {
		return "", err
	}
	filled, err := o.Fill(composed, def, nil)
	if err != nil {
		return "", err
	}
	var in map[string]any
	if err := json.Unmarshal(filled, &in); err != nil {
		t.Fatal(err)
	}
	s, _ := in["at"].(string)
	return s, nil
}

func TestTheDateOfAnAnswerIsComposedByCode(t *testing.T) {
	const local, day = "local-date-time", "date"
	berlin := func(days map[string]string) Obligation { return dateObligation("MISSING", "", "Europe/Berlin", days) }
	cases := []struct {
		name, format, value, at string
		o                       Obligation
		want                    string
	}{
		{"tomorrow at nine", local, `{"day":{"in_days":1},"time":"09:00"}`, "2026-11-26T10:00:00Z", berlin(nil), "2026-11-27T09:00:00"},
		// 23:30 in UTC is already the next day in Auckland: tomorrow counts from the day there.
		{"a zone ahead of UTC near midnight", local, `{"day":{"in_days":1},"time":"09:00"}`, "2026-11-26T23:30:00Z", dateObligation("MISSING", "", "Pacific/Auckland", nil), "2026-11-28T09:00:00"},
		{"a zone behind UTC near midnight", day, `{"day":{"in_days":0}}`, "2026-11-26T02:00:00Z", dateObligation("MISSING", "", "America/New_York", nil), "2026-11-25"},
		// The night the clocks go forward: 23:30 UTC on 28 March is 00:30 on the 29th in Berlin.
		{"the night the clocks go forward", local, `{"day":{"in_days":1},"time":"08:00"}`, "2026-03-28T23:30:00Z", berlin(nil), "2026-03-30T08:00:00"},
		// The night they go back: 22:30 UTC on 24 October is 00:30 on the 25th in Berlin.
		{"the night the clocks go back", day, `{"day":{"in_days":1}}`, "2026-10-24T22:30:00Z", berlin(nil), "2026-10-26"},
		{"a weekday", day, `{"day":{"weekday":"monday"}}`, "2026-11-26T10:00:00Z", berlin(nil), "2026-11-30"},
		{"a date of a month, next year", day, `{"day":{"on_month":3,"on_day":4}}`, "2026-11-26T10:00:00Z", berlin(nil), "2027-03-04"},
		{"a past year is taken as said", day, `{"day":{"on_month":3,"on_day":4,"on_year":2020}}`, "2026-11-26T10:00:00Z", berlin(nil), "2020-03-04"},
		{"a time only, with the day the person named before", local, `{"time":"09:00"}`, "2026-11-26T10:00:00Z", berlin(map[string]string{"at": "2026-12-01"}), "2026-12-01T09:00:00"},
		{"a time only, on a guess to confirm", local, `{"time":"09:00"}`, "2026-11-26T10:00:00Z", dateObligation("CONFIRM", "2026-12-02T10:00:00", "UTC", nil), "2026-12-02T09:00:00"},
		{"a day said again wins over the one before", local, `{"day":{"in_days":0},"time":"22:00"}`, "2026-11-26T10:00:00Z", berlin(map[string]string{"at": "2026-12-01"}), "2026-11-26T22:00:00"},
		{"a plain string stays", local, `"2026-12-03T07:00:00"`, "2026-11-26T10:00:00Z", berlin(nil), "2026-12-03T07:00:00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for range 2 { // the same command composes the same date
				got, err := composeAt(t, tc.o, tc.format, tc.value, tc.at)
				if err != nil || got != tc.want {
					t.Fatalf("composed %q, %v; want %q", got, err, tc.want)
				}
			}
		})
	}
}

func TestADateThatCannotBeComposedIsRefusedWithItsReason(t *testing.T) {
	const local, day, at = "local-date-time", "date", "2026-11-26T10:00:00Z"
	o := dateObligation("MISSING", "", "Europe/Berlin", nil)
	cases := []struct{ name, format, value, at, reason string }{
		{"a time only and no day known", local, `{"time":"09:00"}`, at, "a day is needed"},
		{"a day only", local, `{"day":{"in_days":1}}`, at, "a time is needed"},
		{"a date with a time", day, `{"day":{"in_days":1},"time":"09:00"}`, at, "a date has no time"},
		{"nothing at all", day, `{}`, at, "a day is needed"},
		{"two kinds of day", day, `{"day":{"in_days":1,"weekday":"monday"}}`, at, "the day is not a real or unambiguous day"},
		{"an empty day", day, `{"day":{}}`, at, "the day is not a real or unambiguous day"},
		{"beyond the horizon", day, `{"day":{"in_days":100000}}`, at, "the day is not a real or unambiguous day"},
		{"a date that does not exist", day, `{"day":{"on_month":2,"on_day":30}}`, at, "the day is not a real or unambiguous day"},
		{"24:00", local, `{"day":{"in_days":1},"time":"24:00"}`, at, "the time must be HH:MM"},
		{"9h", local, `{"day":{"in_days":1},"time":"9h"}`, at, "the time must be HH:MM"},
		{"one digit for the hour", local, `{"day":{"in_days":1},"time":"9:00"}`, at, "the time must be HH:MM"},
		{"a member nobody knows", day, `{"day":{"in_days":1},"zone":"UTC"}`, at, "the value is not a day and a time"},
		{"no instant was recorded", day, `{"day":{"in_days":1}}`, "", "the day cannot be worked out"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := composeAt(t, o, tc.format, tc.value, tc.at)
			var fault *InputError
			if !errors.As(err, &fault) || len(fault.Faults) != 1 || fault.Faults[0].Path != "/at" {
				t.Fatalf("err = %v, want one fault of /at", err)
			}
			c := fault.Faults[0].Constraint
			if !strings.Contains(c, "date") || !strings.HasSuffix(c, "; "+tc.reason) {
				t.Errorf("constraint = %q, want the field's and %q", c, tc.reason)
			}
		})
	}
}

func TestADayObjectForAFieldThatIsNoDateIsRefused(t *testing.T) {
	o := modelObligation()
	a := ObligationAnswer{Values: map[string]json.RawMessage{"model_id": json.RawMessage(`{"day":{"in_days":1}}`)}}
	composed, _, err := composeDates(o, a, createDraftDef(), obligationNow)
	if err != nil {
		t.Fatalf("composeDates leaves it to the contract: %v", err)
	}
	if _, err := o.Fill(composed, createDraftDef(), json.RawMessage(`{"name":"a"}`)); !errors.Is(err, ErrAnswerInvalid) {
		t.Fatalf("Fill = %v, want ErrAnswerInvalid", err)
	}
}

// Which answers need the person's yes: a day of the answer that contradicts the known day, or a day without a known one for a capability
// that does not say a wrong date is cheap.
func TestWhenTheDayOfAnAnswerIsInDoubt(t *testing.T) {
	const at = "2026-11-26T10:00:00Z"
	instant, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]string{"at": "2026-11-27"}
	for _, tc := range []struct {
		name, value  string
		days         map[string]string
		cheap, doubt bool
	}{
		{"the known day", `{"day":{"in_days":1},"time":"09:00"}`, named, false, false},
		{"another day", `{"day":{"in_days":2},"time":"09:00"}`, named, false, true},
		{"another day, cheap", `{"day":{"in_days":2},"time":"09:00"}`, named, true, true},
		{"no known day", `{"day":{"in_days":2},"time":"09:00"}`, nil, false, true},
		{"no known day, cheap", `{"day":{"in_days":2},"time":"09:00"}`, nil, true, false},
		{"a time alone", `{"time":"09:00"}`, named, false, false},
		// A date written as a string is judged like a day object: its date part is the day.
		{"the known day written out", `"2026-11-27T09:00:00"`, named, false, false},
		{"another day written out", `"2026-11-29T09:00:00"`, named, false, true},
		{"another day written out, cheap", `"2026-11-29T09:00:00"`, named, true, true},
		{"written out, no known day", `"2026-11-29T09:00:00"`, nil, false, true},
		{"written out, no known day, cheap", `"2026-11-29T09:00:00"`, nil, true, false},
		{"no date at all", `"tomorrow"`, nil, false, false},
	} {
		def := dateDef("local-date-time")
		def.WrongDateIsCheap = tc.cheap
		o := dateObligation(taskplanner.AskMissing, "", "UTC", tc.days)
		a := ObligationAnswer{Values: map[string]json.RawMessage{"at": json.RawMessage(tc.value)}}
		_, doubt, err := composeDates(o, a, def, instant)
		if err != nil || doubt != tc.doubt {
			t.Errorf("%s: doubt %v, %v; want %v", tc.name, doubt, err, tc.doubt)
		}
	}
}

// The question keeps the days the person had named for its fields, worked out from the time and zone of the planning.
func TestTheQuestionKeepsTheDaysThePersonNamed(t *testing.T) {
	answer := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"w","capability":"test.when","input":{"at":"2030-01-01T00:00:00"},"provenance":{"at":{"source":"default","confidence":0,"quote":"tomorrow","day":{"in_days":1}}}}]}`)
	when := taskplanner.When{Request: "remind me tomorrow", Now: time.Date(2026, 11, 26, 23, 30, 0, 0, time.UTC), Zone: "Pacific/Auckland"}
	asks := []taskplanner.Ask{{Step: "w", Capability: "test.when", Field: "at"}}
	if got := namedDays(when, answer, "w", asks); len(got) != 1 || got["at"] != "2026-11-28" {
		t.Errorf("days = %v", got)
	}
	if got := namedDays(when, answer, "other", asks); len(got) != 0 {
		t.Errorf("a step the answer has not got: %v", got)
	}
	if got := namedDays(when, json.RawMessage(`{`), "w", asks); len(got) != 0 {
		t.Errorf("an answer that cannot be read: %v", got)
	}
}

// The day of a guess that was shown to be confirmed is a known day: another one is asked back even where a wrong date is cheap and the
// person had named none.
func TestAContradictedGuessToConfirmIsInDoubt(t *testing.T) {
	instant := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	def := dateDef("local-date-time")
	def.WrongDateIsCheap = true
	o := dateObligation(taskplanner.AskConfirm, "2026-12-02T10:00:00", "UTC", nil)
	for value, want := range map[string]bool{
		`{"day":{"in_days":3},"time":"09:00"}`: true,
		`"2026-12-03T09:00:00"`:                true,
		`"2026-12-02T09:00:00"`:                false,
		`{"time":"09:00"}`:                     false,
	} {
		a := ObligationAnswer{Values: map[string]json.RawMessage{"at": json.RawMessage(value)}}
		if _, doubt, err := composeDates(o, a, def, instant); err != nil || doubt != want {
			t.Errorf("%s: doubt %v, %v; want %v", value, doubt, err, want)
		}
	}
}
