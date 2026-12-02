// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// DefaultBusChannel is the prefix of the notification channels ephemeral frames travel on.
// A frame goes to the channel of its conversation's shard: <prefix>_<shard>.
const DefaultBusChannel = "robotelos_ephemeral"

// DefaultBusShards is how many channels the conversations are spread over.
const DefaultBusShards = 64

// maxNotifyPayload is PostgreSQL's limit for a notification payload, less a margin.
const maxNotifyPayload = 7900

// busFlushEvery is how long frames are collected before they are sent in one statement.
const busFlushEvery = 10 * time.Millisecond

// Bus is the PostgreSQL store.InterestBus. Frames travel as notifications and are never
// stored; a subscriber that is not connected misses them, which is the delivery an
// ephemeral frame has.
//
// Two measures keep it cheap, both taken from what DBOS and Centrifuge learned:
//
//   - Sending is coalesced. A notification takes a global lock at commit, so Publish does
//     not send at once; it queues the frame and one statement sends everything queued
//     every few milliseconds, in order.
//   - Listening is by interest. The conversations are spread over a fixed number of
//     channels, and a process listens to a channel only while it watches a conversation
//     on it. A process with no listener for a conversation is not woken for its frames.
type Bus struct {
	db        *sql.DB
	listenURL string
	prefix    string
	shards    int

	// sending
	outMu    sync.Mutex
	out      []outFrame
	sendCtx  context.Context
	stopSend context.CancelFunc
	started  sync.Once
	sendWG   sync.WaitGroup

	// listening
	lis       *Listener
	ownLis    bool
	mu        sync.Mutex
	interest  map[string]int // conversation -> watchers in this process
	listening bool
}

type outFrame struct{ channel, payload string }

var _ store.InterestBus = (*Bus)(nil)

// BusOption configures a Bus.
type BusOption func(*Bus)

// WithBusChannel changes the channel prefix. Channels are shared by the whole database, so
// tests that share a database give each bus its own prefix.
func WithBusChannel(prefix string) BusOption { return func(b *Bus) { b.prefix = prefix } }

// WithBusShards changes how many channels conversations are spread over (at least 1).
func WithBusShards(n int) BusOption { return func(b *Bus) { b.shards = max(n, 1) } }

// NewBus returns a bus. db sends notifications; listenURL is the connection string of the
// dedicated connection that listens (a notification listener cannot use a pool); it may be
// empty for a process that only publishes, such as the engine. Close it to flush what is queued.
func NewBus(db *sql.DB, listenURL string, opts ...BusOption) *Bus {
	b := &Bus{
		db: db, listenURL: listenURL, prefix: DefaultBusChannel, shards: DefaultBusShards,
		interest: map[string]int{},
	}
	for _, o := range opts {
		o(b)
	}
	if b.lis == nil && listenURL != "" {
		b.lis, b.ownLis = NewListener(listenURL), true
	}
	b.sendCtx, b.stopSend = context.WithCancel(context.Background())
	return b
}

func (b *Bus) shardOf(conversationID string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(conversationID))
	return int(h.Sum32() % uint32(b.shards))
}

func (b *Bus) channel(shard int) string { return fmt.Sprintf("%s_%d", b.prefix, shard) }

type busPayload struct {
	Origin string                  `json:"o"`
	Frame  protocol.EphemeralFrame `json:"f"`
}

// Publish implements store.EphemeralBus. It queues the frame; the flush loop sends it
// within a few milliseconds. A frame that cannot be sent is dropped.
func (b *Bus) Publish(_ context.Context, origin string, f protocol.EphemeralFrame) error {
	raw, err := json.Marshal(busPayload{Origin: origin, Frame: f})
	if err != nil {
		return fmt.Errorf("bus: encode: %w", err)
	}
	if len(raw) > maxNotifyPayload {
		return fmt.Errorf("bus: a frame of %d bytes does not fit in a notification", len(raw))
	}
	b.started.Do(func() {
		b.sendWG.Add(1)
		go b.flushLoop()
	})
	b.outMu.Lock()
	b.out = append(b.out, outFrame{channel: b.channel(b.shardOf(f.ConversationID)), payload: string(raw)})
	b.outMu.Unlock()
	return nil
}

func (b *Bus) flushLoop() {
	defer b.sendWG.Done()
	t := time.NewTicker(busFlushEvery)
	defer t.Stop()
	for {
		select {
		case <-b.sendCtx.Done():
			b.flush(context.Background())
			return
		case <-t.C:
			b.flush(b.sendCtx)
		}
	}
}

// flush sends everything queued in one statement, in order. A failed batch is dropped.
func (b *Bus) flush(ctx context.Context) {
	b.outMu.Lock()
	batch := b.out
	b.out = nil
	b.outMu.Unlock()
	if len(batch) == 0 {
		return
	}
	channels := make([]string, len(batch))
	payloads := make([]string, len(batch))
	for i, f := range batch {
		channels[i], payloads[i] = f.channel, f.payload
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, _ = b.db.ExecContext(cctx,
		`SELECT pg_notify(t.c, t.p) FROM unnest($1::text[], $2::text[]) WITH ORDINALITY AS t(c, p, o) ORDER BY t.o`,
		pgArray(channels), pgArray(payloads))
}

// Close sends what is queued and stops the sending. Listening ends with the context given
// to Subscribe.
func (b *Bus) Close() error {
	b.stopSend()
	b.sendWG.Wait()
	if b.ownLis {
		b.lis.Close()
	}
	return nil
}

// Watch implements store.InterestBus. It returns when the interest is in force, that is,
// when the channel of the conversation's shard is listened to.
func (b *Bus) Watch(ctx context.Context, conversationID string) (func(), error) {
	if b.lis == nil {
		return func() {}, errors.New("bus: no listener: this bus can only publish")
	}
	b.mu.Lock()
	b.interest[conversationID]++
	b.mu.Unlock()
	var once sync.Once
	drop := func() {
		once.Do(func() {
			b.mu.Lock()
			b.interest[conversationID]--
			if b.interest[conversationID] <= 0 {
				delete(b.interest, conversationID)
			}
			b.mu.Unlock()
		})
	}
	release, err := b.lis.Add(ctx, b.channel(b.shardOf(conversationID)))
	if err != nil {
		drop() // the interest was counted before the wait; give it back
		return func() {}, err
	}
	return func() { release(); drop() }, nil
}

// Subscribe implements store.EphemeralBus: it delivers the frames of the watched
// conversations. The listener keeps the connection and reconnects with backoff when it fails;
// frames published meanwhile are lost, as an ephemeral frame may be.
func (b *Bus) Subscribe(ctx context.Context, deliver func(origin string, f protocol.EphemeralFrame)) error {
	if b.lis == nil {
		return errors.New("bus: no listen URL: this bus can only publish")
	}
	b.mu.Lock()
	if b.listening {
		b.mu.Unlock()
		return errors.New("bus: already subscribed")
	}
	b.listening = true
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.listening = false
		b.mu.Unlock()
	}()
	b.lis.Handle(func(channel, payload string) {
		if !strings.HasPrefix(channel, b.prefix+"_") {
			return
		}
		var m busPayload
		if json.Unmarshal([]byte(payload), &m) != nil {
			return
		}
		b.mu.Lock()
		interested := b.interest[m.Frame.ConversationID] > 0 && b.listening
		b.mu.Unlock()
		if interested {
			deliver(m.Origin, m.Frame)
		}
	})
	<-ctx.Done()
	return nil
}

// WithBusListener shares a listening connection, such as the Store's, so that the process holds
// one. The caller closes it.
func WithBusListener(l *Listener) BusOption { return func(b *Bus) { b.lis = l } }
