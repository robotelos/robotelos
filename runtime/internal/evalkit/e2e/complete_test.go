// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// cancelOnCleanup cancels the command while the fixtures are taken away.
type cancelOnCleanup struct{ cancel context.CancelFunc }

func (s cancelOnCleanup) Seed(context.Context, []evals.Fixture) (func(context.Context) error, error) {
	return func(context.Context) error { s.cancel(); return nil }, nil
}

func TestARunThatEndedWithItsOwnErrorBeforeACancelIsComplete(t *testing.T) {
	tg := target(t)
	failed := spec("failed", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	failed.Fixtures = []evals.Fixture{{Kind: "k", Key: "x"}}
	unrunnable := spec("unrunnable", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	unrunnable.PersonaRef = "someone"
	for name, c := range map[string]struct {
		s    evals.Spec
		want evals.Verdict
	}{"fail": {failed, evals.VerdictTechnicalError}, "unrunnable": {unrunnable, evals.VerdictUnrunnable}} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			o := fast
			o.Seeder = cancelOnCleanup{cancel}
			o.OnConversation = func(string) error { return errors.New("disk full") }
			rep := e2e.Run(ctx, tg, []evals.Spec{c.s}, o)
			run := rep.Specs[0].Runs[0]
			if run.Verdict != c.want || !run.Complete || rep.Cancelled {
				t.Fatalf("complete %v, cancelled %v: %+v", run.Complete, rep.Cancelled, run)
			}
		})
	}
}
