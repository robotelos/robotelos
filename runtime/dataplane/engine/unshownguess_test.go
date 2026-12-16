// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A spoken answer takes a guessed value, or a part of it, only when the person heard the question that asked it in full
// (robotelos/robotelos#522, part 3b). UnshownGuesses says which fields of an answer take the guess, or a part of it, without the words of
// the message showing it: a day can never be shown in words, a time is shown when the words write it (taskplanner.TimeShown), and any
// other value when the words hold it as whole words.

// guessQuestion is a question that offers guess for the field "at" of the format, and asks for a name, read from a payload as the
// engine reads one. given and parts are what it keeps, as the payload writes them, or "".
func guessQuestion(t *testing.T, format, guess, given, parts string) Obligation {
	t.Helper()
	payload := `{"ask":[{"capability":"test.when","field":"at","reason":"CONFIRM","assumed":` + guess + `},` +
		`{"capability":"test.when","field":"name","reason":"MISSING"}],"zone":"UTC",` +
		`"schema":{"type":"object","properties":{"at":{"type":"string","format":"` + format + `"},"name":{"type":"string"}}}`
	if given != "" {
		payload += `,"given":` + given
	}
	if parts != "" {
		payload += `,"parts":` + parts
	}
	o := Obligation{ID: "obl_g", Version: 1}
	if err := o.readPayload(payload + "}"); err != nil {
		t.Fatal(err)
	}
	return o
}

func unshownFields(o Obligation, values map[string]json.RawMessage, words string) []string {
	var out []string
	for _, a := range o.UnshownGuesses(values, words, timeAnsweredAt) {
		out = append(out, a.Field)
	}
	return out
}

func TestADateTheGuessGivesIsNeverShownByWords(t *testing.T) {
	// timeAnsweredAt is Thursday 2026-11-26; the guess is Thursday 2026-12-17 at 18:30.
	const guess = `"2026-12-17T18:30:00"`
	for _, tc := range []struct {
		name, value, words string
		taken              bool
	}{
		{"a yes as a time alone takes the day and the time", `{"time":"18:30"}`, "yes", true},
		{"another time, said, on the day of the guess", `{"time":"19:00"}`, "at 7 pm", true},
		{"the day of the guess said in words", `{"day":{"on_month":12,"on_day":17},"time":"19:00"}`, "on 17 December at 19:00", true},
		{"another day with the time of the guess, not said", `{"day":{"in_days":1},"time":"18:30"}`, "tomorrow, fine", true},
		{"another day with the time of the guess, said", `{"day":{"in_days":1},"time":"18:30"}`, "tomorrow at 18:30", false},
		{"another day and another time", `{"day":{"in_days":1},"time":"19:00"}`, "tomorrow at 7 pm", false},
		{"written out: the guess", `"2026-12-17T18:30:00"`, "yes", true},
		{"written out: another day, the time said", `"2026-11-27T18:30:00"`, "Friday 18:30", false},
		{"a half: the day of the guess", `{"day":{"on_month":12,"on_day":17}}`, "on the 17th", true},
		{"a half: another day", `{"day":{"in_days":1}}`, "tomorrow", false},
		{"no words at all", `{"time":"18:30"}`, "", true},
		{"a value the engine cannot read takes nothing", `{"when":"soon"}`, "soon", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := guessQuestion(t, "local-date-time", guess, "", "")
			got := unshownFields(o, map[string]json.RawMessage{"at": json.RawMessage(tc.value), "name": json.RawMessage(`"Anna"`)}, tc.words)
			if want := tc.taken; slices.Equal(got, []string{"at"}) != want || (!want && len(got) != 0) {
				t.Fatalf("unshown %v, want taken %v", got, want)
			}
		})
	}
}

func TestADateOfTheGuessIsTakenUnshown(t *testing.T) {
	o := guessQuestion(t, "date", `"2026-12-17"`, "", "")
	if got := unshownFields(o, map[string]json.RawMessage{"at": json.RawMessage(`{"day":{"on_month":12,"on_day":17}}`)}, "on the 17th"); !slices.Equal(got, []string{"at"}) {
		t.Errorf("the day of the guess: %v", got)
	}
	if got := unshownFields(o, map[string]json.RawMessage{"at": json.RawMessage(`{"day":{"in_days":1}}`)}, "tomorrow"); len(got) != 0 {
		t.Errorf("another day: %v", got)
	}
}

func TestALocalTimeOfTheGuessIsShownOnlyWhenTheWordsWriteIt(t *testing.T) {
	o := guessQuestion(t, "local-time", `"18:30"`, "", "")
	for _, tc := range []struct {
		value, words string
		taken        bool
	}{
		{`"18:30"`, "yes", true},
		{`"18:30:00"`, "yes please", true},
		{`"18:30"`, "18:30 is fine", false},
		{`"19:00"`, "yes", false}, // not the guess: timeInDoubt judges it
	} {
		if got := unshownFields(o, map[string]json.RawMessage{"at": json.RawMessage(tc.value)}, tc.words); (len(got) == 1) != tc.taken {
			t.Errorf("%s for %q: %v, want taken %v", tc.value, tc.words, got, tc.taken)
		}
	}
}

// Any other value is compared as the engine takes it (typed) with the guess, and shown only when the words hold it as whole words.
func TestAnotherValueOfTheGuessIsShownByWholeWords(t *testing.T) {
	question := func(t *testing.T, kind, guess string) Obligation {
		t.Helper()
		o := Obligation{ID: "obl_v", Version: 1}
		if err := o.readPayload(`{"ask":[{"capability":"c","field":"v","reason":"CONFIRM","assumed":` + guess + `}],` +
			`"schema":{"type":"object","properties":{"v":{"type":"` + kind + `"}}}}`); err != nil {
			t.Fatal(err)
		}
		return o
	}
	for _, tc := range []struct {
		name, kind, guess, value, words string
		taken                           bool
	}{
		{"a number: yes", "integer", `4`, `"4"`, "yes", true},
		{"a number in words is not its figure", "integer", `4`, `"4"`, "four", true},
		{"a number said", "integer", `4`, `"4"`, "4 people", false},
		{"another number", "integer", `4`, `"5"`, "yes", false},
		{"a name: yes", "string", `"Anna Berg"`, `"Anna Berg"`, "yes", true},
		{"a name said", "string", `"Anna Berg"`, `"Anna Berg"`, "it is anna berg", false},
		{"a part of the name is not the name", "string", `"Anna Berg"`, `"Anna Berg"`, "Anna", true},
		{"a longer word is not the name", "string", `"Anna"`, `"Anna"`, "Annabelle", true},
		{"a boolean: yes", "boolean", `true`, `"true"`, "yes", true},
		{"a value without a word", "string", `"&"`, `"&"`, "&", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := unshownFields(question(t, tc.kind, tc.guess), map[string]json.RawMessage{"v": json.RawMessage(tc.value)}, tc.words)
			if (len(got) == 1) != tc.taken {
				t.Fatalf("unshown %v, want taken %v", got, tc.taken)
			}
		})
	}
}

// A value that asks to confirm nothing is never judged, and a field that is not asked is not either.
func TestOnlyAGuessIsJudged(t *testing.T) {
	o := Obligation{ID: "obl_m", Version: 1}
	if err := o.readPayload(`{"ask":[{"capability":"c","field":"v","reason":"MISSING"},{"capability":"c","field":"w","reason":"CONFIRM"}]}`); err != nil {
		t.Fatal(err)
	}
	if got := o.UnshownGuesses(map[string]json.RawMessage{"v": json.RawMessage(`"x"`), "w": json.RawMessage(`"y"`), "z": json.RawMessage(`"z"`)}, "yes", timeAnsweredAt); len(got) != 0 {
		t.Errorf("unshown %v", got)
	}
}

// A correction of a kept value to the guess takes the guess as much as an answer does: the kept field is judged too.
func TestACorrectionOfAKeptValueToTheGuessIsJudged(t *testing.T) {
	o := guessQuestion(t, "local-time", `"18:30"`, `{"at":{"value":"19:00","at":"2026-11-26T09:00:00Z","trigger":"evt_1"}}`, "")
	if len(o.Asks) != 1 || o.Asks[0].Field != "name" {
		t.Fatalf("the kept field is still asked: %+v", o.Asks)
	}
	if got := unshownFields(o, map[string]json.RawMessage{"at": json.RawMessage(`"18:30"`)}, "yes, Anna"); !slices.Equal(got, []string{"at"}) {
		t.Errorf("unshown %v, want the corrected field", got)
	}
}

// A day kept as a half on an earlier message was judged when it was kept: a time said now completes it, and only the time is judged. A
// day half that is the guess's own is judged when it is kept (TestADateTheGuessGivesIsNeverShownByWords), so a kept half cannot bring the
// guess's day in unjudged.
func TestAKeptDayIsJudgedWhenItWasKept(t *testing.T) {
	parts := `{"at":{"day":{"on_month":12,"on_day":17},"at":"2026-11-26T09:00:00Z","trigger":"evt_1"}}`
	o := guessQuestion(t, "local-date-time", `"2026-12-17T18:30:00"`, "", parts)
	if got := unshownFields(o, map[string]json.RawMessage{"at": json.RawMessage(`{"time":"19:00"}`)}, "at 7 pm"); len(got) != 0 {
		t.Errorf("a time said for a kept day: %v", got)
	}
	if got := unshownFields(o, map[string]json.RawMessage{"at": json.RawMessage(`{"time":"18:30"}`)}, "yes"); !slices.Equal(got, []string{"at"}) {
		t.Errorf("the time of the guess, not said, for a kept day: %v", got)
	}
}

// The asks it returns are the question's, so that the caller can name the guess (ConfirmationKey).
func TestUnshownGuessesReturnsTheAsk(t *testing.T) {
	o := guessQuestion(t, "local-time", `"18:30"`, "", "")
	got := o.UnshownGuesses(map[string]json.RawMessage{"at": json.RawMessage(`"18:30"`)}, "yes", timeAnsweredAt)
	if len(got) != 1 || got[0].Reason != taskplanner.AskConfirm || ConfirmationKey(o.ID, got[0].Field, got[0].Assumed) == "" {
		t.Fatalf("asks %+v", got)
	}
}
