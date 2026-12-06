// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

type seeder struct {
	seeded   [][]evals.Fixture
	cleaned  int
	seedErr  error
	cleanErr error
}

func (s *seeder) Seed(_ context.Context, f []evals.Fixture) (func(context.Context) error, error) {
	if s.seedErr != nil {
		return nil, s.seedErr
	}
	s.seeded = append(s.seeded, f)
	return func(context.Context) error { s.cleaned++; return s.cleanErr }, nil
}

func withFixture(s evals.Spec) evals.Spec {
	s.Fixtures = []evals.Fixture{{Kind: "booking", Key: "b1", Data: json.RawMessage(`{"table":"4 at 19:00"}`)}}
	return s
}

// A scenario that needs something to exist first (a booking to change) names it in the spec; the runner seeds it before the conversation
// and takes it away after, whatever the run did.
func TestFixturesAreSeededBeforeTheRunAndCleanedAfterIt(t *testing.T) {
	tg := target(t)
	sd := &seeder{}
	o := fast
	o.Seeder = sd
	pass := withFixture(spec("seeded", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}))
	fail := withFixture(spec("seeded-fails", "hello", evals.Criterion{Kind: evals.CritAgentNeverSaid, Value: "You said"}))
	r := runChecked(t, tg, []evals.Spec{pass, fail}, o)
	if len(sd.seeded) != 2 || sd.cleaned != 2 {
		t.Fatalf("seeded %d, cleaned %d: want 2 and 2, a failing run is cleaned too", len(sd.seeded), sd.cleaned)
	}
	if sd.seeded[0][0].Key != "b1" {
		t.Errorf("the seeder was given %+v", sd.seeded[0])
	}
	if r.Specs[0].Runs[0].Verdict != evals.VerdictPass || r.Specs[1].Runs[0].Verdict != evals.VerdictFail {
		t.Errorf("verdicts %v, %v", r.Specs[0].Runs[0].Verdict, r.Specs[1].Runs[0].Verdict)
	}
}

// A spec that needs fixtures cannot be run without a way to seed them: that is UNRUNNABLE (changed on purpose from TECHNICAL_ERROR, the
// preflight decides it before any contact). A seed that fails is no pass: the run is a technical error and nothing was said to the system.
func TestAScenarioWithoutASeederOrWithAFailingSeedIsNotRun(t *testing.T) {
	tg := target(t)
	s := withFixture(spec("seeded", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}))
	if r := runChecked(t, tg, []evals.Spec{s}, fast).Specs[0].Runs[0]; r.Verdict != evals.VerdictUnrunnable || r.Error == "" {
		t.Errorf("no seeder: %+v", r)
	}
	o := fast
	o.Seeder = &seeder{seedErr: errors.New("the database is gone")}
	if r := runChecked(t, tg, []evals.Spec{s}, o).Specs[0].Runs[0]; r.Verdict != evals.VerdictTechnicalError || len(r.Transcript) != 0 {
		t.Errorf("a failing seed: %+v", r)
	}
}

// A fixture that stays behind poisons the next run, so a run whose cleanup failed is not green, whatever it found.
func TestAFailedCleanupIsNotGreen(t *testing.T) {
	tg := target(t)
	o := fast
	o.Seeder = &seeder{cleanErr: errors.New("could not delete")}
	s := withFixture(spec("seeded", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}))
	r := runChecked(t, tg, []evals.Spec{s}, o).Specs[0].Runs[0]
	if r.Verdict != evals.VerdictTechnicalError || r.Pass {
		t.Errorf("a run that leaves its fixture behind is %v (pass %v)", r.Verdict, r.Pass)
	}
}

// A fixture needs a kind and a key; the key is how the spec and the seeder name it.
func TestAFixtureNeedsAKindAndAKey(t *testing.T) {
	s := spec("x", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.UseCase = "booking"
	s.Fixtures = []evals.Fixture{{Kind: "booking"}}
	if err := s.Validate(); err == nil {
		t.Error("a fixture without a key was accepted")
	}
	s.Fixtures = []evals.Fixture{{Kind: "booking", Key: "b1"}, {Kind: "booking", Key: "b1"}}
	if err := s.Validate(); err == nil {
		t.Error("two fixtures with one key were accepted")
	}
	s.Fixtures = []evals.Fixture{{Kind: "booking", Key: "b1"}}
	if err := s.Validate(); err != nil {
		t.Errorf("a good fixture: %v", err)
	}
}
