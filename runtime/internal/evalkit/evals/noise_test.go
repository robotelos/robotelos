// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

const noiseStep = `{"noise_ms":500,"over":{"after_ms":3000}}`

func TestNoiseIsAnActionOfItsOwnThatAlwaysTalksOver(t *testing.T) {
	s, err := evals.Decode(overSpecJSON(plainSay, noiseStep, quiet500))
	if err != nil {
		t.Fatal(err)
	}
	then := s.Branches[0].Then
	if act, err := then.Action(); err != nil || act != evals.ActNoise || then.NoiseMS != 500 || then.Over == nil || then.Over.AfterMS != 3000 {
		t.Fatalf("then = %+v, action %q, %v", then, act, err)
	}
	for _, ms := range []string{"1", "10000"} {
		if _, err := evals.Decode(overSpecJSON(plainSay, `{"noise_ms":`+ms+`,"over":{"after_ms":0}}`, quiet500)); err != nil {
			t.Errorf("noise_ms %s: %v", ms, err)
		}
	}
	bad := map[string][2]string{
		"on start":       {noiseStep, plainSay},
		"without over":   {plainSay, `{"noise_ms":500}`},
		"negative":       {plainSay, `{"noise_ms":-1,"over":{"after_ms":1}}`},
		"too long":       {plainSay, `{"noise_ms":10001,"over":{"after_ms":1}}`},
		"negative after": {plainSay, `{"noise_ms":500,"over":{"after_ms":-1}}`},
		"with intent":    {plainSay, `{"noise_ms":500,"intent":"chat","over":{"after_ms":1}}`},
		"with say":       {plainSay, `{"noise_ms":500,"say":"a","intent":"chat","over":{"after_ms":1}}`},
		"with pause":     {plainSay, `{"noise_ms":500,"pause_ms":5,"over":{"after_ms":1}}`},
		"with entities":  {plainSay, `{"noise_ms":500,"entities":["a"],"over":{"after_ms":1}}`},
		"in a race step": {plainSay, `{"race":[{"noise_ms":5},{"say":"b"}],"intent":"chat"}`},
		"unknown field":  {plainSay, `{"noise_ms":500,"loud":true,"over":{"after_ms":1}}`},
	}
	for name, u := range bad {
		if _, err := evals.Decode(overSpecJSON(u[0], u[1], quiet500)); !errors.Is(err, evals.ErrInvalid) {
			t.Errorf("%s: err = %v, want an invalid spec", name, err)
		}
	}
}

func TestTheTimelineCriteriaNeedABoundAndACallAndAreNoPositiveCheck(t *testing.T) {
	for _, kind := range []string{evals.CritAgentPausedAndResumed, evals.CritAgentSpokeAtLeastMS} {
		if _, err := evals.Decode(overSpecJSON(plainSay, noiseStep, `{"kind":"`+kind+`","n":1}`)); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
		for _, n := range []string{"0", "-5"} {
			if _, err := evals.Decode(overSpecJSON(plainSay, noiseStep, `{"kind":"`+kind+`","n":`+n+`}`)); !errors.Is(err, evals.ErrInvalid) {
				t.Errorf("%s n %s: err = %v, want an invalid spec", kind, n, err)
			}
		}
		c := evals.Criterion{Kind: kind, N: 1}
		if !c.NeedsCall() || c.Positive() {
			t.Errorf("%s: needs a call %v, positive %v", kind, c.NeedsCall(), c.Positive())
		}
	}
}

func sound(start float64, over bool) evals.Sound {
	return evals.Sound{StartMS: start, EndMS: start + 500, Over: over}
}

func timeline(agent []evals.Stretch, sounds ...evals.Sound) *evals.Timeline {
	return &evals.Timeline{Settled: true, Agent: agent, Sounds: sounds}
}

type timelineCase struct {
	n      int
	tl     *evals.Timeline
	pass   bool
	detail string
}

func judgeTimeline(t *testing.T, kind string, cases map[string]timelineCase) {
	t.Helper()
	judge := func(n int, f *evals.Facts) []evals.Finding {
		return evals.Evaluate(evals.Spec{Success: []evals.Criterion{{Kind: kind, N: n}}}, evals.Result{Facts: f})
	}
	for name, tc := range cases {
		got := judge(tc.n, &evals.Facts{Timeline: tc.tl})
		if len(got) != 1 || got[0].Pass != tc.pass || !strings.Contains(got[0].Detail, tc.detail) {
			t.Errorf("%s: %+v, want pass %v and detail with %q", name, got, tc.pass, tc.detail)
		}
	}
	if got := judge(1, nil); len(got) != 1 || got[0].Pass || got[0].Detail == "" {
		t.Errorf("facts not read: %+v", got)
	}
}

// unjudgeable adds the timelines on which neither criterion may pass.
func unjudgeable(cases map[string]timelineCase) map[string]timelineCase {
	stretches := []evals.Stretch{{StartMS: 0, EndMS: 3500}, {StartMS: 4000, EndMS: 20000}}
	cases["no timeline"] = timelineCase{1000, nil, false, "no timeline"}
	cases["not settled"] = timelineCase{1000, &evals.Timeline{Agent: stretches, Sounds: []evals.Sound{sound(3000, true)}}, false, "not settled"}
	cases["no sound"] = timelineCase{1000, timeline(stretches), false, "no sound was over"}
	cases["no sound over"] = timelineCase{1000, timeline(stretches, sound(3000, false)), false, "no sound was over"}
	return cases
}

func TestPausedAndResumedJudgesEverySoundOverTheAgent(t *testing.T) {
	two := []evals.Stretch{{StartMS: 0, EndMS: 3500}, {StartMS: 4000, EndMS: 9000}}
	three := append(two[:2:2], evals.Stretch{StartMS: 10000, EndMS: 12000})
	judgeTimeline(t, evals.CritAgentPausedAndResumed, unjudgeable(map[string]timelineCase{
		"paused and resumed":       {700, timeline(two, sound(3000, true)), true, ""},
		"at the bound":             {500, timeline(two, sound(3000, true)), true, ""},
		"unordered stretches":      {700, timeline([]evals.Stretch{two[1], two[0]}, sound(3000, true)), true, ""},
		"other sounds are ignored": {700, timeline(two, sound(1000, false), sound(3000, true)), true, ""},
		"two sounds":               {700, timeline(three, sound(3000, true), sound(8500, true)), true, ""},
		"paused too late":          {499, timeline(two, sound(3000, true)), false, "500 ms"},
		"agent was not speaking":   {700, timeline(two, sound(3700, true)), false, "was not speaking when the sound at 3700 ms"},
		"never resumed":            {700, timeline(two[:1], sound(3000, true)), false, "did not speak again"},
		"second sound fails":       {700, timeline(two, sound(3000, true), sound(8500, true)), false, "did not speak again"},
	}))
}

func TestSpokeAtLeastSumsFromTheStretchOfTheFirstSoundOver(t *testing.T) {
	agent := []evals.Stretch{{StartMS: 0, EndMS: 1000}, {StartMS: 2000, EndMS: 5000}, {StartMS: 6000, EndMS: 12800}}
	judgeTimeline(t, evals.CritAgentSpokeAtLeastMS, unjudgeable(map[string]timelineCase{
		"exactly":                {9800, timeline(agent, sound(3000, true)), true, ""},
		"first sound over":       {9800, timeline(agent, sound(500, false), sound(7000, true), sound(3000, true)), true, ""},
		"too little":             {9801, timeline(agent, sound(3000, true)), false, "9800 ms"},
		"earlier does not count": {9800, timeline(agent, sound(7000, true)), false, "6800 ms"},
		"agent was not speaking": {1, timeline(agent, sound(1500, true)), false, "was not speaking when the sound at 1500 ms"},
	}))
}

func TestATypedStepMayTalkOver(t *testing.T) {
	s, err := evals.Decode(overSpecJSON(plainSay, `{"type":"stop","intent":"cancel","over":{"after_ms":0}}`, quiet500))
	if err != nil || s.Branches[0].Then.Over == nil {
		t.Fatalf("spec = %+v, %v", s, err)
	}
}

func TestNotPausedNeedsABoundAndACallAndIsNoPositiveCheck(t *testing.T) {
	if _, err := evals.Decode(overSpecJSON(plainSay, noiseStep, `{"kind":"agent_not_paused","n":1}`)); err != nil {
		t.Error(err)
	}
	if _, err := evals.Decode(overSpecJSON(plainSay, noiseStep, `{"kind":"agent_not_paused","n":0}`)); !errors.Is(err, evals.ErrInvalid) {
		t.Errorf("n 0: err = %v", err)
	}
	c := evals.Criterion{Kind: evals.CritAgentNotPaused, N: 1}
	if !c.NeedsCall() || !c.NeedsTimeline() || c.Positive() {
		t.Errorf("needs a call %v, a timeline %v, positive %v", c.NeedsCall(), c.NeedsTimeline(), c.Positive())
	}
}

func TestNotPausedJudgesEverySoundOverTheAgent(t *testing.T) {
	agent := []evals.Stretch{{StartMS: 0, EndMS: 9000}, {StartMS: 10000, EndMS: 12000}}
	judgeTimeline(t, evals.CritAgentNotPaused, unjudgeable(map[string]timelineCase{
		"exactly":                {6000, timeline(agent, sound(3000, true)), true, ""},
		"other sounds":           {6000, timeline(agent, sound(9500, false), sound(3000, true)), true, ""},
		"stopped too early":      {6001, timeline(agent, sound(3000, true)), false, "6000 ms after the sound at 3000 ms"},
		"second sound fails":     {5000, timeline(agent, sound(3000, true), sound(10500, true)), false, "1500 ms after the sound at 10500 ms"},
		"agent was not speaking": {1, timeline(agent, sound(9500, true)), false, "was not speaking when the sound at 9500 ms"},
	}))
}

func TestQuietAfterIsTheRestOfTheStretchThatHoldsTheMoment(t *testing.T) {
	tl := evals.Timeline{Settled: true, Agent: []evals.Stretch{{StartMS: 4000, EndMS: 5000}, {StartMS: 1000, EndMS: 3500}}}
	for at, want := range map[float64]float64{1000: 2500, 3000: 500, 3500: 0, 4200: 800} {
		if got, ok := tl.QuietAfter(at); !ok || got != want {
			t.Errorf("at %v: %v, %v, want %v", at, got, ok, want)
		}
	}
	if _, ok := tl.QuietAfter(3700); ok {
		t.Error("no stretch holds 3700")
	}
	tl.Settled = false
	if _, ok := tl.QuietAfter(3000); ok {
		t.Error("an unsettled timeline measures nothing")
	}
}

func TestATypedSentenceSaysNothingAboutTheRecognizer(t *testing.T) {
	typed := evals.SpokenFact{Said: "stop", Over: true, Typed: true}
	if got := evals.Attribute([]evals.SpokenFact{typed}); got != "" {
		t.Errorf("only typed: %q", got)
	}
	spoken := evals.SpokenFact{Said: "hello", Heard: "hello"}
	if got := evals.Attribute([]evals.SpokenFact{typed, spoken}); got != evals.AttributionAgent {
		t.Errorf("typed and spoken: %q", got)
	}
}
