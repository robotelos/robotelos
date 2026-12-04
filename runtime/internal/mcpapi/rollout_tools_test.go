// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

// fakeRollouts records what the revoke tool sent to the rollout service.
type fakeRollouts struct {
	controlplanev1.UnimplementedAgentRolloutsServer
	mu      sync.Mutex
	user    string
	revoked []*controlplanev1.RevokeAgentRolloutRequest
}

func (f *fakeRollouts) RevokeAgentRollout(ctx context.Context, r *controlplanev1.RevokeAgentRolloutRequest) (*controlplanev1.AgentRollout, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	principal, _ := apiidentity.FromContext(ctx)
	f.user = principal.UserID
	f.revoked = append(f.revoked, r)
	version := int32(2)
	return &controlplanev1.AgentRollout{
		AgentId: r.GetAgentId(), Environment: r.GetEnvironment(), Generation: 4,
		Spec: &controlplanev1.AgentRolloutSpec{Version: &version, Revoked: true},
	}, nil
}

func callRevoke(t *testing.T, h *harness, token string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := h.connect(t, token).CallTool(context.Background(), &mcp.CallToolParams{Name: RolloutToolForMethod["AgentRollouts/RevokeAgentRollout"], Arguments: arguments})
	if err != nil {
		t.Fatalf("revoke_agent_rollout: %v", err)
	}
	return result
}

func TestRevokeAgentRolloutToolCallsItsRPCAsTheCaller(t *testing.T) {
	h := newHarness(t)
	result := callRevoke(t, h, h.token(nil), map[string]any{"account_id": "a1", "agent_id": "x1", "environment": "dev"})
	if result.IsError {
		t.Fatalf("the tool reported an error: %+v", result.Content)
	}
	h.rollouts.mu.Lock()
	defer h.rollouts.mu.Unlock()
	if len(h.rollouts.revoked) != 1 || h.rollouts.user != "user-1" {
		t.Fatalf("calls = %v as %q, want one call as user-1", h.rollouts.revoked, h.rollouts.user)
	}
	got := h.rollouts.revoked[0]
	if got.GetAccountId() != "a1" || got.GetAgentId() != "x1" || got.GetEnvironment() != "dev" || got.ExpectedGeneration != nil {
		t.Fatalf("request = %+v, want a1/x1/dev without an expected generation", got)
	}
	structured, _ := result.StructuredContent.(map[string]any)
	spec, _ := structured["spec"].(map[string]any)
	revoked, _ := spec["revoked"].(bool)
	if !revoked || fmt.Sprint(spec["version"]) != "2" {
		t.Fatalf("result = %+v, want the revoked rollout with its stable version", structured)
	}
}

func TestRevokeAgentRolloutToolPassesTheExpectedGeneration(t *testing.T) {
	h := newHarness(t)
	callRevoke(t, h, h.token(nil), map[string]any{"account_id": "a1", "agent_id": "x1", "environment": "dev", "expected_generation": 3})
	h.rollouts.mu.Lock()
	defer h.rollouts.mu.Unlock()
	if len(h.rollouts.revoked) != 1 || h.rollouts.revoked[0].ExpectedGeneration == nil || *h.rollouts.revoked[0].ExpectedGeneration != 3 {
		t.Fatalf("request = %+v, want expected generation 3", h.rollouts.revoked)
	}
}

// Stopping an environment ends serving, so a client that confirms destructive tools sees this one as destructive.
func TestRevokeAgentRolloutToolIsMarkedDestructive(t *testing.T) {
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range listed.Tools {
		if tool.Name != RolloutToolForMethod["AgentRollouts/RevokeAgentRollout"] {
			continue
		}
		if tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
			t.Fatal("revoke_agent_rollout is not marked destructive")
		}
		return
	}
	t.Fatal("revoke_agent_rollout is not listed")
}

// Stopping a rollout changes state: a client that may only read is refused before the service is reached.
func TestRevokeAgentRolloutToolIsRefusedForAReadOnlyClient(t *testing.T) {
	h := newHarness(t)
	result := callRevoke(t, h, h.token(map[string]string{"scope": `"openid mcp:read"`}), map[string]any{"account_id": "a1", "agent_id": "x1", "environment": "dev"})
	if !result.IsError {
		t.Fatalf("revoke with mcp:read = %+v, want a tool error", result)
	}
	h.rollouts.mu.Lock()
	defer h.rollouts.mu.Unlock()
	if len(h.rollouts.revoked) != 0 {
		t.Fatalf("a read-only client reached the service: %v", h.rollouts.revoked)
	}
}
