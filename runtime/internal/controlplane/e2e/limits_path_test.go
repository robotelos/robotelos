//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage/worker"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
	"github.com/robotelos/robotelos/runtime/dataplane/usagegate"
	"github.com/robotelos/robotelos/usagestore"
)

// limitsControlOf is the control plane as the fleet agent's limits loop calls it.
type limitsControlOf struct {
	s     *stack.Stack
	fleet string
}

func (c limitsControlOf) GetUsageLimits(ctx context.Context) (fleet.UsageLimits, error) {
	return c.s.Coordinator.GetUsageLimits(ctx, c.fleet)
}

// limitsSinkOf is the agent's adapter of the data database writer.
type limitsSinkOf struct{ w *usagestore.LimitsWriter }

func (k limitsSinkOf) ReplaceUsageLimits(ctx context.Context, l fleet.UsageLimits) error {
	state := usagestore.LimitState{ComputedAt: l.ComputedAt}
	for _, x := range l.Limits {
		state.Limits = append(state.Limits, usagestore.Limit{AccountID: x.AccountID, Reason: x.Reason, BlockedMembers: x.BlockedMembers})
	}
	return k.w.Replace(ctx, state)
}

// The whole path of the hard stop: the control plane's decision, the usage role's published state, the fleet agent's copy into the
// data database, the data plane's table, and the refusal of a model call. Lifting the suspension travels the same way.
func TestASuspensionTravelsFromTheControlPlaneToTheGateOfTheDataPlane(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	other := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account) // the fleet serves one of the two accounts
	ctx := s.Env.Ctx()
	admin := s.Env.NewAccount().Owner.ID
	s.SetPlatformAdmin(admin)

	w, err := worker.New(s.Env.Control, s.Meter, nil, worker.WithLimits(s.Usage.Limits))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Once(ctx); err != nil { // provisions the customers; publishes an empty state
		t.Fatal(err)
	}

	writerPool, err := pgxpool.New(ctx, pgtest.WithParams(t, s.Env.Schema.Admin, "options", "-c role=robotelos_usage_reader"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(writerPool.Close)
	lw, err := usagestore.NewLimitsWriter(writerPool)
	if err != nil {
		t.Fatal(err)
	}
	agent := &fleet.LimitsLoop{Control: limitsControlOf{s, fl.ID}, Sink: limitsSinkOf{lw}}

	appPool, err := pgxpool.New(ctx, pgtest.WithParams(t, s.Env.Schema.Admin, "options", "-c role=robotelos_app"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(appPool.Close)
	lr, err := usagestore.NewLimitsReader(appPool)
	if err != nil {
		t.Fatal(err)
	}
	table := usagegate.New(0)
	loader := &usagegate.Loader{Source: usagegate.FromStore(lr), Table: table}
	admit := func(account string) error {
		return table.Admit(ctx, &usage.Origin{AccountID: account, MemberID: "someone"})
	}
	move := func() { // one beat of the whole feed: publish, copy, load
		t.Helper()
		if err := w.PublishLimits(ctx); err != nil {
			t.Fatal(err)
		}
		if err := agent.Once(ctx); err != nil {
			t.Fatal(err)
		}
		if err := loader.Once(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// Before anything reached the data database the gate cannot decide, and lets the call through (the caller counts it).
	if err := admit(tn.Account.ID); !errors.Is(err, usagegate.ErrNoState) {
		t.Fatalf("before any state: %v", err)
	}
	move()
	if err := admit(tn.Account.ID); err != nil {
		t.Fatalf("a state without limits refused a call: %v", err)
	}

	// An administrator suspends both accounts. The fleet serves only one of them, so only that one reaches its data plane.
	for _, id := range []string{tn.Account.ID, other.Account.ID} {
		if _, err := s.Usage.SetAllowance(ctx, admin, id, 1000, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Usage.Suspend(ctx, admin, id, true, "abuse"); err != nil {
			t.Fatal(err)
		}
	}
	move()
	var le *usage.LimitError
	if err := admit(tn.Account.ID); !errors.As(err, &le) || le.Reason != usage.ReasonSuspended || !errors.Is(err, usage.ErrLimitReached) {
		t.Fatalf("a suspended account was admitted or refused wrongly: %v", err)
	}
	if err := admit(other.Account.ID); err != nil {
		t.Fatalf("an account this fleet does not serve was refused: %v", err)
	}

	// Lifting the suspension lifts the refusal on the next beat.
	if _, err := s.Usage.Suspend(ctx, admin, tn.Account.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	move()
	if err := admit(tn.Account.ID); err != nil {
		t.Fatalf("a lifted suspension still refuses: %v", err)
	}
}
