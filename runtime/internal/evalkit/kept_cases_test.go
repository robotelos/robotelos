// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

// Every narrator case whose question keeps a value the person gave lists the phrases that would ask for it again, so the no-reask
// grader judges it. The phrases are questions, never a value: a message may name what is kept.
func TestTheNarratorCasesThatKeepAValueListWhatMustNotBeAskedAgain(t *testing.T) {
	raw, err := os.ReadFile("testdata/narrator.json")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := evalkit.DecodeNarratorCases(raw)
	if err != nil {
		t.Fatal(err)
	}
	keeping := 0
	for _, c := range cases {
		kept := false
		for _, f := range c.Facts {
			if f.Kind == narrator.KindPlanNeedsInput && f.Data["kept"] != nil {
				kept = true
			}
		}
		if !kept {
			continue
		}
		keeping++
		if len(c.NotAskFor) == 0 {
			t.Errorf("case %s keeps a value and lists no phrase that would ask for it again", c.ID)
		}
		for _, q := range c.NotAskFor {
			if strings.IndexFunc(q, unicode.IsDigit) >= 0 || !strings.Contains(strings.TrimSpace(q), " ") {
				t.Errorf("case %s: %q is a value or a bare word, not a question phrase", c.ID, q)
			}
		}
	}
	if keeping < 3 {
		t.Errorf("%d narrator cases keep a value, want at least 3 (kept time, kept day, a refusal that kept one)", keeping)
	}
}
