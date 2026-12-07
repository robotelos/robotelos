// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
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

	mu     sync.Mutex
	seq    uint64
	closed map[string]uint64 // conversation -> sequence at which its result was posted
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
	gctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	id := p.register(in.ConversationID, cancel)
	p.wg.Go(func() {
		defer p.unregister(in.ConversationID, id)
		if err := p.emit(gctx, in, id); err != nil {
			p.log().Warn("progress: line dropped", "conversation", in.ConversationID, "key", in.FrameKey, "error", err)
		}
	})
	return json.RawMessage(`{"queued":true}`), nil
}

func (p *ProgressEmitter) emit(ctx context.Context, in progressInput, id uint64) error {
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
	if p.closed[in.ConversationID] > id {
		return nil
	}
	return p.Publisher.Publish(ctx, protocol.EphemeralFrame{
		ConversationID: in.ConversationID, Kind: protocol.EphemeralProgress, Key: in.FrameKey, Data: data,
	})
}

func (p *ProgressEmitter) register(conv string, cancel context.CancelFunc) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq++
	if p.live == nil {
		p.live = map[string]map[uint64]context.CancelFunc{}
		p.closed = map[string]uint64{}
	}
	if p.live[conv] == nil {
		p.live[conv] = map[uint64]context.CancelFunc{}
	}
	p.live[conv][p.seq] = cancel
	return p.seq
}

func (p *ProgressEmitter) unregister(conv string, id uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.live[conv][id]; c != nil {
		c()
	}
	delete(p.live[conv], id)
	if len(p.live[conv]) == 0 {
		delete(p.live, conv)
		delete(p.closed, conv)
	}
}

// Close is called when the result of a run is posted. Lines still being written for the
// conversation are cancelled and dropped; a line that was already sent stays sent. Lines of
// a later run are not affected.
func (p *ProgressEmitter) Close(conversationID string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.live[conversationID]) == 0 {
		return // nothing is being written, so there is nothing to hold back
	}
	p.seq++
	p.closed[conversationID] = p.seq
	for _, c := range p.live[conversationID] {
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

func (p *ProgressEmitter) log() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.New(slog.DiscardHandler)
}
