// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server_test

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/telemetry"
	"github.com/robotelos/robotelos/protocol/transport"
)

// observed runs a scenario with an in-memory OpenTelemetry SDK and returns what
// was recorded.
func observed(t *testing.T, scenario func(t *testing.T, env *protocoltest.Env), opts ...protocoltest.Option) (metricdata.ResourceMetrics, tracetest.SpanStubs) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	prevM, prevT := otel.GetMeterProvider(), otel.GetTracerProvider()
	otel.SetMeterProvider(mp)
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetMeterProvider(prevM); otel.SetTracerProvider(prevT) })

	env := protocoltest.Start(t, append(opts, protocoltest.WithConfig(func(c *server.Config) {
		c.MeterProvider, c.TracerProvider = mp, tp
	}))...)
	scenario(t, env)
	// Let turns and streams settle before collecting.
	time.Sleep(100 * time.Millisecond)
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	return rm, tracetest.SpanStubsFromReadOnlySpans(recorder.Ended())
}

func metricByName(rm metricdata.ResourceMetrics, name string) (metricdata.Metrics, bool) {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				return m, true
			}
		}
	}
	return metricdata.Metrics{}, false
}

// sum adds up all data points of a counter whose attributes include the pairs.
func sum(m metricdata.Metrics, kv ...string) int64 {
	var total int64
	data, ok := m.Data.(metricdata.Sum[int64])
	if !ok {
		return 0
	}
	for _, dp := range data.DataPoints {
		match := true
		for i := 0; i+1 < len(kv); i += 2 {
			v, ok := dp.Attributes.Value(attrKey(kv[i]))
			if !ok || v.AsString() != kv[i+1] {
				match = false
			}
		}
		if match {
			total += dp.Value
		}
	}
	return total
}

func fullScenario(t *testing.T, env *protocoltest.Env) {
	t.Helper()
	ctx := env.Context()
	owner := env.Connect(protocoltest.NewPrincipal("owner", "acct-1"))
	member := env.Connect(protocoltest.NewPrincipal("member", "acct-1"))
	conv, err := owner.StartGroup(ctx, "team", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Invite(ctx, member.Principal(), ""); err != nil {
		t.Fatal(err)
	}
	mconv, err := member.Join(ctx, conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	agent := ""
	for _, p := range conv.Participants() {
		if p.Kind == "agent" {
			agent = p.ID
		}
	}
	// A mentioned message, then an approval that is approved, then a stale answer.
	if _, err := mconv.Ask(ctx, "hello", robotelos.Mention(agent)); err != nil {
		t.Fatal(err)
	}
	if err := mconv.Send(ctx, "run ls", robotelos.Mention(agent)); err != nil {
		t.Fatal(err)
	}
	pending, err := conv.WaitApproval(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Approve(ctx, pending.ID); err != nil {
		t.Fatal(err)
	}
	_ = conv.Approve(ctx, pending.ID) // stale
	// A retry of the same command is answered from the receipt.
	low := owner.Low()
	if _, err := low.SendText(ctx, conv.ID(), "cmd_replay", "again"); err != nil {
		t.Fatal(err)
	}
	if _, err := low.SendText(ctx, conv.ID(), "cmd_replay", "again"); err != nil {
		t.Fatal(err)
	}
}

func TestMetricsOfAFullScenario(t *testing.T) {
	rm, _ := observed(t, fullScenario)

	want := []string{
		"robotelos.connections", "robotelos.connections.active", "robotelos.subscriptions.active", "robotelos.transport.bytes",
		"robotelos.request.duration", "robotelos.request.size", "robotelos.commands", "robotelos.commands.replayed",
		"robotelos.journal.events", "robotelos.stream.frames", "robotelos.stream.delivery.lag",
		"robotelos.turn.claims", "robotelos.turn.wait", "robotelos.turn.duration", "robotelos.workers.active",
		"robotelos.approvals.raised", "robotelos.approvals.answered", "robotelos.approval.time_to_answer", "robotelos.participants.changes",
		"robotelos.turn.queue.depth", "robotelos.turn.queue.oldest_age",
		"robotelos.client.request.duration",
	}
	for _, name := range want {
		if _, ok := metricByName(rm, name); !ok {
			t.Errorf("metric %s was not recorded", name)
		}
	}

	if m, _ := metricByName(rm, "robotelos.commands"); sum(m, "robotelos.command.type", "submit_message", "robotelos.disposition", "ACCEPTED") < 3 {
		t.Errorf("accepted messages not counted: %+v", m.Data)
	}
	if m, _ := metricByName(rm, "robotelos.commands.replayed"); sum(m, "robotelos.command.type", "submit_message") != 1 {
		t.Errorf("the replayed command should be counted once: %+v", m.Data)
	}
	if m, _ := metricByName(rm, "robotelos.approvals.answered"); sum(m, "robotelos.answer", "approve") != 1 || sum(m, "robotelos.answer", "stale") != 1 {
		t.Errorf("approve and stale should be counted once each: %+v", m.Data)
	}
	if m, _ := metricByName(rm, "robotelos.turn.duration"); m.Data == nil {
		t.Error("turn durations missing")
	}
}

// Every attribute of every metric is on the allowed list: no account,
// conversation or participant id, ever.
func TestMetricAttributesAreBounded(t *testing.T) {
	rm, _ := observed(t, fullScenario)
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			for _, set := range attributeSets(m) {
				for _, kv := range set.ToSlice() {
					if !telemetry.Allowed[kv.Key] {
						t.Errorf("metric %s carries the attribute %q, which is not on the allowed list", m.Name, kv.Key)
					}
				}
			}
		}
	}
}

func spansNamed(spans tracetest.SpanStubs, prefix string) tracetest.SpanStubs {
	var out tracetest.SpanStubs
	for _, s := range spans {
		if len(s.Name) >= len(prefix) && s.Name[:len(prefix)] == prefix {
			out = append(out, s)
		}
	}
	return out
}

// A trace follows a command from the client into the server, and the agent turn
// it causes is its own trace linked back to the command.
func TestTracesFollowACommandAndLinkTheTurn(t *testing.T) {
	_, spans := observed(t, func(t *testing.T, env *protocoltest.Env) {
		t.Helper()
		conv, err := env.Connect(protocoltest.NewPrincipal("u", "a")).Start(env.Context(), "mock", "t")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conv.Ask(env.Context(), "secret message text"); err != nil {
			t.Fatal(err)
		}
	})

	clientSends := spansNamed(spans, "robotelos.client.send")
	if len(clientSends) != 1 {
		t.Fatalf("want one client send span, got %d", len(clientSends))
	}
	trace := clientSends[0].SpanContext.TraceID()

	var inTrace []string
	for _, s := range spans {
		if s.SpanContext.TraceID() == trace {
			inTrace = append(inTrace, s.Name)
		}
	}
	for _, want := range []string{"robotelos.client.send", "robotelos.request command", "robotelos.command submit_message"} {
		found := false
		for _, n := range inTrace {
			found = found || n == want
		}
		if !found {
			t.Errorf("span %q is not in the client's trace; the trace has %v", want, inTrace)
		}
	}

	turns := spansNamed(spans, "robotelos.turn")
	if len(turns) == 0 {
		t.Fatal("no turn span")
	}
	var linked bool
	for _, turn := range turns {
		if turn.SpanContext.TraceID() == trace {
			t.Error("the turn must be a trace of its own, not a child of the command")
		}
		for _, l := range turn.Links {
			linked = linked || l.SpanContext.TraceID() == trace
		}
	}
	if !linked {
		t.Error("the turn span must link to the command that caused it")
	}

	// No message content in any span.
	for _, s := range spans {
		for _, a := range s.Attributes {
			if a.Value.String() == "secret message text" {
				t.Errorf("span %s carries message text", s.Name)
			}
		}
	}
}

// A trace context that arrives with the connection (headers or metadata) is the
// parent of the requests on it, unless a request brings its own.
func TestConnectionTraceIsTheParentOfItsRequests(t *testing.T) {
	const upstream = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	_, spans := observed(t, func(t *testing.T, env *protocoltest.Env) {
		t.Helper()
		a, b := transport.Pipe()
		go func() {
			_ = env.Server().Serve(server.WithTrace(context.Background(), upstream, ""), b, server.Principal{ID: "par_u", Account: "a", Display: "U", Via: server.ViaDirect})
		}()
		c, err := robotelos.FromConn(env.Context(), a, "t")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		if _, err := c.Start(env.Context(), "mock", "t"); err != nil {
			t.Fatal(err)
		}
	})
	found := false
	for _, s := range spansNamed(spans, "robotelos.request ") {
		if s.SpanContext.TraceID().String() == "0af7651916cd43dd8448eb211c80319c" {
			found = true
		}
	}
	if !found {
		t.Fatal("the requests should continue the trace the connection arrived with")
	}
}

// The agent run carries the OpenTelemetry GenAI attributes.
func TestAgentSpanUsesTheGenAIConventions(t *testing.T) {
	_, spans := observed(t, func(t *testing.T, env *protocoltest.Env) {
		t.Helper()
		conv, err := env.Connect(protocoltest.NewPrincipal("u", "a")).Start(env.Context(), "mock", "t")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conv.Ask(env.Context(), "hi"); err != nil {
			t.Fatal(err)
		}
	})
	agent := spansNamed(spans, "invoke_agent mock")
	if len(agent) == 0 {
		t.Fatal("no invoke_agent span")
	}
	got := map[string]string{}
	for _, a := range agent[0].Attributes {
		got[string(a.Key)] = a.Value.String()
	}
	if got["gen_ai.operation.name"] != "invoke_agent" || got["gen_ai.agent.id"] != "mock" || got["gen_ai.agent.name"] == "" {
		t.Fatalf("attributes: %v", got)
	}
}

// callingAgent stands for an agent whose turn asks a model twice: once with an answer of 18 tokens
// and once without one.
type callingAgent struct{}

func (callingAgent) Reply(ctx context.Context, _ []protocol.Event) (protocol.AgentTurn, error) {
	telemetry.AddModelCall(ctx, 18)
	telemetry.AddModelCall(ctx, 0)
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("done")}}, nil
}

func (a callingAgent) Resume(ctx context.Context, h []protocol.Event, _ protocol.ApprovalRequest, _ bool) (protocol.AgentTurn, error) {
	return a.Reply(ctx, h)
}

// The calls and tokens of a turn are recorded when it ends, for that turn and not added to the next.
func TestATurnRecordsItsModelCallsAndTokens(t *testing.T) {
	rm, spans := observed(t, func(t *testing.T, env *protocoltest.Env) {
		t.Helper()
		conv, err := env.Connect(protocoltest.NewPrincipal("u", "a")).Start(env.Context(), "mock", "t")
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := conv.Ask(env.Context(), "hello"); err != nil {
				t.Fatal(err)
			}
		}
	}, protocoltest.WithConfig(func(c *server.Config) { c.Agents[0].Agent = callingAgent{} }))

	for name, want := range map[string]struct {
		unit string
		sum  int64
	}{"robotelos.turn.model.calls": {"{call}", 4}, "robotelos.turn.model.tokens": {"{token}", 36}} {
		m, _ := metricByName(rm, name)
		data, ok := m.Data.(metricdata.Histogram[int64])
		if !ok {
			t.Errorf("%s is not an integer histogram: %v", name, m.Data)
			continue
		}
		var count uint64
		var total int64
		for _, dp := range data.DataPoints {
			count, total = count+dp.Count, total+dp.Sum
			// The outcome tells committed turns from released and abandoned ones, which cost tokens too.
			if _, ok := dp.Attributes.Value(telemetry.KeyOutcome); !ok {
				t.Errorf("%s does not say how the turn ended: %v", name, dp.Attributes.ToSlice())
			}
			for _, kv := range dp.Attributes.ToSlice() {
				if (kv.Key != telemetry.KeyAgentID && kv.Key != telemetry.KeyOutcome) || !telemetry.Allowed[kv.Key] {
					t.Errorf("%s carries %s", name, kv.Key)
				}
			}
		}
		if m.Unit != want.unit || count != 2 || total != want.sum {
			t.Errorf("%s: unit %q, %d turns, sum %d", name, m.Unit, count, total)
		}
	}
	turns := 0
	for _, s := range spans {
		if s.Name != "robotelos.turn" {
			continue
		}
		turns++
		got := map[string]int64{}
		for _, kv := range s.Attributes {
			got[string(kv.Key)] = kv.Value.AsInt64()
		}
		if got["robotelos.turn.model.calls"] != 2 || got["robotelos.turn.model.tokens"] != 18 {
			t.Errorf("the turn span states its calls and tokens: %v", s.Attributes)
		}
	}
	if turns != 2 {
		t.Errorf("%d turn spans", turns)
	}
}
