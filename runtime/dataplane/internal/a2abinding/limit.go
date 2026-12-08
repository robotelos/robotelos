// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2abinding

import (
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// The limit of an account when the configuration names none: a card is asked for rarely, a burst covers a client that
// opens several agents at once.
const (
	defaultRatePerSecond = 20
	defaultBurst         = 40
	// maxLimiters bounds the accounts remembered; idle ones are dropped first.
	maxLimiters = 10000
	idleAfter   = time.Minute
)

type accountLimit struct {
	l    *rate.Limiter
	seen time.Time
}

// limits holds one token bucket per account, so that one account cannot take the data database from the others. The key is
// the account of the authenticated token, never anything the caller sends.
type limits struct {
	perSecond float64
	burst     int
	now       func() time.Time

	mu       sync.Mutex
	accounts map[string]*accountLimit
}

// newLimits returns nil when the limit is off (perSecond below zero).
func newLimits(perSecond float64, burst int, now func() time.Time) *limits {
	if perSecond < 0 {
		return nil
	}
	if perSecond == 0 {
		perSecond = defaultRatePerSecond
	}
	if burst <= 0 {
		burst = max(defaultBurst, int(perSecond))
	}
	if now == nil {
		now = time.Now
	}
	return &limits{perSecond: perSecond, burst: burst, now: now, accounts: map[string]*accountLimit{}}
}

// allow takes a token of the account. When there is none it returns how long to wait.
func (s *limits) allow(account string) (bool, time.Duration) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[account]
	if !ok {
		if len(s.accounts) >= maxLimiters {
			for k, v := range s.accounts {
				if now.Sub(v.seen) > idleAfter {
					delete(s.accounts, k)
				}
			}
		}
		a = &accountLimit{l: rate.NewLimiter(rate.Limit(s.perSecond), s.burst)}
		s.accounts[account] = a
	}
	a.seen = now
	res := a.l.ReserveN(now, 1)
	if d := res.DelayFrom(now); d > 0 {
		res.CancelAt(now)
		return false, d
	}
	return true, 0
}
