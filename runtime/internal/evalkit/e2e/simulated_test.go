// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"errors"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

type userFunc func(context.Context, evals.View) (evals.Utterance, string, bool, error)

func (f userFunc) Next(ctx context.Context, v evals.View) (evals.Utterance, string, bool, error) {
	return f(ctx, v)
}

// playing gives every run its own user, which says the steps in turn and then ends with last. What
// it was shown is kept in seen.
func playing(seen *[]evals.View, last func() (evals.Utterance, string, bool, error), steps ...evals.Utterance) func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser {
	return func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser {
		n := 0
		return userFunc(func(_ context.Context, v evals.View) (evals.Utterance, string, bool, error) {
			*seen = append(*seen, v)
			if n == len(steps) {
				return last()
			}
			n++
			return steps[n-1], "", false, nil
		})
	}
}

func over() (evals.Utterance, string, bool, error) {
	return evals.Utterance{Say: "never said", Intent: evals.IntentChat}, "ignored", true, nil
}

func TestAnErrorOfTheSimulatedUserIsATechnicalErrorAndIsNotGraded(t *testing.T) {
	tg := target(t)
	// The criterion holds after the first exchange: a graded run would pass.
	s := spec("broken-user", "unused", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	var seen []evals.View
	o := fast
	o.SimulatedUser = playing(&seen, func() (evals.Utterance, string, bool, error) {
		return evals.Utterance{}, "", false, errors.New("model gone")
	}, evals.Utterance{Say: "hello there", Intent: evals.IntentChat})

	run := runOneChecked(t, tg, s, o)
	if run.Verdict != evals.VerdictTechnicalError || run.Pass || run.Error != "user: model gone" {
		t.Fatalf("verdict %v, pass %v, error %q", run.Verdict, run.Pass, run.Error)
	}
	if len(run.Findings) != 0 || run.Record.Graded {
		t.Fatalf("a run whose user failed is not graded: %+v", run)
	}
	if len(run.Transcript) != 2 || run.Transcript[0].Text != "hello there" || len(run.Transcript.Agent()) != 1 {
		t.Fatalf("what was said is kept: %+v", run.Transcript)
	}
}

func TestAStepThatComesWithDoneIsNotSaid(t *testing.T) {
	tg := target(t)
	s := spec("done-user", "unused", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Stop.MaxTurns = 3
	var seen []evals.View
	o := fast
	o.SimulatedUser = playing(&seen, over, evals.Utterance{Say: "hello there", Intent: evals.IntentChat})

	run := runOneChecked(t, tg, s, o)
	if run.Verdict != evals.VerdictPass || len(run.Transcript) != 2 || len(seen) != 2 {
		t.Fatalf("asked %d times, run %+v", len(seen), run)
	}
	if len(seen[0].Transcript) != 0 || len(seen[1].Transcript) != 2 || len(seen[1].Open) != 0 || len(seen[1].Surfaces) != 0 {
		t.Fatalf("the user sees the conversation so far: %+v", seen)
	}
}

func TestTheSimulatedUserSeesTheOpenChoiceAndItsSurface(t *testing.T) {
	tg := target(t)
	s := choiceSpec("seen-choice", evals.Utterance{Say: "tea", Intent: evals.IntentAnswer},
		evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Branches = nil
	var seen []evals.View
	run := run1(t, tg, s, func(o *e2e.Options) { o.SimulatedUser = playing(&seen, over, s.Start) })

	if run.Error != "" || len(seen) != 2 {
		t.Fatalf("asked %d times, run %+v", len(seen), run)
	}
	v := seen[1]
	if len(v.Open) != 1 || v.Open[0].Kind != "choice" || v.Open[0].Status != "open" || len(v.Open[0].Options) != 3 {
		t.Fatalf("open = %+v", v.Open)
	}
	if len(v.Surfaces) == 0 || v.Surfaces[0].ObligationID != v.Open[0].ID {
		t.Fatalf("surfaces = %+v", v.Surfaces)
	}
}
