// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestAppliedEvidenceWinsOverAccompanyingTransportError(t *testing.T) {
	result, state, reason := interpretOutcome(ProviderOutcome{
		Status: OutcomeApplied, Result: json.RawMessage(`{"reservation_id":"res-1"}`), EvidenceReference: "res-1",
	}, errors.New("connection closed after response"))
	if state != "SUCCEEDED" || reason != "" || string(result) != `{"reservation_id":"res-1"}` {
		t.Fatalf("interpretOutcome = (%s, %s, %s), want confirmed result despite transport error", state, reason, result)
	}
}

func TestUnusableAppliedEvidenceBecomesUnknownWithoutResult(t *testing.T) {
	result, state, reason := interpretOutcome(ProviderOutcome{
		Status: OutcomeApplied, Result: json.RawMessage(`{"reservation_id":"res-1"}`),
	}, nil)
	if state != "UNKNOWN" || reason == "" || len(result) != 0 {
		t.Fatalf("interpretOutcome = (%s, %s, %s), want UNKNOWN with no trusted result", state, reason, result)
	}
}

func TestExplicitNonApplicationIsFailureWithoutFacts(t *testing.T) {
	result, state, reason := interpretOutcome(ProviderOutcome{
		Status: OutcomeNotApplied, Reason: "venue has no table available",
	}, nil)
	if state != "FAILED" || reason != "venue has no table available" || len(result) != 0 {
		t.Fatalf("interpretOutcome = (%s, %s, %s), want a known refusal and no result", state, reason, result)
	}
}

func TestMalformedOrAmbiguousOutcomeNeverClaimsSuccess(t *testing.T) {
	for _, outcome := range []ProviderOutcome{
		{Status: OutcomeApplied, Result: json.RawMessage(`not-json`), EvidenceReference: "receipt-1"},
		{Status: OutcomeUnknown, Result: json.RawMessage(`{"reservation_id":"res-1"}`), EvidenceReference: ""},
		{Status: OutcomeStatus("invented"), Result: json.RawMessage(`{"reservation_id":"res-1"}`), EvidenceReference: "receipt-1"},
	} {
		result, state, reason := interpretOutcome(outcome, nil)
		if state != "UNKNOWN" || reason == "" || len(result) != 0 {
			t.Errorf("interpretOutcome(%+v) = (%s, %s, %s), want UNKNOWN with no result", outcome, state, reason, result)
		}
	}
}

// The run acts for the principal that sent the message that started it. A provider that must act for that person (the
// agent authoring capability delegates to them at the Control API, ADR-MA-009) reads it from the call.
func TestTheCallCarriesThePrincipalTheRunActsFor(t *testing.T) {
	st := &runState{ID: "run-1", Account: "acct-1", Request: Request{Origin: Origin{Principal: "par_8a1f"}}}
	call := callFor(st, op{Key: "create", Capability: "agent.create_draft", IdemKey: "run-1/create"}, 2)
	if call.Principal != "par_8a1f" || call.RunID != "run-1" || call.AccountID != "acct-1" || call.Attempt != 2 {
		t.Fatalf("call = %+v, want the subject of the run's origin", call)
	}
	if none := callFor(&runState{}, op{}, 1); none.Principal != "" {
		t.Fatalf("a run without a principal carries subject %q", none.Principal)
	}
}
