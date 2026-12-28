// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// ProgressEmitter is the engine's provider for engine.ProgressCapability. It turns a
// milestone of a run into one live line for the clients that listen:
//
//   - It first asks the shared presence whether anybody listens to the conversation. If
//     nobody does, nothing happens: no model call, no frame, nothing stored.
//   - Otherwise a short, disposable goroutine has the narrator write the line once (checked
//     against the milestone's facts, like every message) and puts it on the bus. Every
//     client in every server process gets that one text.
//   - Invoke returns at once, so the run never waits for a model. Whatever goes wrong in the
//     goroutine only costs the line. The Operation is committed before Invoke runs and
//     Lookup always reports it as done, so a restart never sends the line a second time:
//     delivery is at most once, which is all a live line promises.
type ProgressEmitter struct {
	Publisher server.EphemeralPublisher
	Narrator  *narrator.Narrator
	// Timeout bounds the writing and sending of one line; zero selects 20 seconds.
	Timeout time.Duration
	Log     *slog.Logger

	wg sync.WaitGroup

	// Stop never takes mu: a line holds mu across its send, and a send can hang. admit guards only the refuse flag and
	// the start of a line. stopCtx is the parent of every line's context; Stop cancels it when its bound expires.
	admit     sync.Mutex
	refuse    atomic.Bool
	stopOnce  sync.Once
	stopCtx   context.Context
	stopLines context.CancelFunc

	mu  sync.Mutex
	seq uint64
	// Both maps are keyed by the run a line belongs to (progressScope): a conversation holds several open goals, and the
	// result of one closes only its own lines (robotelos/robotelos#770).
	closed map[string]uint64 // run -> sequence at which its result was posted
	live   map[string]map[uint64]context.CancelFunc
}

var _ engine.Provider = (*ProgressEmitter)(nil)

type progressInput struct {
	AccountID      string          `json:"account_id"`
	ConversationID string          `json:"conversation_id"`
	FrameKey       string          `json:"frame_key"`
	Facts          []narrator.Fact `json:"facts"`
}

// Invoke implements engine.Provider.
func (p *ProgressEmitter) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in progressInput
	if err := json.Unmarshal(c.Input, &in); err != nil || in.ConversationID == "" || in.FrameKey == "" || len(in.Facts) == 0 {
		return json.RawMessage(`{"skipped":"bad_input"}`), nil // never fail a run for a status line
	}
	listening, err := p.Publisher.Listening(ctx, in.AccountID, in.ConversationID)
	if err != nil {
		p.log().Warn("progress: presence unreadable", "conversation", in.ConversationID, "error", err)
		return json.RawMessage(`{"skipped":"presence_error"}`), nil
	}
	if !listening {
		return json.RawMessage(`{"skipped":"no_listeners"}`), nil
	}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	// admit is held only while the line is started, never across its send: Stop sees every line that started before it.
	p.admit.Lock()
	defer p.admit.Unlock()
	if p.refuse.Load() {
		return json.RawMessage(`{"skipped":"stopping"}`), nil
	}
	gctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	unlink := context.AfterFunc(p.parent(), cancel)
	scope := progressScope(c.RunID, in.ConversationID)
	id := p.register(scope, cancel)
	p.wg.Go(func() {
		defer unlink()
		defer p.unregister(scope, id)
		if err := p.emit(gctx, in, scope, id); err != nil {
			p.log().Warn("progress: line dropped", "conversation", in.ConversationID, "key", in.FrameKey, "error", err)
		}
	})
	return json.RawMessage(`{"queued":true}`), nil
}

// progressScope is the key under which the lines of a run are tracked: the run, or the conversation for a caller that
// names no run (each such caller then shares one scope per conversation, as before runs were told apart).
func progressScope(runID, conversationID string) string {
	if runID != "" {
		return "run:" + runID
	}
	return "conversation:" + conversationID
}

func (p *ProgressEmitter) emit(ctx context.Context, in progressInput, scope string, id uint64) error {
	msg, err := p.Narrator.Compose(ctx, narrator.Input{Facts: in.Facts})
	if err != nil {
		return fmt.Errorf("write the line: %w", err)
	}
	data, err := json.Marshal(protocol.ProgressData{Text: msg.Text})
	if err != nil {
		return fmt.Errorf("encode the progress data: %w", err)
	}
	// A line must never follow the result it leads up to: checked and published under the
	// same lock Close takes, so a line is either sent before the result is posted or not at all.
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed[scope] > id {
		return nil
	}
	return p.Publisher.Publish(ctx, protocol.EphemeralFrame{
		ConversationID: in.ConversationID, Kind: protocol.EphemeralProgress, Key: in.FrameKey, Data: data,
	})
}

func (p *ProgressEmitter) register(scope string, cancel context.CancelFunc) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq++
	if p.live == nil {
		p.live = map[string]map[uint64]context.CancelFunc{}
		p.closed = map[string]uint64{}
	}
	if p.live[scope] == nil {
		p.live[scope] = map[uint64]context.CancelFunc{}
	}
	p.live[scope][p.seq] = cancel
	return p.seq
}

func (p *ProgressEmitter) unregister(scope string, id uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.live[scope][id]; c != nil {
		c()
	}
	delete(p.live[scope], id)
	if len(p.live[scope]) == 0 {
		delete(p.live, scope)
		delete(p.closed, scope)
	}
}

// Close is called when the result of a run is posted, with the run and its conversation. Lines still being written for
// that run are cancelled and dropped; a line that was already sent stays sent. Lines of every other run are not affected,
// whether it started earlier and is still open (another goal of the same conversation) or starts later.
func (p *ProgressEmitter) Close(runID, conversationID string) {
	if p == nil {
		return
	}
	scope := progressScope(runID, conversationID)
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.live[scope]) == 0 {
		return // nothing is being written, so there is nothing to hold back
	}
	p.seq++
	p.closed[scope] = p.seq
	for _, c := range p.live[scope] {
		c()
	}
}

// Lookup implements engine.Provider: a progress Operation is always considered done, so
// that a run that restarted does not send a line again.
func (p *ProgressEmitter) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return json.RawMessage(`{"skipped":"unknown_after_restart"}`), true, nil
}

// Wait blocks until the lines in flight are written or dropped. A process that is shutting
// down calls it; tests use it.
func (p *ProgressEmitter) Wait() { p.wg.Wait() }

// Stop is called once by a process that is shutting down, after its work loop has ended and before its bus closes. From
// then on no new line is started. It waits up to bound for the lines in flight; when the bound expires it cancels them all
// and returns at once without waiting any further: a line stuck in its send is left behind and costs only itself. It
// reports whether every line ended within the bound. It never takes mu, which a line holds while it sends.
func (p *ProgressEmitter) Stop(bound time.Duration) bool {
	if p == nil {
		return true
	}
	p.admit.Lock()
	p.refuse.Store(true)
	p.admit.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.wg.Wait()
	}()
	t := time.NewTimer(bound)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		p.parent()
		p.stopLines()
		return false
	}
}

// parent is the context every line's context is tied to; Stop cancels it when it gives up.
func (p *ProgressEmitter) parent() context.Context {
	p.stopOnce.Do(func() { p.stopCtx, p.stopLines = context.WithCancel(context.Background()) })
	return p.stopCtx
}

func (p *ProgressEmitter) log() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.New(slog.DiscardHandler)
}
