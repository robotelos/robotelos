// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package usagegate is the data plane's side of the hard stop (ADR 0038, slice S6): a small table of the accounts and members that
// may not spend, which the control plane keeps fresh, and a usage.Gate that reads it before each model call. The data plane never
// asks the meter (ADR 0038 point 2).
//
// The gate accepts overshoot and fails open. It refuses only what the last state names; it cannot know what was spent since. A
// state older than the bound is not trusted in either direction: the call runs, and the caller counts it so an operator is alerted.
package usagegate

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol/usage"
)

// ErrNoState is returned before the first state arrived; ErrStale when the state is older than the bound. Neither is a refusal.
var (
	ErrNoState = errors.New("usagegate: no limit state has arrived yet")
	ErrStale   = errors.New("usagegate: the limit state is older than its bound")
)

// AccountLimit is what stops an account. Reason is empty when the account itself may spend; BlockedMembers are the members who
// used up their budget, and only they are refused.
type AccountLimit struct {
	Reason         string
	BlockedMembers []string
}

// Limits is the whole state: an account that is not in the map has no limit.
type Limits struct {
	Accounts map[string]AccountLimit
}

// Table holds the latest Limits. Replace swaps it whole, so a lifted limit leaves with it.
type Table struct {
	mu       sync.RWMutex
	accounts map[string]AccountLimit
	loaded   bool
	at       time.Time
	born     time.Time // when the table started: the age of a feed that never delivered
	maxAge   time.Duration
	now      func() time.Time
}

var _ usage.Gate = (*Table)(nil)

// New returns a table that distrusts a state older than maxAge; zero or less selects ten minutes.
func New(maxAge time.Duration) *Table {
	if maxAge <= 0 {
		maxAge = 10 * time.Minute
	}
	t := &Table{maxAge: maxAge, now: time.Now}
	t.born = t.now()
	return t
}

// Replace installs a new state computed just now. It copies what it is given.
func (t *Table) Replace(l Limits) { t.ReplaceAt(l, t.now()) }

// ReplaceAt installs a new state that the control plane computed at the given time. The state ages from that time, so a feed that
// stopped copying shows as an old state and not as a fresh one.
func (t *Table) ReplaceAt(l Limits, computedAt time.Time) {
	accounts := make(map[string]AccountLimit, len(l.Accounts))
	for id, a := range l.Accounts {
		accounts[id] = AccountLimit{Reason: a.Reason, BlockedMembers: slices.Clone(a.BlockedMembers)}
	}
	t.mu.Lock()
	t.accounts, t.loaded, t.at = accounts, true, computedAt
	t.mu.Unlock()
}

// Age says how old the state is, for an alert on a feed that stopped. Before the first state it is the time since the table
// started and the second result is false, so a feed that never delivered still ages. It is never negative: a control plane clock
// ahead of this one reads as zero.
func (t *Table) Age() (time.Duration, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	from, ok := t.at, t.loaded
	if !ok {
		from = t.born
	}
	return max(t.now().Sub(from), 0), ok
}

// Admit refuses an origin whose account is blocked, or whose member used up the budget; every other origin is admitted. A call with
// no origin or no account names nobody and is admitted.
func (t *Table) Admit(_ context.Context, o *usage.Origin) error {
	if o == nil || o.AccountID == "" {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	switch {
	case !t.loaded:
		return ErrNoState
	case t.now().Sub(t.at) > t.maxAge:
		return ErrStale
	}
	a, ok := t.accounts[o.AccountID]
	if !ok {
		return nil
	}
	if a.Reason != "" {
		return &usage.LimitError{Reason: a.Reason}
	}
	if o.MemberID != "" && slices.Contains(a.BlockedMembers, o.MemberID) {
		return &usage.LimitError{Reason: usage.ReasonMemberBudget}
	}
	return nil
}
