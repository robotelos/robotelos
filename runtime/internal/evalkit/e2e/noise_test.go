// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// noisy says hello, makes a noise over the answer and then says goodbye.
func noisy(crit ...evals.Criterion) evals.Spec {
	s := spec("noisy", "hello", crit...)
	when := evals.Condition{AfterAgentMessage: 1}
	s.Branches = []evals.Branch{
		{ID: "noise", When: when, Required: true, Then: evals.Utterance{NoiseMS: 500, Over: &evals.TalkOver{AfterMS: 3000}}},
		{ID: "bye", When: when, Required: true, Then: evals.Utterance{Say: "bye", Intent: evals.IntentChat}},
	}
	s.Stop = evals.Stop{MaxTurns: 3, MaxSeconds: 10}
	return s
}

var (
	resumed = evals.Criterion{Kind: evals.CritAgentPausedAndResumed, N: 700}
	spoke   = evals.Criterion{Kind: evals.CritAgentSpokeAtLeastMS, N: 5000}
	echoed  = evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said: bye"}
)

const goodTimeline = `{"settled":true,"agent":[{"start_ms":0,"end_ms":3400},{"start_ms":4000,"end_ms":7000}],"sounds":[{"start_ms":3000,"end_ms":3500,"over":true}]}`

func noEmptyUserTurn(t *testing.T, tr evals.Transcript) {
	t.Helper()
	if slices.ContainsFunc(tr, func(e evals.Entry) bool { return e.Role == "user" && strings.TrimSpace(e.Text) == "" }) {
		t.Errorf("an empty user turn: %+v", tr)
	}
}

func TestANoiseStepIsSentToTheCallerAndNotWaitedFor(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{timeline: goodTimeline}
	o := fast
	o.Channel = c.start(t, tg)
	run := runChecked(t, tg, []evals.Spec{noisy(resumed, spoke, echoed)}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(run.Findings) != 3 {
		t.Fatalf("run = %+v", run)
	}
	if len(c.said) != 3 || !reflect.DeepEqual(c.said[1], map[string]any{"noise_ms": 500.0, "talk_over_ms": 3000.0}) || c.said[2]["listen_ms"] != 0.0 {
		t.Errorf("requests = %v", c.said)
	}
	// A wait for a reply to the noise would last the 10 seconds of max_seconds.
	if run.DurationMS > 5000 {
		t.Errorf("the run took %d ms: the noise was waited for", run.DurationMS)
	}
	noEmptyUserTurn(t, run.Transcript)
	if run.Voice == nil || len(run.Voice.Utterances) != 2 {
		t.Errorf("a noise is no utterance: %+v", run.Voice)
	}
	if want := []string{"call-1 settle_ms=6000 Bearer secret"}; !reflect.DeepEqual(c.timelineReads, want) {
		t.Errorf("timeline reads = %v, want %v", c.timelineReads, want)
	}
	if tl := run.Record.Input.Facts.Facts.Timeline; tl == nil || !tl.Settled || len(tl.Agent) != 2 || len(tl.Sounds) != 1 || !tl.Sounds[0].Over {
		t.Errorf("stored timeline = %+v", tl)
	}
}

func TestOverTextANoiseDoesNothingAndTheTimelineCriteriaAreNotApplicable(t *testing.T) {
	run := runChecked(t, target(t), []evals.Spec{noisy(resumed, spoke, echoed)}, fast).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(run.NotApplicable) != 2 || run.DurationMS > 5000 {
		t.Errorf("run = %+v", run)
	}
	noEmptyUserTurn(t, run.Transcript)
}

func TestTheTimelineIsReadOnlyWhenACriterionNeedsIt(t *testing.T) {
	tg := target(t)
	live := resumed
	live.Profile = evals.ProfileLive
	c := &talkingCaller{timelineStatus: http.StatusInternalServerError}
	o := fast
	o.Channel = c.start(t, tg)
	run := runChecked(t, tg, []evals.Spec{noisy(echoed, live)}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(c.timelineReads) != 0 {
		t.Errorf("run = %+v, reads = %v", run, c.timelineReads)
	}
}

func TestATimelineThatCannotBeReadIsATechnicalError(t *testing.T) {
	tg := target(t)
	for name, c := range map[string]*talkingCaller{
		"refused": {timelineStatus: http.StatusBadGateway},
		"garbled": {timeline: "not json"},
	} {
		o := fast
		o.Channel = c.start(t, tg)
		run := runChecked(t, tg, []evals.Spec{noisy(spoke)}, o).Specs[0].Runs[0]
		if run.Verdict != evals.VerdictTechnicalError || len(run.Findings) != 0 || !strings.Contains(run.Error, "timeline") {
			t.Errorf("%s: run = %+v", name, run)
		}
	}
}

func TestATimelineThatIsNotSettledFailsTheCriterion(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{timeline: strings.Replace(goodTimeline, "true", "false", 1)}
	o := fast
	o.Channel = c.start(t, tg)
	run := runChecked(t, tg, []evals.Spec{noisy(resumed)}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictFail || len(run.Findings) < 1 || !strings.Contains(run.Findings[0].Detail, "not settled") {
		t.Errorf("run = %+v", run)
	}
}

// A side without a timeline gives nothing to judge, so the criterion fails.
func TestACallThatKeepsNoTimelineFailsTheCriterion(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{}
	o := fast
	o.Channel = untimed{c.start(t, tg)}
	run := runChecked(t, tg, []evals.Spec{noisy(resumed)}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictFail || len(run.Findings) < 1 || !strings.Contains(run.Findings[0].Detail, "no timeline") {
		t.Errorf("run = %+v", run)
	}
}

func TestATimelineCriterionWhoseFactsWereNotReadIsNotJudged(t *testing.T) {
	in := input()
	in.Voice, in.Facts = true, e2e.FactsInput{}
	g := e2e.Grade(spec("q", "hi", resumed, spoke), in)
	if g.Verdict != evals.VerdictIncomplete || len(g.Skipped) != 2 || len(g.Findings) != 0 {
		t.Errorf("not read: %+v", g)
	}
}

// untimed is a channel whose sides only speak.
type untimed struct{ c e2e.Channel }

func (u untimed) Open(ctx context.Context, id string, who e2e.Cast) (e2e.UserSide, error) {
	side, err := u.c.Open(ctx, id, who)
	if err != nil {
		return nil, err
	}
	return struct{ e2e.UserSide }{side}, nil
}
