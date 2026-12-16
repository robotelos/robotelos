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
	"github.com/robotelos/robotelos/protocol/telemetry"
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

const (
	busMaxFrames = 1024
	busMaxBytes  = 4 << 20
	busBatchSize = 128
	busIOTimeout = 2 * time.Second
)

var errBusClosed = errors.New("bus: closed")

// Bus is the PostgreSQL store.InterestBus. Frames travel as notifications and are never
// stored; a subscriber that is not connected misses them, which is the delivery an
// ephemeral frame has.
//
// Two measures keep it cheap, both taken from what DBOS and Centrifuge learned:
//
//   - Sending is coalesced. A notification takes a global lock at commit, so Publish does
//     not send at once. The worker sends bounded batches in admission order.
//   - Listening is by interest. The conversations are spread over a fixed number of
//     channels, and a process listens to a channel only while it watches a conversation
//     on it. A process with no listener for a conversation is not woken for its frames.
type Bus struct {
	db        *sql.DB
	listenURL string
	prefix    string
	shards    int

	// outMu protects the queue and admission to the send goroutine. The
	// outstanding totals include the batch held by an in-flight SQL call.
	outMu     sync.Mutex
	out       []outFrame
	outFrames int
	outBytes  int
	started   bool
	closed    bool
	sendCtx   context.Context
	stopSend  context.CancelFunc
	sendWG    sync.WaitGroup
	metrics   *telemetry.Metrics

	// listening
	lis       *Listener
	ownLis    bool
	mu        sync.Mutex
	interest  map[string]int // conversation -> watchers in this process
	listening bool
}

type outFrame struct{ channel, payload string }

func (f outFrame) bytes() int { return len(f.channel) + len(f.payload) }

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
	b.metrics, _ = telemetry.New(nil)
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

// Publish implements store.EphemeralBus. Overload drops the arriving frame,
// preserving the order of already admitted frames. Overflow and SQL losses
// are counted because a publisher cannot recover a best-effort frame.
func (b *Bus) Publish(ctx context.Context, origin string, f protocol.EphemeralFrame) error {
	if len(origin)+len(f.ConversationID)+len(f.Kind)+len(f.Key)+len(f.Data) > maxNotifyPayload {
		b.recordDrop(ctx, 1, "payload_limit")
		return errors.New("bus: frame fields exceed the notification payload limit")
	}
	raw, err := json.Marshal(busPayload{Origin: origin, Frame: f})
	if err != nil {
		return fmt.Errorf("bus: encode: %w", err)
	}
	if len(raw) > maxNotifyPayload {
		b.recordDrop(ctx, 1, "payload_limit")
		return fmt.Errorf("bus: a frame of %d bytes does not fit in a notification", len(raw))
	}
	channel := b.channel(b.shardOf(f.ConversationID))
	bytes := len(channel) + len(raw)
	b.outMu.Lock()
	switch {
	case b.closed:
		b.outMu.Unlock()
		b.recordDrop(ctx, 1, "closed")
		return errBusClosed
	case b.outFrames == busMaxFrames || b.outBytes+bytes > busMaxBytes:
		b.outMu.Unlock()
		b.recordDrop(ctx, 1, "overflow")
		return nil
	}
	b.out = append(b.out, outFrame{channel: channel, payload: string(raw)})
	b.updateOutstanding(ctx, 1, bytes)
	if !b.started {
		b.started = true
		b.sendWG.Add(1)
		go b.flushLoop()
	}
	b.outMu.Unlock()
	return nil
}

// updateOutstanding is called under outMu.
func (b *Bus) updateOutstanding(ctx context.Context, frames, bytes int) {
	b.outFrames += frames
	b.outBytes += bytes
	b.metrics.Gauge(ctx, b.metrics.EphemeralBusFrames, int64(frames))
	b.metrics.Gauge(ctx, b.metrics.EphemeralBusBytes, int64(bytes))
}

func (b *Bus) recordDrop(ctx context.Context, n int, reason string) {
	b.metrics.Count(ctx, b.metrics.EphemeralBusDropped, int64(n), telemetry.KeyReason.String(reason))
}

func (b *Bus) flushLoop() {
	defer b.sendWG.Done()
	t := time.NewTicker(busFlushEvery)
	defer t.Stop()
	for {
		select {
		case <-b.sendCtx.Done():
			b.drain()
			return
		case <-t.C:
			if b.sendCtx.Err() == nil {
				b.flush(b.sendCtx)
			}
		}
	}
}

// flush sends one bounded batch in admission order. It retains the charges
// while SQL is in flight so a blocked database cannot enlarge the queue.
func (b *Bus) flush(ctx context.Context) bool {
	b.outMu.Lock()
	n := min(len(b.out), busBatchSize)
	batch := b.out[:n:n]
	if n == len(b.out) {
		b.out = nil
	} else {
		b.out = b.out[n:]
	}
	b.outMu.Unlock()
	if n == 0 {
		return false
	}
	channels := make([]string, n)
	payloads := make([]string, n)
	bytes := 0
	for i, f := range batch {
		channels[i], payloads[i] = f.channel, f.payload
		bytes += f.bytes()
	}
	clear(batch)

	// A context whose deadline is already within one SQL timeout (the drain's)
	// is used as is: a second timer with the same deadline could fire first,
	// and the drain loop, still seeing its own context live, would start
	// another batch after its budget. Any other context gets busIOTimeout.
	cctx, cancel := ctx, context.CancelFunc(func() {})
	if d, ok := ctx.Deadline(); !ok || time.Until(d) > busIOTimeout {
		cctx, cancel = context.WithTimeout(ctx, busIOTimeout)
	}
	_, err := b.db.ExecContext(cctx,
		`SELECT pg_notify(t.c, t.p) FROM unnest($1::text[], $2::text[]) WITH ORDINALITY AS t(c, p, o) ORDER BY t.o`,
		pgArray(channels), pgArray(payloads))
	cancel()
	b.outMu.Lock()
	b.updateOutstanding(ctx, -n, -bytes)
	b.outMu.Unlock()
	if err != nil {
		b.recordDrop(ctx, n, "sql_failure")
	}
	return true
}

func (b *Bus) drain() {
	ctx, cancel := context.WithTimeout(context.Background(), busIOTimeout)
	defer cancel()
	for ctx.Err() == nil {
		if !b.flush(ctx) {
			break
		}
	}
	b.outMu.Lock()
	remaining := len(b.out)
	b.out = nil
	b.updateOutstanding(ctx, -remaining, -b.outBytes)
	b.outMu.Unlock()
	if remaining != 0 {
		b.recordDrop(ctx, remaining, "shutdown")
	}
}

// Close stops admission and attempts to flush queued frames within one SQL
// timeout. Listening ends with the context given to Subscribe.
func (b *Bus) Close() error {
	b.outMu.Lock()
	b.closed = true
	b.stopSend()
	b.outMu.Unlock()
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
