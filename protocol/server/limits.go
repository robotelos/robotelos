// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"math"
	"sync"
	"time"
)

// Limits per principal keep one client from taking the server from the others: how many
// connections it may hold, how many conversations one connection may follow, and how fast it may
// send commands. Each subscription is a goroutine and a read loop, and each command is a write
// transaction, so none of the three is free. A negative setting turns its limit off.
//
// Defaults: 20 connections, 100 subscriptions per connection, 20 commands per second with a burst
// of 40 (twice the rate). The numbers are a starting point for a single deployment, not a
// recommendation; the measure of whether they fit is metric robotelos.limit.rejected.
const (
	defaultMaxConnections   = 20
	defaultMaxSubscriptions = 100
	defaultCommandRate      = 20.0
)

type bucket struct {
	tokens float64
	last   time.Time
}

// principalLimits counts what each principal holds and meters its commands. It is safe for
// concurrent use.
type principalLimits struct {
	maxConns, maxSubs int     // zero means no limit
	rate, burst       float64 // a rate of zero or less means no limit
	now               func() time.Time
	sweepAt           int // how many buckets are tolerated before the full idle ones are dropped

	mu      sync.Mutex
	conns   map[string]int
	buckets map[string]*bucket
}

// newPrincipalLimits applies the defaults: zero selects them, a negative number switches the limit
// off. A burst of zero is twice the rate, and at least one token.
func newPrincipalLimits(maxConns, maxSubs int, rate float64, burst int, now func() time.Time) *principalLimits {
	l := &principalLimits{now: now, sweepAt: 1024, conns: map[string]int{}, buckets: map[string]*bucket{}}
	switch {
	case maxConns == 0:
		l.maxConns = defaultMaxConnections
	case maxConns > 0:
		l.maxConns = maxConns
	}
	switch {
	case maxSubs == 0:
		l.maxSubs = defaultMaxSubscriptions
	case maxSubs > 0:
		l.maxSubs = maxSubs
	}
	switch {
	case rate == 0:
		l.rate = defaultCommandRate
	case rate > 0:
		l.rate = rate
	}
	if l.rate > 0 {
		l.burst = float64(burst)
		if burst <= 0 {
			l.burst = math.Max(2*l.rate, 1)
		}
		l.burst = math.Max(l.burst, 1)
	}
	return l
}

// admit counts a connection of the principal, or refuses it when the principal holds the maximum.
// A refused connection is not counted and needs no release.
func (l *principalLimits) admit(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.maxConns > 0 && l.conns[key] >= l.maxConns {
		return false
	}
	l.conns[key]++
	if len(l.buckets) > l.sweepAt {
		l.sweepLocked()
	}
	return true
}

// release ends the count of one connection. Releasing a principal that holds none does nothing.
func (l *principalLimits) release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch n := l.conns[key]; {
	case n > 1:
		l.conns[key] = n - 1
	case n == 1:
		delete(l.conns, key)
	}
}

// allow takes one token from the principal's bucket. When there is none it says how long until
// there is. The bucket is the principal's, shared by all its connections.
func (l *principalLimits) allow(key string) (bool, time.Duration) {
	if l.rate <= 0 {
		return true, 0
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[key]
	if b == nil {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	l.refillLocked(b, now)
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	// round to a microsecond: the division of floating point numbers is not exact
	wait := time.Duration(math.Round((1-b.tokens)/l.rate*1e6)) * time.Microsecond
	return false, wait
}

func (l *principalLimits) refillLocked(b *bucket, now time.Time) {
	if d := now.Sub(b.last); d > 0 {
		b.tokens = math.Min(l.burst, b.tokens+d.Seconds()*l.rate)
		b.last = now
	}
}

// sweepLocked drops the buckets of principals that hold no connection and whose bucket is full
// again: a full bucket is the same as a new one. A bucket that is not full is kept, so that
// disconnecting and reconnecting does not hand back tokens that were just spent.
func (l *principalLimits) sweepLocked() {
	now := l.now()
	for k, b := range l.buckets {
		if l.conns[k] > 0 {
			continue
		}
		l.refillLocked(b, now)
		if b.tokens >= l.burst {
			delete(l.buckets, k)
		}
	}
}

// tracked says how many principals hold connections and how many buckets are kept, for tests and
// for finding a leak.
func (l *principalLimits) tracked() (principals, buckets int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.conns), len(l.buckets)
}

// principalKey is the key under which the limits of a principal are kept: the same ID in
// another account is another principal.
func principalKey(p Principal) string { return p.Account + "\x00" + p.ID }

// retryAfterMs rounds a wait up to whole milliseconds, never less than one, for the protocol
// error that tells a client when to try again.
func retryAfterMs(d time.Duration) int {
	ms := int((d + time.Millisecond - 1) / time.Millisecond)
	return max(ms, 1)
}
