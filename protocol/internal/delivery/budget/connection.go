// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package budget owns bounded delivery resource accounting.
package budget

import "sync/atomic"

// ConnectionQueue accounts estimated live-feed bytes queued for, or being sent
// to, one connection. It is safe for concurrent subscriptions to share.
type ConnectionQueue struct {
	limit int64
	used  atomic.Int64
}

// NewConnectionQueue creates a byte budget. A non-positive limit admits no
// positive reservation; server configuration applies its default before use.
func NewConnectionQueue(limit int) *ConnectionQueue {
	return &ConnectionQueue{limit: int64(limit)}
}

// Reserve charges n bytes if doing so would keep usage within the configured
// limit. Non-positive reservations do not consume budget.
func (q *ConnectionQueue) Reserve(n int) bool {
	if n <= 0 {
		return true
	}
	charge := int64(n)
	for {
		current := q.used.Load()
		if charge > q.limit-current {
			return false
		}
		if q.used.CompareAndSwap(current, current+charge) {
			return true
		}
	}
}

// Release returns a byte charge. It reports false if the aggregate outstanding
// usage is smaller than n, rather than allowing underflow to weaken the
// admission limit. The aggregate counter cannot identify reservation ownership:
// callers remain responsible for releasing each reservation exactly once.
func (q *ConnectionQueue) Release(n int) bool {
	if n <= 0 {
		return true
	}
	charge := int64(n)
	for {
		current := q.used.Load()
		if charge > current {
			return false
		}
		if q.used.CompareAndSwap(current, current-charge) {
			return true
		}
	}
}

// Used reports the current queued and in-flight estimate.
func (q *ConnectionQueue) Used() int64 { return q.used.Load() }
