// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/bearerauth"
)

const (
	testSecretID      = "11111111-2222-3333-4444-555555555555"
	testSecretVersion = "99999999-8888-7777-6666-555555555555"
)

// fakeSecrets records what the secret tools sent to the Secrets service, as whom.
type fakeSecrets struct {
	controlplanev1.UnimplementedSecretsServer
	mu      sync.Mutex
	user    string
	gets    []*controlplanev1.GetSecretRequest
	revokes []*controlplanev1.RevokeSecretVersionRequest
	grants  int
	err     error
}

func (f *fakeSecrets) seen(ctx context.Context) error {
	principal, _ := bearerauth.CallerFromContext(ctx)
	f.user = principal.UserID
	return f.err
}

func (f *fakeSecrets) GetSecret(ctx context.Context, r *controlplanev1.GetSecretRequest) (*controlplanev1.Secret, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets = append(f.gets, r)
	if err := f.seen(ctx); err != nil {
		return nil, err
	}
	return &controlplanev1.Secret{Id: r.GetId(), Versions: []*controlplanev1.SecretVersion{
		{VersionId: testSecretVersion, Environment: "dev", State: controlplanev1.SecretVersionState_SECRET_VERSION_STATE_PENDING},
	}}, nil
}

func (f *fakeSecrets) RevokeSecretVersion(ctx context.Context, r *controlplanev1.RevokeSecretVersionRequest) (*controlplanev1.SecretVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revokes = append(f.revokes, r)
	if err := f.seen(ctx); err != nil {
		return nil, err
	}
	return &controlplanev1.SecretVersion{VersionId: r.GetVersionId(), Environment: "dev", State: controlplanev1.SecretVersionState_SECRET_VERSION_STATE_PENDING}, nil
}

func (f *fakeSecrets) IssueSecretIntakeGrant(context.Context, *controlplanev1.IssueSecretIntakeGrantRequest) (*controlplanev1.SecretIntakeGrant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.grants++
	return &controlplanev1.SecretIntakeGrant{Token: "grant-token-must-not-reach-a-tool"}, nil
}

func getSecretTool() string    { return SecretsToolForMethod["Secrets/GetSecret"] }
func revokeSecretTool() string { return SecretsToolForMethod["Secrets/RevokeSecretVersion"] }

func callSecretTool(t *testing.T, h *harness, token, name string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := h.connect(t, token).CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return result
}

func listedTool(t *testing.T, h *harness, name string) *mcp.Tool {
	t.Helper()
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range listed.Tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("the tool %q is not listed", name)
	return nil
}

// The two secret tools are named as the parity table of design-secrets.md section 5 names them.
func TestTheSecretToolsAreGetSecretAndRevokeSecret(t *testing.T) {
	if getSecretTool() != "get_secret" || revokeSecretTool() != "revoke_secret" {
		t.Fatalf("SecretsToolForMethod = %v, want get_secret and revoke_secret", SecretsToolForMethod)
	}
	h := newHarness(t)
	for _, name := range []string{"get_secret", "revoke_secret"} {
		if tool := listedTool(t, h, name); tool.Description == "" {
			t.Errorf("%s has no description", name)
		}
	}
}

// Reading the state is read-only, so a client with mcp:read may call it; revoking is destructive, so a client that
// confirms destructive tools asks the person first.
func TestGetSecretIsReadOnlyAndRevokeSecretIsDestructive(t *testing.T) {
	h := newHarness(t)
	get := listedTool(t, h, getSecretTool())
	if get.Annotations == nil || !get.Annotations.ReadOnlyHint {
		t.Errorf("get_secret is not marked read-only: %+v", get.Annotations)
	}
	revoke := listedTool(t, h, revokeSecretTool())
	if revoke.Annotations == nil || revoke.Annotations.ReadOnlyHint || revoke.Annotations.DestructiveHint == nil || !*revoke.Annotations.DestructiveHint {
		t.Errorf("revoke_secret is not marked destructive: %+v", revoke.Annotations)
	}
}

func TestGetSecretCallsItsRPCAsTheCallerAndShowsStatesOnly(t *testing.T) {
	h := newHarness(t)
	result := callSecretTool(t, h, h.token(nil), getSecretTool(), map[string]any{"account_id": "a1", "id": testSecretID})
	if result.IsError {
		t.Fatalf("the tool reported an error: %+v", result.Content)
	}
	h.secrets.mu.Lock()
	defer h.secrets.mu.Unlock()
	if len(h.secrets.gets) != 1 || h.secrets.user != "user-1" || h.secrets.gets[0].GetAccountId() != "a1" || h.secrets.gets[0].GetId() != testSecretID {
		t.Fatalf("calls = %v as %q, want one call for a1/%s as user-1", h.secrets.gets, h.secrets.user, testSecretID)
	}
	raw, _ := json.Marshal(result.StructuredContent)
	var got struct {
		ID       string           `json:"id"`
		Versions []map[string]any `json:"versions"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || got.ID != testSecretID || len(got.Versions) != 1 {
		t.Fatalf("result = %s, want the secret with one version", raw)
	}
	keys := make([]string, 0, len(got.Versions[0]))
	for k := range got.Versions[0] {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"environment", "state", "versionId"}) || got.Versions[0]["state"] != "SECRET_VERSION_STATE_PENDING" {
		t.Fatalf("a version carries %v (%s), want the version id, the environment and the state only", keys, raw)
	}
}

func TestRevokeSecretCallsItsRPCAsTheCaller(t *testing.T) {
	h := newHarness(t)
	result := callSecretTool(t, h, h.token(nil), revokeSecretTool(), map[string]any{"account_id": "a1", "id": testSecretID, "version_id": testSecretVersion})
	if result.IsError {
		t.Fatalf("the tool reported an error: %+v", result.Content)
	}
	h.secrets.mu.Lock()
	defer h.secrets.mu.Unlock()
	if len(h.secrets.revokes) != 1 || h.secrets.user != "user-1" {
		t.Fatalf("calls = %v as %q, want one call as user-1", h.secrets.revokes, h.secrets.user)
	}
	if r := h.secrets.revokes[0]; r.GetAccountId() != "a1" || r.GetId() != testSecretID || r.GetVersionId() != testSecretVersion {
		t.Fatalf("request = %+v", r)
	}
	if h.secrets.grants != 0 {
		t.Fatal("a secret tool issued an intake grant")
	}
	structured, _ := result.StructuredContent.(map[string]any)
	if structured["versionId"] != testSecretVersion || structured["environment"] != "dev" || structured["state"] != "SECRET_VERSION_STATE_PENDING" || len(structured) != 3 {
		t.Fatalf("result = %+v, want the version id, environment and state only", structured)
	}
}

// Revoking changes state: a client that may only read is refused before the service is reached. Reading is open to it.
func TestRevokeSecretIsRefusedForAReadOnlyClientAndGetSecretIsNot(t *testing.T) {
	h := newHarness(t)
	readOnly := h.token(map[string]string{"scope": `"openid mcp:read"`})
	result := callSecretTool(t, h, readOnly, revokeSecretTool(), map[string]any{"account_id": "a1", "id": testSecretID, "version_id": testSecretVersion})
	if !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "PermissionDenied") {
		t.Fatalf("revoke with mcp:read = %+v, want a PermissionDenied tool error", result)
	}
	if result := callSecretTool(t, h, readOnly, getSecretTool(), map[string]any{"account_id": "a1", "id": testSecretID}); result.IsError {
		t.Fatalf("get with mcp:read = %+v, want the secret", result.Content)
	}
	noScope := h.token(map[string]string{"scope": `"openid"`})
	if result := callSecretTool(t, h, noScope, getSecretTool(), map[string]any{"account_id": "a1", "id": testSecretID}); !result.IsError {
		t.Fatal("get without an MCP scope succeeded")
	}
	h.secrets.mu.Lock()
	defer h.secrets.mu.Unlock()
	if len(h.secrets.revokes) != 0 || len(h.secrets.gets) != 1 {
		t.Fatalf("revokes = %v, gets = %v; want no revoke and one get", h.secrets.revokes, h.secrets.gets)
	}
}

// A refusal of the Control API reaches the model as a tool error with the gRPC code and message, as for every tool.
func TestTheSecretToolsReportTheControlAPIRefusal(t *testing.T) {
	for _, code := range []codes.Code{codes.PermissionDenied, codes.NotFound, codes.InvalidArgument} {
		h := newHarness(t)
		h.secrets.err = status.Error(code, "refused by the test")
		for name, args := range map[string]map[string]any{
			getSecretTool():    {"account_id": "a1", "id": testSecretID},
			revokeSecretTool(): {"account_id": "a1", "id": testSecretID, "version_id": testSecretVersion},
		} {
			result := callSecretTool(t, h, h.token(nil), name, args)
			if !result.IsError || result.StructuredContent != nil {
				t.Fatalf("%s with %s = %+v, want a tool error and no result", name, code, result)
			}
			if text := result.Content[0].(*mcp.TextContent).Text; text != code.String()+": refused by the test" {
				t.Errorf("%s with %s: text = %q", name, code, text)
			}
		}
	}
}

// The id is the id segment of the reference, the same form the CLI takes (`get secret ID`). A whole reference or a
// kind/id path is refused before the service is reached, with a message that says which form to use.
func TestTheSecretToolsRefuseAReferenceInsteadOfAnID(t *testing.T) {
	h := newHarness(t)
	for _, id := range []string{"secret://models/" + testSecretID, "models/" + testSecretID, ""} {
		for name, args := range map[string]map[string]any{
			getSecretTool():    {"account_id": "a1", "id": id},
			revokeSecretTool(): {"account_id": "a1", "id": id, "version_id": testSecretVersion},
		} {
			result := callSecretTool(t, h, h.token(nil), name, args)
			if !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "InvalidArgument") {
				t.Errorf("%s with id %q = %+v, want an InvalidArgument tool error", name, id, result.Content)
			}
		}
	}
	h.secrets.mu.Lock()
	defer h.secrets.mu.Unlock()
	if len(h.secrets.gets)+len(h.secrets.revokes) != 0 {
		t.Fatalf("the service was reached: %v %v", h.secrets.gets, h.secrets.revokes)
	}
}

// A person may paste a secret value into the id field. The refusal must not hand it back: the input is in neither the
// tool error nor any other part of the result, and the message still says which form the id takes.
func TestTheSecretToolsDoNotEchoARefusedID(t *testing.T) {
	const marker = "sk-pasted-value-not-for-a-tool-result"
	h := newHarness(t)
	for _, id := range []string{"secret://models/" + marker, marker + "/x"} {
		for name, args := range map[string]map[string]any{
			getSecretTool():    {"account_id": "a1", "id": id},
			revokeSecretTool(): {"account_id": "a1", "id": id, "version_id": testSecretVersion},
		} {
			result := callSecretTool(t, h, h.token(nil), name, args)
			if !result.IsError {
				t.Fatalf("%s with a slash in the id = %+v, want a tool error", name, result)
			}
			raw, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), marker) {
				t.Errorf("%s echoed the refused id: %s", name, raw)
			}
			if text := result.Content[0].(*mcp.TextContent).Text; !strings.Contains(text, "InvalidArgument") || !strings.Contains(text, "without a slash") {
				t.Errorf("%s: text = %q, want an InvalidArgument that says the id is the id segment without a slash", name, text)
			}
		}
	}
}

// No secret tool takes a value: the input schemas are the contract, and the server rejects an argument that is not in
// them, so a model that tries to pass a value gets an error and the service never sees it.
func TestNoSecretToolTakesACredentialValue(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, tool := range listed.Tools {
		if tool.Name != getSecretTool() && tool.Name != revokeSecretTool() {
			continue
		}
		checked++
		raw, _ := json.Marshal(tool.InputSchema)
		var schema struct {
			Properties map[string]any `json:"properties"`
		}
		_ = json.Unmarshal(raw, &schema)
		names := make([]string, 0, len(schema.Properties))
		for name := range schema.Properties {
			names = append(names, name)
			for _, bad := range []string{"credential", "secret", "password", "api_key", "token", "value", "grant"} {
				if strings.Contains(name, bad) {
					t.Errorf("tool %s takes %q, which could carry a credential value", tool.Name, name)
				}
			}
		}
		slices.Sort(names)
		want := []string{"account_id", "id"}
		if tool.Name == revokeSecretTool() {
			want = []string{"account_id", "id", "version_id"}
		}
		if !slices.Equal(names, want) {
			t.Errorf("tool %s takes %v, want %v", tool.Name, names, want)
		}
	}
	if checked != 2 {
		t.Fatalf("checked %d secret tools, want 2", checked)
	}
	for _, name := range []string{getSecretTool(), revokeSecretTool()} {
		args := map[string]any{"account_id": "a1", "id": testSecretID, "value": "sk-live-1"}
		if name == revokeSecretTool() {
			args["version_id"] = testSecretVersion
		}
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err == nil && !result.IsError {
			t.Errorf("%s accepted a value argument", name)
		}
	}
	h.secrets.mu.Lock()
	defer h.secrets.mu.Unlock()
	if len(h.secrets.gets)+len(h.secrets.revokes) != 0 {
		t.Fatalf("a call with a value reached the service: %v %v", h.secrets.gets, h.secrets.revokes)
	}
}
