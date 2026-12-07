// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// unreachable is a target nobody listens on: a run that contacted it would end TECHNICAL_ERROR "connect:", so an UNRUNNABLE verdict
// proves the preflight ended the run before any contact.
var unreachable = e2e.Target{Transport: "ws", URL: "ws://127.0.0.1:1", Agent: "mock"}

// countingReader records every read; a preflight failure must leave it at zero.
type countingReader struct{ calls int }

func (r *countingReader) ListAgentDrafts(context.Context, string) ([]e2e.AgentDraft, error) {
	r.calls++
	return nil, nil
}

func unrunnable(t *testing.T, tg e2e.Target, s evals.Spec, o e2e.Options, want ...string) e2e.Report {
	t.Helper()
	o.Quiet = fast.Quiet
	rep := runChecked(t, tg, []evals.Spec{s}, o)
	for i, run := range rep.Specs[0].Runs {
		if run.Verdict != evals.VerdictUnrunnable || run.Pass || len(run.Findings) != 0 || len(run.Transcript) != 0 {
			t.Fatalf("run %d: want UNRUNNABLE without findings or transcript, got %+v", i, run)
		}
		for _, w := range want {
			if !strings.Contains(run.Error, w) {
				t.Errorf("run %d: error %q does not name %q", i, run.Error, w)
			}
		}
	}
	if m := rep.Metrics; m.Unrunnable != len(rep.Specs[0].Runs) || !e2e.Failing(m) {
		t.Errorf("metrics %+v: want every run counted unrunnable and failing", m)
	}
	return rep
}

func TestPreflightMissingEffectURLIsUnrunnableBeforeAnyContact(t *testing.T) {
	s := spec("pf-effects", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Count: 0}}
	unrunnable(t, unreachable, s, e2e.Options{}, "EffectURL")
}

func TestPreflightMissingAuthoringReaderIsUnrunnableBeforeAnyContact(t *testing.T) {
	s := spec("pf-drafts", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "acct-1", Count: 1, Name: "x"}}
	unrunnable(t, unreachable, s, e2e.Options{}, "AuthoringReader")
}

func TestPreflightMissingSeederIsUnrunnableBeforeAnyContact(t *testing.T) {
	s := withFixture(spec("pf-seed", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}))
	unrunnable(t, unreachable, s, e2e.Options{}, "Seeder")
}

func TestPreflightHangupWithoutAnyVoiceChannelIsUnrunnableBeforeAnyContactAndPerRun(t *testing.T) {
	s := spec("pf-call", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Branches = []evals.Branch{{ID: "h", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Hangup: true}}}
	rep := unrunnable(t, unreachable, s, e2e.Options{K: 2}, "call", "channel voice")
	if n := len(rep.Specs[0].Runs); n != 2 {
		t.Errorf("k=2 gave %d runs", n)
	}
	// A rejoin in the start step is a call step too.
	s2 := spec("pf-rejoin", "hello")
	s2.Start = evals.Utterance{Rejoin: true}
	unrunnable(t, unreachable, s2, e2e.Options{}, "call", "channel voice")
}

// On purpose: a hangup in a branch that would never fire on a text run still makes the spec unrunnable there. The spec asks for a call,
// and a run that skipped the call step would be a different scenario than the one written.
func TestPreflightHangupInABranchThatNeverFiresIsStillUnrunnableOnText(t *testing.T) {
	s := spec("pf-never", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Branches = []evals.Branch{{ID: "h", When: evals.Condition{AfterAgentMessage: 99}, Then: evals.Utterance{Hangup: true}}}
	unrunnable(t, unreachable, s, e2e.Options{}, "call")
}

func TestPreflightPassesWhenTheThingsExist(t *testing.T) {
	tg := target(t)
	rd := &countingReader{}
	s := spec("pf-ok", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "acct-1", Count: 0}}
	o := fast
	o.AuthoringReader = rd
	if run := runChecked(t, tg, []evals.Spec{s}, o).Specs[0].Runs[0]; run.Verdict == evals.VerdictUnrunnable || rd.calls == 0 {
		t.Errorf("a configured reader must be used: %+v, calls %d", run, rd.calls)
	}
}

// Whether the side of a channel can hang up is known only once it is open; speechChannel's side cannot, so the mid-run fallback ends the
// run UNRUNNABLE.
func TestAChannelWhoseSideCannotHangUpEndsUnrunnableMidRun(t *testing.T) {
	tg := target(t)
	s := spec("pf-side", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Branches = []evals.Branch{{ID: "h", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Hangup: true}}}
	s.Stop.MaxTurns = 3
	ch := &speechChannel{t: t, tg: tg, recognize: func(s string) string { return s }}
	run := run1(t, tg, s, func(o *e2e.Options) { o.Channel = ch })
	if run.Verdict != evals.VerdictUnrunnable || !strings.Contains(run.Error, "call") || len(run.Transcript) == 0 {
		t.Errorf("want a mid-run UNRUNNABLE that says it needs a call, got %+v", run)
	}
}
