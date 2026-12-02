// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

// revisionChannel is the notification channel that the trigger of fleet_revisions sends on. The
// payload is "<fleet id>:<revision>".
const revisionChannel = "robotelos_fleet_revision"

// defaultSafetyInterval is how often a waiting fleet reads its revision although nothing woke it,
// so that a lost notification costs latency and never correctness.
const defaultSafetyInterval = 15 * time.Second

// hub fans notifications out to waiting fleets. One database connection listens for the whole
// process; each waiting fleet registers a channel under its fleet id and is woken only by
// its own fleet's notifications.
type hub struct {
	mu        sync.Mutex
	waiters   map[string]map[*waiter]struct{}
	connected atomic.Bool
}

// waiter is one WaitRevision call. Its channel holds the latest revision that was announced, or
// zero when the call should read the revision itself.
type waiter struct{ ch chan int64 }

func newHub() *hub { return &hub{waiters: map[string]map[*waiter]struct{}{}} }

func (h *hub) register(fleetID string) *waiter {
	w := &waiter{ch: make(chan int64, 1)}
	h.mu.Lock()
	if h.waiters[fleetID] == nil {
		h.waiters[fleetID] = map[*waiter]struct{}{}
	}
	h.waiters[fleetID][w] = struct{}{}
	h.mu.Unlock()
	return w
}

func (h *hub) unregister(fleetID string, w *waiter) {
	h.mu.Lock()
	delete(h.waiters[fleetID], w)
	if len(h.waiters[fleetID]) == 0 {
		delete(h.waiters, fleetID)
	}
	h.mu.Unlock()
}

// deliver leaves the newest revision in the waiter's channel without ever blocking.
func (w *waiter) deliver(rev int64) {
	select {
	case w.ch <- rev:
		return
	default:
	}
	select { // full: replace what is there by the newer value
	case old := <-w.ch:
		rev = max(rev, old)
	default:
	}
	select {
	case w.ch <- rev:
	default:
	}
}

func (h *hub) notify(fleetID string, rev int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for w := range h.waiters[fleetID] {
		w.deliver(rev)
	}
}

// wakeAll tells every waiter to read its revision itself, for the moments when notifications may
// have been missed: after the listener connected, and after it was lost.
func (h *hub) wakeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ws := range h.waiters {
		for w := range ws {
			w.deliver(0)
		}
	}
}

func parsePayload(p string) (fleetID string, rev int64, ok bool) {
	id, r, found := strings.Cut(p, ":")
	if !found || id == "" {
		return "", 0, false
	}
	rev, err := strconv.ParseInt(r, 10, 64)
	return id, rev, err == nil
}

// StartNotifications starts the coordinator's listener: one database connection that receives the
// revision notifications and wakes the waiting fleets, instead of every fleet reading its revision
// every poll interval. It returns once the connection is listening, or with the reason it could
// not. It runs until ctx ends, reconnects with backoff when the connection is lost, and in the
// meantime waiting falls back to polling, so a lost listener slows a fleet down and never stops it.
func (c *Coordinator) StartNotifications(ctx context.Context) error {
	h := newHub()
	if !c.hub.CompareAndSwap(nil, h) {
		return errors.New("notifications are already started")
	}
	first := make(chan error, 1)
	go c.listen(ctx, h, first)
	select {
	case err := <-first:
		if err != nil {
			c.hub.Store(nil)
			return err
		}
		return nil
	case <-ctx.Done():
		c.hub.Store(nil)
		return fmt.Errorf("start notifications: %w", ctx.Err())
	}
}

func (c *Coordinator) listen(ctx context.Context, h *hub, first chan<- error) {
	logger := slog.Default()
	backoff := 100 * time.Millisecond
	reported := false
	for ctx.Err() == nil {
		err := c.listenOnce(ctx, h, func() {
			if !reported {
				reported = true
				first <- nil
			}
			backoff = 100 * time.Millisecond
		})
		h.connected.Store(false)
		h.wakeAll()
		if ctx.Err() != nil {
			return
		}
		if !reported {
			reported = true
			first <- err
			return // the first attempt failed: the caller decides, nothing runs behind its back
		}
		logger.Warn("the fleet revision listener was lost; waiting falls back to polling until it returns", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 5*time.Second)
	}
}

// listenOnce connects, listens and delivers notifications until the connection fails.
func (c *Coordinator) listenOnce(ctx context.Context, h *hub, connected func()) error {
	conn, err := pgx.ConnectConfig(ctx, c.control.Config().ConnConfig.Copy())
	if err != nil {
		return fmt.Errorf("connect the revision listener: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(ctx, "LISTEN "+revisionChannel); err != nil {
		return fmt.Errorf("listen for revisions: %w", err)
	}
	h.connected.Store(true)
	connected()
	h.wakeAll() // anything that changed before the listener was up is found by reading
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return fmt.Errorf("wait for a revision notification: %w", err)
		}
		if id, rev, ok := parsePayload(n.Payload); ok {
			h.notify(id, rev)
		}
	}
}
