//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/internal/platform/oidcverify"
	"github.com/robotelos/robotelos/runtime/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/internal/mcpapi"
)

// parityPersona sets every field of PersonaSpec; requireEveryField fails when the proto grows one it lacks.
func parityPersona(name string) *controlplanev1.PersonaSpec {
	return &controlplanev1.PersonaSpec{
		Name: name, Description: "calls about a late parcel", Scope: "personal", Language: "German",
		Tone: "Direct", KnowledgeLevel: "Expert", EmotionalState: "Impatient",
		BehaviorModifiers: []string{"interrupts often", "repeats the question"},
		TtsVoice:          "voice-parity", SpokenLanguage: "de-AT", Traits: []string{"curt", "in a hurry"},
		Speech: &controlplanev1.PersonaSpeech{Style: "hesitant", Fillers: []string{"um"}, SelfCorrections: []string{"no, wait"}, PauseMs: 250, Rate: 0.5},
	}
}

// requireSchema fails for a field of the message that the input schema of a tool does not offer.
func requireSchema(t *testing.T, tool string, schema map[string]any, message protoreflect.MessageDescriptor) {
	t.Helper()
	properties, _ := schema["properties"].(map[string]any)
	fields := message.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		property, ok := properties[string(f.Name())].(map[string]any)
		if !ok {
			t.Errorf("tool %s does not offer %s", tool, f.FullName())
			continue
		}
		if isNested(f) {
			requireSchema(t, tool, property, f.Message())
		}
	}
}

// requireInText fails for a value of the message that the text does not show.
func requireInText(t *testing.T, text string, m protoreflect.Message) {
	t.Helper()
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if isNested(f) {
			requireInText(t, text, m.Get(f).Message())
			continue
		}
		values := []protoreflect.Value{m.Get(f)}
		if f.IsList() {
			values = values[:0]
			for j := range m.Get(f).List().Len() {
				values = append(values, m.Get(f).List().Get(j))
			}
		}
		for _, v := range values {
			if !strings.Contains(text, fmt.Sprint(v.Interface())) {
				t.Errorf("the text output does not show %s = %v:\n%s", f.FullName(), v.Interface(), text)
			}
		}
	}
}

// userVerifier accepts the test tokens of the harness, with the scope to write.
type userVerifier struct{}

func (userVerifier) Verify(_ context.Context, raw string) (oidcverify.Identity, error) {
	return oidcverify.Identity{Subject: strings.TrimPrefix(raw, "user:"), Scopes: []string{"mcp:write"}, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

type asUser string

func (u asUser) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer user:"+string(u))
	response, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, fmt.Errorf("round trip: %w", err)
	}
	return response, nil
}

func protoNames(t *testing.T, m proto.Message) []byte {
	t.Helper()
	raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// createOverREST sends what the web UI sends: the gateway route and the JSON names.
func createOverREST(t *testing.T, conn *grpc.ClientConn, account, user string, spec *controlplanev1.PersonaSpec) {
	t.Helper()
	gateway := runtime.NewServeMux(apiserver.GatewayOptions()...)
	if err := controlplanev1.RegisterPersonasHandler(t.Context(), gateway, conn); err != nil {
		t.Fatal(err)
	}
	body, err := protojson.Marshal(&controlplanev1.CreatePersonaRequest{Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/accounts/"+account+"/personas", bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer user:"+user)
	response := httptest.NewRecorder()
	gateway.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("REST create = %d %s", response.Code, response.Body)
	}
}

// mcpSession connects to the MCP tools of the API as the user.
func mcpSession(t *testing.T, conn *grpc.ClientConn, user string) *mcp.ClientSession {
	t.Helper()
	mux := http.NewServeMux()
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	handler, err := mcpapi.NewHandler(mcpapi.Config{
		Client: controlplanev1.NewAccountsClient(conn), Personas: controlplanev1.NewPersonasClient(conn), Verifier: userVerifier{},
		PublicURL: web.URL, AuthorizationServer: web.URL, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle("/", handler)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "parity", Version: "1"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: web.URL + "/mcp", HTTPClient: &http.Client{Transport: asUser(user)}, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// createOverMCP checks that the persona tools offer every field and that update_persona says the scope is fixed, then
// creates the persona through the tool.
func createOverMCP(t *testing.T, session *mcp.ClientSession, account string, spec *controlplanev1.PersonaSpec) {
	t.Helper()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	createTool, updateTool := mcpapi.AuthoringToolForMethod["Personas/CreatePersona"], mcpapi.AuthoringToolForMethod["Personas/UpdatePersona"]
	checked := 0
	for _, tool := range listed.Tools {
		if tool.Name != createTool && tool.Name != updateTool {
			continue
		}
		schema, ok := tool.InputSchema.(map[string]any)
		if !ok {
			t.Fatalf("the input schema of %s is a %T", tool.Name, tool.InputSchema)
		}
		requireSchema(t, tool.Name, schema, spec.ProtoReflect().Descriptor())
		if tool.Name == updateTool && !strings.Contains(tool.Description, "The scope cannot change") {
			t.Errorf("the description of %s does not say the scope is fixed: %s", tool.Name, tool.Description)
		}
		checked++
	}
	if checked != 2 {
		t.Fatalf("checked %d tools, want create and update", checked)
	}

	arguments := map[string]any{}
	if err := json.Unmarshal(protoNames(t, spec), &arguments); err != nil {
		t.Fatal(err)
	}
	arguments["account_id"] = account
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: createTool, Arguments: arguments})
	if err != nil {
		t.Fatalf("MCP create: %v", err)
	}
	if result.IsError {
		t.Fatalf("MCP create: %+v", result.Content[0])
	}
}

// The web UI (REST), MCP and the command line store the same persona, and each of them knows every field.
func TestAPersonaIsTheSameOverRESTMCPAndTheCommandLine(t *testing.T) {
	requireEveryField(t, parityPersona("parity").ProtoReflect())
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	conn, err := grpc.NewClient(h.addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	createOverREST(t, conn, acct, owner, parityPersona("over-rest"))
	session := mcpSession(t, conn, owner)
	createOverMCP(t, session, acct, parityPersona("over-mcp"))
	// The command line applies a Persona file, written by the code that writes the file of get.
	doc, err := personaItem(personaContent(parityPersona("over-cli"))).document(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var file strings.Builder
	if err := writeYAMLDocs(&file, nil, []any{doc}); err != nil {
		t.Fatal(err)
	}
	if out, err := h.run(owner, "apply -f "+personaFile(t, file.String())+" --account "+acct); err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}

	// What is stored, read back the same way for all three.
	personas := controlplanev1.NewPersonasClient(conn)
	asOwner := grpc.PerRPCCredentials(bearerCreds{owner})
	list, err := personas.ListPersonas(t.Context(), &controlplanev1.ListPersonasRequest{AccountId: acct}, asOwner)
	if err != nil {
		t.Fatal(err)
	}
	stored := map[string]*controlplanev1.Persona{}
	for _, p := range list.GetPersonas() {
		got, err := personas.GetPersona(t.Context(), &controlplanev1.GetPersonaRequest{AccountId: acct, PersonaId: p.GetId()}, asOwner)
		if err != nil {
			t.Fatal(err)
		}
		stored[got.GetName()] = got
	}
	for _, name := range []string{"over-rest", "over-mcp", "over-cli"} {
		got, ok := stored[name]
		if !ok {
			t.Fatalf("no persona %q is stored", name)
		}
		want := parityPersona(name).ProtoReflect()
		fields := want.Descriptor().Fields()
		for i := range fields.Len() {
			f := fields.Get(i)
			in := got.ProtoReflect().Descriptor().Fields().ByName(f.Name())
			if in == nil {
				t.Fatalf("Persona has no field for %s", f.FullName())
			}
			if value := got.ProtoReflect().Get(in); !value.Equal(want.Get(f)) {
				t.Errorf("%s: %s stored as %v, want %v", name, f.Name(), value, want.Get(f))
			}
		}
	}

	// #676 acceptance 13 over MCP: update_persona with another scope is refused and the row stays; the same update with
	// the stored scope or none succeeds.
	mcpPersona := stored["over-mcp"]
	update := func(scope, description string) *mcp.CallToolResult {
		t.Helper()
		arguments := map[string]any{}
		if err := json.Unmarshal(protoNames(t, parityPersona("over-mcp")), &arguments); err != nil {
			t.Fatal(err)
		}
		arguments["account_id"], arguments["persona_id"], arguments["scope"], arguments["description"] = acct, mcpPersona.GetId(), scope, description
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: mcpapi.AuthoringToolForMethod["Personas/UpdatePersona"], Arguments: arguments})
		if err != nil {
			t.Fatalf("MCP update: %v", err)
		}
		return result
	}
	if result := update("team", "moved"); !result.IsError {
		t.Errorf("MCP update to another scope was accepted: %+v", result.Content)
	}
	if after, err := personas.GetPersona(t.Context(), &controlplanev1.GetPersonaRequest{AccountId: acct, PersonaId: mcpPersona.GetId()}, asOwner); err != nil ||
		after.GetScope() != "personal" || after.GetOwnerUserId() != mcpPersona.GetOwnerUserId() || after.GetVersion() != mcpPersona.GetVersion() || after.GetDescription() != mcpPersona.GetDescription() {
		t.Errorf("after the refused MCP move: %v, %v", after, err)
	}
	for i, scope := range []string{"personal", ""} {
		if result := update(scope, fmt.Sprintf("kept %d", i)); result.IsError {
			t.Errorf("MCP update with scope %q: %+v", scope, result.Content)
		}
	}

	// The text output of the command line shows every field. The ID is cut so that a number cannot match inside it.
	id := stored["over-cli"].GetId()
	shown, err := h.run(owner, "get persona over-cli --account "+acct)
	if err != nil {
		t.Fatalf("get persona: %v\n%s", err, shown)
	}
	requireInText(t, strings.ReplaceAll(shown, id, ""), parityPersona("over-cli").ProtoReflect())
}
