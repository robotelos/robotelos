// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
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

func progressCall(key string) engine.Call {
	in, _ := json.Marshal(progressInput{
		AccountID: "a", ConversationID: "c", FrameKey: key,
		Facts: []narrator.Fact{{ID: "p1", Kind: narrator.KindProgressStep, Data: map[string]any{"step": "reserve"}}},
	})
	return engine.Call{Input: in}
}

// A line that is still being written when the result is posted is dropped: it must never
// reach a client after the result.
func TestAProgressLineNeverFollowsTheResult(t *testing.T) {
	g := gate{release: make(chan struct{})}
	e, out := newEmitter(t, g)
	if _, err := e.Invoke(context.Background(), progressCall("g/step1")); err != nil {
		t.Fatal(err)
	}
	e.Close("c") // the result is being posted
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
	e.Close("c") // nothing in flight: nothing to remember
	if _, err := e.Invoke(context.Background(), progressCall("g2/step1")); err != nil {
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
