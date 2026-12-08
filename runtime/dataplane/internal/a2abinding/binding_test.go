// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2abinding_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2abinding"
)

const publicURL = "https://agents.example.test"

// fakeDirectory serves agents by account and name and records the account each lookup was made for.
type fakeDirectory struct {
	mu     sync.Mutex
	agents map[string]a2abinding.Agent // key: account + "/" + name
	err    error
	calls  []string
	ctxErr error
}

func (d *fakeDirectory) PublicAgent(ctx context.Context, account, name string) (a2abinding.Agent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, account+"/"+name)
	d.ctxErr = ctx.Err()
	if d.err != nil {
		return a2abinding.Agent{}, d.err
	}
	a, ok := d.agents[account+"/"+name]
	if !ok {
		return a2abinding.Agent{}, a2abinding.ErrAgentNotFound
	}
	return a, nil
}

func structured() a2abinding.Agent {
	return a2abinding.Agent{
		Name: "invoice-extractor", Description: "Extracts invoice fields.", Version: "7",
		Args: []a2abinding.Arg{
			{Name: "invoice_text", Description: "The raw text", Required: true},
			{Name: "currency", Description: "Expected currency"},
		},
		Output: a2abinding.Output{
			Mode: a2abinding.OutputObject, Strict: true,
			Schema: json.RawMessage(`{"type":"object","properties":{"total":{"type":"number"}},"required":["total"]}`),
		},
	}
}

func newBinding(t *testing.T, dir a2abinding.Directory) http.Handler {
	t.Helper()
	who := auth.HTTP(auth.Static(map[string]server.Principal{
		"tok-a": {ID: "alice", Account: "acct-a"},
		"tok-b": {ID: "bob", Account: "acct-b"},
	}))
	b, err := a2abinding.New(a2abinding.Config{Directory: dir, Authenticate: who, PublicURL: publicURL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	return b.Middleware()(next)
}

func do(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const cardPath = "/a2a/v1/agents/invoice-extractor/.well-known/agent-card.json"

func card(t *testing.T, w *httptest.ResponseRecorder) a2a.AgentCard {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", w.Code, w.Body)
	}
	var c a2a.AgentCard
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
		t.Fatalf("card is not JSON: %v\n%s", err, w.Body)
	}
	return c
}

func TestCardOfAnAgentOfTheCallersAccount(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	w := do(newBinding(t, dir), http.MethodGet, cardPath, "tok-a", "")
	c := card(t, w)

	if c.Name != "invoice-extractor" || c.Version != "7" || c.Description != "Extracts invoice fields." {
		t.Errorf("identity fields: %+v", c)
	}
	if len(c.SupportedInterfaces) != 1 {
		t.Fatalf("interfaces: %+v", c.SupportedInterfaces)
	}
	i := c.SupportedInterfaces[0]
	if i.URL != publicURL+"/a2a/v1/agents/invoice-extractor" || i.ProtocolBinding != a2a.TransportProtocolJSONRPC || i.ProtocolVersion != "1.0" {
		t.Errorf("interface: %+v", i)
	}
	if c.Capabilities.Streaming || c.Capabilities.PushNotifications {
		t.Errorf("capabilities claim more than is served: %+v", c.Capabilities)
	}
	if got := strings.Join(c.DefaultInputModes, ","); got != "text/plain,application/json" {
		t.Errorf("input modes: %s", got)
	}
	if got := strings.Join(c.DefaultOutputModes, ","); got != "application/json" {
		t.Errorf("output modes: %s", got)
	}
	if len(c.Skills) != 1 || c.Skills[0].ID != "invoice-extractor" {
		t.Errorf("skills: %+v", c.Skills)
	}
	if _, ok := c.SecuritySchemes["bearer"]; !ok || len(c.SecurityRequirements) != 1 {
		t.Errorf("a bearer token is required and the card must say so: %+v %+v", c.SecuritySchemes, c.SecurityRequirements)
	}
	if got := dir.calls; len(got) != 1 || got[0] != "acct-a/invoice-extractor" {
		t.Errorf("directory lookups: %v", got)
	}
	if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "private") {
		t.Errorf("a card for one account must not be cached by shared caches: %q", cc)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content type %q", ct)
	}
}

func TestCardCarriesThePromptContractExtension(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	c := card(t, do(newBinding(t, dir), http.MethodGet, cardPath, "tok-a", ""))

	if len(c.Capabilities.Extensions) != 1 {
		t.Fatalf("extensions: %+v", c.Capabilities.Extensions)
	}
	e := c.Capabilities.Extensions[0]
	if e.URI != a2abinding.PromptArgumentsExtension {
		t.Errorf("uri %q", e.URI)
	}
	if !e.Required {
		t.Error("an argument is required, so the extension must be required")
	}
	raw, _ := json.Marshal(e.Params)
	var p struct {
		Arguments []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Required    bool   `json:"required"`
		} `json:"arguments"`
		Output struct {
			Mode   string          `json:"mode"`
			Strict bool            `json:"strict"`
			Schema json.RawMessage `json:"schema"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("params: %v", err)
	}
	if len(p.Arguments) != 2 || p.Arguments[0].Name != "invoice_text" || !p.Arguments[0].Required || p.Arguments[1].Required {
		t.Errorf("arguments: %+v", p.Arguments)
	}
	if p.Output.Mode != "object" || !p.Output.Strict || !strings.Contains(string(p.Output.Schema), `"total"`) {
		t.Errorf("output: %+v", p.Output)
	}
}

func TestOutputModesAndOptionalExtension(t *testing.T) {
	cases := []struct {
		name         string
		agent        a2abinding.Agent
		wantOutput   string
		wantInput    string
		wantRequired bool
		wantExt      bool
	}{
		{
			"text without arguments",
			a2abinding.Agent{Name: "invoice-extractor", Version: "1", Output: a2abinding.Output{Mode: a2abinding.OutputText}},
			"text/plain", "text/plain", false, false,
		},
		{
			"zero value output is text",
			a2abinding.Agent{Name: "invoice-extractor", Version: "1"},
			"text/plain", "text/plain", false, false,
		},
		{
			"array",
			a2abinding.Agent{Name: "invoice-extractor", Version: "1", Output: a2abinding.Output{Mode: a2abinding.OutputArray, Schema: json.RawMessage(`{"type":"string"}`)}},
			"application/json", "text/plain", false, true,
		},
		{
			"enum",
			a2abinding.Agent{Name: "invoice-extractor", Version: "1", Output: a2abinding.Output{Mode: a2abinding.OutputEnum, EnumValues: []string{"a", "b"}}},
			"application/json", "text/plain", false, true,
		},
		{
			"optional arguments only",
			a2abinding.Agent{Name: "invoice-extractor", Version: "1", Args: []a2abinding.Arg{{Name: "tone"}}},
			"text/plain", "text/plain,application/json", false, true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": tc.agent}}
			c := card(t, do(newBinding(t, dir), http.MethodGet, cardPath, "tok-a", ""))
			if got := strings.Join(c.DefaultOutputModes, ","); got != tc.wantOutput {
				t.Errorf("output modes %q, want %q", got, tc.wantOutput)
			}
			if got := strings.Join(c.DefaultInputModes, ","); got != tc.wantInput {
				t.Errorf("input modes %q, want %q", got, tc.wantInput)
			}
			if got := len(c.Capabilities.Extensions) == 1; got != tc.wantExt {
				t.Fatalf("extension present = %v, want %v", got, tc.wantExt)
			}
			if tc.wantExt && c.Capabilities.Extensions[0].Required != tc.wantRequired {
				t.Errorf("required = %v, want %v", c.Capabilities.Extensions[0].Required, tc.wantRequired)
			}
		})
	}
}

func TestEnumValuesAreOnTheCard(t *testing.T) {
	a := a2abinding.Agent{Name: "invoice-extractor", Version: "1", Output: a2abinding.Output{Mode: a2abinding.OutputEnum, EnumValues: []string{"approve", "reject"}}}
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": a}}
	w := do(newBinding(t, dir), http.MethodGet, cardPath, "tok-a", "")
	if !strings.Contains(w.Body.String(), `"approve"`) || !strings.Contains(w.Body.String(), `"reject"`) {
		t.Errorf("enum values missing: %s", w.Body)
	}
}

func TestUnauthenticatedIsRefusedBeforeTheDirectoryIsAsked(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	h := newBinding(t, dir)
	for name, token := range map[string]string{"no token": "", "unknown token": "nope"} {
		t.Run(name, func(t *testing.T) {
			w := do(h, http.MethodGet, cardPath, token, "")
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status %d", w.Code)
			}
			if got := w.Header().Get("WWW-Authenticate"); !strings.HasPrefix(got, "Bearer") {
				t.Errorf("WWW-Authenticate %q", got)
			}
		})
	}
	if len(dir.calls) != 0 {
		t.Errorf("the directory was asked without a principal: %v", dir.calls)
	}
}

// An agent of another account and an agent that does not exist must be indistinguishable. That an agent
// that is not public gives the same answer is the contract of the Directory (ErrAgentNotFound); its
// implementation tests it.
func TestNotFoundIsTheSameForUnknownAndForeign(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	h := newBinding(t, dir)

	foreign := do(h, http.MethodGet, cardPath, "tok-b", "")
	unknown := do(h, http.MethodGet, "/a2a/v1/agents/ghost/.well-known/agent-card.json", "tok-b", "")
	if foreign.Code != http.StatusNotFound || unknown.Code != http.StatusNotFound {
		t.Fatalf("status %d and %d", foreign.Code, unknown.Code)
	}
	if foreign.Body.String() != unknown.Body.String() {
		t.Errorf("bodies differ:\n%s\n%s", foreign.Body, unknown.Body)
	}
	if strings.Contains(foreign.Body.String(), "invoice-extractor") {
		t.Errorf("the body names the agent: %s", foreign.Body)
	}
}

func TestTheAccountComesFromTheTokenOnly(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	h := newBinding(t, dir)
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, cardPath+"?account=acct-a&tenant=acct-a", http.NoBody)
	r.Header.Set("Authorization", "Bearer tok-b")
	r.Header.Set("X-Account", "acct-a")
	r.Header.Set("A2A-Tenant", "acct-a")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status %d: a caller must not choose the account", w.Code)
	}
	if len(dir.calls) != 1 || dir.calls[0] != "acct-b/invoice-extractor" {
		t.Errorf("lookups: %v", dir.calls)
	}
}

func TestDirectoryFailureIsAnInternalErrorThatLeaksNothing(t *testing.T) {
	dir := &fakeDirectory{err: errors.New("pq: connection refused to db-7.internal:5432")}
	w := do(newBinding(t, dir), http.MethodGet, cardPath, "tok-a", "")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "db-7") || strings.Contains(w.Body.String(), "pq:") {
		t.Errorf("internal detail leaked: %s", w.Body)
	}
}

func TestRequestContextReachesTheDirectory(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	h := newBinding(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, cardPath, http.NoBody)
	r.Header.Set("Authorization", "Bearer tok-a")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if dir.ctxErr == nil {
		t.Error("the directory did not get the request context")
	}
}

func TestOnlyGetServesTheCard(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	h := newBinding(t, dir)
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		w := do(h, m, cardPath, "tok-a", "")
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET" {
			t.Errorf("%s: status %d allow %q", m, w.Code, w.Header().Get("Allow"))
		}
	}
}

func TestBadAgentNamesNeverReachTheDirectory(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{}}
	h := newBinding(t, dir)
	for _, name := range []string{"..", "a%2fb", "with%20space", "x" + strings.Repeat("y", 200), "-lead", "a.b"} {
		w := do(h, http.MethodGet, "/a2a/v1/agents/"+name+"/.well-known/agent-card.json", "tok-a", "")
		if w.Code != http.StatusNotFound {
			t.Errorf("%q: status %d", name, w.Code)
		}
	}
	if len(dir.calls) != 0 {
		t.Errorf("directory lookups for invalid names: %v", dir.calls)
	}
}

func TestOtherRoutesPassThrough(t *testing.T) {
	h := newBinding(t, &fakeDirectory{})
	for _, p := range []string{"/v1/stream", "/healthz", "/a2a", "/a2aX/v1/agents/x", "/"} {
		if w := do(h, http.MethodGet, p, "", ""); w.Code != http.StatusTeapot {
			t.Errorf("%s: status %d, want the next handler", p, w.Code)
		}
	}
}

func rpc(method string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{"id":"t1","message":{"messageId":"m1","role":"ROLE_USER","parts":[{"text":"hi"}]}}}`
}

func rpcCall(h http.Handler, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/a2a/v1/agents/invoice-extractor", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("A2A-Version", "1.0") // without it a2a-go answers every call with VERSION_NOT_SUPPORTED
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// refusedCode is the JSON-RPC error code of a unary response, or of the first SSE event, and fails if there is a result.
func refusedCode(t *testing.T, w *httptest.ResponseRecorder) int {
	t.Helper()
	body := w.Body.String()
	for line := range strings.SplitSeq(body, "\n") { // an SSE stream: the first data line is the event
		if rest, ok := strings.CutPrefix(line, "data:"); ok {
			body = rest
			break
		}
	}
	var resp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &resp); err != nil {
		t.Fatalf("not JSON-RPC: %v\n%s", err, body)
	}
	if resp.Error == nil || len(resp.Result) != 0 {
		t.Fatalf("the operation must be refused, got %s", body)
	}
	return resp.Error.Code
}

// Until the executor exists (M2) every operation is refused with the same error, whatever the
// library's defaults would do; none may look like success.
func TestJSONRPCEndpointRefusesEveryOperationUntilServed(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	h := newBinding(t, dir)
	methods := []string{
		"SendMessage", "SendStreamingMessage", "GetTask", "ListTasks", "CancelTask", "SubscribeToTask",
		"GetExtendedAgentCard", "CreateTaskPushNotificationConfig", "GetTaskPushNotificationConfig",
		"ListTaskPushNotificationConfigs", "DeleteTaskPushNotificationConfig",
	}
	var want int
	for _, m := range methods {
		t.Run(m, func(t *testing.T) {
			w := rpcCall(h, "tok-a", rpc(m))
			code := refusedCode(t, w)
			if want == 0 {
				want = code
			}
			if code != want {
				t.Errorf("code %d, want the same refusal %d for every method", code, want)
			}
		})
	}
}

func TestJSONRPCEndpointAuthenticatesAndHidesForeignAgents(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	h := newBinding(t, dir)
	const path = "/a2a/v1/agents/"

	if w := do(h, http.MethodPost, path+"invoice-extractor", "", rpc("SendMessage")); w.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated: status %d", w.Code)
	}
	foreign := do(h, http.MethodPost, path+"invoice-extractor", "tok-b", rpc("SendMessage"))
	unknown := do(h, http.MethodPost, path+"ghost", "tok-b", rpc("SendMessage"))
	if foreign.Code != http.StatusNotFound || foreign.Code != unknown.Code || foreign.Body.String() != unknown.Body.String() {
		t.Errorf("foreign %d %q, unknown %d %q", foreign.Code, foreign.Body, unknown.Code, unknown.Body)
	}
}

func TestJSONRPCEndpointRefusesAnOversizeBody(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	big := `{"jsonrpc":"2.0","id":1,"method":"SendMessage","params":{"pad":"` + strings.Repeat("x", 2<<20) + `"}}`
	w := rpcCall(newBinding(t, dir), "tok-a", big)
	if strings.Contains(w.Body.String(), `"result"`) {
		t.Errorf("an oversize body was served: %.200s", w.Body)
	}
	if w.Code == http.StatusOK && !strings.Contains(w.Body.String(), `"error"`) {
		t.Errorf("status %d body %.200s", w.Code, w.Body)
	}
}

func TestAnAuthenticatedPrincipalWithoutAnAccountIsRefused(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"/invoice-extractor": structured()}}
	b, err := a2abinding.New(a2abinding.Config{
		Directory: dir, PublicURL: publicURL,
		Authenticate: func(*http.Request) (server.Principal, bool) { return server.Principal{ID: "svc"}, true },
	})
	if err != nil {
		t.Fatal(err)
	}
	w := do(b.Middleware()(http.NotFoundHandler()), http.MethodGet, cardPath, "any", "")
	if w.Code != http.StatusUnauthorized || len(dir.calls) != 0 {
		t.Errorf("status %d, directory calls %v", w.Code, dir.calls)
	}
}

func TestNewValidatesItsConfiguration(t *testing.T) {
	ok := auth.HTTP(auth.Static(nil))
	dir := &fakeDirectory{}
	cases := map[string]a2abinding.Config{
		"no directory":    {Authenticate: ok, PublicURL: publicURL},
		"no authenticate": {Directory: dir, PublicURL: publicURL},
		"no public url":   {Directory: dir, Authenticate: ok},
		"relative url":    {Directory: dir, Authenticate: ok, PublicURL: "/agents"},
		"wrong scheme":    {Directory: dir, Authenticate: ok, PublicURL: "ftp://x.test"},
		"query in url":    {Directory: dir, Authenticate: ok, PublicURL: "https://x.test/?a=1"},
		"fragment":        {Directory: dir, Authenticate: ok, PublicURL: "https://x.test/#f"},
		"userinfo":        {Directory: dir, Authenticate: ok, PublicURL: "https://u:p@x.test"},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := a2abinding.New(cfg); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestPublicURLWithPathPrefixAndTrailingSlash(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured()}}
	who := auth.HTTP(auth.Static(map[string]server.Principal{"tok-a": {Account: "acct-a"}}))
	b, err := a2abinding.New(a2abinding.Config{Directory: dir, Authenticate: who, PublicURL: "https://gw.example.test/edge/"})
	if err != nil {
		t.Fatal(err)
	}
	c := card(t, do(b.Middleware()(http.NotFoundHandler()), http.MethodGet, cardPath, "tok-a", ""))
	if got := c.SupportedInterfaces[0].URL; got != "https://gw.example.test/edge/a2a/v1/agents/invoice-extractor" {
		t.Errorf("interface url %q", got)
	}
}
