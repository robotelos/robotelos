//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

type evidenceRestaurant struct {
	*Restaurant
	responseError bool
	missingProof  bool
}

func (p *evidenceRestaurant) InvokeOutcome(ctx context.Context, call engine.Call) (engine.ProviderOutcome, error) {
	result, err := p.Restaurant.Invoke(ctx, call)
	if err != nil {
		return engine.ProviderOutcome{Status: engine.OutcomeUnknown, Reason: err.Error()}, err
	}
	outcome := appliedRestaurantOutcome(result)
	if p.missingProof {
		outcome.EvidenceReference = ""
	}
	if p.responseError {
		return outcome, errors.New("connection closed after provider committed the reservation")
	}
	return outcome, nil
}

func (p *evidenceRestaurant) LookupOutcome(ctx context.Context, call engine.Call) (engine.ProviderOutcome, bool, error) {
	result, found, err := p.Restaurant.Lookup(ctx, call)
	if err != nil || !found {
		return engine.ProviderOutcome{}, found, err
	}
	outcome := appliedRestaurantOutcome(result)
	if p.missingProof {
		outcome.EvidenceReference = ""
	}
	return outcome, true, nil
}

func (p *evidenceRestaurant) Invoke(ctx context.Context, call engine.Call) (json.RawMessage, error) {
	outcome, err := p.InvokeOutcome(ctx, call)
	return outcome.Result, err
}

func (p *evidenceRestaurant) Lookup(ctx context.Context, call engine.Call) (json.RawMessage, bool, error) {
	outcome, found, err := p.LookupOutcome(ctx, call)
	return outcome.Result, found, err
}

func appliedRestaurantOutcome(result json.RawMessage) engine.ProviderOutcome {
	var receipt struct {
		ID string `json:"reservation_id"`
	}
	_ = json.Unmarshal(result, &receipt)
	return engine.ProviderOutcome{Status: engine.OutcomeApplied, Result: result, EvidenceReference: receipt.ID}
}

type typedPickyRestaurant struct{ *pickyRestaurant }

func (p *typedPickyRestaurant) InvokeOutcome(ctx context.Context, call engine.Call) (engine.ProviderOutcome, error) {
	result, err := p.pickyRestaurant.Invoke(ctx, call)
	if errors.Is(err, engine.ErrRefused) {
		return engine.ProviderOutcome{Status: engine.OutcomeNotApplied, Reason: "no table for that party size"}, nil
	}
	if err != nil {
		return engine.ProviderOutcome{Status: engine.OutcomeUnknown, Reason: err.Error()}, err
	}
	return appliedRestaurantOutcome(result), nil
}

func (p *typedPickyRestaurant) LookupOutcome(ctx context.Context, call engine.Call) (engine.ProviderOutcome, bool, error) {
	result, found, err := p.pickyRestaurant.Lookup(ctx, call)
	if err != nil || !found {
		return engine.ProviderOutcome{}, found, err
	}
	return appliedRestaurantOutcome(result), true, nil
}

func (p *typedPickyRestaurant) Invoke(ctx context.Context, call engine.Call) (json.RawMessage, error) {
	outcome, err := p.InvokeOutcome(ctx, call)
	if outcome.Status == engine.OutcomeNotApplied {
		return nil, errors.Join(err, engine.ErrRefused)
	}
	return outcome.Result, err
}

func (p *typedPickyRestaurant) Lookup(ctx context.Context, call engine.Call) (json.RawMessage, bool, error) {
	outcome, found, err := p.LookupOutcome(ctx, call)
	return outcome.Result, found, err
}

func TestTypedNotAppliedOutcomeOpensOnlyTheDeclaredAlternative(t *testing.T) {
	w, provider, _ := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
		return &pickyRestaurant{Restaurant: r, refuse: map[int]bool{2: true}}
	})
	w.providers["restaurant.reserve"] = &typedPickyRestaurant{pickyRestaurant: provider}
	w.start(w.engine("engine-typed-refusal", engine.Hooks{}))
	w.ask(askTable, "On it")
	w.eventually("the alternative booking to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_two'`); got != "FAILED" {
		t.Errorf("the evidenced NOT_APPLIED branch is %s, want FAILED", got)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_three'`); got != "SUCCEEDED" {
		t.Errorf("the next declared alternative is %s, want SUCCEEDED", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("goal state = %s, want ACHIEVED on the successful alternative", got)
	}
	if n, _ := w.rest.Counts(); n != 1 || provider.askedFor(2) != 1 || provider.askedFor(3) != 1 {
		t.Errorf("effects=%d; calls for two=%d and three=%d, want one effect and one call per branch", n, provider.askedFor(2), provider.askedFor(3))
	}
}

func TestProviderAppliedProofSurvivesTransportErrorAndDrivesGoalAchievement(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	provider := &evidenceRestaurant{Restaurant: w.rest, responseError: true}
	w.providers = map[string]engine.Provider{"restaurant.reserve": provider, "taxi.book": w.taxi}
	w.start(w.engine("engine-outcome", engine.Hooks{}))
	w.requireReserved(w.ask("Book a table for two at 19:00", "Done:"))
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); got != "SUCCEEDED" {
		t.Errorf("the operation is %s, want SUCCEEDED from the applied receipt", got)
	}
}

func TestUnprovenAppliedOutcomeIsUnknownAndCannotCreateFacts(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	provider := &evidenceRestaurant{Restaurant: w.rest, missingProof: true}
	w.providers = map[string]engine.Provider{"restaurant.reserve": provider, "taxi.book": w.taxi}
	w.start(w.engine("engine-unproven", engine.Hooks{}))
	conversation, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := conversation.Send(w.ctx, "Book a table for two at 19:00"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to pause on unknown outcome", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); got != "UNKNOWN" {
		t.Errorf("the operation is %s, want UNKNOWN", got)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_facts WHERE key LIKE 'reservation.%'`); got != 0 {
		t.Errorf("unproven output created %d reservation facts", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got == "ACHIEVED" {
		t.Error("the goal must not be achieved without provider evidence")
	}
	if got, _ := w.rest.Counts(); got != 1 {
		t.Errorf("provider effect count = %d; the effect is real but its malformed proof must not be accepted", got)
	}
}
