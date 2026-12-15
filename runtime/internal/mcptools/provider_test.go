// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"

	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/mcpconn"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/obs/obstest"
)

const environment = "prod"

var key = mcpconn.Key{AccountID: "acc", AgentID: "agent", Environment: environment, ReleaseDigest: "sha256:1", ServerID: "srv", EffectiveRevision: "sha256:rev"}

func newRunner(t *testing.T, url string) *mcpconn.Runner {
	t.Helper()
	policy, err := mcpclient.ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	limits := mcpclient.Limits{Connect: 2 * time.Second, Operation: 5 * time.Second, Call: 5 * time.Second, MaxBytes: 1 << 20, MaxTools: 100}
	connections := mcpconn.Static{key: {URL: url + "/mcp", Transport: mcpclient.TransportStreamableHTTP}}
	return mcpconn.NewRunner(connections, mcpclient.New(policy, limits))
}

type world struct {
	provider *Provider
	count    func(tool string) int
	observer *obstest.Observer
}

func newWorld(t *testing.T) world {
	t.Helper()
	handler, count := mcpmock.CountingHandler()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	o := obstest.New(t)
	p, err := NewProvider(newRunner(t, server.URL), environment, o.Providers)
	if err != nil {
		t.Fatal(err)
	}
	return world{provider: p, count: count, observer: o}
}

func input(t *testing.T, tool string, arguments string) json.RawMessage {
	t.Helper()
	in := steps.ToolInput{
		Tool:              steps.ToolPin{Kind: steps.ToolKindMCP, ServerID: key.ServerID, Name: tool},
		AgentID:           key.AgentID,
		ReleaseDigest:     key.ReleaseDigest,
		EffectiveRevision: key.EffectiveRevision,
		CallID:            "c1",
	}
	if arguments != "" {
		in.Arguments = json.RawMessage(arguments)
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func call(raw json.RawMessage) engine.Call {
	return engine.Call{AccountID: key.AccountID, OpKey: "m1/t0", Input: raw}
}

func TestProviderCallsTheToolAndReturnsItsText(t *testing.T) {
	w := newWorld(t)
	out, err := w.provider.Invoke(context.Background(), call(input(t, "echo", `{"message":"hello"}`)))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"text":"hello"}` {
		t.Fatalf("output = %s", out)
	}
	if n := w.count("echo"); n != 1 {
		t.Fatalf("echo was called %d times, want 1", n)
	}
}

func TestAnErrorResultIsAnOutputNotAnError(t *testing.T) {
	w := newWorld(t)
	out, err := w.provider.Invoke(context.Background(), call(input(t, "fail", `{}`)))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"is_error":true,"text":"the tool failed on purpose"}` {
		t.Fatalf("output = %s", out)
	}
}

func TestAToolCallLeavesASpanWithoutItsArguments(t *testing.T) {
	const secret = "pa55-secret-word"
	w := newWorld(t)
	ctx := context.Background()
	if _, err := w.provider.Invoke(ctx, call(input(t, "echo", `{"message":"`+secret+`"}`))); err != nil {
		t.Fatal(err)
	}
	if out, err := w.provider.Invoke(ctx, call(input(t, "fail", `{"x":"`+secret+`"}`))); err != nil || !strings.Contains(string(out), `"is_error":true`) {
		t.Fatalf("fail = %s, %v", out, err)
	}
	if _, err := w.provider.Invoke(ctx, call(input(t, "no-such-tool", `{"x":"`+secret+`"}`))); err == nil {
		t.Fatal("an unknown tool succeeded")
	}
	broken := strings.Replace(string(input(t, "echo", `{}`)), `"arguments":{}`, `"arguments":{"message":"`+secret+`"`+secret+`}`, 1)
	for _, raw := range []string{
		string(input(t, "echo", `["`+secret+`"]`)),
		string(input(t, "echo", `"`+secret+`"`)),
		broken,
		strings.Replace(broken, `"call_id"`, `"`+secret+`"`, 1),
	} {
		_, refusal := w.provider.Invoke(ctx, call(json.RawMessage(raw)))
		if refusal == nil || strings.Contains(refusal.Error(), secret) {
			t.Fatalf("refusal = %v", refusal)
		}
	}
	if leaks := w.observer.Leaks(secret, "/mcp", "127.0.0.1"); len(leaks) != 0 {
		t.Fatalf("leaks: %v", leaks)
	}
	// mcptools records spans only (plan 3.13). This guards against a future metric
	// that would carry an unbounded attribute.
	if bad := w.observer.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Fatalf("unbounded metric attributes: %v", bad)
	}
	var outcomes []string
	for _, s := range w.observer.SpansNamed("execute_tool") {
		attrs := map[attribute.Key]string{}
		for _, kv := range s.Attributes() {
			attrs[kv.Key] = kv.Value.String()
		}
		if attrs[obs.KeyToolKind] != "mcp" {
			t.Errorf("tool kind = %q", attrs[obs.KeyToolKind])
		}
		if attrs[obs.KeyToolName] == "" {
			t.Errorf("a span has no tool name")
		}
		outcomes = append(outcomes, attrs[obs.KeyOutcome])
	}
	if got := strings.Join(outcomes, ","); got != "ok,error_result,unknown" {
		t.Fatalf("outcomes = %s, want ok,error_result,unknown (a refused call makes no span)", got)
	}
}

// rawProvider is a provider whose server answers with the arguments exactly as they arrived, and counts the calls.
func rawProvider(t *testing.T) (*Provider, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	server := mcp.NewServer(&mcp.Implementation{Name: "raw", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "raw", InputSchema: map[string]any{"type": "object"}},
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			calls.Add(1)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(req.Params.Arguments)}}}, nil
		})
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	p, err := NewProvider(newRunner(t, ts.URL), environment, obs.Providers{})
	if err != nil {
		t.Fatal(err)
	}
	return p, &calls
}

func TestALargeIntegerArrivesExactly(t *testing.T) {
	p, _ := rawProvider(t)
	out, err := p.Invoke(context.Background(), call(input(t, "raw", `{"n":9007199254740993}`)))
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Text string }
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Text, `9007199254740993`) {
		t.Fatalf("the server received %s", got.Text)
	}
}

func TestMissingOrNullArgumentsArriveAsAnEmptyObject(t *testing.T) {
	for name, arguments := range map[string]string{"missing": "", "null": "null"} {
		t.Run(name, func(t *testing.T) {
			p, calls := rawProvider(t)
			out, err := p.Invoke(context.Background(), call(input(t, "raw", arguments)))
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != `{"text":"{}"}` || calls.Load() != 1 {
				t.Fatalf("output = %s, calls = %d", out, calls.Load())
			}
		})
	}
}

func TestEachRefusalSendsNothing(t *testing.T) {
	good := func() steps.ToolInput {
		return steps.ToolInput{Tool: steps.ToolPin{Kind: steps.ToolKindMCP, ServerID: "srv", Name: "raw"}, AgentID: "agent", ReleaseDigest: "sha256:1", EffectiveRevision: "sha256:rev"}
	}
	marshal := func(in steps.ToolInput) json.RawMessage {
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	with := func(f func(*steps.ToolInput)) json.RawMessage {
		in := good()
		f(&in)
		return marshal(in)
	}
	cases := map[string]engine.Call{
		"no account":      {Input: marshal(good())},
		"another kind":    {AccountID: "acc", Input: with(func(in *steps.ToolInput) { in.Tool.Kind = "http" })},
		"unknown field":   {AccountID: "acc", Input: json.RawMessage(`{"surprise":1}`)},
		"not json":        {AccountID: "acc", Input: json.RawMessage(`nope`)},
		"empty tool":      {AccountID: "acc", Input: with(func(in *steps.ToolInput) { in.Tool.Name = "" })},
		"empty server":    {AccountID: "acc", Input: with(func(in *steps.ToolInput) { in.Tool.ServerID = "" })},
		"empty agent":     {AccountID: "acc", Input: with(func(in *steps.ToolInput) { in.AgentID = "" })},
		"empty release":   {AccountID: "acc", Input: with(func(in *steps.ToolInput) { in.ReleaseDigest = "" })},
		"empty revision":  {AccountID: "acc", Input: with(func(in *steps.ToolInput) { in.EffectiveRevision = "" })},
		"array arguments": {AccountID: "acc", Input: with(func(in *steps.ToolInput) { in.Arguments = json.RawMessage(`[1]`) })},
		"string argument": {AccountID: "acc", Input: with(func(in *steps.ToolInput) { in.Arguments = json.RawMessage(`"x"`) })},
		"data after":      {AccountID: "acc", Input: json.RawMessage(string(marshal(good())) + ` {}`)},
	}
	p, calls := rawProvider(t)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := p.Invoke(context.Background(), c)
			if err == nil {
				t.Fatal("the call was not refused")
			}
			if errors.Is(err, engine.ErrRefused) {
				t.Fatalf("error matches engine.ErrRefused: %v", err)
			}
		})
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("%d calls reached the server", n)
	}
}

func TestAServerRefusingTheToolIsNotAnEngineRefusal(t *testing.T) {
	w := newWorld(t)
	_, err := w.provider.Invoke(context.Background(), call(input(t, "no-such-tool", `{}`)))
	if err == nil {
		t.Fatal("expected an error")
	}
	if errors.Is(err, engine.ErrRefused) {
		t.Fatalf("error matches engine.ErrRefused: %v", err)
	}
}

func TestAnUnknownConnectionIsAFailureNotARefusal(t *testing.T) {
	w := newWorld(t)
	c := call(input(t, "echo", `{"message":"x"}`))
	c.AccountID = "other"
	_, err := w.provider.Invoke(context.Background(), c)
	if err == nil || errors.Is(err, engine.ErrRefused) {
		t.Fatalf("err = %v", err)
	}
}

func TestLookupReportsNotFound(t *testing.T) {
	w := newWorld(t)
	out, found, err := w.provider.Lookup(context.Background(), call(input(t, "echo", `{}`)))
	if out != nil || found || err != nil {
		t.Fatalf("Lookup = %s, %v, %v", out, found, err)
	}
}

func TestConstructorRefusals(t *testing.T) {
	runner := newRunner(t, "http://localhost")
	if _, err := NewProvider(runner, "", obs.Providers{}); err == nil {
		t.Error("an empty environment was accepted")
	}
	if _, err := NewProvider(nil, environment, obs.Providers{}); err == nil {
		t.Error("a nil runner was accepted")
	}
}
