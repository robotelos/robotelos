// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/releasestore"
)

// Channel is the PostgreSQL notification channel on which the data database announces a changed pointer.
// The payload is the key, "<account>/<agent>/<environment>", and nothing else.
const Channel = "robotelos_serving_releases"

// Source reads the active pointer from the database. A *releasestore.Reader is one.
type Source interface {
	AdmitSplit(ctx context.Context, accountID, agentID, environment string) (releasestore.Active, error)
}

// PointerCache keeps the active pointer of each agent and environment for a short time, so that admitting a
// conversation does not read the database every time. It is told when a pointer changes and drops that key;
// when a notification is lost the time to live is the bound. It never serves a pointer older than that, and
// a cache miss reads the database, which is the only authority.
type PointerCache struct {
	source Source
	ttl    time.Duration
	now    func() time.Time

	mu      sync.Mutex
	entries map[string]cached
	// Reads counts reads of the source, for tests and metrics.
	reads int64
}

type cached struct {
	active  releasestore.Active
	expires time.Time
}

// NewPointerCache returns a cache over source (a *releasestore.Reader) that keeps a pointer for ttl.
func NewPointerCache(source Source, ttl time.Duration) (*PointerCache, error) {
	if source == nil || ttl <= 0 {
		return nil, errors.New("a pointer source and a positive time to live are required")
	}
	return &PointerCache{source: source, ttl: ttl, now: time.Now, entries: map[string]cached{}}, nil
}

// AdmitSplit returns the cached pointer, or reads and caches it. An agent that is not active is not cached.
func (p *PointerCache) AdmitSplit(ctx context.Context, accountID, agentID, environment string) (releasestore.Active, error) {
	key := accountID + "/" + agentID + "/" + environment
	p.mu.Lock()
	if c, ok := p.entries[key]; ok && p.now().Before(c.expires) {
		p.mu.Unlock()
		return c.active, nil
	}
	p.mu.Unlock()
	active, err := p.source.AdmitSplit(ctx, accountID, agentID, environment)
	if err != nil {
		return releasestore.Active{}, fmt.Errorf("read the pointer: %w", err)
	}
	p.mu.Lock()
	p.reads++
	p.entries[key] = cached{active: active, expires: p.now().Add(p.ttl)}
	p.mu.Unlock()
	return active, nil
}

// Invalidate drops the cached pointer of a key.
func (p *PointerCache) Invalidate(key string) {
	p.mu.Lock()
	delete(p.entries, key)
	p.mu.Unlock()
}

// Reads returns how many times the source was read.
func (p *PointerCache) Reads() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reads
}

// Listen follows the data database's notifications until ctx ends, dropping the key of each one, and
// reconnects after a failure. While it is not connected nothing is lost: the time to live bounds how long a
// pointer can be stale, and a reconnection drops every entry because a notification may have been missed.
func (p *PointerCache) Listen(ctx context.Context, connString string, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		err := p.listenOnce(ctx, connString)
		if ctx.Err() != nil {
			break
		}
		logger.WarnContext(ctx, "pointer notifications interrupted; entries expire on their time to live", "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
		if backoff *= 2; backoff > 10*time.Second {
			backoff = 10 * time.Second
		}
	}
	return ctx.Err() //nolint:wrapcheck // the context's own error
}

func (p *PointerCache) listenOnce(ctx context.Context, connString string) error {
	conn, err := pgx.Connect(ctx, connString)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	if _, err := conn.Exec(ctx, "LISTEN "+Channel); err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	// A notification between the last connection and this one may have been missed.
	p.mu.Lock()
	clear(p.entries)
	p.mu.Unlock()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return fmt.Errorf("wait for a notification: %w", err)
		}
		p.Invalidate(n.Payload)
	}
}
