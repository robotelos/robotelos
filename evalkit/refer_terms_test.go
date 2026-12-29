// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
)

// asked keeps the last question and answers that nothing is meant.
type asked struct{ system, user string }

func (a *asked) Generate(_ context.Context, system, user string, _ json.RawMessage) (json.RawMessage, error) {
	a.system, a.user = system, user
	return json.RawMessage(refersTo("none")), nil
}

func (a *asked) InputTokens() int { return len(a.user) }

// oneCase asks for a taxi while there is a table and a stay, which has no term.
func oneCase(t *testing.T) evalkit.ReferData {
	t.Helper()
	d, err := evalkit.DecodeRefer([]byte(strings.Replace(referHead, `{"type":"ride"}`, `{"type":"stay"}`, 1) + referCase("a", "none", "x") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestEveryVariantTellsTheQuestionWhatItIsNamedFor(t *testing.T) {
	const meaning, relation, other = "A table held at a restaurant", "ride can be for reservation", "calendar"
	for v, want := range map[evalkit.TermsVariant]struct {
		prompt                       string
		stay, meaning, related, more bool
	}{
		evalkit.TermsOff:     {prompt: "refer@"},
		evalkit.TermsNames:   {prompt: "refer-terms@", stay: true},
		evalkit.TermsExcerpt: {prompt: "refer-terms@", stay: true, meaning: true},
		evalkit.TermsRelated: {prompt: "refer-terms@", stay: true, meaning: true, related: true},
		evalkit.TermsAll:     {prompt: "refer-terms@", stay: true, meaning: true, related: true, more: true},
	} {
		t.Run(string(v), func(t *testing.T) {
			d, m := oneCase(t), &asked{}
			d.Terms = v
			r := evalkit.RunRefer(t.Context(), m, d, evalkit.Options{})
			if !strings.HasPrefix(r.Prompt, want.prompt) || r.Terms != v {
				t.Errorf("the report names the prompt %s and the variant %q", r.Prompt, r.Terms)
			}
			for text, there := range map[string]bool{`<term>{"name":"stay"}</term>`: want.stay, meaning: want.meaning, relation: want.related, other: want.more, `"name":"ride"`: want.stay} {
				if strings.Contains(m.user, text) != there {
					t.Errorf("%q is there: %v, want %v\n%s", text, !there, there, m.user)
				}
			}
			if r.Metrics.TokensP50 != int64(len(m.user)) || r.Cases[0].Runs[0].Tokens != len(m.user) {
				t.Errorf("the report has %d tokens, want %d", r.Metrics.TokensP50, len(m.user))
			}
			raw, err := evalkit.EncodeReferReport(r)
			if err != nil {
				t.Fatal(err)
			}
			if back, err := evalkit.DecodeReferReport(raw); err != nil || back.Terms != v || back.Metrics != r.Metrics {
				t.Errorf("the report comes back as %+v, %v", back, err)
			}
		})
	}
	if n := len(evalkit.TermsVariants()); n != 5 {
		t.Errorf("there are %d variants, this test knows 5", n)
	}
}

func TestARunWithTermsIsComparedWithTheOneOfTheProduct(t *testing.T) {
	report := func(passK, wrong int, ids ...string) evalkit.ReferReport {
		r := evalkit.ReferReport{K: 3, Metrics: evalkit.ReferMetrics{Runs: 120, PassK: passK, Wrong: wrong}}
		for _, id := range ids {
			r.Cases = append(r.Cases, evalkit.ReferResult{Case: evalkit.ReferCase{ID: id}})
		}
		return r
	}
	base := report(33, 3, "a", "b")
	for name, c := range map[string]struct {
		now  evalkit.ReferReport
		want string
	}{
		"the same":            {report(33, 3, "b", "a"), ""},
		"one case fewer":      {report(32, 3, "a", "b"), ""},
		"two cases fewer":     {report(31, 3, "a", "b"), "31 cases"},
		"better, but a wrong": {report(40, 4, "a", "b"), "4 wrong things"},
		"other cases":         {report(33, 3, "a", "c"), "different cases"},
	} {
		if got := strings.Join(evalkit.CompareRefer(base, c.now), "; "); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	for name, bad := range map[string]string{
		"no JSON": `{`, "trailing data": `{"format":"` + evalkit.ReportFormat + `","target":"refer"} {}`, "another report": fmt.Sprintf(`{"format":%q,"target":"planner"}`, evalkit.ReportFormat),
	} {
		if _, err := evalkit.DecodeReferReport([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
