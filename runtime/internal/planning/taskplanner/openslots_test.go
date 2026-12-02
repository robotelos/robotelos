// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"testing"
)

// docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, section 3: a plan with open slots is kept, so that it can be adopted
// and the answer can fill the slots. Each ask says which step it belongs to.

func TestAPlanWithAnOpenSlotKeepsItsProposalAndEachAskNamesItsStep(t *testing.T) {
	cat := bookCatalog(t)
	d := NextPlanning([]json.RawMessage{planWith(`{"party_size":1,"time":"19:00"}`, partyIsADft)}, cat)
	if d.Kind != DecideClarify || !d.FromSlots {
		t.Fatalf("a default is still asked for: %+v", d)
	}
	if len(d.Proposal.Steps) != 1 || d.Proposal.Steps[0].Key != "b" {
		t.Fatalf("the proposal of the plan is kept for adoption: %+v", d.Proposal)
	}
	if len(d.Asks) != 1 || d.Asks[0].Step != "b" || d.Asks[0].Field != "party_size" {
		t.Fatalf("the ask names its step: %+v", d.Asks)
	}
}

func TestAClarificationTheModelWroteHasNoPlanToKeep(t *testing.T) {
	cat := bookCatalog(t)
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"x.book","field":"time"}],"questions":["When?"]}`)
	d := NextPlanning([]json.RawMessage{raw}, cat)
	if d.Kind != DecideClarify || d.FromSlots {
		t.Fatalf("not from slots: %+v", d)
	}
	if len(d.Proposal.Steps) != 0 {
		t.Fatalf("a question without a plan keeps no steps: %+v", d.Proposal)
	}
	if len(d.Asks) != 1 || d.Asks[0].Step != "" {
		t.Fatalf("the model's own question names no step: %+v", d.Asks)
	}
}

func TestTheStepOfEachAskIsKeptWhenSeveralStepsNeedInput(t *testing.T) {
	cat := bookCatalog(t)
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book two"},"steps":[` +
		`{"key":"first","capability":"x.book","input":{"party_size":1,"time":"19:00"},"provenance":` + partyIsADft + `},` +
		`{"key":"second","capability":"x.book","input":{"party_size":2,"time":"20:00"},"provenance":` + timeIsAGuss + `}]}`)
	d := NextPlanning([]json.RawMessage{raw}, cat)
	if d.Kind != DecideClarify || len(d.Asks) != 2 {
		t.Fatalf("two asks: %+v", d)
	}
	if d.Asks[0].Step != "first" || d.Asks[1].Step != "second" {
		t.Fatalf("each ask names its own step, so that two steps of one capability are told apart: %+v", d.Asks)
	}
}
