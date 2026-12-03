// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

const runIDAttr = "robotelos.load.run.id"

// rawCall sends one request envelope as it is and returns the response.
func rawCall(t *testing.T, ctx context.Context, c transport.Conn, id, op string, body any, tr *protocol.Trace) protocol.Response {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := json.Marshal(protocol.Request{ID: id, Op: op, Body: b, Trace: tr})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Send(ctx, msg); err != nil {
		t.Fatal(err)
	}
	for {
		raw, err := c.Recv(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var resp protocol.Response
		if json.Unmarshal(raw, &resp) == nil && resp.ID == id {
			return resp
		}
	}
}

// callWithTrace opens a raw connection and sends one command with the given trace.
func callWithTrace(t *testing.T, env *protocoltest.Env, conn *protocol.Trace) {
	t.Helper()
	ctx := env.Context()
	a, b := transport.Pipe()
	go func() { _ = env.Server().Serve(context.Background(), b, protocoltest.NewPrincipal("u", "a")) }()
	t.Cleanup(func() { _ = a.Close() })
	init := rawCall(t, ctx, a, "r1", protocol.OpInitialize, protocol.InitializeRequest{ProtocolVersions: []string{protocol.Version}}, nil)
	if !init.OK {
		t.Fatalf("initialize: %+v", init.Error)
	}
	cmd := rawCall(t, ctx, a, "r2", protocol.OpCommand, protocol.Command{
		CommandID: "c1", Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	}, conn)
	if !cmd.OK {
		t.Fatalf("a call with this trace must still succeed: %+v", cmd.Error)
	}
}

func attrOf(s tracetest.SpanStub, key string) (string, bool) {
	for _, a := range s.Attributes {
		if string(a.Key) == key {
			return a.Value.AsString(), true
		}
	}
	return "", false
}

func TestRunIDBaggageBecomesASpanAttributeOnly(t *testing.T) {
	member := func(v string) string { return protocol.RunIDBaggageKey + "=" + v }
	cases := []struct {
		name    string
		baggage string
		want    string // "" means no attribute
	}{
		{"valid member", member("20260101T000000Z-abc-fanout-1.x_y"), "20260101T000000Z-abc-fanout-1.x_y"},
		{"valid among others", "a=1," + member("run-2") + ",b=2;prop=x", "run-2"},
		{"properties on the run id member", member("run-3") + ";prop=x;flag", "run-3"},
		{"128 chars", member(strings.Repeat("a", 128)), strings.Repeat("a", 128)},
		{"other keys only", "a=1,b=2", ""},
		{"bad character", member("run~1"), ""},
		{"129 chars", member(strings.Repeat("a", 129)), ""},
		{"1025 bytes", member("run-3") + ",k=" + strings.Repeat("v", 1025-len(member("run-3"))-3), ""},
		{"malformed", "this is not baggage", ""},
		{"percent encoded space", member("a%20b"), ""},
		{"empty value", member(""), ""},
		{"empty", "", ""},
		{"duplicate keys, last wins", member("first") + "," + member("second"), "second"},
		{"percent encoded non-ASCII", member("%C3%A4"), ""},
		{"percent encoded dot", member("a%2Eb"), "a.b"},
		{"one invalid member voids the string", member("run-1") + ",bad member", ""},
	}
	for _, c := range cases {
		if c.name == "1025 bytes" && len(c.baggage) != 1025 {
			t.Fatalf("test case 1025 bytes has %d bytes", len(c.baggage))
		}
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rm, spans := observed(t, func(t *testing.T, env *protocoltest.Env) {
				t.Helper()
				callWithTrace(t, env, &protocol.Trace{Baggage: c.baggage})
			})
			var cmd *tracetest.SpanStub
			for _, s := range spansNamed(spans, "robotelos.request command") {
				cmd = &s
			}
			if cmd == nil {
				t.Fatal("no request span")
			}
			got, ok := attrOf(*cmd, runIDAttr)
			if c.want == "" && ok {
				t.Fatalf("attribute %q set to %q, want none", runIDAttr, got)
			}
			if c.want != "" && got != c.want {
				t.Fatalf("attribute = %q (set %v), want %q", got, ok, c.want)
			}
			assertNoRunIDInMetrics(t, rm)
		})
	}
}

func assertNoRunIDInMetrics(t *testing.T, rm metricdata.ResourceMetrics) {
	t.Helper()
	n := 0
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			for _, set := range attributeSets(m) {
				n++
				if _, ok := set.Value(attrKey(runIDAttr)); ok {
					t.Errorf("metric %s has the attribute %s", m.Name, runIDAttr)
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("no metric data point was recorded, the check proves nothing")
	}
}

// A request that has only baggage keeps the parent the connection arrived with, and the
// connection's own baggage is never read.
func TestRunIDBaggageKeepsTheConnectionParent(t *testing.T) {
	const upstream = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	_, spans := observed(t, func(t *testing.T, env *protocoltest.Env) {
		t.Helper()
		ctx := env.Context()
		a, b := transport.Pipe()
		go func() {
			_ = env.Server().Serve(server.WithTrace(context.Background(), upstream, ""), b, protocoltest.NewPrincipal("u", "a"))
		}()
		t.Cleanup(func() { _ = a.Close() })
		rawCall(t, ctx, a, "r1", protocol.OpInitialize, protocol.InitializeRequest{ProtocolVersions: []string{protocol.Version}}, &protocol.Trace{Baggage: protocol.RunIDBaggageKey + "=run-9"})
	})
	got := spansNamed(spans, "robotelos.request initialize")
	if len(got) != 1 {
		t.Fatalf("want one initialize span, got %d", len(got))
	}
	if got[0].SpanContext.TraceID().String() != "0af7651916cd43dd8448eb211c80319c" {
		t.Errorf("trace id = %s, want the connection's", got[0].SpanContext.TraceID())
	}
	if v, _ := attrOf(got[0], runIDAttr); v != "run-9" {
		t.Errorf("attribute = %q, want run-9", v)
	}
}
