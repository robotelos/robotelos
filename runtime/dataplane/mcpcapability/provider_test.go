// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpcapability_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/mcpmock"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpcapability"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpconn"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

var (
	zone = time.FixedZone("CET", 3600)
	key  = mcpconn.Key{AccountID: "acc", AgentID: "agent", Environment: "prod", ReleaseDigest: "sha256:1", ServerID: "srv", EffectiveRevision: "sha256:rev"}
)

func pin() mcpcapability.Pin {
	return mcpcapability.Pin{
		Capability: "calendar.busy", ContractVersion: "1", Tool: "freebusy", Access: "read", ReadOnlyHint: true,
		Input:  map[string]string{"from": "start", "to": "end"},
		Output: map[string]string{"busy": "data.events", "busy.start": "data.events.begin", "busy.end": "data.events.until"},
	}
}

type fakeCaller struct {
	calls  int
	args   map[string]any
	tool   string
	idem   string
	result mcpclient.CallResult
	err    error
}

func (f *fakeCaller) CallTool(_ context.Context, _ mcpconn.Key, tool string, arguments map[string]any, idempotencyKey string) (mcpclient.CallResult, error) {
	f.calls++
	f.tool, f.args, f.idem = tool, arguments, idempotencyKey
	return f.result, f.err
}

func events(items ...map[string]any) map[string]any {
	list := make([]any, len(items))
	for i, it := range items {
		list[i] = it
	}
	return map[string]any{"data": map[string]any{"events": list}}
}

func call(on string) engine.Call {
	return engine.Call{AccountID: "acc", Capability: "calendar.busy", Principal: "person", IdempotencyKey: "run/op", Input: json.RawMessage(`{"on":"` + on + `"}`)}
}

func newProvider(t *testing.T, f *fakeCaller) *mcpcapability.Provider {
	t.Helper()
	p, err := mcpcapability.New(pin(), key, zone, f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProviderSendsFromAndToAndReadsTheBusyTimes(t *testing.T) {
	f := &fakeCaller{result: mcpclient.CallResult{Structured: events(
		map[string]any{"begin": "2026-03-01T14:00:00+01:00", "until": "2026-03-01T15:00:00+01:00"},
		map[string]any{"begin": "2026-03-01T09:00:00Z", "until": "2026-03-01T10:00:00Z", "title": "secret"},
		map[string]any{"begin": "2026-03-02T09:00:00+01:00", "until": "2026-03-02T10:00:00+01:00"},
	)}}
	out, err := newProvider(t, f).Invoke(context.Background(), call("2026-03-01T17:30:00"))
	if err != nil {
		t.Fatal(err)
	}
	if f.tool != "freebusy" || len(f.args) != 2 || f.args["start"] != "2026-03-01T00:00:00+01:00" || f.args["end"] != "2026-03-02T00:00:00+01:00" {
		t.Fatalf("tool %q args %v", f.tool, f.args)
	}
	if f.idem != mcpconn.WireKey("acc", "run/op") {
		t.Fatalf("idempotency key %q", f.idem)
	}
	want := `{"busy":[{"end":"2026-03-01T11:00:00+01:00","start":"2026-03-01T10:00:00+01:00"},{"end":"2026-03-01T15:00:00+01:00","start":"2026-03-01T14:00:00+01:00"}],"day":"2026-03-01"}`
	if string(out) != want {
		t.Fatalf("out = %s\nwant %s", out, want)
	}
	if got, found, err := newProvider(t, f).Lookup(context.Background(), call("2026-03-01T17:30:00")); got != nil || found || err != nil {
		t.Fatalf("Lookup = %s %v %v", got, found, err)
	}
}

func TestProviderGivesAnEmptyDay(t *testing.T) {
	f := &fakeCaller{result: mcpclient.CallResult{Structured: events()}}
	out, err := newProvider(t, f).Invoke(context.Background(), call("2026-03-01T08:00:00"))
	if err != nil || string(out) != `{"busy":[],"day":"2026-03-01"}` {
		t.Fatalf("out = %s, %v", out, err)
	}
}

func TestProviderRefusesBeforeSendingAnything(t *testing.T) {
	for name, tc := range map[string]func(*engine.Call){
		"wrong capability": func(c *engine.Call) { c.Capability = "appointment.record" },
		"other account":    func(c *engine.Call) { c.AccountID = "other" },
		"no subject":       func(c *engine.Call) { c.Principal = "" },
		"unreadable input": func(c *engine.Call) { c.Input = json.RawMessage(`[1]`) },
		"no on":            func(c *engine.Call) { c.Input = json.RawMessage(`{}`) },
		"bad on":           func(c *engine.Call) { c.Input = json.RawMessage(`{"on":"tomorrow secret-value"}`) },
	} {
		f := &fakeCaller{}
		c := call("2026-03-01T08:00:00")
		tc(&c)
		_, err := newProvider(t, f).Invoke(context.Background(), c)
		if !errors.Is(err, engine.ErrRefused) || f.calls != 0 {
			t.Errorf("%s: err = %v, calls = %d", name, err, f.calls)
		}
		if err != nil && strings.Contains(err.Error(), "secret-value") {
			t.Errorf("%s: the error quotes the input: %v", name, err)
		}
	}
}

func TestProviderMapsFailuresWithoutQuotingTheServer(t *testing.T) {
	const leak = "LEAK-from-server"
	good := map[string]any{"begin": "2026-03-01T09:00:00+01:00", "until": "2026-03-01T10:00:00+01:00"}
	unreadable := map[string]mcpclient.CallResult{
		"error result":       {IsError: true, Text: leak, Structured: events(good)},
		"no structured":      {Text: leak},
		"text only":          {Text: `{"data":{"events":[]}}`},
		"not an object":      {Structured: []any{leak}},
		"no list":            {Structured: map[string]any{"data": map[string]any{}}},
		"list is not list":   {Structured: map[string]any{"data": map[string]any{"events": leak}}},
		"path crosses list":  {Structured: map[string]any{"data": []any{map[string]any{"events": []any{}}}}},
		"element not object": {Structured: events(good, map[string]any{"begin": 1, "until": 2})},
		"missing field":      {Structured: events(map[string]any{"begin": "2026-03-01T09:00:00+01:00"})},
		"wrong type":         {Structured: events(map[string]any{"begin": 5, "until": "2026-03-01T09:00:00+01:00"})},
		"unparseable time":   {Structured: events(map[string]any{"begin": leak, "until": "2026-03-01T09:00:00+01:00"})},
		"end not after":      {Structured: events(map[string]any{"begin": "2026-03-01T09:00:00+01:00", "until": "2026-03-01T09:00:00+01:00"})},
	}
	for name, res := range unreadable {
		f := &fakeCaller{result: res}
		_, err := newProvider(t, f).Invoke(context.Background(), call("2026-03-01T08:00:00"))
		if !errors.Is(err, mcpcapability.ErrUnreadable) || errors.Is(err, engine.ErrRefused) || strings.Contains(err.Error(), leak) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	notSent := &fakeCaller{err: errors.Join(mcpconn.ErrNotSent, errors.New(leak))}
	_, err := newProvider(t, notSent).Invoke(context.Background(), call("2026-03-01T08:00:00"))
	if !errors.Is(err, engine.ErrNotSent) || errors.Is(err, engine.ErrRefused) || strings.Contains(err.Error(), leak) {
		t.Errorf("not sent: err = %v", err)
	}
	lost := &fakeCaller{err: errors.New(leak)}
	_, err = newProvider(t, lost).Invoke(context.Background(), call("2026-03-01T08:00:00"))
	if err == nil || errors.Is(err, engine.ErrNotSent) || errors.Is(err, engine.ErrRefused) || errors.Is(err, mcpcapability.ErrUnreadable) || strings.Contains(err.Error(), leak) {
		t.Errorf("lost answer: err = %v", err)
	}
	cancelled := &fakeCaller{err: errors.Join(context.Canceled, errors.New(leak))}
	_, err = newProvider(t, cancelled).Invoke(context.Background(), call("2026-03-01T08:00:00"))
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), leak) {
		t.Errorf("cancelled: err = %v", err)
	}
}

func TestNewRefusesAPinThatDoesNotFitTheContract(t *testing.T) {
	for name, change := range map[string]func(*mcpcapability.Pin, *mcpconn.Key){
		"unknown capability": func(p *mcpcapability.Pin, _ *mcpconn.Key) { p.Capability = "mail.send" },
		"other version":      func(p *mcpcapability.Pin, _ *mcpconn.Key) { p.ContractVersion = "2" },
		"no tool":            func(p *mcpcapability.Pin, _ *mcpconn.Key) { p.Tool = "" },
		"write access":       func(p *mcpcapability.Pin, _ *mcpconn.Key) { p.Access = "write" },
		"no read-only hint":  func(p *mcpcapability.Pin, _ *mcpconn.Key) { p.ReadOnlyHint = false },
		"input unmapped":     func(p *mcpcapability.Pin, _ *mcpconn.Key) { delete(p.Input, "to") },
		"same input field":   func(p *mcpcapability.Pin, _ *mcpconn.Key) { p.Input["to"] = "start" },
		"derived mapped":     func(p *mcpcapability.Pin, _ *mcpconn.Key) { p.Output["day"] = "d" },
		"output unmapped":    func(p *mcpcapability.Pin, _ *mcpconn.Key) { delete(p.Output, "busy.end") },
		"same output field":  func(p *mcpcapability.Pin, _ *mcpconn.Key) { p.Output["busy.end"] = "data.events.begin" },
		"element elsewhere":  func(p *mcpcapability.Pin, _ *mcpconn.Key) { p.Output["busy.end"] = "other.until" },
		"incomplete key":     func(_ *mcpcapability.Pin, k *mcpconn.Key) { k.ServerID = "" },
	} {
		p, k := pin(), key
		p.Input, p.Output = map[string]string{"from": "start", "to": "end"}, map[string]string{"busy": "data.events", "busy.start": "data.events.begin", "busy.end": "data.events.until"}
		change(&p, &k)
		if _, err := mcpcapability.New(p, k, zone, &fakeCaller{}); err == nil {
			t.Errorf("%s: the pin was taken", name)
		}
	}
	if _, err := mcpcapability.New(pin(), key, nil, &fakeCaller{}); err == nil {
		t.Error("no zone: the pin was taken")
	}
	if _, err := mcpcapability.New(pin(), key, zone, nil); err == nil {
		t.Error("no caller: the pin was taken")
	}
}

// The provider over the real runner and the mock server: the structured content of a fixture reaches it.
func TestProviderAgainstTheMockServer(t *testing.T) {
	fx := mcpmock.NewMemoryFixtures()
	if err := fx.Add("freebusy", json.RawMessage(`{"start":"2026-03-01T00:00:00+01:00","end":"2026-03-02T00:00:00+01:00"}`), mcpmock.Fixture{
		Behavior: mcpmock.Result, Text: "ignored text, not read",
		StructuredContent: events(map[string]any{"begin": "2026-03-01T09:00:00+01:00", "until": "2026-03-01T10:00:00+01:00"}),
	}); err != nil {
		t.Fatal(err)
	}
	handler, err := mcpmock.HandlerWith(fx, []string{"freebusy"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	policy, err := mcpclient.ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	limits := mcpclient.Limits{Connect: 2 * time.Second, Operation: 5 * time.Second, Call: 5 * time.Second, MaxBytes: 1 << 20, MaxTools: 100}
	runner := mcpconn.NewRunner(mcpconn.Static{key: {URL: server.URL + "/mcp", Transport: mcpclient.TransportStreamableHTTP}}, mcpclient.New(policy, limits))
	p, err := mcpcapability.New(pin(), key, zone, runner)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Invoke(context.Background(), call("2026-03-01T12:00:00"))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"busy":[{"end":"2026-03-01T10:00:00+01:00","start":"2026-03-01T09:00:00+01:00"}],"day":"2026-03-01"}`; string(out) != want {
		t.Fatalf("out = %s", out)
	}
	// An account the key does not name reaches no server.
	other := call("2026-03-01T12:00:00")
	other.AccountID = "other"
	if _, err := p.Invoke(context.Background(), other); !errors.Is(err, engine.ErrRefused) {
		t.Fatalf("other account: %v", err)
	}
	// A server that has no connection for the key: nothing was sent.
	bad := mcpconn.NewRunner(mcpconn.Static{}, mcpclient.New(policy, limits))
	p2, _ := mcpcapability.New(pin(), key, zone, bad)
	if _, err := p2.Invoke(context.Background(), call("2026-03-01T12:00:00")); !errors.Is(err, engine.ErrNotSent) {
		t.Fatalf("no connection: %v", err)
	}
}
