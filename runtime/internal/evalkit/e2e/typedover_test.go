// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// typing says hello, types over the answer to it and then says goodbye.
func typing(crit ...evals.Criterion) evals.Spec {
	s := spec("typing", "hello", crit...)
	when := evals.Condition{AfterAgentMessage: 1}
	s.Branches = []evals.Branch{
		{ID: "typed", When: when, Required: true, Then: evals.Utterance{Type: "stop", Intent: evals.IntentCancel, Over: &evals.TalkOver{AfterMS: 3000}}},
		{ID: "bye", When: when, Required: true, Then: evals.Utterance{Say: "bye", Intent: evals.IntentChat}},
	}
	s.Stop = evals.Stop{MaxTurns: 3, MaxSeconds: 10}
	return s
}

var (
	typedEcho = evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said: stop"}
	notPaused = evals.Criterion{Kind: evals.CritAgentNotPaused, N: 2900}
)

const typedTimeline = `{"settled":true,"agent":[{"start_ms":0,"end_ms":3400},{"start_ms":4000,"end_ms":7000}],"sounds":[{"start_ms":4100,"end_ms":4100,"over":true,"typed":true}]}`

func TestATypedStepOverTheAgentIsMarkedSentAndMeasuredFromTheTimeline(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{mark: `{"at_ms":3000}`, timeline: typedTimeline}
	o := fast
	o.Channel = c.start(t, tg)
	run := runChecked(t, tg, []evals.Spec{typing(quietWithin, notPaused, typedEcho)}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(run.Findings) != 3 {
		t.Fatalf("run = %+v", run)
	}
	if want := []string{`call-1 {"after_ms":3000} Bearer secret`}; !reflect.DeepEqual(c.marks, want) {
		t.Errorf("marks = %q, want %q", c.marks, want)
	}
	if len(c.said) != 2 || c.said[0]["listen_ms"] != 0.0 || c.said[1]["listen_ms"] != 0.0 {
		t.Errorf("requests = %v", c.said)
	}
	if run.DurationMS > 5000 || len(run.ReplyMS) != 3 {
		t.Errorf("duration %d, replies %v", run.DurationMS, run.ReplyMS)
	}
	spoken := run.Record.Input.Facts.Facts.Spoken
	if len(spoken) != 3 || !spoken[1].Typed || !spoken[1].Over || spoken[1].QuietAfterOnsetMS == nil || *spoken[1].QuietAfterOnsetMS != 400 {
		t.Fatalf("spoken = %+v", spoken)
	}
	u := run.Voice.Utterances
	if len(u) != 3 || u[1].AtMS == nil || *u[1].AtMS != 3000 || u[2].Heard != "bye" || run.Voice.MeanWER != 0 || len(run.Record.Input.Utterances) != 2 {
		t.Errorf("voice = %+v, input = %+v", run.Voice, run.Record.Input.Utterances)
	}
	if tl := run.Record.Input.Facts.Facts.Timeline; tl == nil || len(tl.Sounds) != 1 || !tl.Sounds[0].Typed {
		t.Errorf("timeline = %+v", tl)
	}
}

func TestATypedOverStepThatCannotBeMeasuredFailsTheQuietCriterion(t *testing.T) {
	tg := target(t)
	for name, timeline := range map[string]string{
		"unsettled":  strings.Replace(typedTimeline, `"settled":true`, `"settled":false`, 1),
		"no stretch": `{"settled":true,"agent":[{"start_ms":0,"end_ms":100}],"sounds":[]}`,
		"null":       `null`,
	} {
		c := &talkingCaller{mark: `{"at_ms":3000}`, timeline: timeline}
		o := fast
		o.Channel = c.start(t, tg)
		run := runChecked(t, tg, []evals.Spec{typing(quietWithin)}, o).Specs[0].Runs[0]
		if run.Verdict != evals.VerdictFail || len(run.Findings) < 1 || !strings.Contains(run.Findings[0].Detail, "not measured") {
			t.Errorf("%s: run = %+v", name, run)
		}
	}
}

func TestAMarkThatFailsIsATechnicalErrorAndNothingIsTyped(t *testing.T) {
	tg := target(t)
	for name, c := range map[string]*talkingCaller{
		"refused":  {markStatus: http.StatusBadGateway},
		"no at_ms": {mark: `{}`},
		"garbled":  {mark: `not json`},
	} {
		o := fast
		o.Channel = c.start(t, tg)
		run := runChecked(t, tg, []evals.Spec{typing(quietWithin)}, o).Specs[0].Runs[0]
		typed := slices.ContainsFunc(run.Transcript, func(e evals.Entry) bool { return e.Role == "user" && e.Text == "stop" })
		if run.Verdict != evals.VerdictTechnicalError || len(run.Findings) != 0 || !strings.Contains(run.Error, "mark") || typed {
			t.Errorf("%s: run = %+v", name, run)
		}
	}
}

func TestACallThatCannotMarkCannotRunATypedOverStep(t *testing.T) {
	tg := target(t)
	o := fast
	o.Channel = untimed{(&talkingCaller{}).start(t, tg)}
	run := runChecked(t, tg, []evals.Spec{typing(quietWithin)}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictUnrunnable {
		t.Errorf("run = %+v", run)
	}
}

func TestOverTextATypedOverStepIsSentPlainly(t *testing.T) {
	run := runChecked(t, target(t), []evals.Spec{typing(quietWithin, notPaused, typedEcho)}, fast).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(run.NotApplicable) != 2 {
		t.Errorf("run = %+v", run)
	}
}

func TestATypedOverStepWithoutACriterionThatNeedsItReadsNoTimeline(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{mark: `{"at_ms":3000}`, timelineStatus: http.StatusInternalServerError}
	o := fast
	o.Channel = c.start(t, tg)
	live := quietWithin
	live.Profile = evals.ProfileLive
	run := runChecked(t, tg, []evals.Spec{typing(typedEcho, live)}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(c.timelineReads) != 0 {
		t.Errorf("run = %+v, reads = %v", run, c.timelineReads)
	}
}

func TestATypedOverStepAfterTheHangUpIsATechnicalError(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{mark: `{"at_ms":3000}`}
	o := fast
	o.Channel = c.start(t, tg)
	s := typing(typedEcho)
	s.Branches[1] = s.Branches[0]
	s.Branches[0] = evals.Branch{ID: "gone", When: s.Branches[1].When, Then: evals.Utterance{Hangup: true}}
	run := runChecked(t, tg, []evals.Spec{s}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "not on a call") || len(c.marks) != 0 {
		t.Errorf("run = %+v, marks = %v", run, c.marks)
	}
}
