// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

// scriptedAgent runs the next step of its script for every Reply and answers "ok" once the
// script is used up.
type scriptedAgent struct {
	calls atomic.Int32
	steps []func(ctx context.Context) (protocol.AgentTurn, error)
	// lastErr records the error of the context the agent saw on its last call.
	lastErr atomic.Value
}

func (a *scriptedAgent) Reply(ctx context.Context, _ []protocol.Event) (protocol.AgentTurn, error) {
	n := int(a.calls.Add(1)) - 1
	defer func() { a.lastErr.Store(errBox{ctx.Err()}) }()
	if n < len(a.steps) {
		return a.steps[n](ctx)
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("ok")}}, nil
}

func (a *scriptedAgent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, nil
}

type errBox struct{ err error }

// turnHarness is a server with one agent and one direct conversation with it.
type turnHarness struct {
	t      *testing.T
	ms     store.Store
	conv   string
	reader *sdkmetric.ManualReader
	send   func(commandID, text string)
}

func newTurnHarness(t *testing.T, ms store.Store, cfg Config, agent Agent) *turnHarness {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	cfg.Store = ms
	cfg.MeterProvider = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	cfg.Agents = []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: agent, TurnTimeout: cfg.Agents[0].TurnTimeout}}
	if cfg.TurnPoll == 0 {
		cfg.TurnPoll = 10 * time.Millisecond
	}
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, testPrincipal) }()
	t.Cleanup(func() { _ = a.Close() }) // ends Serve, so no goroutine outlives the test
	call := func(id, op string, body any) protocol.Envelope {
		raw, _ := json.Marshal(body)
		req, _ := json.Marshal(protocol.Request{ID: id, Op: op, Body: raw})
		if err := a.Send(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		for {
			m, err := a.Recv(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var env protocol.Envelope
			if json.Unmarshal(m, &env) == nil && env.Kind() == "response" && env.ID == id {
				return env
			}
		}
	}
	call("init", protocol.OpInitialize, protocol.InitializeRequest{ProtocolVersions: []string{"1"}})
	env := call("create", protocol.OpCommand, protocol.Command{
		CommandID: "c1", Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	})
	var rcp protocol.Receipt
	_ = json.Unmarshal(env.Result, &rcp)
	if rcp.ConversationID == "" {
		t.Fatalf("create: %+v", env)
	}
	h := &turnHarness{t: t, ms: ms, conv: rcp.ConversationID, reader: reader}
	h.send = func(commandID, text string) {
		content, _ := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(text)}})
		call(commandID, protocol.OpCommand, protocol.Command{
			CommandID: commandID, Type: protocol.CmdSubmitMessage,
			ConversationID: h.conv, Content: content,
		})
	}
	return h
}

// agentResults lists what the agent's turns committed, in order: "failed" for a failed
// outcome and the text of a message otherwise.
func (h *turnHarness) agentResults() []string {
	var out []string
	_ = h.ms.View(store.AsSystem(context.Background()), h.conv, func(r store.Reader) error {
		for _, st := range r.Range(0, 1000) {
			switch st.Event.Type {
			case protocol.TypeOutcome:
				var oc protocol.OutcomeContent
				_ = json.Unmarshal(st.Event.Content, &oc)
				out = append(out, oc.Status)
			case protocol.TypeMessage:
				var mc protocol.MessageContent
				_ = json.Unmarshal(st.Event.Content, &mc)
				if mc.Agent != nil && len(mc.Parts) > 0 && mc.Parts[0].Text != nil {
					out = append(out, *mc.Parts[0].Text)
				}
			}
		}
		return nil
	})
	return out
}

func (h *turnHarness) waitResults(n int) []string {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got := h.agentResults(); len(got) >= n {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("expected %d agent results, have %v", n, h.agentResults())
	return nil
}

// faults sums robotelos.turn.faults by reason.
func (h *turnHarness) faults() map[string]int64 {
	h.t.Helper()
	var rm metricdata.ResourceMetrics
	if err := h.reader.Collect(context.Background(), &rm); err != nil {
		h.t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "robotelos.turn.faults" {
				continue
			}
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				reason, _ := dp.Attributes.Value("robotelos.reason")
				out[reason.AsString()] += dp.Value
			}
		}
	}
	return out
}

// An agent that panics does not take the process down: its turn ends as a failed outcome,
// the panic is counted, and the next message is answered by the same server.
func TestPanickingAgentEndsTheTurnAsFailedAndTheServerKeepsServing(t *testing.T) {
	ag := &scriptedAgent{steps: []func(context.Context) (protocol.AgentTurn, error){
		func(context.Context) (protocol.AgentTurn, error) { panic("boom") },
	}}
	h := newTurnHarness(t, memstore.New(), Config{Workers: 1, Agents: []AgentSpec{{}}}, ag)

	h.send("m1", "first")
	if got := h.waitResults(1); got[0] != "failed" {
		t.Fatalf("the panicking turn must end as failed, got %v", got)
	}
	h.send("m2", "second")
	got := h.waitResults(2)
	if got[1] != "ok" {
		t.Fatalf("the server must keep answering after a panic, got %v", got)
	}
	if f := h.faults(); f[faultPanic] != 1 || f[faultTimeout] != 0 {
		t.Errorf("faults: %v, want one panic", f)
	}
	if n := ag.calls.Load(); n != 2 {
		t.Errorf("the agent was called %d times; a panic is a failed turn, not a retry", n)
	}
}

// An agent that runs past its time limit sees its context end with a deadline, and its
// turn ends as a failed outcome; the next turn gets a fresh limit.
func TestAgentPastItsTimeLimitEndsTheTurnAsFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := &scriptedAgent{steps: []func(context.Context) (protocol.AgentTurn, error){
			func(ctx context.Context) (protocol.AgentTurn, error) {
				<-ctx.Done()
				return protocol.AgentTurn{}, ctx.Err()
			},
		}}
		h := newTurnHarness(t, memstore.New(), Config{Workers: 1, TurnTimeout: 50 * time.Millisecond, Agents: []AgentSpec{{}}}, ag)

		h.send("m1", "first")
		if got := h.waitResults(1); got[0] != "failed" {
			t.Fatalf("the slow turn must end as failed, got %v", got)
		}
		if box, _ := ag.lastErr.Load().(errBox); !errors.Is(box.err, context.DeadlineExceeded) {
			t.Errorf("the agent's context ended with %v, want a deadline", box.err)
		}
		h.send("m2", "second")
		if got := h.waitResults(2); got[1] != "ok" {
			t.Fatalf("the next turn must run with a fresh limit, got %v", got)
		}
		if f := h.faults(); f[faultTimeout] != 1 || f[faultPanic] != 0 {
			t.Errorf("faults: %v, want one timeout", f)
		}
	})
}

// The agent's spec overrides the server's limit; a negative limit means none.
func TestAgentSpecTimeoutOverridesTheServerDefault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ag := &scriptedAgent{steps: []func(context.Context) (protocol.AgentTurn, error){
			func(ctx context.Context) (protocol.AgentTurn, error) {
				if _, ok := ctx.Deadline(); ok {
					return protocol.AgentTurn{}, errors.New("a spec without limit must get no deadline")
				}
				select {
				case <-time.After(100 * time.Millisecond): // past the server's limit
				case <-ctx.Done():
					return protocol.AgentTurn{}, ctx.Err()
				}
				return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("slow but allowed")}}, nil
			},
		}}
		h := newTurnHarness(t, memstore.New(), Config{
			Workers: 1, TurnTimeout: 20 * time.Millisecond,
			Agents: []AgentSpec{{TurnTimeout: -1}},
		}, ag)
		h.send("m1", "first")
		if got := h.waitResults(1); got[0] != "slow but allowed" {
			t.Fatalf("got %v", got)
		}
	})
}

func TestTimeoutFor(t *testing.T) {
	cases := []struct {
		server, spec, want time.Duration
	}{
		{server: 0, spec: 0, want: defaultTurnTimeout},
		{server: time.Second, spec: 0, want: time.Second},
		{server: time.Second, spec: 2 * time.Second, want: 2 * time.Second},
		{server: time.Second, spec: -1, want: 0},
		{server: -1, spec: 0, want: 0},
		{server: -1, spec: 3 * time.Second, want: 3 * time.Second},
	}
	for _, c := range cases {
		s, err := New(Config{Workers: -1, TurnTimeout: c.server})
		if err != nil {
			t.Fatal(err)
		}
		if got := s.timeoutFor(AgentSpec{TurnTimeout: c.spec}); got != c.want {
			t.Errorf("server %v, spec %v: got %v, want %v", c.server, c.spec, got, c.want)
		}
		s.Close()
	}
}

// An agent error that is not caused by the time limit stays the agent's own error and is
// not counted as a fault.
func TestAgentErrorIsNotAFault(t *testing.T) {
	ag := &scriptedAgent{steps: []func(context.Context) (protocol.AgentTurn, error){
		func(context.Context) (protocol.AgentTurn, error) {
			return protocol.AgentTurn{}, errors.New("model refused")
		},
	}}
	h := newTurnHarness(t, memstore.New(), Config{Workers: 1, Agents: []AgentSpec{{}}}, ag)
	h.send("m1", "first")
	if got := h.waitResults(1); got[0] != "failed" {
		t.Fatalf("got %v", got)
	}
	if f := h.faults(); len(f) != 0 {
		t.Errorf("faults: %v, want none", f)
	}
}

// panicOnceStore panics in the first Update after it is armed, as a bug in the server's
// commit path would.
type panicOnceStore struct {
	*memstore.Store
	armed atomic.Bool
}

func (p *panicOnceStore) Update(ctx context.Context, convID string, fn func(store.Tx) error) error {
	if p.armed.CompareAndSwap(true, false) {
		panic("commit bug")
	}
	return p.Store.Update(ctx, convID, fn)
}

// A panic in the server's own code while it runs a turn does not take the process down.
// The turn is left to its lease, claimed again and answered.
func TestServerPanicDuringATurnIsRetriedAfterTheLease(t *testing.T) {
	ps := &panicOnceStore{Store: memstore.New()}
	ag := &scriptedAgent{}
	// No workers while the conversation is set up, so the panic hits the turn's commit.
	h := newTurnHarness(t, ps, Config{Workers: -1, Agents: []AgentSpec{{}}}, ag)
	h.send("m1", "first")
	ps.armed.Store(true)

	reader := sdkmetric.NewManualReader()
	runner, err := New(Config{
		Store: ps, Workers: 1, TurnPoll: 10 * time.Millisecond, TurnLease: 100 * time.Millisecond,
		MeterProvider: sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)),
		Agents:        []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: ag}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Close)
	h.reader = reader

	if got := h.waitResults(1); got[0] != "ok" {
		t.Fatalf("the turn must be answered after the panic, got %v", got)
	}
	if n := ag.calls.Load(); n != 2 {
		t.Errorf("the agent was called %d times, want 2: the panicked attempt and the retry", n)
	}
	if f := h.faults(); f[faultServerPanic] != 1 {
		t.Errorf("faults: %v, want one server panic", f)
	}
}
