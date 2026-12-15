// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestLiveMCPServer drives a real deployment: the mcp command, the webapi
// native listener, PostgreSQL and Keycloak. Opt in with the MCP endpoint URL
// and an access token from the robotelos-cli device flow:
//
//	ROBOTELOS_TEST_MCP_URL=http://127.0.0.1:8791/mcp ROBOTELOS_TEST_MCP_TOKEN=... go test -run TestLiveMCPServer ./runtime/internal/mcpapi
//
// ROBOTELOS_TEST_MCP_FLEET_ACCOUNT and ROBOTELOS_TEST_MCP_FLEET_ID (optional) name an account of the user with a granted nonprod
// fleet, for the issued conversation token.
//
// It creates a team account and an invitation in that deployment.
func TestLiveMCPServer(t *testing.T) {
	endpoint, token := os.Getenv("ROBOTELOS_TEST_MCP_URL"), os.Getenv("ROBOTELOS_TEST_MCP_TOKEN")
	if endpoint == "" || token == "" {
		t.Skip("set ROBOTELOS_TEST_MCP_URL and ROBOTELOS_TEST_MCP_TOKEN to run against a real deployment")
	}
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "live-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: endpoint, HTTPClient: &http.Client{Transport: bearerTransport{token}}, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = session.Close() }()

	call := func(name string, arguments map[string]any) map[string]any {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if result.IsError {
			t.Fatalf("%s failed: %s", name, result.Content[0].(*mcp.TextContent).Text)
		}
		raw, _ := json.Marshal(result.StructuredContent)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return out
	}
	callFails := func(name string, arguments map[string]any, wantCode string) {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
		if err != nil || !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, wantCode) {
			t.Fatalf("%s: result = %+v, err = %v; want a %s tool error", name, result, err, wantCode)
		}
	}

	me := call("get_current_user", nil)
	if me["email"] == "" || me["userId"] == "" {
		t.Fatalf("get_current_user = %v", me)
	}
	created := call("create_account", map[string]any{"name": "MCP live test"})
	accountID, _ := created["id"].(string)
	if accountID == "" || created["accountRole"] != "owner" {
		t.Fatalf("create_account = %v", created)
	}
	if listed, _ := json.Marshal(call("list_accounts", nil)); !strings.Contains(string(listed), accountID) {
		t.Fatalf("list_accounts does not include the new account: %s", listed)
	}
	if members, _ := json.Marshal(call("get_account_members", map[string]any{"account_id": accountID})); !strings.Contains(string(members), me["email"].(string)) {
		t.Fatalf("get_account_members = %s", members)
	}
	call("set_active_account", map[string]any{"account_id": accountID})
	if after := call("get_current_user", nil); after["activeAccountId"] != accountID {
		t.Fatalf("active account = %v, want %s", after["activeAccountId"], accountID)
	}
	invitation := call("create_account_invitation", map[string]any{"account_id": accountID, "email": "sam@example.test", "account_role": "developer"})
	invitationID, _ := invitation["invitation"].(map[string]any)["id"].(string)
	if invitationID == "" {
		t.Fatalf("create_account_invitation = %v", invitation)
	}
	call("revoke_account_invitation", map[string]any{"account_id": accountID, "invitation_id": invitationID})
	// A conversation token names an environment and a fleet. The new account is a member's but has no fleet granted, so the
	// refusal is about the fleet, not the membership. With an account that has a granted fleet (ROBOTELOS_TEST_MCP_FLEET_ACCOUNT
	// and ROBOTELOS_TEST_MCP_FLEET_ID), the token is issued.
	callFails("issue_conversation_token", map[string]any{"account_id": accountID, "environment": "dev"}, "no active fleet")
	if fleetAccount, fleetID := os.Getenv("ROBOTELOS_TEST_MCP_FLEET_ACCOUNT"), os.Getenv("ROBOTELOS_TEST_MCP_FLEET_ID"); fleetAccount != "" && fleetID != "" {
		if issued := call("issue_conversation_token", map[string]any{"account_id": fleetAccount, "environment": "dev", "fleet_id": fleetID}); issued["accessToken"] == "" || issued["accountId"] != fleetAccount {
			t.Fatal("issue_conversation_token returned no usable token")
		}
	}

	// Authorization is enforced by the Control API, not by the adapter.
	callFails("get_account_members", map[string]any{"account_id": "00000000-0000-4000-8000-000000000000"}, "NotFound")
	// Not a member: refused as a missing account before any fleet is looked up.
	callFails("issue_conversation_token", map[string]any{"account_id": "00000000-0000-4000-8000-000000000000", "environment": "dev"}, "account not found")
}
