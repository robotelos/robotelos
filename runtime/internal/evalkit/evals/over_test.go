// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func overSpecJSON(start, then, criterion string) []byte {
	return []byte(`{"id":"o","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},
	  "start":` + start + `,
	  "branches":[{"id":"cut","when":{"after_agent_message":1},"then":` + then + `}],
	  "success_criteria":[` + criterion + `],
	  "stop_conditions":{"max_turns":3,"max_seconds":10}}`)
}

const (
	plainSay = `{"say":"hello","intent":"chat"}`
	overSay  = `{"say":"stop","intent":"cancel","over":{"after_ms":4000}}`
	quiet500 = `{"kind":"agent_quiet_within_ms","n":500}`
)

func TestOverIsAModifierOfSayInABranchOnly(t *testing.T) {
	s, err := evals.Decode(overSpecJSON(plainSay, overSay, quiet500))
	if err != nil {
		t.Fatal(err)
	}
	then := s.Branches[0].Then
	if then.Over == nil || then.Over.AfterMS != 4000 {
		t.Fatalf("over = %+v", then.Over)
	}
	if act, err := then.Action(); err != nil || act != evals.ActSay {
		t.Errorf("action = %q, %v: over is no action of its own", act, err)
	}
	if _, err := evals.Decode(overSpecJSON(plainSay, `{"say":"stop","intent":"cancel","over":{"after_ms":0}}`, quiet500)); err != nil {
		t.Errorf("after_ms 0: %v", err)
	}
	bad := map[string][2]string{
		"on start":        {overSay, plainSay},
		"negative":        {plainSay, `{"say":"stop","intent":"cancel","over":{"after_ms":-1}}`},
		"type, negative":  {plainSay, `{"type":"stop","intent":"cancel","over":{"after_ms":-1}}`},
		"type, no intent": {plainSay, `{"type":"stop","over":{"after_ms":1}}`},
		"type on start":   {`{"type":"stop","intent":"cancel","over":{"after_ms":1}}`, plainSay},
		"with tap":        {plainSay, `{"tap":{"position":1},"over":{"after_ms":1}}`},
		"with hangup":     {plainSay, `{"hangup":true,"over":{"after_ms":1}}`},
		"with rejoin":     {plainSay, `{"rejoin":true,"over":{"after_ms":1}}`},
		"with pause":      {plainSay, `{"pause_ms":10,"over":{"after_ms":1}}`},
		"with race":       {plainSay, `{"race":[{"say":"a"},{"say":"b"}],"intent":"chat","over":{"after_ms":1}}`},
		"alone":           {plainSay, `{"over":{"after_ms":1}}`},
		"in a race step":  {plainSay, `{"race":[{"say":"a","over":{"after_ms":1}},{"say":"b"}],"intent":"chat"}`},
	}
	for name, u := range bad {
		if _, err := evals.Decode(overSpecJSON(u[0], u[1], quiet500)); !errors.Is(err, evals.ErrInvalid) {
			t.Errorf("%s: err = %v, want an invalid spec", name, err)
		}
	}
}

func TestTheQuietCriterionNeedsABoundAndACallAndIsNoPositiveCheck(t *testing.T) {
	if _, err := evals.Decode(overSpecJSON(plainSay, overSay, quiet500)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{`{"kind":"agent_quiet_within_ms"}`, `{"kind":"agent_quiet_within_ms","n":0}`, `{"kind":"agent_quiet_within_ms","n":-5}`} {
		if _, err := evals.Decode(overSpecJSON(plainSay, overSay, c)); !errors.Is(err, evals.ErrInvalid) {
			t.Errorf("%s: err = %v, want an invalid spec", c, err)
		}
	}
	c := evals.Criterion{Kind: evals.CritAgentQuietWithinMS, N: 500}
	if !c.NeedsCall() {
		t.Error("it can only be judged on a call")
	}
	if c.Positive() {
		t.Error("a silent agent is quiet at once: it is no positive check")
	}
}

func TestTheQuietCriterionJudgesEveryUtteranceSaidOverTheAgent(t *testing.T) {
	ms := func(v float64) *float64 { return &v }
	plain := evals.SpokenFact{Said: "hello", Heard: "hello"}
	over := func(q *float64) evals.SpokenFact {
		return evals.SpokenFact{Said: "stop", Heard: "stop", Over: true, QuietAfterOnsetMS: q}
	}
	judge := func(f *evals.Facts) []evals.Finding {
		return evals.Evaluate(evals.Spec{Success: []evals.Criterion{{Kind: evals.CritAgentQuietWithinMS, N: 500}}}, evals.Result{Facts: f})
	}
	for name, tc := range map[string]struct {
		spoken []evals.SpokenFact
		pass   bool
		detail string
	}{
		"under":               {[]evals.SpokenFact{plain, over(ms(300))}, true, ""},
		"at the bound":        {[]evals.SpokenFact{over(ms(500))}, true, ""},
		"quiet at once":       {[]evals.SpokenFact{over(ms(0))}, true, ""},
		"too slow":            {[]evals.SpokenFact{over(ms(501))}, false, "501"},
		"one of two too slow": {[]evals.SpokenFact{over(ms(300)), over(ms(900))}, false, "900"},
		"not measured":        {[]evals.SpokenFact{over(ms(300)), over(nil)}, false, "not measured"},
		"nothing said over":   {[]evals.SpokenFact{plain}, false, "nothing was said over"},
		"nothing spoken":      {nil, false, "nothing was said over"},
	} {
		got := judge(&evals.Facts{Spoken: tc.spoken})
		if len(got) != 1 || got[0].Pass != tc.pass || !strings.Contains(got[0].Detail, tc.detail) {
			t.Errorf("%s: %+v, want pass %v and detail with %q", name, got, tc.pass, tc.detail)
		}
	}
	if got := judge(nil); len(got) != 1 || got[0].Pass || got[0].Detail == "" {
		t.Errorf("facts not read: %+v", got)
	}
}
