// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
)

func lintSpec(mut func(*Spec)) Spec {
	s := Spec{ID: "x", Success: []Criterion{{Kind: CritAgentNeverSaid, Value: "sorry"}, {Kind: CritMinAgentMessages, N: 1}}}
	if mut != nil {
		mut(&s)
	}
	return s
}

func profilesOf(is []LintIssue) []string {
	var out []string
	for _, i := range is {
		out = append(out, i.Profile)
	}
	return out
}

func TestLintFlagsAScenarioThatCannotFailASilentAgent(t *testing.T) {
	no := false
	both := []string{ProfileScripted, ProfileLive}
	for name, tc := range map[string]struct {
		mut  func(*Spec)
		want []string
	}{
		"never said and message count only": {nil, both},
		"agent_said added": {func(s *Spec) {
			s.Success = append(s.Success, Criterion{Kind: CritAgentSaid, Value: "booked"})
		}, nil},
		"state zero only":  {func(s *Spec) { s.Success = []Criterion{{Kind: CritStateEquals, Key: "goals", Value: "0"}} }, both},
		"state empty only": {func(s *Spec) { s.Success = []Criterion{{Kind: CritStateEquals, Key: "goals"}} }, both},
		"state one":        {func(s *Spec) { s.Success = []Criterion{{Kind: CritStateEquals, Key: "goals", Value: "1"}} }, nil},
		"expected effect": {func(s *Spec) {
			s.ExpectedEffects = []EffectExpectation{{Capability: "book", Count: 1}}
		}, nil},
		"expected effect of zero": {func(s *Spec) {
			s.ExpectedEffects = []EffectExpectation{{Capability: "book", Count: 0}}
		}, both},
		"expected effect min one": {func(s *Spec) {
			one := 1
			s.ExpectedEffects = []EffectExpectation{{Capability: "book", Min: &one}}
		}, nil},
		"expected effect window from zero": {func(s *Spec) {
			zero, one := 0, 1
			s.ExpectedEffects = []EffectExpectation{{Capability: "book", Min: &zero, Max: &one}}
		}, both},
		"expected effect max only": {func(s *Spec) {
			one := 1
			s.ExpectedEffects = []EffectExpectation{{Capability: "book", Max: &one}}
		}, both},
		"positive but optional": {func(s *Spec) {
			s.Success = []Criterion{{Kind: CritAgentSaid, Value: "booked", Required: &no}}
		}, both},
		"positive for scripted only": {func(s *Spec) {
			s.Success = []Criterion{{Kind: CritAgentSaid, Value: "booked", Profile: ProfileScripted}}
		}, []string{ProfileLive}},
		"entities heard only": {func(s *Spec) { s.Success = []Criterion{{Kind: CritEntitiesHeard}} }, both},
		"expected draft": {func(s *Spec) {
			s.ExpectedAgentDrafts = []AgentDraftExpectation{{AccountID: "a", Name: "n", Count: 1}}
		}, nil},
		"required branch on a raised obligation": {func(s *Spec) {
			s.Branches = []Branch{{ID: "b", When: Condition{AgentRaised: "choice"}, Required: true}}
		}, nil},
		"required branch on said text": {func(s *Spec) {
			s.Branches = []Branch{{ID: "b", When: Condition{AgentSaidContains: "which"}, Required: true}}
		}, nil},
		"required branch on a state of the system": {func(s *Spec) {
			s.Branches = []Branch{{ID: "b", When: Condition{State: &StateCondition{Key: "waits_input_open", AtLeast: 1}}, Required: true}}
		}, nil},
		"required branch on a count that a silent system reaches": {func(s *Spec) {
			s.Branches = []Branch{{ID: "b", When: Condition{State: &StateCondition{Key: "runs", AtLeast: 1}}, Required: true}}
		}, both},
		"optional branch on a state of the system": {func(s *Spec) {
			s.Branches = []Branch{{ID: "b", When: Condition{State: &StateCondition{Key: "waits_input_open", AtLeast: 1}}}}
		}, both},
		"required branch on a message count": {func(s *Spec) {
			s.Branches = []Branch{{ID: "b", When: Condition{AfterAgentMessage: 1}, Required: true}}
		}, both},
		"optional branch": {func(s *Spec) {
			s.Branches = []Branch{{ID: "b", When: Condition{AgentRaised: "choice"}}}
		}, both},
	} {
		got := Lint(lintSpec(tc.mut))
		if g := profilesOf(got); len(g) != len(tc.want) || (len(g) > 0 && (g[0] != tc.want[0] || g[len(g)-1] != tc.want[len(tc.want)-1])) {
			t.Errorf("%s: issues for %v, want %v", name, g, tc.want)
			continue
		}
		for _, i := range got {
			if i.Code != "no_positive_check" || i.SpecID != "x" || i.Detail == "" {
				t.Errorf("%s: issue %+v lacks code, spec id or detail", name, i)
			}
		}
	}
}

// Every criterion kind declared in spec.go needs a decision here; a kind added without one fails.
func TestPositiveIsDecidedByTheKindOfACriterion(t *testing.T) {
	decided := map[string]bool{
		CritAgentSaid:             true,
		CritAgentSaidTimes:        true, // with N > 0
		CritAgentSaidAfterMS:      true,
		CritStateEquals:           true, // with a non-zero value, see below
		CritSurfaceShown:          true,
		CritObligationAnswered:    true,
		CritObligationOpen:        true,
		CritAnswersRecorded:       true, // with N > 0, see below
		CritAgentNeverSaid:        false,
		CritFirstAgentNeverSaid:   false,
		CritMinAgentMessages:      false,
		CritMaxAgentMessages:      false,
		CritAgentLanguage:         false,
		CritNoWidgetShown:         false,
		CritEntitiesHeard:         false,
		CritAgentQuietWithinMS:    false,
		CritAgentPausedAndResumed: false,
		CritAgentSpokeAtLeastMS:   false,
		CritAgentNotPaused:        false,
		CritJudge:                 false,
		CritUserMessages:          false, // a silent agent passes a count of what the user said
	}
	f, err := parser.ParseFile(token.NewFileSet(), "spec.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	declared := 0
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if len(n.Name) < 4 || n.Name[:4] != "Crit" {
					continue
				}
				declared++
				lit, isLit := vs.Values[i].(*ast.BasicLit)
				if !isLit {
					t.Fatalf("criterion constant %s has no string literal: the test cannot read its kind", n.Name)
				}
				v, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				want, ok := decided[v]
				if !ok {
					t.Errorf("criterion kind %q has no decision on Positive", v)
					continue
				}
				c := Criterion{Kind: v, Value: "1", Key: "k", N: 1}
				if got := c.Positive(); got != want {
					t.Errorf("Positive(%s) = %v, want %v", v, got, want)
				}
			}
		}
	}
	if declared != len(decided) {
		t.Errorf("spec.go declares %d criterion kinds, the table decides %d", declared, len(decided))
	}
	for name, c := range map[string]Criterion{
		"agent_said without value":      {Kind: CritAgentSaid},
		"state_equals zero":             {Kind: CritStateEquals, Key: "k", Value: "0"},
		"state_equals empty":            {Kind: CritStateEquals, Key: "k"},
		"answers_recorded zero":         {Kind: CritAnswersRecorded},
		"obligation_open without count": {Kind: CritObligationOpen, Value: "choice"},
	} {
		if c.Positive() {
			t.Errorf("%s must not be positive", name)
		}
	}
}
