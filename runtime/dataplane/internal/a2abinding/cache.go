// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2abinding

import (
	"context"
	"errors"
	"sync"
	"time"
)

// maxCached bounds the entries of a CachedDirectory. A full cache is emptied: the next requests read the directory again.
const maxCached = 10000

// DefaultCardCacheTTL is how long the gateway lets a card lookup stand. A card that is withdrawn is gone from the
// directory at once and from the callers' view after this time at the latest.
const DefaultCardCacheTTL = 15 * time.Second

type cacheKey struct{ account, name string }

type cacheEntry struct {
	agent   Agent
	found   bool
	expires time.Time
}

// CachedDirectory remembers the answers of a Directory for a short time, found and not found alike, so that a caller who asks
// again and again does not reach the database each time. It never caches a failure, and it keeps accounts apart: the
// account is part of the key, taken from the caller's token as for the Directory itself.
type CachedDirectory struct {
	dir Directory
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	entries map[cacheKey]cacheEntry
}

// NewCachedDirectory wraps dir. A ttl of zero or less returns dir's answers unchanged on every call. now may be nil.
func NewCachedDirectory(dir Directory, ttl time.Duration, now func() time.Time) *CachedDirectory {
	if now == nil {
		now = time.Now
	}
	return &CachedDirectory{dir: dir, ttl: ttl, now: now, entries: map[cacheKey]cacheEntry{}}
}

// Len is the number of entries held, for tests and metrics.
func (c *CachedDirectory) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// PublicAgent implements Directory.
func (c *CachedDirectory) PublicAgent(ctx context.Context, account, name string) (Agent, error) {
	if c.ttl <= 0 {
		return c.dir.PublicAgent(ctx, account, name)
	}
	key := cacheKey{account, name}
	now := c.now()
	c.mu.Lock()
	e, ok := c.entries[key]
	c.mu.Unlock()
	if ok && now.Before(e.expires) {
		if !e.found {
			return Agent{}, ErrAgentNotFound
		}
		return e.agent, nil
	}
	agent, err := c.dir.PublicAgent(ctx, account, name)
	switch {
	case err == nil:
		c.store(key, cacheEntry{agent: agent, found: true, expires: now.Add(c.ttl)})
	case errors.Is(err, ErrAgentNotFound):
		c.store(key, cacheEntry{expires: now.Add(c.ttl)})
	}
	return agent, err
}

func (c *CachedDirectory) store(key cacheKey, e cacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= maxCached {
		clear(c.entries)
	}
	c.entries[key] = e
}
