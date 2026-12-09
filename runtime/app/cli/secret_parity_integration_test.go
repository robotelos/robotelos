//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/internal/mcpapi"
)

// lockedBuffer collects the logs of the server and of the MCP endpoint, which write from their own goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p) //nolint:wrapcheck // a bytes.Buffer
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// secretToolsAs opens an MCP session as user to an MCP endpoint whose secret tools call the real Secrets API.
func secretToolsAs(t *testing.T, conn *grpc.ClientConn, user string, logger *slog.Logger) *mcp.ClientSession {
	t.Helper()
	mux := http.NewServeMux()
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	handler, err := mcpapi.NewHandler(mcpapi.Config{
		Client: controlplanev1.NewAccountsClient(conn), Secrets: controlplanev1.NewSecretsClient(conn), Verifier: userVerifier{},
		PublicURL: web.URL, AuthorizationServer: web.URL, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle("/", handler)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "secret-parity", Version: "1"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: web.URL + "/mcp", HTTPClient: &http.Client{Transport: asUser(user)}, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// stateOf finds the state of a version in a get_secret result or the JSON of `get secret -o json`.
func stateOf(t *testing.T, raw []byte, versionID string) string {
	t.Helper()
	var secret struct {
		Versions []struct {
			VersionID string `json:"versionId"`
			State     string `json:"state"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(raw, &secret); err != nil {
		t.Fatalf("decode a secret: %v\n%s", err, raw)
	}
	for _, v := range secret.Versions {
		if v.VersionID == versionID {
			return v.State
		}
	}
	t.Fatalf("version %s is not in %s", versionID, raw)
	return ""
}

// Issue 332: the MCP tools revoke a granted version and read its state, and show the same state the CLI shows. A member
// without the manage permission is refused and writes nothing. No value of the secret is in a tool result, a log or an
// audit record.
func TestARevokeThroughMCPShowsTheSameStateAsTheCLIAndWritesNothingForAMemberWhoMayNotManage(t *testing.T) {
	logs := &lockedBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h := newCLIHarnessLogging(t, logger)
	tn := h.s.NewTenant()
	acct, owner, reporter := tn.Account.ID, tn.Owner.UserID, tn.Reporter.UserID
	ctx := h.s.Env.Ctx()
	model, err := h.s.Models.Create(ctx, tn.Owner, models.Spec{Name: "gpt", Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key"})
	if err != nil {
		t.Fatal(err)
	}
	// A known value behind the model's reference: it must turn up nowhere below.
	const marker = "sk-issue-332-marker-value-not-for-anyone"
	if err := h.s.Secrets.Put(ctx, acct, model.SecretRef, []byte(marker)); err != nil {
		t.Fatal(err)
	}
	fleet := h.s.Env.NewFleet("nonprod", tn.Account)
	conn, err := grpc.NewClient(h.addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	// A granted version V of the model's secret, through the API as the owner.
	grant, err := controlplanev1.NewSecretsClient(conn).IssueSecretIntakeGrant(ctx, &controlplanev1.IssueSecretIntakeGrantRequest{
		AccountId: acct, FleetId: fleet.ID, Environment: "dev", SecretRef: model.SecretRef,
	}, grpc.PerRPCCredentials(bearerCreds{owner}))
	if err != nil {
		t.Fatalf("issue a grant: %v", err)
	}
	id, version := strings.TrimPrefix(model.SecretRef, models.SecretRefPrefix), grant.GetVersionId()

	var results []string
	call := func(session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw, _ := json.Marshal(result)
		results = append(results, string(raw))
		return result
	}
	getTool, revokeTool := mcpapi.SecretsToolForMethod["Secrets/GetSecret"], mcpapi.SecretsToolForMethod["Secrets/RevokeSecretVersion"]
	asOwner, asReporter := secretToolsAs(t, conn, owner, logger), secretToolsAs(t, conn, reporter, logger)

	before := call(asOwner, getTool, map[string]any{"account_id": acct, "id": id})
	if before.IsError {
		t.Fatalf("get_secret before the revoke: %+v", before.Content)
	}
	if raw, _ := json.Marshal(before.StructuredContent); stateOf(t, raw, version) != "SECRET_VERSION_STATE_GRANTED" {
		t.Fatalf("before the revoke V is %s, want GRANTED", raw)
	}

	// Acceptance 3: a reporter may not manage models. The tool is refused and nothing is written.
	count := func() (int64, int64, int64) {
		return h.s.Env.Count(`SELECT count(*) FROM secret_revocations WHERE account_id = $1`, acct),
			h.s.Env.Count(`SELECT count(*) FROM outbox_events WHERE account_id = $1`, acct),
			h.s.Env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1`, acct)
	}
	revocations0, outbox0, audit0 := count()
	refused := call(asReporter, revokeTool, map[string]any{"account_id": acct, "id": id, "version_id": version})
	if !refused.IsError || !strings.Contains(refused.Content[0].(*mcp.TextContent).Text, "PermissionDenied") {
		t.Fatalf("revoke_secret as a reporter = %+v, want a PermissionDenied tool error", refused.Content)
	}
	if revocations, outbox, audit := count(); revocations != revocations0 || outbox != outbox0 || audit != audit0 {
		t.Fatalf("a refused revoke wrote rows: revocations %d->%d, outbox %d->%d, audit %d->%d", revocations0, revocations, outbox0, outbox, audit0, audit)
	}

	// Acceptance 1: the owner revokes V through MCP; the tool and the CLI then show the same state, PENDING or REVOKED.
	revoked := call(asOwner, revokeTool, map[string]any{"account_id": acct, "id": id, "version_id": version})
	if revoked.IsError {
		t.Fatalf("revoke_secret as the owner: %+v", revoked.Content)
	}
	if revocations, outbox, audit := count(); revocations != revocations0+1 || outbox != outbox0+1 || audit != audit0+1 {
		t.Fatalf("the revoke wrote revocations %d->%d, outbox %d->%d, audit %d->%d; want one of each", revocations0, revocations, outbox0, outbox, audit0, audit)
	}
	after := call(asOwner, getTool, map[string]any{"account_id": acct, "id": id})
	if after.IsError {
		t.Fatalf("get_secret after the revoke: %+v", after.Content)
	}
	mcpRaw, _ := json.Marshal(after.StructuredContent)
	mcpState := stateOf(t, mcpRaw, version)
	if mcpState != "SECRET_VERSION_STATE_PENDING" && mcpState != "SECRET_VERSION_STATE_REVOKED" {
		t.Fatalf("after the revoke get_secret shows V as %s, want PENDING or REVOKED", mcpState)
	}
	cliJSON, err := h.run(owner, "get secret "+id+" --account "+acct+" -o json")
	if err != nil {
		t.Fatalf("get secret -o json: %v\n%s", err, cliJSON)
	}
	if cliState := stateOf(t, []byte(cliJSON), version); cliState != mcpState {
		t.Fatalf("the CLI shows V as %s, get_secret as %s", cliState, mcpState)
	}
	cliText, err := h.run(owner, "get secret "+id+" --account "+acct)
	if err != nil {
		t.Fatalf("get secret: %v\n%s", err, cliText)
	}
	short := strings.TrimPrefix(mcpState, "SECRET_VERSION_STATE_")
	if !strings.Contains(cliText, version) || !strings.Contains(cliText, short) {
		t.Fatalf("the CLI text does not show V as %s:\n%s", short, cliText)
	}

	// Acceptance 4: the value is in no tool result, no CLI output, no log and no audit or outbox record. Nor is the grant.
	for _, leak := range []string{marker, grant.GetToken()} {
		for _, r := range append(results, cliJSON, cliText) {
			if strings.Contains(r, leak) {
				t.Errorf("an output holds a secret value or grant: %s", r)
			}
		}
		if strings.Contains(logs.String(), leak) {
			t.Error("the logs hold a secret value or grant")
		}
		if n := h.s.Env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND audit_events::text LIKE '%' || $2 || '%'`, acct, leak); n != 0 {
			t.Errorf("%d audit records hold a secret value or grant", n)
		}
		if n := h.s.Env.Count(`SELECT count(*) FROM outbox_events WHERE account_id = $1 AND outbox_events::text LIKE '%' || $2 || '%'`, acct, leak); n != 0 {
			t.Errorf("%d outbox records hold a secret value or grant", n)
		}
	}
	if !strings.Contains(logs.String(), "level=") {
		t.Log("no log line was written; the log check is vacuous for this run")
	}
}
