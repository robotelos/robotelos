// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Listener is the one connection of a process that listens for PostgreSQL notifications. The
// commit wake-ups of the Store and the ephemeral frames of the Bus both travel over it, so a
// process holds one listening connection, not one per feature.
//
// The set of channels changes while it runs: a user adds a channel with Add and gets a release
// function, and the connection listens to a channel only while somebody holds it. Add returns
// when the channel is listened to. When the connection fails it reconnects with backoff, listens
// to every held channel again and tells each OnConnect callback, because notifications may have
// been missed meanwhile.
type Listener struct {
	connect func(context.Context) (listenerConn, error)

	mu        sync.Mutex
	refs      map[string]int // channel -> holders
	revision  uint64         // changes when a channel gains its first or loses its last holder
	applied   uint64
	active    map[string]bool // PostgreSQL channels confirmed in the current connection
	changed   chan struct{}
	interrupt context.CancelFunc // ends the wait for a notification so that a command is applied
	connected bool
	handlers  []func(channel, payload string)
	onConnect []func()

	start  sync.Once
	cancel context.CancelFunc
	wg     sync.WaitGroup
	closed bool

	received atomic.Int64 // notifications taken from the connection, for tests and diagnosis
}

var errListenerClosed = errors.New("postgres notification listener is closed")

type listenerConn interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	WaitForNotification(context.Context) (*pgconn.Notification, error)
	IsClosed() bool
	Close(context.Context) error
}

// NewListener returns a Listener that connects to url when it is first used. Close it when the
// process ends.
func NewListener(url string) *Listener {
	return &Listener{connect: func(ctx context.Context) (listenerConn, error) {
		conn, err := pgx.Connect(ctx, url)
		if err != nil {
			return nil, fmt.Errorf("connect notification listener: %w", err)
		}
		return conn, nil
	}, refs: map[string]int{}, changed: make(chan struct{})}
}

// Close stops the connection.
func (l *Listener) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	if !l.closed {
		l.closed = true
		l.signalLocked()
	}
	cancel := l.cancel
	l.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	l.wg.Wait()
}

// Handle registers a function that receives every notification of the channels held, from the
// goroutine that reads the connection: it must not block.
func (l *Listener) Handle(fn func(channel, payload string)) {
	l.mu.Lock()
	l.handlers = append(l.handlers, fn)
	l.mu.Unlock()
	l.begin()
}

// OnConnect registers a function that runs after the first successful reconciliation
// on each connection. Channels added during that reconciliation may still be pending.
// It runs on the goroutine that reads the connection.
func (l *Listener) OnConnect(fn func()) {
	l.mu.Lock()
	l.onConnect = append(l.onConnect, fn)
	l.mu.Unlock()
	l.begin()
}

func (l *Listener) begin() {
	l.start.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			cancel()
			return
		}
		l.cancel = cancel
		l.wg.Add(1)
		l.mu.Unlock()
		go l.run(ctx)
	})
}

// Received is how many notifications the connection has delivered.
func (l *Listener) Received() int64 { return l.received.Load() }

// Add holds a channel and waits until the current connection has applied its interest.
// Cancellation or Close releases the reference and returns an error.
func (l *Listener) Add(ctx context.Context, channel string) (func(), error) {
	release, err := l.hold(ctx, channel)
	if err != nil {
		return release, err
	}
	if err := l.await(ctx, channel, false); err != nil {
		release()
		return func() {}, err
	}
	return release, nil
}

// await waits for this channel, independently of other channels. Durable callers
// can use journal polling when a connection is missing or reconciliation is slow.
func (l *Listener) await(ctx context.Context, channel string, allowPolling bool) error {
	var fallback <-chan time.Time
	for {
		l.mu.Lock()
		connected, ready := l.connected, l.active[channel]
		closed, changed := l.closed, l.changed
		l.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if closed {
			return errListenerClosed
		}
		if ready || (allowPolling && !connected) {
			return nil
		}
		if allowPolling && fallback == nil {
			t := time.NewTimer(unhealthyPoll)
			defer t.Stop()
			fallback = t.C
		}
		select {
		case <-ctx.Done():
		case <-changed:
		case <-fallback:
			return ctx.Err()
		}
	}
}

// hold registers interest locally. Durable readers can poll while it is being applied.
func (l *Listener) hold(ctx context.Context, channel string) (func(), error) {
	l.mu.Lock()
	if err := ctx.Err(); err != nil {
		l.mu.Unlock()
		return func() {}, err
	}
	if l.closed {
		l.mu.Unlock()
		return func() {}, errListenerClosed
	}
	l.refs[channel]++
	if l.refs[channel] == 1 {
		l.revision++
		l.wakeLocked()
	}
	l.mu.Unlock()
	l.begin()
	return sync.OnceFunc(func() { l.release(channel) }), nil
}

func (l *Listener) release(channel string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refs[channel]--
	if l.refs[channel] == 0 {
		delete(l.refs, channel)
		l.revision++
		l.wakeLocked()
	}
}

func (l *Listener) signalLocked() {
	close(l.changed)
	l.changed = make(chan struct{})
}

// Held reports whether somebody holds the channel.
func (l *Listener) Held(channel string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.refs[channel] > 0
}

func (l *Listener) wakeLocked() {
	if l.interrupt != nil {
		l.interrupt()
	}
}

// run keeps the connection, reconnecting with backoff, until ctx ends.
func (l *Listener) run(ctx context.Context) {
	defer l.wg.Done()
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		dialCtx, cancel := context.WithTimeout(ctx, listenerOperationTimeout)
		conn, err := l.connect(dialCtx)
		cancel()
		if err == nil {
			if l.serve(ctx, conn) {
				backoff = 100 * time.Millisecond
			}
			closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			_ = conn.Close(closeCtx)
			cancel()
		}
		if ctx.Err() != nil {
			return
		}
		select {
		case <-time.After(backoff):
			backoff = min(backoff*2, 5*time.Second)
		case <-ctx.Done():
			return
		}
	}
}

const (
	listenerOperationTimeout = 2 * time.Second
	listenerDrainBatch       = 32
)

// reconcile applies the current differences without holding the mutex across SQL.
func (l *Listener) reconcile(ctx context.Context, conn listenerConn) error {
	l.mu.Lock()
	revision := l.revision
	var add, remove []string
	for channel := range l.refs {
		if !l.active[channel] {
			add = append(add, channel)
		}
	}
	for channel := range l.active {
		if l.refs[channel] == 0 {
			// A new holder must wait for another LISTEN if UNLISTEN is already planned.
			delete(l.active, channel)
			remove = append(remove, channel)
		}
	}
	l.mu.Unlock()

	for _, channel := range remove {
		if err := applyInterest(ctx, conn, "UNLISTEN", channel); err != nil {
			return err
		}
	}
	for _, channel := range add {
		if err := applyInterest(ctx, conn, "LISTEN", channel); err != nil {
			return err
		}
	}

	l.mu.Lock()
	if l.closed || ctx.Err() != nil {
		l.mu.Unlock()
		return ctx.Err()
	}
	first := !l.connected
	for _, channel := range add {
		l.active[channel] = true
	}
	l.connected, l.applied = true, revision
	l.signalLocked()
	fns := l.onConnect
	l.mu.Unlock()
	if first {
		for _, fn := range fns {
			fn()
		}
	}
	return nil
}

func applyInterest(ctx context.Context, conn listenerConn, verb, channel string) error {
	opCtx, cancel := context.WithTimeout(ctx, listenerOperationTimeout)
	defer cancel()
	_, err := conn.Exec(opCtx, verb+" "+pgx.Identifier{channel}.Sanitize())
	return err
}

// serve alternates interest reconciliation with notification delivery. pgx buffers
// notifications received during SQL, and returns those buffered items even if the
// wait context is canceled. Bound the drain so steady traffic cannot delay LISTEN.
func (l *Listener) serve(ctx context.Context, conn listenerConn) (wasConnected bool) {
	l.mu.Lock()
	l.active = make(map[string]bool)
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		wasConnected = l.connected
		l.connected = false
		l.active = nil
		l.signalLocked()
		l.mu.Unlock()
	}()

	for ctx.Err() == nil {
		l.mu.Lock()
		if !l.connected || l.applied != l.revision {
			l.mu.Unlock()
			if err := l.reconcile(ctx, conn); err != nil {
				return
			}
			buffered, cancel := context.WithCancel(ctx)
			cancel()
			for i := 0; i < listenerDrainBatch && ctx.Err() == nil; i++ {
				n, err := conn.WaitForNotification(buffered)
				if err != nil {
					if conn.IsClosed() || !errors.Is(err, context.Canceled) {
						return
					}
					break
				}
				l.deliver(n)
			}
			continue
		}
		wctx, cancel := context.WithCancel(ctx)
		l.interrupt = cancel
		l.mu.Unlock()
		n, err := conn.WaitForNotification(wctx)
		l.mu.Lock()
		l.interrupt = nil
		l.mu.Unlock()
		interrupted := wctx.Err() != nil && ctx.Err() == nil
		cancel()
		if err != nil {
			if interrupted && !conn.IsClosed() {
				continue
			}
			return
		}
		l.deliver(n)
	}
	return
}

func (l *Listener) deliver(n *pgconn.Notification) {
	l.mu.Lock()
	fns := l.handlers
	l.mu.Unlock()
	l.received.Add(1)
	for _, fn := range fns {
		fn(n.Channel, n.Payload)
	}
}

// listening reports whether a channel is active in the current generation.
func (l *Listener) listening(channel string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.closed && l.active[channel]
}
