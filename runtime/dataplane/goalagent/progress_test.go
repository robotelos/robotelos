// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// gate is a model that answers only when released, like a slow provider.
type gate struct{ release chan struct{} }

func (g gate) Generate(ctx context.Context, _ narrator.Request) (json.RawMessage, error) {
	select {
	case <-g.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return json.RawMessage(`{"text":"Working on it.","asserts":[{"kind":"PROGRESS","fact":"p1"}]}`), nil
}

type sink struct {
	mu     sync.Mutex
	frames []protocol.EphemeralFrame
}

func (s *sink) count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.frames) }

func newEmitter(t *testing.T, g gate) (*ProgressEmitter, *sink) {
	t.Helper()
	pres := memstore.NewPresence(time.Now)
	if err := pres.Touch(context.Background(), store.Listener{
		AccountID: "a", ConversationID: "c", ConnectionID: "x", Ephemeral: true,
	}, time.Minute); err != nil {
		t.Fatal(err)
	}
	bus := memstore.NewBus()
	out := &sink{}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		_ = bus.Subscribe(ctx, func(_ string, f protocol.EphemeralFrame) {
			out.mu.Lock()
			out.frames = append(out.frames, f)
			out.mu.Unlock()
		})
	}()
	time.Sleep(50 * time.Millisecond) // the subscriber registers itself
	return &ProgressEmitter{
		Narrator:  &narrator.Narrator{Model: g},
		Publisher: server.EphemeralPublisher{Presence: pres, Bus: bus, Origin: "engine"},
		Timeout:   5 * time.Second,
	}, out
}

func runProgressCall(run, key string) engine.Call {
	in, _ := json.Marshal(progressInput{
		AccountID: "a", ConversationID: "c", FrameKey: key,
		Facts: []narrator.Fact{{ID: "p1", Kind: narrator.KindProgressStep, Data: map[string]any{"step": "reserve"}}},
	})
	return engine.Call{RunID: run, ConversationID: "c", Input: in}
}

func (s *sink) keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.frames))
	for i, f := range s.frames {
		out[i] = f.Key
	}
	return out
}

func waitForLines(t *testing.T, out *sink, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for out.count() < n && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
}

// A line that is still being written when the result is posted is dropped: it must never
// reach a client after the result.
func TestAProgressLineNeverFollowsTheResult(t *testing.T) {
	g := gate{release: make(chan struct{})}
	e, out := newEmitter(t, g)
	if _, err := e.Invoke(context.Background(), runProgressCall("r1", "g/step1")); err != nil {
		t.Fatal(err)
	}
	e.Close("r1", "c") // the result is being posted
	close(g.release)
	e.Wait()
	time.Sleep(100 * time.Millisecond)
	if n := out.count(); n != 0 {
		t.Fatalf("%d lines were sent after the result", n)
	}
}

// Closing one run's lines does not silence the next run in the same conversation.
func TestALaterRunStillGetsItsLines(t *testing.T) {
	g := gate{release: make(chan struct{})}
	close(g.release)
	e, out := newEmitter(t, g)
	e.Close("r1", "c") // nothing in flight: nothing to remember
	if _, err := e.Invoke(context.Background(), runProgressCall("r2", "g2/step1")); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	deadline := time.Now().Add(2 * time.Second)
	for out.count() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if out.count() != 1 {
		t.Fatalf("%d lines, want 1", out.count())
	}
	if len(e.closed) != 0 || len(e.live) != 0 {
		t.Errorf("bookkeeping leaked: closed %v live %v", e.closed, e.live)
	}
}

// A conversation holds several open goals (robotelos/robotelos#770). When run B posts its result while run A still works,
// only B's lines in flight are dropped: A's line in flight and A's later lines still reach the client.
func TestTheResultOfOneRunLeavesTheLinesOfAnotherRun(t *testing.T) {
	g := gate{release: make(chan struct{})}
	e, out := newEmitter(t, g)
	ctx := context.Background()
	for _, c := range []engine.Call{runProgressCall("A", "a/step1"), runProgressCall("B", "b/step1")} {
		if _, err := e.Invoke(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	e.Close("B", "c") // B's result is being posted while both lines are still being written
	close(g.release)
	e.Wait()
	if _, err := e.Invoke(ctx, runProgressCall("A", "a/step2")); err != nil { // A goes on after B's result
		t.Fatal(err)
	}
	e.Wait()
	waitForLines(t, out, 2)
	time.Sleep(100 * time.Millisecond) // a dropped line of B would have arrived by now
	got := out.keys()
	if len(got) != 2 || !slices.Contains(got, "a/step1") || !slices.Contains(got, "a/step2") {
		t.Fatalf("lines sent %v, want A's two lines and none of B", got)
	}
	if len(e.closed) != 0 || len(e.live) != 0 {
		t.Errorf("bookkeeping leaked: closed %v live %v", e.closed, e.live)
	}
}

// A late line of the run whose result was posted is still dropped, also while another run of the conversation has lines
// in flight: the rule only became per run.
func TestALateLineOfTheFinishedRunIsStillDropped(t *testing.T) {
	g := gate{release: make(chan struct{})}
	e, out := newEmitter(t, g)
	ctx := context.Background()
	if _, err := e.Invoke(ctx, runProgressCall("A", "a/step1")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Invoke(ctx, runProgressCall("B", "b/late")); err != nil {
		t.Fatal(err)
	}
	e.Close("B", "c")
	close(g.release)
	e.Wait()
	waitForLines(t, out, 1)
	time.Sleep(100 * time.Millisecond)
	if got := out.keys(); len(got) != 1 || got[0] != "a/step1" {
		t.Fatalf("lines sent %v, want only a/step1", got)
	}
}

// A caller that names no run keeps the earlier behaviour: the lines of the conversation share one scope.
func TestLinesWithoutARunShareTheConversation(t *testing.T) {
	if progressScope("", "c") == progressScope("c", "c") {
		t.Fatal("scopes are not told apart by run")
	}
	g := gate{release: make(chan struct{})}
	e, out := newEmitter(t, g)
	if _, err := e.Invoke(context.Background(), runProgressCall("", "x/step1")); err != nil {
		t.Fatal(err)
	}
	e.Close("", "c")
	close(g.release)
	e.Wait()
	time.Sleep(100 * time.Millisecond)
	if n := out.count(); n != 0 {
		t.Fatalf("%d lines were sent after the result", n)
	}
}

// The reporter closes the lines of the run whose result it posts, not those of the conversation (robotelos/robotelos#770).
func TestTheReporterClosesOnlyTheLinesOfItsRun(t *testing.T) {
	g := gate{release: make(chan struct{})}
	e, out := newEmitter(t, g)
	ctx := context.Background()
	for _, c := range []engine.Call{runProgressCall("A", "a/step1"), runProgressCall("B", "b/step1")} {
		if _, err := e.Invoke(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	st := memstore.New()
	created, err := json.Marshal(protocol.ConversationContent{Kind: "direct", ConversationVersion: 1, HomeAccount: "a"})
	if err != nil {
		t.Fatal(err)
	}
	stateKey := ""
	if _, err := st.Create(store.WithAccount(ctx, "a"), store.ReceiptKey{Sender: "s", CommandID: "c"}, "c", func(tx store.Tx) error {
		_, err := tx.Append("s", "c", []protocol.Event{{
			EventID: "c_c", ConversationID: "c", Type: protocol.TypeConversation, Sender: "s",
			CreatedAt: "2026-01-01T00:00:00Z", Content: created, StateKey: &stateKey,
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r := Reporter{
		Conversations:  st,
		Narrator:       &narrator.Narrator{Model: gate{release: make(chan struct{})}},
		Progress:       e,
		ComposeTimeout: 50 * time.Millisecond,
	}
	in, err := json.Marshal(postInput{
		ConversationID: "c", AgentID: "a", EventID: "e",
		Facts: []narrator.Fact{{ID: "p1", Kind: narrator.KindProgressStep, Data: map[string]any{"step": "reserve"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// The model of the report hangs, so the post fails after the lines were closed; only the close is under test here.
	_, _ = r.Invoke(ctx, engine.Call{RunID: "B", ConversationID: "c", AccountID: "a", Input: in})
	close(g.release)
	e.Wait()
	waitForLines(t, out, 1)
	time.Sleep(100 * time.Millisecond)
	if got := out.keys(); len(got) != 1 || got[0] != "a/step1" {
		t.Fatalf("lines sent %v, want only a/step1", got)
	}
}
