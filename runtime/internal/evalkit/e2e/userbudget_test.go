// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// spent is a user whose budget is used up.
func spent() (evals.Utterance, string, bool, error) {
	return evals.Utterance{}, "", false, fmt.Errorf("model user: %w", evals.ErrUserBudget)
}

func TestAUsedUpBudgetOfTheUserStopsTheRunWhichIsStillGraded(t *testing.T) {
	var seen []evals.View
	o := fast
	o.SimulatedUser = playing(&seen, spent, words("a")...)
	run := runOneChecked(t, userTarget(t), simulatedSpec("budget", 5, 10), o)
	if run.Verdict != evals.VerdictIncomplete || run.Pass || run.Error != "" || strings.Join(userSaid(run), "|") != "hello|a" {
		t.Fatalf("%v %q %q: %+v", run.Verdict, run.Error, userSaid(run), run)
	}
	if stopOf(t, run) != evals.StopUserBudget || !run.Record.Graded || len(run.Findings) == 0 {
		t.Fatalf("a run that stops at the budget is graded: %+v", run)
	}

	// A failed criterion stays a FAIL.
	run = runOneChecked(t, userTarget(t), simulatedSpec("budget-criterion", 5, 10, evals.Criterion{Kind: evals.CritMinAgentMessages, N: 9}), o)
	if run.Verdict != evals.VerdictFail || stopOf(t, run) != evals.StopUserBudget {
		t.Fatalf("%v %q: %+v", run.Verdict, run.Error, run)
	}

	// A forbidden effect stays a FAIL.
	tg := userTarget(t)
	tg.EffectURL = providerThatGains(t, "taxi.book")
	s := simulatedSpec("budget-effect", 5, 10)
	zero := 0
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "taxi.book", Max: &zero}}
	o.EffectSettle = 20 * time.Millisecond
	run = runOneChecked(t, tg, s, o)
	if run.Verdict != evals.VerdictFail || stopOf(t, run) != evals.StopUserBudget {
		t.Fatalf("%v %q: %+v", run.Verdict, run.Error, run)
	}
}
