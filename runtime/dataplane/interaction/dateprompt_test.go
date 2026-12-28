// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// The SHA-256 of the system prompts that are sent, compared byte for byte, for the current interpreter prompt (version 21, which added the part <goal_status>, robotelos/robotelos#855: without a goal the prompt is the one of version 20, which added REPEAT_QUESTION and rule 14b, robotelos/robotelos#522; version 19 added rule
// 11a and a sentence to CANCEL_WORK about work that stopped by itself, robotelos/robotelos#291). shaDateAndPlain is the prompt for a date
// asked beside a value without a format (the date section of version 17, kept as <date_fields_mixed>), shaNoDate the prompt with the date
// part cut, shaOnlyDates the prompt for a question whose values are all dates (the date section of version 18). Any change of the prompt
// text changes them: take them again from the failing test, and say in the commit which version they are of.
const (
	shaDateAndPlain = "a2b44c90125a5463c817fcdb2ca1199c379bd50b4445a8652a0d49b42bdb8e3d"
	shaNoDate       = "da4b772f920db6a733a83109831184f014e95bce5a44341a59bd61f325ab7804"
	shaOnlyDates    = "019a68d25bf842356670fb374391654de539a24040c2128786c3e8f2f0f9080d"
)

func sentPrompt(t *testing.T, open Open) string {
	t.Helper()
	model := &captured{}
	if _, err := (Interpreter{Model: model, Attempts: 1}).InterpretWith(context.Background(), "x", nil, nil, open); err != nil {
		t.Fatal(err)
	}
	return model.system
}

// Which date section is sent depends on what is asked: only dates, dates beside plain values, or no date.
func TestTheDateSectionIsChosenByWhatIsAsked(t *testing.T) {
	at := OpenField{Field: "at", Format: "local-date-time"}
	date := OpenField{Field: "date", Format: "date"}
	plain := OpenField{Field: "time"}
	known := []KnownField{{Field: "taxi.time", Now: "18:00"}}
	for name, tc := range map[string]struct {
		open Open
		sha  string
	}{
		"one date":                       {Open{Fields: []OpenField{date}}, shaOnlyDates},
		"only dates, with a known value": {Open{Fields: []OpenField{at, date}, Known: known}, shaOnlyDates},
		"a date and a plain value":       {Open{Fields: []OpenField{date, plain}}, shaDateAndPlain},
		"several tasks":                  {Open{Fields: []OpenField{at, date, plain}, Known: known}, shaDateAndPlain},
		"the plain value first":          {Open{Fields: []OpenField{plain, at}}, shaDateAndPlain},
		"nothing asked":                  {Open{}, shaNoDate},
		"no date, with a known value":    {Open{Fields: []OpenField{plain}, Known: known}, shaNoDate},
	} {
		got := sentPrompt(t, tc.open)
		sum := sha256.Sum256([]byte(got))
		if h := hex.EncodeToString(sum[:]); h != tc.sha {
			t.Errorf("%s: sha %s, want %s; ends %q", name, h, tc.sha, got[max(0, len(got)-80):])
		}
		// With a goal the part about its status is added, before the dates, and nothing else changes.
		tc.open.Goals = []KnownGoal{{Objective: "x", State: "WORKING"}}
		with := sentPrompt(t, tc.open)
		i, j := strings.Index(with, "\n\n<goal_status>\n"), strings.Index(with, "</goal_status>")
		if i < 0 || j < i || strings.TrimRight(with[:i]+with[j+len("</goal_status>"):], "\n") != strings.TrimRight(got, "\n") {
			t.Errorf("%s: with a goal the prompt is not the same with the part about goals: %d %d", name, i, j)
		}
	}
}

// A prompt file tried with --prompt-file may hold one date section or none.
func TestAPromptWithOneDateSectionOrNone(t *testing.T) {
	date := OpenField{Field: "date", Format: "date"}
	onlyDate, both, plain := Open{Fields: []OpenField{date}}, Open{Fields: []OpenField{date, {Field: "time"}}}, Open{}
	for name, tc := range map[string]struct{ prompt, onlyDate, both, plain string }{
		"none":              {"rules\n", "rules\n", "rules\n", "rules"},
		"date_fields":       {"rules\n\n<date_fields>\nd\n</date_fields>\n", "rules\n\n<date_fields>\nd\n</date_fields>\n", "rules\n\n<date_fields>\nd\n</date_fields>\n", "rules"},
		"date_fields_mixed": {"rules\n\n<date_fields_mixed>\nm\n</date_fields_mixed>", "rules\n\n<date_fields>\nm\n</date_fields>", "rules\n\n<date_fields>\nm\n</date_fields>", "rules"},
		"both, with CRLF":   {"rules\r\n\r\n<date_fields>\r\nd\r\n</date_fields>\r\n\r\n<date_fields_mixed>\r\nm\r\n</date_fields_mixed>", "d", "m", "rules"},
		"both":              {"rules\n\n<date_fields>\nd\n</date_fields>\n\n<date_fields_mixed>\nm\n</date_fields_mixed>", "rules\n\n<date_fields>\nd\n</date_fields>", "rules\n\n<date_fields>\nm\n</date_fields>", "rules"},
	} {
		for kind, c := range map[string]struct {
			open Open
			want string
		}{"only dates": {onlyDate, tc.onlyDate}, "mixed": {both, tc.both}, "no date": {plain, tc.plain}} {
			got := promptFor(tc.prompt, c.open)
			if name == "both, with CRLF" && kind != "no date" {
				// Line ends are the file's own: only which section is sent is checked.
				if !strings.Contains(got, "<date_fields>\r\n"+c.want+"\r\n</date_fields>") || strings.Count(got, "<date_fields") != 1 {
					t.Errorf("%s, %s: %q", name, kind, got)
				}
				continue
			}
			if name == "both, with CRLF" {
				got = strings.TrimSpace(got)
			}
			if got != c.want {
				t.Errorf("%s, %s: %q, want %q", name, kind, got, c.want)
			}
		}
	}
}
