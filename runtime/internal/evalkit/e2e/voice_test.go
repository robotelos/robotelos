// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// speechChannel stands in for a call: what the simulated user says is "heard" by a recognizer
// (here a function) and then enters the conversation as the person, the way the voice gateway
// does it: a second client of the same person sends the recognized words.
type speechChannel struct {
	t         *testing.T
	tg        e2e.Target
	recognize func(string) string
	failOpen  error
	failSay   error
	audio     bool

	mu     sync.Mutex
	opened int
	closed int
	said   []string
}

func (c *speechChannel) Open(ctx context.Context, conversationID string, _ e2e.Cast) (e2e.UserSide, error) {
	if c.failOpen != nil {
		return nil, c.failOpen
	}
	cl, err := robotelos.Connect(ctx, robotelos.Options{Transport: c.tg.Transport, URL: c.tg.URL, Token: c.tg.Token, ClientName: "fake-call", Reconnect: robotelos.Reconnect{Disabled: true}})
	if err != nil {
		return nil, err
	}
	conv, err := cl.Open(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.opened++
	c.mu.Unlock()
	return &speechSide{c: c, cl: cl, conv: conv}, nil
}

type speechSide struct {
	c    *speechChannel
	cl   *robotelos.Client
	conv *robotelos.Conversation
}

func (s *speechSide) Say(ctx context.Context, u evals.Utterance) (e2e.Said, error) {
	if s.c.failSay != nil {
		return e2e.Said{}, s.c.failSay
	}
	s.c.mu.Lock()
	s.c.said = append(s.c.said, u.Say)
	s.c.mu.Unlock()
	if heard := s.c.recognize(u.Say); heard != "" { // nothing recognized: nothing reaches the conversation
		if err := s.conv.Send(ctx, heard); err != nil {
			return e2e.Said{}, err
		}
	}
	metrics := map[string]float64{"speech_ms": 1200}
	if s.c.audio {
		metrics["first_audio_ms"] = 0 // audio can start immediately
	}
	return e2e.Said{Metrics: metrics}, nil
}

func (s *speechSide) Close() error {
	s.c.mu.Lock()
	s.c.closed++
	s.c.mu.Unlock()
	return s.cl.Close()
}

func TestAVoiceChannelSpeaksTheSpecAndTheReportShowsWhatWasHeard(t *testing.T) {
	tg := target(t)
	ch := &speechChannel{t: t, tg: tg, recognize: func(s string) string { return strings.ReplaceAll(s, " there", "") }}
	s := spec("echo", "hello there my friend", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	opts := fast
	opts.Channel = ch
	r := runChecked(t, tg, []evals.Spec{s}, opts)

	run := r.Specs[0].Runs[0]
	if run.Error != "" || !run.Pass {
		t.Fatalf("the run did not pass: %+v", run)
	}
	if ch.opened != 1 || ch.closed != 1 || len(ch.said) != 1 || ch.said[0] != "hello there my friend" {
		t.Errorf("opened %d, closed %d, said %q", ch.opened, ch.closed, ch.said)
	}
	// The agent answered what the system heard, not what the spec says.
	if got := run.Transcript.Agent(); len(got) == 0 || !strings.Contains(got[0].Text, "hello my friend") {
		t.Errorf("agent answered %v, want an echo of the heard words", got)
	}
	v := run.Voice
	if v == nil || len(v.Utterances) != 1 {
		t.Fatalf("no voice result: %+v", v)
	}
	u := v.Utterances[0]
	if u.Said != "hello there my friend" || u.Heard != "hello my friend" || u.WER != 0.25 || u.Metrics["speech_ms"] != 1200 {
		t.Errorf("utterance = %+v", u)
	}
	if v.MeanWER != 0.25 {
		t.Errorf("mean WER = %v", v.MeanWER)
	}
}

func TestRequiringSpokenReplyFailsWhenTheCallerOnlyReceivesText(t *testing.T) {
	tg := target(t)
	for _, audio := range []bool{false, true} {
		opts := fast
		opts.Channel = &speechChannel{t: t, tg: tg, recognize: func(s string) string { return s }, audio: audio}
		opts.RequireSpokenReply = true
		s := spec("echo", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
		run := runChecked(t, tg, []evals.Spec{s}, opts).Specs[0].Runs[0]
		if run.Error != "" || run.Pass != audio {
			t.Fatalf("audio received = %t: %+v", audio, run)
		}
	}
}

func TestTheTextChannelHasNoVoiceResult(t *testing.T) {
	tg := target(t)
	r := runChecked(t, tg, []evals.Spec{spec("echo", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})}, fast)
	if r.Specs[0].Runs[0].Voice != nil {
		t.Error("a run over the text channel reports voice results")
	}
}

func TestAChannelThatCannotBeOpenedOrSpokenIntoIsATechnicalErrorNotAFailure(t *testing.T) {
	tg := target(t)
	for name, ch := range map[string]*speechChannel{
		"open": {tg: tg, failOpen: errors.New("no call")},
		"say":  {tg: tg, recognize: func(s string) string { return s }, failSay: errors.New("microphone broke")},
	} {
		t.Run(name, func(t *testing.T) {
			opts := fast
			opts.Channel = ch
			r := runChecked(t, tg, []evals.Spec{spec("echo", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})}, opts)
			run := r.Specs[0].Runs[0]
			if run.Verdict != evals.VerdictTechnicalError || run.Error == "" || run.Pass {
				t.Errorf("run = %+v, want a technical error", run)
			}
		})
	}
}

func TestSpeechThatIsNotRecognizedFailsTheRunAndShowsAFullWordErrorRate(t *testing.T) {
	tg := target(t)
	ch := &speechChannel{tg: tg, recognize: func(string) string { return "" }}
	opts := fast
	opts.Channel = ch
	opts.FirstWait = 600 * time.Millisecond
	r := runChecked(t, tg, []evals.Spec{spec("echo", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})}, opts)
	run := r.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictFail {
		t.Fatalf("verdict = %v, want a failure: the agent was never spoken to", run.Verdict)
	}
	if v := run.Voice; v == nil || len(v.Utterances) != 1 || v.Utterances[0].Heard != "" || v.Utterances[0].WER != 1 {
		t.Errorf("voice = %+v", v)
	}
}

// A criterion about what a call heard cannot be judged over text: it is not applicable there, so a
// spec that has only that criterion is not passed (INCOMPLETE). Over a call it is judged.
func TestACriterionThatNeedsACallIsNotApplicableOverText(t *testing.T) {
	tg := target(t)
	s := spec("heard", "hello there my friend", evals.Criterion{Kind: evals.CritEntitiesHeard})
	s.Start.Entities = []string{"friend"}
	run := runChecked(t, tg, []evals.Spec{s}, fast).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictIncomplete || len(run.NotApplicable) != 1 || len(run.Findings) != 0 {
		t.Errorf("over text: %+v", run)
	}

	ch := &speechChannel{t: t, tg: tg, recognize: func(s string) string { return s }}
	o := fast
	o.Channel = ch
	run = runChecked(t, tg, []evals.Spec{s}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(run.NotApplicable) != 0 || len(run.Findings) != 1 {
		t.Errorf("over a call it is judged: %+v", run)
	}
}
