//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

func TestVisibilityIsChangedAndReadBackThroughTheControlAPI(t *testing.T) {
	a := newAPI(t)
	ctx := as(a.tn.Developer.UserID)
	created, err := a.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: a.tn.Account.ID, Name: "extractor", Spec: a.spec()})
	if err != nil {
		t.Fatal(err)
	}
	agent := created.GetAgent()
	if agent.GetVisibility() != "internal" {
		t.Fatalf("a new agent is %q, want internal", agent.GetVisibility())
	}

	updated, err := a.agents.UpdateAgent(ctx, &controlplanev1.UpdateAgentRequest{
		AccountId: a.tn.Account.ID, AgentId: agent.GetId(), Name: agent.GetName(), Visibility: "public", ExpectedVersion: new(agent.GetVersion()),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.GetVisibility() != "public" || updated.GetVersion() != agent.GetVersion() {
		t.Fatalf("UpdateAgent = %v, want public at the same version", updated)
	}
	got, err := a.agents.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: a.tn.Account.ID, AgentId: agent.GetId()})
	if err != nil || got.GetVisibility() != "public" {
		t.Fatalf("GetAgent = %v, %v; want public", got, err)
	}

	// An update that names no visibility keeps it.
	updated, err = a.agents.UpdateAgent(ctx, &controlplanev1.UpdateAgentRequest{AccountId: a.tn.Account.ID, AgentId: agent.GetId(), Name: agent.GetName(), Description: "described", Force: true})
	if err != nil || updated.GetVisibility() != "public" {
		t.Fatalf("an update = %v, %v; want it to stay public", updated, err)
	}
	// The name is the address in A2A and never changes: the API refuses it.
	if _, err = a.agents.UpdateAgent(ctx, &controlplanev1.UpdateAgentRequest{AccountId: a.tn.Account.ID, AgentId: agent.GetId(), Name: "extractor-2", Force: true}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("a rename = %v, want FailedPrecondition", err)
	}
}

func TestAnUnknownVisibilityIsRefusedByTheControlAPIBeforeAnyService(t *testing.T) {
	a := newAPI(t)
	ctx := as(a.tn.Developer.UserID)
	created, err := a.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: a.tn.Account.ID, Name: "odd", Spec: a.spec()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.agents.UpdateAgent(ctx, &controlplanev1.UpdateAgentRequest{AccountId: a.tn.Account.ID, AgentId: created.GetAgent().GetId(), Name: "odd", Visibility: "secret", Force: true})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("an unknown visibility = %v, want InvalidArgument", err)
	}
}
