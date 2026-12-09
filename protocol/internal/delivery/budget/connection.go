// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package budget owns bounded delivery resource accounting.
package budget

import "sync"

// ConnectionQueue accounts estimated live-feed bytes queued for, or being sent
// to, one connection. It is safe for concurrent subscriptions to share.
type ConnectionQueue struct {
	mu     sync.Mutex
	limit  int64
	used   int64
	parent *ConnectionQueue
}

// NewConnectionQueue creates a byte budget. A non-positive limit admits no
// positive reservation; server configuration applies its default before use.
func NewConnectionQueue(limit int) *ConnectionQueue {
	return &ConnectionQueue{limit: int64(limit)}
}

// NewChildConnectionQueue creates a per-connection budget that also charges a
// process-wide parent budget. A reservation is admitted only when both limits
// have room; callers still release each accepted charge exactly once.
func NewChildConnectionQueue(limit int, parent *ConnectionQueue) *ConnectionQueue {
	return &ConnectionQueue{limit: int64(limit), parent: parent}
}

// Reserve charges n bytes if doing so would keep usage within the configured
// limit. Non-positive reservations do not consume budget.
func (q *ConnectionQueue) Reserve(n int) bool {
	reserved, _ := q.ReserveWithReason(n)
	return reserved
}

// ReserveWithReason reports which aggregate bound rejected n: connection for
// this queue's local cap, process for its shared parent cap, or empty on success.
func (q *ConnectionQueue) ReserveWithReason(n int) (bool, string) {
	if n <= 0 {
		return true, ""
	}
	if q.parent != nil {
		q.parent.mu.Lock()
		defer q.parent.mu.Unlock()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	charge := int64(n)
	if charge > q.limit-q.used {
		return false, "connection_budget"
	}
	if q.parent != nil && charge > q.parent.limit-q.parent.used {
		return false, "process_budget"
	}
	q.used += charge
	if q.parent != nil {
		q.parent.used += charge
	}
	return true, ""
}

// Release returns a byte charge. It reports false if the aggregate outstanding
// usage is smaller than n, rather than allowing underflow to weaken the
// admission limit. The aggregate counter cannot identify reservation ownership:
// callers remain responsible for releasing each reservation exactly once.
func (q *ConnectionQueue) Release(n int) bool {
	if n <= 0 {
		return true
	}
	if q.parent != nil {
		q.parent.mu.Lock()
		defer q.parent.mu.Unlock()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	charge := int64(n)
	if charge > q.used || (q.parent != nil && charge > q.parent.used) {
		return false
	}
	q.used -= charge
	if q.parent != nil {
		q.parent.used -= charge
	}
	return true
}

// Used reports the current queued and in-flight estimate.
func (q *ConnectionQueue) Used() int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.used
}
