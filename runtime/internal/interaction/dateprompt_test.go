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

// The SHA-256 of the system prompts that are compared byte for byte. The first two are of interpreter prompt version 17, taken from
// `git show 34c1f6d2:runtime/internal/prompts/files/interpreter.md` (text after the header, trimmed; "cut" ends before <date_fields>).
// The third is of the whole text of version 18 with its one date section.
const (
	sha17Full = "f185409ca62dfa84b612bd693da60d3e32a2fa135c65c47a78f32f52a01a6747"
	sha17Cut  = "5535957f63a636d908e4a7f468ade84e9096e5536b630f394d9b8259d5748905"
	sha18All  = "573ed7e004addb14944bab52a99ef7f3a3427d49d8213f21cdc89d2f7a1428ca"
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
		"one date":                       {Open{Fields: []OpenField{date}}, sha18All},
		"only dates, with a known value": {Open{Fields: []OpenField{at, date}, Known: known}, sha18All},
		"a date and a plain value":       {Open{Fields: []OpenField{date, plain}}, sha17Full},
		"several tasks":                  {Open{Fields: []OpenField{at, date, plain}, Known: known}, sha17Full},
		"the plain value first":          {Open{Fields: []OpenField{plain, at}}, sha17Full},
		"nothing asked":                  {Open{}, sha17Cut},
		"no date, with a known value":    {Open{Fields: []OpenField{plain}, Known: known}, sha17Cut},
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
