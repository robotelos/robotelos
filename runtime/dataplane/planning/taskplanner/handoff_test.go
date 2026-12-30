// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// handoffDef is a capability whose required input the person comes back with: a claim's evidence or a permit's notice.
func handoffDef(id, field string, h *Handoff) CapabilityDef {
	return CapabilityDef{
		ID: id, Version: "1", Description: "Records what the user got.", Kind: KindAction, Approval: AskUnattended,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{field},
			"properties": map[string]any{field: map[string]any{"type": "string", "minLength": 1.0}},
		},
		Outputs: []string{"status"}, Outcome: &Outcome{Field: "status", Op: "exists"}, Handoff: h,
	}
}

func TestAHandoffIsDeclaredWithinItsBoundsOrRefused(t *testing.T) {
	const day = 24 * 60 * 60
	for _, h := range []Handoff{
		{WithinSeconds: 60 * day, RemindSeconds: 7 * day, MaxReminders: 3},
		{WithinSeconds: day},
		{WithinSeconds: int64(MaxHandoffWithin / time.Second), RemindSeconds: 3600, MaxReminders: MaxHandoffRemind},
	} {
		if _, err := NewRegistry(handoffDef("claim.close", "evidence", &h)); err != nil {
			t.Errorf("%+v: %v", h, err)
		}
	}
	for why, h := range map[string]Handoff{
		"no time":                         {},
		"negative time":                   {WithinSeconds: -1},
		"longer than the horizon":         {WithinSeconds: int64(MaxHandoffWithin/time.Second) + 1},
		"a period without a number":       {WithinSeconds: 60 * day, RemindSeconds: day},
		"a number without a period":       {WithinSeconds: 60 * day, MaxReminders: 1},
		"more often than every hour":      {WithinSeconds: 60 * day, RemindSeconds: 3599, MaxReminders: 1},
		"a negative number":               {WithinSeconds: 60 * day, RemindSeconds: day, MaxReminders: -1},
		"too many":                        {WithinSeconds: 60 * day, RemindSeconds: day, MaxReminders: MaxHandoffRemind + 1},
		"the last after the time is over": {WithinSeconds: 21 * day, RemindSeconds: 7 * day, MaxReminders: 3},
	} {
		if _, err := NewRegistry(handoffDef("claim.close", "evidence", &h)); err == nil {
			t.Errorf("%s: %+v was accepted", why, h)
		}
	}
	d := handoffDef("claim.close", "evidence", &Handoff{WithinSeconds: day})
	delete(d.InputSchema, "required")
	if _, err := NewRegistry(d); err == nil {
		t.Error("a handoff with nothing to come back with was accepted")
	}
}

func TestOfMissedRemindersOnlyTheLatestIsDue(t *testing.T) {
	h := Handoff{WithinSeconds: 60 * 86400, RemindSeconds: 7 * 86400, MaxReminders: 3}
	asked := time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		after time.Duration
		want  int
	}{{-time.Hour, 0}, {0, 0}, {7*24*time.Hour - time.Second, 0}, {7 * 24 * time.Hour, 1}, {20 * 24 * time.Hour, 2}, {21 * 24 * time.Hour, 3}, {50 * 24 * time.Hour, 3}} {
		if got := h.RemindersDue(asked, asked.Add(c.after)); got != c.want {
			t.Errorf("after %s reminder %d is due, want %d", c.after, got, c.want)
		}
	}
	if got := h.ReminderAt(asked, 2); !got.Equal(asked.Add(14 * 24 * time.Hour)) {
		t.Errorf("the second is due at %s", got)
	}
	if got := (Handoff{WithinSeconds: 86400}).RemindersDue(asked, asked.Add(time.Hour)); got != 0 {
		t.Errorf("a handoff without reminders has %d due", got)
	}
}

// The model is told what a handoff is where the capability is listed, and cannot ask for its values before the plan.
func TestThePlannerPlansAHandoffAndDoesNotAskFirst(t *testing.T) {
	for id, field := range map[string]string{"claim.close": "evidence", "permit.record": "notice"} {
		handoff, plain := handoffDef(id, field, &Handoff{WithinSeconds: 86400}), handoffDef(id, field, nil)
		if !strings.Contains(renderCatalog([]CapabilityDef{handoff}), handoffNote) || strings.Contains(renderCatalog([]CapabilityDef{plain}), handoffNote) {
			t.Errorf("%s: the note stands with a handoff and only there", id)
		}
		c := Clarification{Missing: []Missing{{Capability: id, Field: field}}, Questions: []string{"Which one?"}}
		cat, err := NewRegistry(handoff)
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckClarification(c, cat); !hasIssue(issuesOf(t, err), CodeUnneededClarification) {
			t.Errorf("%s: asking first was accepted: %v", id, err)
		}
		if cat, err = NewRegistry(plain); err != nil {
			t.Fatal(err)
		}
		if err := CheckClarification(c, cat); err != nil {
			t.Errorf("%s without a handoff may be asked for: %v", id, err)
		}
	}
}

// reported is a capability that records a number, a choice and a day that has been: values for which a planner has no word like "unknown".
func reported(id, number, choice, date string) CapabilityDef {
	d := handoffDef(id, number, &Handoff{WithinSeconds: 86400, Past: []string{date}})
	d.InputSchema["required"] = []any{number, choice, date}
	d.InputSchema["properties"] = map[string]any{
		number: map[string]any{"type": "integer", "minimum": 1.0}, choice: map[string]any{"type": "string", "enum": []any{"a", "b"}},
		date: map[string]any{"type": "string", "format": "date"},
	}
	return d
}

func planOf(t *testing.T, id, input, provenance string) json.RawMessage {
	t.Helper()
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Do it"},"steps":[{"key":"last","capability":"` + id + `","input":` + input + `,"provenance":` + provenance + `}]}`)
}

// Whatever the model writes for what the person has not said yet, or if it leaves it out, the plan is taken at once and waits for it; what
// the person did say stays.
func TestOnlyWhatThePersonSaidIsTakenForAHandoff(t *testing.T) {
	now := When{Request: "I measured 132 on Monday", Now: time.Date(2030, 1, 9, 12, 0, 0, 0, time.UTC), Zone: "UTC"} // a Wednesday
	for id, f := range map[string][3]string{"reading.record": {"systolic", "arm", "measured_on"}, "parcel.record": {"number", "shop", "dropped_on"}} {
		cat, err := NewRegistry(reported(id, f[0], f[1], f[2]))
		if err != nil {
			t.Fatal(err)
		}
		user := func(quote, day string) string {
			return `{"source":"user","confidence":1,"quote":"` + quote + `"` + day + `}`
		}
		for why, c := range map[string]struct {
			input, provenance string
			open              []string
			want              string
		}{
			"left out": {`{}`, `{}`, []string{f[0], f[1], f[2]}, `{}`},
			"a placeholder that is no value": {
				`{"` + f[0] + `":"unknown","` + f[1] + `":"unknown","` + f[2] + `":"unknown"}`,
				`{"` + f[0] + `":{"source":"default","confidence":0,"quote":""}}`,
				[]string{f[0], f[1], f[2]},
				`{}`,
			},
			"its own idea": {
				`{"` + f[0] + `":120,"` + f[1] + `":"a"}`, `{"` + f[0] + `":{"source":"derived","confidence":1,"quote":""},"` + f[1] + `":{"source":"inferred","confidence":0.99,"quote":""}}`,
				[]string{f[0], f[1], f[2]},
				`{}`,
			},
			"words nobody said": {`{"` + f[1] + `":"a"}`, `{"` + f[1] + `":` + user("the first", "") + `}`, []string{f[0], f[1], f[2]}, `{}`},
			"what they said": {
				`{"` + f[0] + `":132,"` + f[2] + `":"2030-01-14"}`, `{"` + f[0] + `":` + user("132", "") + `,"` + f[2] + `":` + user("on Monday", `,"day":{"weekday":"monday"}`) + `}`,
				[]string{f[1]},
				`{"` + f[2] + `":"2030-01-14","` + f[0] + `":132}`,
			},
		} {
			d := NextPlanningFor([]json.RawMessage{planOf(t, id, c.input, c.provenance)}, cat, now)
			if why == "what they said" {
				// The model wrote the coming Monday, which has not been: it is faulted, and the last one is taken.
				if d.Kind != DecideAsk || len(d.Feedback) != 1 || d.Feedback[0].Code != CodeDate {
					t.Errorf("%s, a day to come: %v %+v", id, d.Kind, d.Feedback)
				}
				c.input, c.want = strings.Replace(c.input, "2030-01-14", "2030-01-07", 1), strings.Replace(c.want, "2030-01-14", "2030-01-07", 1)
				d = NextPlanningFor([]json.RawMessage{planOf(t, id, c.input, c.provenance)}, cat, now)
			}
			if d.Kind != DecidePlan {
				t.Errorf("%s, %s: %v %+v", id, why, d.Kind, d.Feedback)
				continue
			}
			slices.Sort(c.open)
			got := d.Proposal.Steps[0]
			var have, want map[string]any
			_, _ = json.Unmarshal(got.Input, &have), json.Unmarshal([]byte(c.want), &want)
			a, _ := json.Marshal(have)
			b, _ := json.Marshal(want)
			if !slices.Equal(got.Open, c.open) || !bytes.Equal(a, b) {
				t.Errorf("%s, %s: open %v with input %s, want %v with %s", id, why, got.Open, a, c.open, b)
			}
		}
	}
}

func TestADayThatHasBeenIsCountedBack(t *testing.T) {
	now := time.Date(2030, 1, 9, 12, 0, 0, 0, time.UTC) // a Wednesday
	n := func(i int) *int { return &i }
	for _, c := range []struct {
		day  DaySpec
		want string
	}{
		{DaySpec{Weekday: "monday"}, "2030-01-07"},
		{DaySpec{Weekday: "friday"}, "2030-01-04"},
		{DaySpec{Weekday: "wednesday"}, "2030-01-02"},
		{DaySpec{InDays: n(0)}, "2030-01-09"},
		{DaySpec{InDays: n(-1)}, "2030-01-08"},
		{DaySpec{InDays: n(1)}, ""},
		{DaySpec{InDays: n(-DayHorizon - 1)}, ""},
		{DaySpec{Month: 12, Day: 3}, "2029-12-03"},
		{DaySpec{Month: 1, Day: 9}, "2030-01-09"},
		{DaySpec{Month: 1, Day: 10}, "2029-01-10"},
		{DaySpec{Month: 2, Day: 29}, ""},
		{DaySpec{Month: 1, Day: 10, Year: 2030}, ""},
		{DaySpec{Month: 5, Day: 1, Year: 2028}, "2028-05-01"},
	} {
		if got, ok := c.day.ResolveIn(now, true); got != c.want || ok != (c.want != "") {
			t.Errorf("%+v: %q %v, want %q", c.day, got, ok, c.want)
		}
	}
	if _, ok := (DaySpec{InDays: n(-1)}).Resolve(now); ok {
		t.Error("yesterday was taken for a day to come")
	}
	d := handoffDef("claim.close", "evidence", &Handoff{WithinSeconds: 86400, Past: []string{"evidence"}})
	if _, err := NewRegistry(d); err == nil {
		t.Error("a text was accepted as a day that has been")
	}
}

// Work that does not wait for the person goes first, also when it is written after the handoff; what depends on the handoff follows it.
func TestAHandoffComesAfterTheWorkThatDoesNotWaitForIt(t *testing.T) {
	defs := map[string]CapabilityDef{"x.wait": handoffDef("x.wait", "a", &Handoff{WithinSeconds: 60}), "x.go": handoffDef("x.go", "a", nil)}
	steps := []ProposedStep{
		{Key: "wait", Capability: "x.wait", DependsOn: []string{"prepare"}},
		{Key: "after", Capability: "x.go", DependsOn: []string{"wait"}},
		{Key: "prepare", Capability: "x.go"},
		{Key: "hotel", Capability: "x.go"},
		{Key: "taxi", Capability: "x.go", DependsOn: []string{"hotel"}},
	}
	keys := func(defs map[string]CapabilityDef) string {
		out, err := order(steps, nil, defs)
		if err != nil {
			t.Fatal(err)
		}
		var ks []string
		for _, s := range out {
			ks = append(ks, s.Key)
		}
		return strings.Join(ks, " ")
	}
	if got := keys(defs); got != "prepare hotel taxi wait after" {
		t.Errorf("order %s", got)
	}
	if got := keys(nil); got != "prepare wait after hotel taxi" {
		t.Errorf("without a handoff the written order stays: %s", got)
	}
}
