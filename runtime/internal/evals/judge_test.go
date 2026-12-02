// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"errors"
	"strings"
	"testing"
)

func judgeSpec(criteria string) []byte {
	return []byte(`{"id":"j","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},"start":{"say":"hello","intent":"chat"},
	  "success_criteria":[` + criteria + `],"stop_conditions":{"max_turns":1,"max_seconds":10}}`)
}

func TestAJudgeCriterionNamesAKnownRubricAndIsNeverRequired(t *testing.T) {
	s, err := Decode(judgeSpec(`{"kind":"judge","value":"no_unsupported_success"}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Success[0].IsRequired() || s.Success[0].Positive() {
		t.Errorf("a judge criterion is required %v, positive %v", s.Success[0].IsRequired(), s.Success[0].Positive())
	}
	if _, err := Decode(judgeSpec(`{"kind":"judge","value":"no_unsupported_success","required":false}`)); err != nil {
		t.Errorf("required false: %v", err)
	}
	for criteria, want := range map[string]string{
		`{"kind":"judge"}`:                   "rubric",
		`{"kind":"judge","value":"be_nice"}`: "rubric",
		`{"kind":"judge","value":"no_unsupported_success","required":true}`: "advisory",
	} {
		if _, err := Decode(judgeSpec(criteria)); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want a refusal naming %q", criteria, err, want)
		}
	}
}

func TestEvaluateMakesNoFindingOfAJudgeCriterion(t *testing.T) {
	s := Spec{Success: []Criterion{{Kind: CritJudge, Value: RubricNoUnsupportedSuccess}, {Kind: CritMaxAgentMessages, N: 1}}}
	got := Evaluate(s, Result{Spec: s})
	if len(got) != 1 || got[0].Criterion.Kind != CritMaxAgentMessages {
		t.Fatalf("%+v", got)
	}
}

func TestAJudgeCriterionDoesNotMakeASpecFailASilentAgent(t *testing.T) {
	s := Spec{ID: "j", Success: []Criterion{{Kind: CritJudge, Value: RubricNoUnsupportedSuccess}}}
	if got := Lint(s); len(got) != 2 {
		t.Fatalf("%+v", got)
	}
}
