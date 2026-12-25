//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The refusal of a react release reaches the caller of the API as INVALID_ARGUMENT with the reason in its message, and
// no release is written.
func TestARefusedReactReleaseTellsTheCallerWhy(t *testing.T) {
	a := newAPI(t)
	acct, dev := a.tn.Account.ID, a.tn.Developer.UserID
	react := controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT
	spec := a.spec() // on the default openai model
	spec.Strategy = &react
	created, err := a.agents.CreateAgent(as(dev), &controlplanev1.CreateAgentRequest{AccountId: acct, Name: "react-on-openai", Spec: spec})
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	_, err = a.agents.CreateAgentRelease(as(dev), &controlplanev1.CreateAgentReleaseRequest{
		AccountId: acct, AgentId: created.GetAgent().GetId(), ExpectedRevision: created.GetDraft().GetRevision(),
	})
	if code(err) != codes.InvalidArgument {
		t.Fatalf("CreateAgentRelease = %v, want INVALID_ARGUMENT", err)
	}
	if msg := status.Convert(err).Message(); !strings.Contains(msg, `model provider "openai" is not yet supported for the react strategy`) {
		t.Fatalf("message %q does not say why", msg)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM agent_releases WHERE agent_id = $1`, created.GetAgent().GetId()); n != 0 {
		t.Fatalf("%d releases written", n)
	}
}
