// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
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
	url string

	mu        sync.Mutex
	refs      map[string]int // channel -> holders
	pending   []listenCmd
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

type listenCmd struct {
	listen  bool
	channel string
	done    chan struct{} // closed when applied; nil when nobody waits
}

// NewListener returns a Listener that connects to url when it is first used. Close it when the
// process ends.
func NewListener(url string) *Listener {
	return &Listener{url: url, refs: map[string]int{}}
}

// Close stops the connection.
func (l *Listener) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.closed = true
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

// OnConnect registers a function that runs after every (re)connection, once the held channels are
// listened to. It runs on the goroutine that reads the connection.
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
			cancel()
		}
		l.cancel = cancel
		l.mu.Unlock()
		l.wg.Add(1)
		go l.run(ctx)
	})
}

// Received is how many notifications the connection has delivered.
func (l *Listener) Received() int64 { return l.received.Load() }

// Add holds a channel until the returned function is called. It returns when the channel is
// listened to, or when ctx ends, or after a few seconds if the connection is down (it listens to
// every held channel when it is back).
func (l *Listener) Add(ctx context.Context, channel string) (func(), error) {
	l.begin()
	l.mu.Lock()
	l.refs[channel]++
	var wait chan struct{}
	if l.refs[channel] == 1 && l.connected {
		wait = make(chan struct{})
		l.pending = append(l.pending, listenCmd{listen: true, channel: channel, done: wait})
		l.wakeLocked()
	}
	l.mu.Unlock()
	var once sync.Once
	release := func() { once.Do(func() { l.release(channel) }) }
	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
			release()
			return func() {}, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
	return release, nil
}

func (l *Listener) release(channel string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.refs[channel]--
	if l.refs[channel] > 0 {
		return
	}
	delete(l.refs, channel)
	if l.connected {
		l.pending = append(l.pending, listenCmd{listen: false, channel: channel})
		l.wakeLocked()
	}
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
		conn, err := pgx.Connect(ctx, l.url)
		if err == nil {
			err = l.listenAll(ctx, conn)
		}
		if err == nil {
			backoff = 100 * time.Millisecond
			l.mu.Lock()
			fns := append([]func(){}, l.onConnect...)
			l.mu.Unlock()
			for _, fn := range fns {
				fn()
			}
			l.serve(ctx, conn)
			l.mu.Lock()
			l.connected = false
			l.mu.Unlock()
			_ = conn.Close(context.WithoutCancel(ctx))
		} else if conn != nil {
			_ = conn.Close(context.WithoutCancel(ctx))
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

// listenAll listens to every held channel on a fresh connection and then marks the Listener
// connected. The commands that were waiting are covered by the snapshot.
func (l *Listener) listenAll(ctx context.Context, conn *pgx.Conn) error {
	l.mu.Lock()
	channels := make([]string, 0, len(l.refs))
	for c := range l.refs {
		channels = append(channels, c)
	}
	pending := l.pending
	l.pending = nil
	l.mu.Unlock()
	defer func() {
		for _, c := range pending {
			if c.done != nil {
				close(c.done)
			}
		}
	}()
	for _, c := range channels {
		if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{c}.Sanitize()); err != nil {
			return fmt.Errorf("listen on %s: %w", c, err)
		}
	}
	l.mu.Lock()
	// A channel added after the snapshot is listened to by the commands that arrive from now on.
	l.connected = true
	l.mu.Unlock()
	return nil
}

// serve reads notifications and applies listen and unlisten commands between reads, until the
// connection fails or ctx ends.
func (l *Listener) serve(ctx context.Context, conn *pgx.Conn) {
	for ctx.Err() == nil {
		l.mu.Lock()
		cmds := l.pending
		l.pending = nil
		wctx, cancel := context.WithCancel(ctx)
		if len(cmds) == 0 {
			l.interrupt = cancel
		}
		l.mu.Unlock()
		for _, c := range cmds {
			verb := "UNLISTEN "
			if c.listen {
				verb = "LISTEN "
			}
			_, err := conn.Exec(ctx, verb+pgx.Identifier{c.channel}.Sanitize())
			if c.done != nil {
				close(c.done)
			}
			if err != nil {
				cancel()
				return
			}
		}
		if len(cmds) > 0 {
			cancel()
			continue
		}
		n, err := conn.WaitForNotification(wctx)
		l.mu.Lock()
		l.interrupt = nil
		fns := l.handlers
		l.mu.Unlock()
		interrupted := wctx.Err() != nil && ctx.Err() == nil
		cancel()
		if err != nil {
			if interrupted && !conn.IsClosed() {
				continue // woken to apply a command; the connection is fine
			}
			return
		}
		l.received.Add(1)
		for _, fn := range fns {
			fn(n.Channel, n.Payload)
		}
	}
}

// Connected reports whether the connection is up and listening to the held channels.
func (l *Listener) Connected() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.connected
}
