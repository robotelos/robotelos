// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
	"github.com/robotelos/robotelos/protocol/transport"
)

// syncBuffer is a log sink that is safe for the server's goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func withRunID(t *testing.T, ctx context.Context, id string) context.Context {
	t.Helper()
	m, err := baggage.NewMemberRaw(protocol.RunIDBaggageKey, id)
	if err != nil {
		t.Fatal(err)
	}
	b, err := baggage.New(m)
	if err != nil {
		t.Fatal(err)
	}
	return baggage.ContextWithBaggage(ctx, b)
}

func turnSpans(spans tracetest.SpanStubs, kind string) tracetest.SpanStubs {
	var out tracetest.SpanStubs
	for _, s := range spansNamed(spans, "robotelos.turn") {
		if k, _ := attrOf(s, string(telemetry.KeyKind)); k == kind {
			out = append(out, s)
		}
	}
	return out
}

func requireTurnRunID(t *testing.T, spans tracetest.SpanStubs, kind, want string) {
	t.Helper()
	got := turnSpans(spans, kind)
	if len(got) == 0 {
		t.Fatalf("no %s turn span", kind)
	}
	for _, s := range got {
		v, ok := attrOf(s, runIDAttr)
		if want == "" && ok {
			t.Errorf("%s turn span has %s=%q, want none", kind, runIDAttr, v)
		}
		if want != "" && v != want {
			t.Errorf("%s turn span has %s=%q (set %v), want %q", kind, runIDAttr, v, ok, want)
		}
	}
}

// The turn runs later in a trace of its own, so the run id of the request that queued it
// goes on the turn span too: a search by run id finds the turns of that run.
func TestTurnSpansCarryTheRunIDOfTheRequestThatQueuedThem(t *testing.T) {
	logs := &syncBuffer{}
	rm, spans := observed(t, func(t *testing.T, env *protocoltest.Env) {
		t.Helper()
		ctx := env.Context()
		conv, err := env.Connect(protocoltest.NewPrincipal("u", "a")).Start(ctx, "mock", "t")
		if err != nil {
			t.Fatal(err)
		}
		if err := conv.Send(withRunID(t, ctx, "run-1"), "run ls"); err != nil {
			t.Fatal(err)
		}
		pending, err := conv.WaitApproval(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := conv.Approve(withRunID(t, ctx, "run-2"), pending.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := conv.Ask(withRunID(t, ctx, "run-3"), "hello"); err != nil {
			t.Fatal(err)
		}
	}, protocoltest.WithConfig(func(c *server.Config) {
		c.Logger = slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}))

	replies := turnSpans(spans, "reply")
	if len(replies) != 2 {
		t.Fatalf("want 2 reply turn spans, got %d", len(replies))
	}
	seen := map[string]bool{}
	for _, s := range replies {
		v, _ := attrOf(s, runIDAttr)
		seen[v] = true
	}
	if !seen["run-1"] || !seen["run-3"] {
		t.Errorf("reply turn spans carry %v, want run-1 and run-3", seen)
	}
	requireTurnRunID(t, spans, "resume", "run-2")
	assertNoRunIDInMetrics(t, rm)
	for _, id := range []string{"run-1", "run-2", "run-3"} {
		if strings.Contains(logs.String(), id) {
			t.Errorf("a log line carries the run id %s", id)
		}
	}
}

func TestTurnSpansWithoutARunIDHaveNoAttribute(t *testing.T) {
	_, spans := observed(t, func(t *testing.T, env *protocoltest.Env) {
		t.Helper()
		ctx := env.Context()
		conv, err := env.Connect(protocoltest.NewPrincipal("u", "a")).Start(ctx, "mock", "t")
		if err != nil {
			t.Fatal(err)
		}
		if err := conv.Send(ctx, "run ls"); err != nil {
			t.Fatal(err)
		}
		pending, err := conv.WaitApproval(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := conv.Approve(ctx, pending.ID); err != nil {
			t.Fatal(err)
		}
	})
	requireTurnRunID(t, spans, "reply", "")
	requireTurnRunID(t, spans, "resume", "")
}

// An invalid or oversize id on the request is dropped at the request; the turn completes.
func TestTurnWithAnInvalidRequestRunIDCompletesWithoutAttribute(t *testing.T) {
	for name, bag := range map[string]string{
		"bad character": protocol.RunIDBaggageKey + "=run~1",
		"oversize":      protocol.RunIDBaggageKey + "=" + strings.Repeat("a", protocol.MaxRunIDLen+1),
	} {
		t.Run(name, func(t *testing.T) {
			_, spans := observed(t, func(t *testing.T, env *protocoltest.Env) {
				t.Helper()
				ctx := env.Context()
				p := protocoltest.NewPrincipal("u", "a")
				conv, err := env.Connect(p).Start(ctx, "mock", "t")
				if err != nil {
					t.Fatal(err)
				}
				a, b := transport.Pipe()
				go func() { _ = env.Server().Serve(context.Background(), b, p) }()
				t.Cleanup(func() { _ = a.Close() })
				if init := rawCall(t, ctx, a, "r1", protocol.OpInitialize, protocol.InitializeRequest{ProtocolVersions: []string{protocol.Version}}, nil); !init.OK {
					t.Fatalf("initialize: %+v", init.Error)
				}
				resp := rawCall(t, ctx, a, "r2", protocol.OpCommand, protocol.Command{
					CommandID: "c-bad", Type: protocol.CmdSubmitMessage, ConversationID: conv.ID(),
					Content: json.RawMessage(`{"parts":[{"text":"hello"}]}`),
				}, &protocol.Trace{Baggage: bag})
				if !resp.OK {
					t.Fatalf("command: %+v", resp.Error)
				}
			})
			requireTurnRunID(t, spans, "reply", "")
			for _, s := range turnSpans(spans, "reply") {
				if o, _ := attrOf(s, string(telemetry.KeyOutcome)); o != "ok" {
					t.Errorf("turn outcome = %q, want ok", o)
				}
			}
		})
	}
}

// runTurn checks the stored id again: a turn queued straight into the store with an invalid id
// runs without the attribute and completes.
func TestTurnWithAnInvalidStoredRunIDHasNoAttribute(t *testing.T) {
	st := memstore.New()
	_, spans := observed(t, func(t *testing.T, env *protocoltest.Env) {
		t.Helper()
		ctx := env.Context()
		p := protocoltest.NewPrincipal("u", "a")
		conv, err := env.Connect(p).Start(ctx, "mock", "t")
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
		for i, id := range []string{"bad id", strings.Repeat("a", protocol.MaxRunIDLen+1), "run-ok"} {
			if err := st.Update(store.WithAccount(ctx, "a"), conv.ID(), func(tx store.Tx) error {
				tx.EnqueueTurn(store.Turn{
					ID: protocol.NewID("trn"), ConversationID: conv.ID(), Kind: store.TurnReply,
					ParticipantID: agentParticipant(t, tx), AgentID: "mock", TriggerEventID: "evt_direct" + string(rune('a'+i)),
					HistoryUpTo: tx.Head(), RunID: id,
				})
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
	}, protocoltest.WithConfig(func(c *server.Config) { c.Store = st }))
	got := map[string]int{}
	for _, s := range turnSpans(spans, "reply") {
		v, _ := attrOf(s, runIDAttr)
		got[v]++
	}
	if got[""] != 2 || got["run-ok"] != 1 {
		t.Fatalf("turn spans by run id attribute = %v, want two without and one run-ok", got)
	}
}

func agentParticipant(t *testing.T, tx store.Tx) string {
	t.Helper()
	for id, m := range tx.Members() {
		if m.Kind == "agent" {
			return id
		}
	}
	t.Fatal("no agent member")
	return ""
}
