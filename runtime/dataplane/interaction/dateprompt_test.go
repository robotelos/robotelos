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

// The SHA-256 of the system prompts that are sent, compared byte for byte, for the current interpreter prompt (version 21, which added ASK_STATUS and rule 14c, robotelos/robotelos#855; version 20 added REPEAT_QUESTION and rule 14b, robotelos/robotelos#522; version 19 added rule
// 11a and a sentence to CANCEL_WORK about work that stopped by itself, robotelos/robotelos#291). shaDateAndPlain is the prompt for a date
// asked beside a value without a format (the date section of version 17, kept as <date_fields_mixed>), shaNoDate the prompt with the date
// part cut, shaOnlyDates the prompt for a question whose values are all dates (the date section of version 18). Any change of the prompt
// text changes them: take them again from the failing test, and say in the commit which version they are of.
const (
	shaDateAndPlain = "9af827940b7c23c1eda873621cb8c831dcfb33e20fa2e04fb8182ccce2e2e886"
	shaNoDate       = "6a9376eade6d4f27a05fe48a8486cbe7a7d521639efeb9ef68bd0420489bbe0f"
	shaOnlyDates    = "00054c1126384b46714cdde58787f3d7e23e0c5928fd63194d780dd83b61662c"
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
