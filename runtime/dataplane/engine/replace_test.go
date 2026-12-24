// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// A kept value can be corrected (design-vague-and-not-that-part.md, V1): the new value replaces it after the same check a first value
// gets. One that fails it replaces nothing and says why.

var correctedAt = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC) // Thursday, two hours after keptAt

const friday = `{"day":{"weekday":"friday"}}`

func raws(values map[string]string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range values {
		out[k] = json.RawMessage(v)
	}
	return out
}

func keptTimeEight(t *testing.T, unshown bool) Obligation {
	t.Helper()
	extra := ""
	if unshown {
		extra = `,"unshown":true`
	}
	return keptQuestion(t, `{"time":{"value":"20:00","at":"`+keptAt+`","trigger":"evt_1"`+extra+`}}`)
}

func TestACorrectionReplacesAKeptValueWithItsInstantAndMessage(t *testing.T) {
	o := keptTimeEight(t, false)
	out, replaced, refused := o.replaceKept(raws(map[string]string{"time": `"21:00"`}), nil, correctedAt, "evt_2", "no, at 21:00")
	if !slices.Equal(replaced, []string{"time"}) || len(refused) != 0 {
		t.Fatalf("replaced %v, refused %v", replaced, refused)
	}
	k := out.kept["time"]
	if string(k.Value) != `"21:00"` || !k.At.Equal(correctedAt) || k.Trigger != "evt_2" || k.Unshown {
		t.Errorf("kept %+v", k)
	}
	if !slices.Contains(out.superseded, "evt_1") {
		t.Errorf("the message of the old value is not recorded as superseded: %v", out.superseded)
	}
	if string(o.kept["time"].Value) != `"20:00"` {
		t.Errorf("the question it was called on was changed: %+v", o.kept)
	}
	if got := out.Kept(); len(got) != 1 || got[0].Value != "21:00" {
		t.Errorf("Kept() = %+v", got)
	}
}

func TestAnInvalidCorrectionKeepsTheOldValueAndSaysWhy(t *testing.T) {
	o := keptTimeEight(t, false)
	out, replaced, refused := o.replaceKept(raws(map[string]string{"time": `"late"`}), nil, correctedAt, "evt_2", "no, late")
	if len(replaced) != 0 || len(refused) != 1 {
		t.Fatalf("replaced %v, refused %v", replaced, refused)
	}
	if f := refused[0]; f.Path != "/time" || f.Code == "" || f.Constraint == "" {
		t.Errorf("the refusal says %+v", f)
	}
	if !reflect.DeepEqual(out.kept, o.kept) || len(out.superseded) != 0 {
		t.Errorf("kept %+v, superseded %v", out.kept, out.superseded)
	}
}

// The same value again is no correction: nothing is written. A day in words is compared as the day it means, so "Friday" said again in
// the same week is the same, and "Saturday" is not.
func TestTheSameValueAgainReplacesNothing(t *testing.T) {
	o := keptQuestion(t, `{"time":{"value":"20:00","at":"`+keptAt+`","trigger":"evt_1"},`+
		`"date":{"value":{"day":{"weekday":"friday"}},"at":"`+keptAt+`","trigger":"evt_1"}}`)
	_, replaced, refused := o.replaceKept(raws(map[string]string{"time": `"20:00"`, "date": friday}), nil, correctedAt, "evt_2", "20:00 on Friday")
	if len(replaced) != 0 || len(refused) != 0 {
		t.Errorf("replaced %v, refused %v", replaced, refused)
	}
	out, replaced, _ := o.replaceKept(raws(map[string]string{"date": `{"day":{"weekday":"saturday"}}`}), nil, correctedAt, "evt_3", "Saturday")
	if !slices.Equal(replaced, []string{"date"}) {
		t.Fatalf("replaced %v", replaced)
	}
	if got := out.Kept(); got[1].Field != "date" || got[1].Value != "2026-11-28" {
		t.Errorf("Kept() = %+v", got)
	}
}

// Whether the time was shown is judged on the words of the correction (issue 42), not on those of the first value.
func TestACorrectionIsJudgedOnItsOwnWords(t *testing.T) {
	for _, tc := range []struct {
		name, words string
		unshown     bool
		wasUnshown  bool
	}{
		{"shown now, unshown before", "no, at 21:00", false, true},
		{"not shown now, shown before", "no, later", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, replaced, _ := keptTimeEight(t, tc.wasUnshown).replaceKept(raws(map[string]string{"time": `"21:00"`}), nil, correctedAt, "evt_2", tc.words)
			if len(replaced) != 1 || out.kept["time"].Unshown != tc.unshown {
				t.Errorf("replaced %v, unshown %v; want %v", replaced, out.kept["time"].Unshown, tc.unshown)
			}
		})
	}
}

// reminderKept asks the text and the moment of a reminder and keeps the moment as a whole, Friday 27 November at 20:00. The planning
// knew another day, the 30th, which must not win over the kept one.
func reminderKept(t *testing.T) Obligation {
	t.Helper()
	payload := `{"ask":[{"capability":"reminder.create","field":"text","reason":"MISSING","description":"what"},` +
		`{"capability":"reminder.create","field":"at","reason":"MISSING","description":"when"}],"zone":"Europe/Berlin","days":{"at":"2026-11-30"},` +
		`"schema":{"type":"object","properties":{"text":{"type":"string"},"at":{"type":"string","format":"local-date-time"}}},` +
		`"given":{"at":{"value":"2026-11-27T20:00:00","at":"` + keptAt + `","trigger":"evt_1"}}}`
	o := Obligation{ID: "obl_r", Version: 2}
	if err := o.readPayload(payload); err != nil {
		t.Fatal(err)
	}
	return o
}

// A half of a kept date and time corrects that half: the other half is the kept one, not the day the planning knew.
func TestAHalfCorrectionOfAKeptDateAndTimeKeepsTheOtherHalf(t *testing.T) {
	for _, tc := range []struct{ name, value, want string }{
		{"the time", `{"time":"21:00"}`, "2026-11-27T21:00:00"},
		{"the day", `{"day":{"weekday":"saturday"}}`, "2026-11-28T20:00:00"},
		{"both", `{"day":{"weekday":"saturday"},"time":"21:00"}`, "2026-11-28T21:00:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, replaced, refused := reminderKept(t).replaceKept(raws(map[string]string{"at": tc.value}), nil, correctedAt, "evt_2", "21:00")
			if !slices.Equal(replaced, []string{"at"}) || len(refused) != 0 {
				t.Fatalf("replaced %v, refused %v", replaced, refused)
			}
			if got := out.Kept(); len(got) != 1 || got[0].Value != tc.want {
				t.Errorf("Kept() = %+v, want %s", got, tc.want)
			}
		})
	}
	out, replaced, refused := reminderKept(t).replaceKept(raws(map[string]string{"at": `{"time":"25:00"}`}), nil, correctedAt, "evt_2", "25:00")
	if len(replaced) != 0 || len(refused) != 1 || refused[0].Path != "/at" || out.Kept()[0].Value != "2026-11-27T20:00:00" {
		t.Errorf("an invalid half: replaced %v, refused %v, kept %+v", replaced, refused, out.Kept())
	}
}

func TestOnlyAKeptFieldCanBeReplaced(t *testing.T) {
	o := keptTimeEight(t, false)
	for name, tc := range map[string]struct{ replace, values map[string]string }{
		"a field that is asked":           {map[string]string{"date": friday}, nil},
		"a field that was never asked":    {map[string]string{"restaurant_name": `"Roma"`}, nil},
		"a field replaced and given both": {map[string]string{"time": `"21:00"`}, map[string]string{"time": `"21:00"`}},
	} {
		if err := o.admitsReplace(raws(tc.replace), raws(tc.values)); !errors.Is(err, ErrAnswerIncomplete) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := o.admitsReplace(raws(map[string]string{"time": `"21:00"`}), raws(map[string]string{"date": friday})); err != nil {
		t.Errorf("a kept field beside an asked one: %v", err)
	}
}

// The messages whose kept values were replaced are kept in the payload, beside the kept values, and survive every rewrite of them.
func TestSupersededMessagesSurviveARewrite(t *testing.T) {
	payload, err := withSuperseded(`{"ask":[{"field":"time"}],"given":{"time":{"value":"20:00"}}}`, []string{"evt_1"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := rewritePayload("obl_k", payload, nil, nil)
	if err != nil || !strings.Contains(out, `"superseded":["evt_1"]`) {
		t.Fatalf("written %s, %v", out, err)
	}
	var o Obligation
	if err := o.readPayload(out); err != nil || !slices.Equal(o.superseded, []string{"evt_1"}) {
		t.Errorf("read %v, %v", o.superseded, err)
	}
	if same, err := withSuperseded(out, nil); err != nil || same != out {
		t.Errorf("nothing superseded rewrote the payload: %s, %v", same, err)
	}
}

// A field is given as a new value or corrected, not both: the message would say two things about it.
func TestAFieldCannotBeGivenAndCorrectedAtOnce(t *testing.T) {
	o := keptTimeEight(t, false)
	err := o.admitsReplace(raws(map[string]string{"time": `"21:00"`}), raws(map[string]string{"time": `"22:00"`}))
	if !errors.Is(err, ErrAnswerIncomplete) || !strings.Contains(err.Error(), "given and corrected") {
		t.Errorf("err = %v", err)
	}
}

// A question that keeps no contract cannot check a correction: nothing is replaced, and the fault says it was not checked.
func TestACorrectionNothingCanCheckReplacesNothing(t *testing.T) {
	o := keptTimeEight(t, false)
	o.Schema = nil
	out, replaced, refused := o.replaceKept(raws(map[string]string{"time": `"21:00"`}), nil, correctedAt, "evt_2", "at 21:00")
	if len(replaced) != 0 || len(refused) != 1 || refused[0].Code != "UNCHECKED" || refused[0].Path != "/time" {
		t.Fatalf("replaced %v, refused %+v", replaced, refused)
	}
	if !reflect.DeepEqual(out.kept, o.kept) {
		t.Errorf("kept %+v", out.kept)
	}
}

// The superseded messages are written into the payload; a payload that cannot be read is an error, never a silent loss.
func TestSupersededMessagesAreWrittenOrTheErrorIsReturned(t *testing.T) {
	got, err := withSuperseded(`{"a":1}`, []string{"evt_1"})
	if err != nil || !strings.Contains(got, `"superseded":["evt_1"]`) || !strings.Contains(got, `"a":1`) {
		t.Errorf("payload %q, %v", got, err)
	}
	if got, err := withSuperseded(`{"a":1}`, nil); err != nil || got != `{"a":1}` {
		t.Errorf("nothing superseded changed the payload: %q, %v", got, err)
	}
	if _, err := withSuperseded(`not json`, []string{"evt_1"}); err == nil {
		t.Error("a payload that cannot be read gave no error")
	}
}
