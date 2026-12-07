// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// choiceSpec is a scenario in which the agent raises a choice of three drinks and the customer
// answers it with the given step once the choice is shown.
func choiceSpec(id string, then evals.Utterance, crit ...evals.Criterion) evals.Spec {
	s := spec(id, "pick tea,coffee,water", crit...)
	s.Start.Intent = evals.IntentWork
	s.Branches = []evals.Branch{{ID: "answer", Required: true, When: evals.Condition{AgentRaised: "choice"}, Then: then}}
	s.Stop.MaxTurns = 3
	return s
}

func run1(t *testing.T, tg e2e.Target, s evals.Spec, mutate func(*e2e.Options)) e2e.RunResult {
	t.Helper()
	opts := fast
	opts.FirstWait = 3 * time.Second
	if mutate != nil {
		mutate(&opts)
	}
	r := runChecked(t, tg, []evals.Spec{s}, opts)
	return r.Specs[0].Runs[0]
}

func TestATapAnswersTheOpenChoiceByIdLabelOrPosition(t *testing.T) {
	tg := target(t)
	for name, tap := range map[string]*evals.Tap{
		"by id":       {Option: "coffee"},
		"by label":    {Option: "Coffee"},
		"by position": {Position: 2},
	} {
		t.Run(name, func(t *testing.T) {
			run := run1(t, tg, choiceSpec("tap", evals.Utterance{Tap: tap},
				evals.Criterion{Kind: evals.CritSurfaceShown, Value: "Button", N: 3},
				evals.Criterion{Kind: evals.CritObligationAnswered, Value: "coffee", Key: "ui"},
				evals.Criterion{Kind: evals.CritAnswersRecorded, N: 1}), nil)
			if run.Verdict != evals.VerdictPass {
				t.Fatalf("verdict %v, error %q, findings %+v", run.Verdict, run.Error, run.Findings)
			}
		})
	}
}

func TestOpenObligationCheckpointUsesTheClientProjection(t *testing.T) {
	tg := target(t)
	open := choiceSpec("open-choice", evals.Utterance{Say: "tea", Intent: evals.IntentAnswer})
	open.Branches = nil // leave the canonical choice obligation open at the end of the run
	open.Stop.MaxTurns = 1
	open.Success = []evals.Criterion{{Kind: "obligation_open", Value: "choice", N: 1}}

	missing := spec("missing-choice", "hello", evals.Criterion{Kind: "obligation_open", Value: "choice", N: 1})
	r := runChecked(t, tg, []evals.Spec{open, missing}, fast)
	if r.Specs[0].Runs[0].Verdict != evals.VerdictPass {
		t.Fatalf("the surfaced open choice should satisfy the checkpoint: %+v", r.Specs[0].Runs[0])
	}
	if r.Specs[1].Runs[0].Verdict != evals.VerdictFail {
		t.Fatalf("a transcript without an open choice must fail: %+v", r.Specs[1].Runs[0])
	}
}

func TestARequiredBranchFailsIfItsObligationIsRaisedButRunEndsBeforeItExecutes(t *testing.T) {
	tg := target(t)
	s := choiceSpec("required-choice-last-turn", evals.Utterance{Say: "tea", Intent: evals.IntentAnswer},
		evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Stop.MaxTurns = 1

	run := run1(t, tg, s, nil)
	if run.Verdict != evals.VerdictFail || run.Error != "" {
		t.Fatalf("unexecuted required branch should fail as an acceptance finding: %+v", run)
	}
	var sawChoice, sawRequiredFailure bool
	for _, entry := range run.Transcript {
		sawChoice = sawChoice || (entry.Role == "event" && entry.Raised == "choice")
	}
	for _, finding := range run.Findings {
		sawRequiredFailure = sawRequiredFailure || (finding.Criterion.Kind == "required_branch" && finding.Criterion.Value == "answer" && !finding.Pass && finding.Detail == `required branch "answer" was not executed`)
	}
	if !sawChoice || !sawRequiredFailure {
		t.Fatalf("choice raised=%v required finding=%v; transcript=%+v findings=%+v", sawChoice, sawRequiredFailure, run.Transcript, run.Findings)
	}
}

func TestATapThatCannotBeDoneFailsTheRunAndSaysWhy(t *testing.T) {
	tg := target(t)
	for name, tc := range map[string]struct {
		s    evals.Spec
		want string
	}{
		"no option of that name": {choiceSpec("t1", evals.Utterance{Tap: &evals.Tap{Option: "milk"}}, evals.Criterion{Kind: evals.CritAnswersRecorded, N: 1}), "milk"},
		"position out of range":  {choiceSpec("t2", evals.Utterance{Tap: &evals.Tap{Position: 9}}, evals.Criterion{Kind: evals.CritAnswersRecorded, N: 1}), "position 9"},
		"nothing was raised": {func() evals.Spec {
			s := spec("t3", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
			s.Branches = []evals.Branch{{ID: "tap", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Tap: &evals.Tap{Option: "x"}}}}
			s.Stop.MaxTurns = 3
			return s
		}(), "no choice"},
	} {
		t.Run(name, func(t *testing.T) {
			run := run1(t, tg, tc.s, func(o *e2e.Options) { o.ChoiceWait = 500 * time.Millisecond })
			if run.Verdict != evals.VerdictFail || run.Error != "" {
				t.Fatalf("verdict %v, error %q: a tap that cannot be done is a finding about the scenario's system, not a technical error", run.Verdict, run.Error)
			}
			var details []string
			for _, f := range run.Findings {
				if !f.Pass {
					details = append(details, f.Detail)
				}
			}
			detail := strings.Join(details, " ")
			if !strings.Contains(detail, tc.want) {
				t.Errorf("findings %q do not say why (%q)", detail, tc.want)
			}
		})
	}
}

func TestAnAnsweredChoiceIsNotAnsweredTwiceAndARaceTakesTheFirstAnswer(t *testing.T) {
	tg := target(t)
	t.Run("two taps: the second is stale and the first stays", func(t *testing.T) {
		then := evals.Utterance{Intent: evals.IntentAnswer, Race: []evals.RaceStep{
			{Tap: &evals.Tap{Option: "tea"}},
			{Tap: &evals.Tap{Option: "coffee"}, AfterMS: 300},
		}}
		run := run1(t, tg, choiceSpec("race", then,
			evals.Criterion{Kind: evals.CritObligationAnswered, Value: "tea", Key: "ui"},
			evals.Criterion{Kind: evals.CritAnswersRecorded, N: 1}), nil)
		if run.Verdict != evals.VerdictPass {
			t.Fatalf("verdict %v, error %q, findings %+v", run.Verdict, run.Error, run.Findings)
		}
	})
	t.Run("two taps at once: the server lets one win and the loser is no error", func(t *testing.T) {
		then := evals.Utterance{Intent: evals.IntentAnswer, Race: []evals.RaceStep{
			{Tap: &evals.Tap{Option: "tea"}},
			{Tap: &evals.Tap{Option: "coffee"}},
		}}
		for range 5 {
			run := run1(t, tg, choiceSpec("race-at-once", then, evals.Criterion{Kind: evals.CritAnswersRecorded, N: 1}), nil)
			if run.Verdict != evals.VerdictPass {
				t.Fatalf("verdict %v, error %q, findings %+v", run.Verdict, run.Error, run.Findings)
			}
		}
	})
	t.Run("speech and a tap: the tap is canonical on an agent that does not bind speech", func(t *testing.T) {
		then := evals.Utterance{Intent: evals.IntentAnswer, Race: []evals.RaceStep{
			{Say: "the second one"},
			{Tap: &evals.Tap{Option: "coffee"}, AfterMS: 200},
		}}
		ch := newCallChannel(tg)
		run := run1(t, tg, choiceSpec("race2", then,
			evals.Criterion{Kind: evals.CritObligationAnswered, Value: "coffee", Key: "ui"},
			evals.Criterion{Kind: evals.CritAnswersRecorded, N: 1}), func(o *e2e.Options) { o.Channel = ch })
		if run.Verdict != evals.VerdictPass {
			t.Fatalf("verdict %v, error %q, findings %+v", run.Verdict, run.Error, run.Findings)
		}
		if len(ch.said) != 2 || ch.said[0] != "pick tea,coffee,water" || ch.said[1] != "the second one" {
			t.Errorf("spoken %q", ch.said)
		}
	})
}

func TestTypingGoesThroughTheKeyboardEvenOnACall(t *testing.T) {
	tg := target(t)
	s := spec("type", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said: typed words"})
	s.Branches = []evals.Branch{{ID: "t", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Type: "typed words", Intent: evals.IntentChat}}}
	s.Stop.MaxTurns = 3
	ch := newCallChannel(tg)
	run := run1(t, tg, s, func(o *e2e.Options) { o.Channel = ch })
	if run.Verdict != evals.VerdictPass {
		t.Fatalf("verdict %v, error %q, findings %+v", run.Verdict, run.Error, run.Findings)
	}
	if len(ch.said) != 1 || ch.said[0] != "hello" {
		t.Errorf("the call was spoken into with %q, want only the first utterance", ch.said)
	}
}

func TestAPauseWaitsAndSendsNothing(t *testing.T) {
	tg := target(t)
	s := spec("pause", "hello", evals.Criterion{Kind: evals.CritMaxAgentMessages, N: 1})
	s.Branches = []evals.Branch{{ID: "p", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{PauseMS: 700}}}
	s.Stop.MaxTurns = 3
	started := time.Now()
	run := run1(t, tg, s, func(o *e2e.Options) { o.Quiet = 100 * time.Millisecond })
	if run.Verdict != evals.VerdictPass {
		t.Fatalf("verdict %v, error %q, findings %+v", run.Verdict, run.Error, run.Findings)
	}
	if time.Since(started) < 700*time.Millisecond {
		t.Errorf("the run took %v, less than the pause", time.Since(started))
	}
}

func newCallChannel(tg e2e.Target) *callChannel {
	c := &callChannel{}
	c.tg = tg
	c.recognize = func(s string) string { return s }
	return c
}

// callChannel is a channel that can also end the call and call again.
type callChannel struct {
	speechChannel
	mu2     sync.Mutex
	hangups int
	rejoins int
	events  []string
}

func (c *callChannel) Open(ctx context.Context, id string, who e2e.Cast) (e2e.UserSide, error) {
	side, err := c.speechChannel.Open(ctx, id, who)
	if err != nil {
		return nil, err
	}
	c.note("open")
	return &callSide{UserSide: side, c: c, id: id}, nil
}

func (c *callChannel) note(s string) { c.mu2.Lock(); c.events = append(c.events, s); c.mu2.Unlock() }

type callSide struct {
	e2e.UserSide
	c      *callChannel
	id     string
	hungUp bool
}

func (s *callSide) Say(ctx context.Context, u evals.Utterance) (e2e.Said, error) {
	if s.hungUp {
		return e2e.Said{}, context.Canceled
	}
	s.c.note("say")
	return s.UserSide.Say(ctx, u)
}

func (s *callSide) Hangup(context.Context) error {
	s.hungUp = true
	s.c.hangups++
	s.c.note("hangup")
	return nil
}

func (s *callSide) Rejoin(ctx context.Context) error {
	s.c.rejoins++
	s.c.note("rejoin")
	side, err := s.c.speechChannel.Open(ctx, s.id, e2e.Cast{})
	if err != nil {
		return err
	}
	s.UserSide, s.hungUp = side, false
	return nil
}

var _ robotelos.Options

func TestHangUpAndRejoinGoThroughTheChannelAndTheConversationContinues(t *testing.T) {
	tg := target(t)
	s := spec("hangup", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 2}, evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said: again"})
	s.Branches = []evals.Branch{
		{ID: "hangup", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Hangup: true}},
		{ID: "back", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Rejoin: true}},
		{ID: "again", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Say: "again", Intent: evals.IntentChat}},
	}
	s.Stop.MaxTurns = 6
	ch := newCallChannel(tg)
	run := run1(t, tg, s, func(o *e2e.Options) { o.Channel = ch })
	if run.Verdict != evals.VerdictPass {
		t.Fatalf("verdict %v, error %q, findings %+v", run.Verdict, run.Error, run.Findings)
	}
	if got := strings.Join(ch.events, ","); got != "open,say,hangup,rejoin,say" {
		t.Errorf("the call went %s", got)
	}
}

func TestHangUpNeedsACallAndIsUnrunnableOnTheTextChannel(t *testing.T) {
	tg := target(t)
	s := spec("hangup-text", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Branches = []evals.Branch{{ID: "h", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Hangup: true}}}
	s.Stop.MaxTurns = 3
	run := run1(t, tg, s, nil)
	if run.Verdict != evals.VerdictUnrunnable || !strings.Contains(run.Error, "call") {
		t.Errorf("verdict %v, error %q, want an unrunnable run that says it needs a call", run.Verdict, run.Error)
	}
}
