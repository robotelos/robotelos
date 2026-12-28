// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A Tuesday, 11:00 in Berlin.
func tuesday(t *testing.T) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(2026, 11, 17, 11, 0, 0, 0, loc)
}

// The code holds no word of any language (DESIGN-LANGUAGE-FREE-DAYS.md): the model copies the day from the calendar of the call, in
// whatever language the request is, and the code gives it no list of day names to resolve.
func TestTheCallCarriesTheCalendarAndNoDaysResolvedByCode(t *testing.T) {
	in := PlanningInput{
		Catalog: []CapabilityDef{reminderDef()}, Now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), Zone: "Europe/Berlin",
		Request: "Rappelle-moi vendredi à 14h30 de payer le loyer",
	}
	_, user, err := RenderPlanning(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(user, "<days>") {
		t.Errorf("the code resolved a day from a word list:\n%s", user)
	}
	if !strings.Contains(user, "Friday 2026-11-20") || !strings.Contains(user, "Tuesday 2026-11-17 (today)") {
		t.Errorf("the calendar of the call is what the model copies a day from:\n%s", user)
	}
}

func dateCatalog(t *testing.T) *Registry {
	t.Helper()
	def := CapabilityDef{
		ID: "x.do", Version: "1", Description: "Does it.", Kind: KindAction, Approval: AskUnattended,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"d"},
			"properties": map[string]any{
				"d": map[string]any{"type": "string", "format": "date"},
				"t": map[string]any{"type": "string", "format": "date-time"},
				"l": map[string]any{"type": "string", "format": "local-date-time"},
				"n": map[string]any{"type": "string", "maxLength": 20.0},
			},
		},
		Outputs: []string{"status"}, Outcome: &Outcome{Field: "status", Op: "exists"},
	}
	r, err := NewRegistry(def)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func stepWith(input string) Proposal {
	return Proposal{Steps: []ProposedStep{{Key: "a", Capability: "x.do", Input: json.RawMessage(input)}}}
}

// A day is checked by its shape, never by what a word of the request means: it is not before today and not beyond the horizon, in the
// zone of the account, in each of the date formats.
func TestADayBeforeTodayOrBeyondTheHorizonIsAFaultWithTheLimit(t *testing.T) {
	cat := dateCatalog(t)
	w := When{Request: "any request, in any language", Now: tuesday(t), Zone: "Europe/Berlin"}

	if got := CheckDates(w, stepWith(`{"d":"2026-11-17","l":"2026-11-17T08:00:00","t":"2026-11-16T23:30:00Z","n":"Mon"}`), cat); len(got) != 0 {
		t.Errorf("today in all three formats (the instant is 00:30 of today in Berlin) is no fault: %v", got)
	}
	if got := CheckDates(w, stepWith(`{"d":"2031-11-17"}`), cat); len(got) != 0 {
		t.Errorf("the last day of the horizon is no fault: %v", got)
	}
	got := CheckDates(w, stepWith(`{"d":"2026-11-16","l":"2026-11-16T23:00:00","t":"2026-11-16T22:30:00Z"}`), cat)
	if len(got) != 3 {
		t.Fatalf("each of the three fields is before today (the instant is 23:30 on the 16th in Berlin): %v", got)
	}
	for _, is := range got {
		if is.Code != CodeDate || is.Detail != "NOT BEFORE 2026-11-17" || !strings.HasPrefix(is.Path, "steps[0].input/") {
			t.Errorf("the fault carries a code, a path and the limit: %+v", is)
		}
	}
	if got[0].Path != "steps[0].input/d" || got[1].Path != "steps[0].input/l" || got[2].Path != "steps[0].input/t" {
		t.Errorf("the faults are sorted by path: %v", got)
	}
	far := CheckDates(w, stepWith(`{"d":"2031-11-18"}`), cat)
	if len(far) != 1 || far[0].Detail != "NOT AFTER 2031-11-17" {
		t.Errorf("a day beyond the horizon: %v", far)
	}
}

// Without the context there is nothing to compare with, and the check says nothing.
func TestTheDateCheckStaysSilentWithoutTheTimeOrTheZone(t *testing.T) {
	cat := dateCatalog(t)
	past := stepWith(`{"d":"2020-01-01"}`)
	for name, w := range map[string]When{
		"no context at all":    {},
		"no time":              {Request: "Do it", Zone: "Europe/Berlin"},
		"a zone that is wrong": {Request: "Do it", Now: tuesday(t), Zone: "Mars/Base"},
	} {
		if got := CheckDates(w, past, cat); len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func reminderAnswer(at string) json.RawMessage {
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind"},"steps":[{"key":"r","capability":"reminder.create","input":{"text":"pay the rent","at":"` + at + `"}}]}`)
}

// The check is part of the decision: a day in the past goes back to the model as a fault, once, and the corrected answer is taken.
func TestADayInThePastIsRepairedThroughTheSameDecisionAsEveryOtherFault(t *testing.T) {
	cat, err := NewRegistry(reminderDef())
	if err != nil {
		t.Fatal(err)
	}
	// "at 2:30 pm" is in the request: the check asks back a time nobody said.
	w := When{Request: "Rappelle-moi vendredi à 14h30 (at 2:30 pm) de payer le loyer", Now: tuesday(t), Zone: "Europe/Berlin"}

	past := reminderAnswer("2026-11-13T14:30:00")
	d := NextPlanningFor([]json.RawMessage{past}, cat, w)
	if d.Kind != DecideAsk || len(d.Feedback) != 1 || d.Feedback[0].Code != CodeDate || d.Feedback[0].Detail != "NOT BEFORE 2026-11-17" {
		t.Fatalf("a day in the past must be asked again with the limit: %+v", d)
	}
	if d := NextPlanningFor([]json.RawMessage{past, reminderAnswer("2026-11-20T14:30:00")}, cat, w); d.Kind != DecidePlan {
		t.Errorf("the corrected answer is taken: %+v", d)
	}
	if d := NextPlanningFor([]json.RawMessage{past, past}, cat, w); d.Kind != DecideStop {
		t.Errorf("the same fault twice still stops the planner: %+v", d)
	}
	if d := NextPlanning([]json.RawMessage{past}, cat); d.Kind != DecidePlan {
		t.Errorf("without the context nothing is checked: %+v", d)
	}
}

// The marker list of the time check is English only (a known limit): "à 14h30" carries no marker it knows, so the time is asked back.
// Five committed planner eval cases would now be asked: rem-tomorrow-de, rem-date-de, table-de, calendar-de, rem-in-two-hours.
func TestAFrenchTimeIsAskedBackBecauseTheMarkerListIsEnglishOnly(t *testing.T) {
	cat, err := NewRegistry(reminderDef())
	if err != nil {
		t.Fatal(err)
	}
	w := When{Request: "Rappelle-moi vendredi à 14h30 de payer le loyer", Now: tuesday(t), Zone: "Europe/Berlin"}
	d := NextPlanningFor([]json.RawMessage{reminderAnswer("2026-11-20T14:30:00")}, cat, w)
	if d.Kind != DecideClarify || len(d.Asks) != 1 || d.Asks[0].Field != "at" || d.Asks[0].Reason != AskConfirm {
		t.Fatalf("a time written in French is asked back: %+v", d)
	}
}

func bookCatalogWithDay(t *testing.T) *Registry {
	t.Helper()
	def := CapabilityDef{
		ID: "x.book", Version: "1", Description: "Books it.", Kind: KindAction, Approval: AskUnattended,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"date", "time"},
			"properties": map[string]any{
				"date": map[string]any{"type": "string", "format": "date"},
				"time": map[string]any{"type": "string", "minLength": 5.0, "maxLength": 5.0},
			},
		},
		Outputs: []string{"status"}, Outcome: &Outcome{Field: "status", Op: "exists"},
	}
	r, err := NewRegistry(def)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func bookNoDay() json.RawMessage {
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book"},"steps":[{"key":"b","capability":"x.book","input":{"time":"19:00"},"provenance":{"time":{"source":"user","confidence":1,"quote":"19:00"}}}]}`)
}

func bookWithDay() json.RawMessage {
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book"},"steps":[{"key":"b","capability":"x.book","input":{"date":"2026-11-18","time":"19:00"},"provenance":{"date":{"source":"derived","confidence":1,"quote":"demain"},"time":{"source":"user","confidence":1,"quote":"19:00"}}}]}`)
}

// A day the model left out goes back to it once, the way every other fault does; code does not put a day in from a word list. Only when the
// model leaves it out again is the person asked.
func TestAMissingDayGoesBackToTheModelOnceAndThenThePersonIsAsked(t *testing.T) {
	cat := bookCatalogWithDay(t)
	w := When{Request: "Réserve une table demain à 19:00", Now: tuesday(t), Zone: "Europe/Berlin"}

	d := NextPlanningFor([]json.RawMessage{bookNoDay()}, cat, w)
	if d.Kind != DecideAsk || len(d.Feedback) != 1 || d.Feedback[0].Code != CodeInput || d.Feedback[0].Detail != "REQUIRED" || d.Feedback[0].Path != "steps[0].input/date" {
		t.Fatalf("the first answer without a day goes back: %+v", d)
	}
	if d := NextPlanningFor([]json.RawMessage{bookNoDay(), bookWithDay()}, cat, w); d.Kind != DecidePlan {
		t.Errorf("the day the model gave the second time is taken: %+v", d)
	}
	d = NextPlanningFor([]json.RawMessage{bookNoDay(), bookNoDay()}, cat, w)
	if d.Kind != DecideClarify || !d.FromSlots || len(d.Asks) != 1 || d.Asks[0].Field != "date" {
		t.Errorf("a second answer without a day asks the person for the day: %+v", d)
	}
}

// The model says what the person means by a day in a form that is the same in every language (a weekday number, a number of days, a
// month and a day), and code works out the date. A small model that is asked to copy a date from a calendar writes a Friday for a
// Saturday (measured: qwen3:8b, "am Samstag", 2026-11-27 for 2026-11-21); it translates well and counts badly.
func TestADaySpecIsResolvedByCodeInsteadOfBeingCountedByTheModel(t *testing.T) {
	now := tuesday(t) // Tuesday 2026-11-17, 11:00 in Berlin
	three, zero, ten := 3, 0, 10
	for name, tc := range map[string]struct {
		spec DaySpec
		want string
	}{
		"a Saturday": {DaySpec{Weekday: "saturday"}, "2026-11-21"},
		"a Sunday":   {DaySpec{Weekday: "sunday"}, "2026-11-22"},
		"a Monday":   {DaySpec{Weekday: "monday"}, "2026-11-23"},
		"the weekday of today means the next one": {DaySpec{Weekday: "tuesday"}, "2026-11-24"},
		"today":              {DaySpec{InDays: &zero}, "2026-11-17"},
		"in three days":      {DaySpec{InDays: &three}, "2026-11-20"},
		"a date with a year": {DaySpec{Month: 6, Day: 15, Year: 2030}, "2030-06-15"},
		"a date without a year, still ahead this year": {DaySpec{Month: 12, Day: 1}, "2026-12-01"},
		"a date without a year that has passed":        {DaySpec{Month: 3, Day: 2}, "2027-03-02"},
		"today again, as a date":                       {DaySpec{Month: 11, Day: 17}, "2026-11-17"},
	} {
		got, ok := tc.spec.Resolve(now)
		if !ok || got != tc.want {
			t.Errorf("%s: %q %v, want %q", name, got, ok, tc.want)
		}
	}
	for name, spec := range map[string]DaySpec{
		"nothing":               {},
		"a weekday that is not": {Weekday: "funday"},
		"a day that is not":     {Month: 2, Day: 30},
		"two meanings at once":  {Weekday: "friday", InDays: &ten},
		"a negative offset":     {InDays: new(-1)},
	} {
		if got, ok := spec.Resolve(now); ok {
			t.Errorf("%s: resolved to %q", name, got)
		}
	}
}

// The plan says "2026-11-27" but its label says a Saturday: the label wins, and the time of the day the model wrote stays.
func TestAnAnswerWhoseLabelNamesADayHasTheDayOfTheLabel(t *testing.T) {
	cat := dateCatalog(t)
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Do"},"steps":[
	  {"key":"a","capability":"x.do","input":{"d":"2026-11-27","l":"2026-11-27T20:00:00"},
	   "provenance":{"d":{"source":"derived","confidence":1,"quote":"am Samstag","day":{"weekday":"saturday"}},
	                 "l":{"source":"derived","confidence":1,"quote":"am Samstag um 20 Uhr","day":{"weekday":"saturday"}}}}]}`)
	a, err := DecodeAnswer(raw)
	if err != nil {
		t.Fatal(err)
	}
	ApplyDays(When{Request: "am Samstag um 20 Uhr", Now: tuesday(t), Zone: "Europe/Berlin"}, a.Plan, cat)
	var in map[string]string
	if err := json.Unmarshal(a.Plan.Steps[0].Input, &in); err != nil {
		t.Fatal(err)
	}
	if in["d"] != "2026-11-21" || in["l"] != "2026-11-21T20:00:00" {
		t.Errorf("the days were not set from the labels: %v", in)
	}
	// A label without a day leaves the model's own date alone.
	plain := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Do"},"steps":[
	  {"key":"a","capability":"x.do","input":{"d":"2030-06-15"},"provenance":{"d":{"source":"user","confidence":1,"quote":"2030-06-15"}}}]}`)
	b, err := DecodeAnswer(plain)
	if err != nil {
		t.Fatal(err)
	}
	ApplyDays(When{Request: "2030-06-15", Now: tuesday(t), Zone: "Europe/Berlin"}, b.Plan, cat)
	if string(b.Plan.Steps[0].Input) != `{"d":"2030-06-15"}` {
		t.Errorf("a date the person wrote was changed: %s", b.Plan.Steps[0].Input)
	}
}

// The answer schema lets the model give the day, and nothing else about it.
func TestTheAnswerSchemaAllowsADayInTheLabel(t *testing.T) {
	schema, err := AnswerSchema(dateCatalog(t).List())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(schema), `"weekday"`) || !strings.Contains(string(schema), `"in_days"`) {
		t.Errorf("the schema has no way to say a day:\n%s", schema)
	}
}

// A weekday label that agrees with the date the model wrote (it is that weekday) never changes it: the model wrote the day it meant ("June 15, 2030" is a
// Saturday): the date stays. A weekday that disagrees with the date, or a date within the week, is counted by code.
func TestAWeekdayLabelDoesNotOverwriteAnExplicitDateItAgreesWith(t *testing.T) {
	cat := dateCatalog(t)
	for name, tc := range map[string]struct{ written, weekday, want, quote string }{
		"a far date that is that weekday":            {"2030-06-15", "saturday", "2030-06-15", "x"},
		"a far date that is another weekday":         {"2030-06-15", "thursday", "2026-11-19", "x"},
		"the wrong week of the same weekday":         {"2026-11-28", "saturday", "2026-11-28", "x"},
		"a date within the week, wrong":              {"2026-11-27", "saturday", "2026-11-21", "x"},
		"a date within the week, right":              {"2026-11-21", "saturday", "2026-11-21", "x"},
		"today under the weekday of today (tonight)": {"2026-11-17", "tuesday", "2026-11-17", "x"},
		// The day of the month is in the words the person wrote: a date written out, whatever weekday the label says.
		"a date written out under the wrong weekday":          {"2026-12-01", "thursday", "2026-12-01", "am 1. Dezember um 10 Uhr"},
		"the day of the month is not in the words":            {"2026-11-26", "friday", "2026-11-20", "on Friday at 14:30"},
		"a number of a time of day is not a day of the month": {"2026-11-30", "friday", "2026-11-20", "am Freitag um 14:30"},
		"the hour is not a day of the month either":           {"2026-11-14", "friday", "2026-11-20", "am Freitag um 14:30"},
	} {
		raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Do"},"steps":[{"key":"a","capability":"x.do","input":{"d":"` + tc.written + `"},"provenance":{"d":{"source":"derived","confidence":1,"quote":"` + tc.quote + `","day":{"weekday":"` + tc.weekday + `"}}}}]}`)
		a, err := DecodeAnswer(raw)
		if err != nil {
			t.Fatal(err)
		}
		ApplyDays(When{Request: "x", Now: tuesday(t), Zone: "Europe/Berlin"}, a.Plan, cat)
		if got := string(a.Plan.Steps[0].Input); got != `{"d":"`+tc.want+`"}` {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

// A booking years ahead is a real request (a wedding, a conference): the horizon is five years, and a year that is a typing slip is still refused.
func TestABookingFourYearsAheadIsNoFaultAndATypingSlipIs(t *testing.T) {
	cat := dateCatalog(t)
	w := When{Request: "any request", Now: tuesday(t), Zone: "Europe/Berlin"}
	if got := CheckDates(w, stepWith(`{"d":"2030-06-15"}`), cat); len(got) != 0 {
		t.Errorf("15 June 2030 is no fault: %v", got)
	}
	if got := CheckDates(w, stepWith(`{"d":"2099-06-15"}`), cat); len(got) != 1 {
		t.Errorf("the year 2099 is a typing slip: %v", got)
	}
}
