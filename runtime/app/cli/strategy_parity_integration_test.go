//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/mcpserver/mcpapi"
)

// A create retried through the MCP tool with the same command id creates one agent, stored with the strategy it named.
func TestTheSameCommandIdThroughTheToolCreatesOneAgent(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	conn, err := grpc.NewClient(h.addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	mux := http.NewServeMux()
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	agentsClient := controlplanev1.NewAgentsClient(conn)
	handler, err := mcpapi.NewHandler(mcpapi.Config{
		Client: controlplanev1.NewAccountsClient(conn), Agents: agentsClient, Verifier: integrationIDP.authenticator,
		PublicURL: web.URL, AuthorizationServer: web.URL, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle("/", handler)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "parity", Version: "1"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: web.URL + "/mcp", HTTPClient: &http.Client{Transport: asUser(dev)}, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	create := func() string {
		t.Helper()
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: mcpapi.AuthoringToolForMethod["Agents/CreateAgent"], Arguments: map[string]any{
			"account_id": acct, "name": "retried", "model_version_id": tn.Deps.ModelVersionID, "strategy": "react",
			"command_id": "6f1a0d3e-2f4b-4f0a-9c53-1d2b7a8e4c11",
		}})
		if err != nil {
			t.Fatalf("create_agent: %v", err)
		}
		if result.IsError {
			t.Fatalf("create_agent: %+v", result.Content[0])
		}
		output, _ := result.StructuredContent.(map[string]any)
		agent, _ := output["agent"].(map[string]any)
		id, _ := agent["id"].(string)
		if id == "" {
			t.Fatalf("create_agent answered no agent: %+v", result.StructuredContent)
		}
		return id
	}
	first, second := create(), create()
	if first != second {
		t.Fatalf("the retry answered agent %s, the first call %s", second, first)
	}

	asDeveloper := grpc.PerRPCCredentials(bearerCreds{dev})
	list, err := agentsClient.ListAgents(t.Context(), &controlplanev1.ListAgentsRequest{AccountId: acct, Query: "retried"}, asDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.GetAgents()) != 1 || list.GetAgents()[0].GetId() != first {
		t.Fatalf("agents named retried = %v, want the one created", list.GetAgents())
	}
	draft, err := agentsClient.GetAgentDraft(t.Context(), &controlplanev1.GetAgentDraftRequest{AccountId: acct, AgentId: first}, asDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	if got := draft.GetSpec().GetStrategy(); got != controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT {
		t.Fatalf("stored strategy = %v, want react", got)
	}
}
