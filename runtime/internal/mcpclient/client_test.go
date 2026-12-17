// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// The client is tested against a real MCP server (package mcpmock) on the loopback, which the policy of the test
// opens on purpose; what the default policy does with the loopback is tested on its own.

func local(t *testing.T) Policy {
	t.Helper()
	policy, err := ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func serve(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(mcpmock.Handler())
	t.Cleanup(server.Close)
	return server
}

func fast() Limits {
	return Limits{Connect: 2 * time.Second, Operation: 5 * time.Second, Call: 5 * time.Second, MaxBytes: 1 << 20, MaxTools: 100}
}

func TestDiscoverListsTheToolsOverBothTransports(t *testing.T) {
	server := serve(t)
	client := New(local(t), fast())
	for transport, path := range map[string]string{TransportStreamableHTTP: "/mcp", TransportSSE: "/sse"} {
		got, err := client.Discover(context.Background(), Target{URL: server.URL + path, Transport: transport})
		if err != nil {
			t.Fatalf("%s: %v", transport, err)
		}
		if got.ServerName != "robotelos-mcp-mock" || got.ServerVersion != "1.0.0" {
			t.Errorf("%s: server = %q %q", transport, got.ServerName, got.ServerVersion)
		}
		names := map[string]Tool{}
		for _, tool := range got.Tools {
			names[tool.Name] = tool
		}
		for _, want := range []string{"echo", "add", "list-personas", "fail", "slow", "big"} {
			if _, ok := names[want]; !ok {
				t.Errorf("%s: tool %q missing from %v", transport, want, names)
			}
		}
		echo := names["echo"]
		if echo.Title != "Echo" || echo.Description == "" || echo.InputSchema["type"] != "object" || !echo.ReadOnly {
			t.Errorf("%s: echo = %+v", transport, echo)
		}
	}
}

func TestCallToolReturnsTheContentAndTheStructuredResult(t *testing.T) {
	server := serve(t)
	client := New(local(t), fast())
	target := Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}

	echo, err := client.CallTool(context.Background(), target, "echo", map[string]any{"message": "hello"})
	if err != nil || echo.IsError || echo.Text != "hello" {
		t.Fatalf("echo = %+v, %v", echo, err)
	}
	add, err := client.CallTool(context.Background(), target, "add", map[string]any{"a": 2, "b": 3})
	if err != nil || add.IsError || add.Structured == nil {
		t.Fatalf("add = %+v, %v", add, err)
	}
	if sum, _ := add.Structured.(map[string]any)["sum"].(json.Number); sum != json.Number("5") {
		t.Fatalf("add structured = %v", add.Structured)
	}
}

func TestAToolThatAnswersWithAnErrorIsAResultNotAFailureOfTheCall(t *testing.T) {
	server := serve(t)
	got, err := New(local(t), fast()).CallTool(context.Background(), Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}, "fail", nil)
	if err != nil || !got.IsError || !strings.Contains(got.Text, "on purpose") {
		t.Fatalf("fail = %+v, %v", got, err)
	}
}

func TestCallingAToolThatDoesNotExistIsRefusedByTheServer(t *testing.T) {
	server := serve(t)
	_, err := New(local(t), fast()).CallTool(context.Background(), Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}, "nope", nil)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("an unknown tool = %v, want ErrRefused", err)
	}
}

func TestCheckHealthSaysHowLongTheServerTookAndRefusesWhatIsNotAServer(t *testing.T) {
	server := serve(t)
	client := New(local(t), fast())
	took, err := client.CheckHealth(context.Background(), Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP})
	if err != nil || took <= 0 {
		t.Fatalf("health = %v, %v", took, err)
	}
	if _, err := client.CheckHealth(context.Background(), Target{URL: server.URL + "/health", Transport: TransportStreamableHTTP}); err == nil {
		t.Fatal("a JSON endpoint that is not an MCP server was healthy")
	}
}

func TestTheAuthenticationIsSentAndNeverShownInAnError(t *testing.T) {
	var seen atomic.Value
	secured := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.Header.Get("Authorization") + "|" + r.Header.Get("X-Api-Key"))
		http.Error(w, "denied", http.StatusUnauthorized)
	}))
	t.Cleanup(secured.Close)
	_, err := New(local(t), fast()).Discover(context.Background(), Target{
		URL: secured.URL, Transport: TransportStreamableHTTP, Headers: map[string]string{"Authorization": "Bearer sekret-token-123", "X-Api-Key": "key-456"},
	})
	if err == nil {
		t.Fatal("a refused call succeeded")
	}
	if got, _ := seen.Load().(string); got != "Bearer sekret-token-123|key-456" {
		t.Fatalf("the server saw %q", got)
	}
	for _, secret := range []string{"sekret-token-123", "key-456"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("the error shows a secret: %v", err)
		}
	}
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("a 401 = %v, want ErrUnauthorized", err)
	}
}

func TestTheDefaultPolicyDoesNotCallTheLoopbackNotEvenByName(t *testing.T) {
	server := serve(t)
	client := New(Policy{AllowHTTP: true}, fast())
	if _, err := client.Discover(context.Background(), Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("the loopback by address = %v, want ErrBlockedAddress", err)
	}
	// A name that resolves to the loopback is refused where the connection is opened, not at the URL.
	byName := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	if _, err := client.Discover(context.Background(), Target{URL: byName + "/mcp", Transport: TransportStreamableHTTP}); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("the loopback by name = %v, want ErrBlockedAddress", err)
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	var reached atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	t.Cleanup(target.Close)
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/secret", http.StatusFound)
	}))
	t.Cleanup(redirector.Close)
	if _, err := New(local(t), fast()).Discover(context.Background(), Target{URL: redirector.URL, Transport: TransportStreamableHTTP}); err == nil {
		t.Fatal("a redirect was taken as an MCP server")
	}
	if reached.Load() {
		t.Fatal("the redirect was followed")
	}
}

func TestASlowToolIsGivenUpAfterTheLimitAndSaidSo(t *testing.T) {
	server := serve(t)
	limits := fast()
	limits.Call = 300 * time.Millisecond
	start := time.Now()
	_, err := New(local(t), limits).CallTool(context.Background(), Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}, "slow", map[string]any{"milliseconds": 1500})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("a slow tool = %v, want ErrTimeout", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("the call held on for %v", took)
	}
}

func TestACallerThatCancelsStopsTheCall(t *testing.T) {
	server := serve(t)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	_, err := New(local(t), fast()).CallTool(ctx, Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}, "slow", map[string]any{"milliseconds": 1500})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled call = %v, want context.Canceled", err)
	}
}

func TestAnAnswerBeyondTheLimitIsRefused(t *testing.T) {
	server := serve(t)
	limits := fast()
	limits.MaxBytes = 64 << 10
	_, err := New(local(t), limits).CallTool(context.Background(), Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}, "big", map[string]any{"bytes": 1 << 20})
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("a 1 MiB answer under a 64 KiB limit = %v, want ErrResponseTooLarge", err)
	}
}

func TestAServerWithMoreToolsThanTheLimitIsRefused(t *testing.T) {
	server := serve(t)
	limits := fast()
	limits.MaxTools = 3
	if _, err := New(local(t), limits).Discover(context.Background(), Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}); !errors.Is(err, ErrTooManyTools) {
		t.Fatalf("six tools under a limit of three = %v, want ErrTooManyTools", err)
	}
}

func TestAServerThatIsNotThereIsUnreachable(t *testing.T) {
	server := serve(t)
	url := server.URL
	server.Close()
	_, err := New(local(t), fast()).Discover(context.Background(), Target{URL: url + "/mcp", Transport: TransportStreamableHTTP})
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("a closed server = %v, want ErrUnreachable", err)
	}
}

func TestAnUnknownTransportAndABadURLAreRefusedBeforeConnecting(t *testing.T) {
	client := New(Policy{}, fast())
	if _, err := client.Discover(context.Background(), Target{URL: "https://mcp.example.com/mcp", Transport: "carrier-pigeon"}); err == nil {
		t.Error("an unknown transport was accepted")
	}
	if _, err := client.Discover(context.Background(), Target{URL: "http://mcp.example.com/mcp", Transport: TransportStreamableHTTP}); !errors.Is(err, ErrInvalidURL) {
		t.Errorf("plain http = %v, want ErrInvalidURL", err)
	}
	if _, err := client.CallTool(context.Background(), Target{URL: "https://10.0.0.1/mcp", Transport: TransportSSE}, "x", nil); !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("a private address = %v, want ErrBlockedAddress", err)
	}
}

// rawResult serves the given JSON as the result of every tools/call. A server written with the SDK cannot send every
// answer the wire allows, so this one writes the messages itself.
func rawResult(t *testing.T, result string) Target {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				ProtocolVersion string `json:"protocolVersion"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if msg.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		answer := `"error":{"code":-32601,"message":"method not found"}`
		switch msg.Method {
		case "initialize":
			answer = fmt.Sprintf(`"result":{"protocolVersion":%q,"capabilities":{"tools":{}},"serverInfo":{"name":"raw","version":"1"}}`, msg.Params.ProtocolVersion)
		case "tools/call":
			answer = `"result":` + result
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,%s}`, msg.ID, answer)
	}))
	t.Cleanup(server.Close)
	return Target{URL: server.URL, Transport: TransportStreamableHTTP}
}

func TestAStructuredResultThatIsNullIsNoStructuredResult(t *testing.T) {
	target := rawResult(t, `{"content":[{"type":"text","text":"kept"}],"structuredContent":null}`)
	got, err := New(local(t), fast()).CallTool(context.Background(), target, "any", nil)
	if err != nil || got.IsError || got.Text != "kept" {
		t.Fatalf("call = %+v, %v", got, err)
	}
	if got.Structured != nil {
		t.Fatalf("structured = %#v, want nil", got.Structured)
	}
}

func TestALargeIntegerInTheStructuredResultArrivesExactly(t *testing.T) {
	target := rawResult(t, `{"content":[],"structuredContent":{"n":9007199254740993}}`) // 2^53+1
	got, err := New(local(t), fast()).CallTool(context.Background(), target, "any", nil)
	if err != nil {
		t.Fatal(err)
	}
	structured, ok := got.Structured.(map[string]any)
	if !ok || structured["n"] != json.Number("9007199254740993") {
		t.Fatalf("structured = %#v", got.Structured)
	}
}

func TestARawStructuredValueThatIsNotNullIsKept(t *testing.T) {
	got, ok := structuredValue(json.RawMessage(`{"a":1}`)).(json.RawMessage)
	if !ok || string(got) != `{"a":1}` {
		t.Fatalf("structured = %s", got)
	}
}
