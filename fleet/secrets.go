// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"sync"
	"time"
)

// The states the agent reports for a secret revocation (docs/architecture/plan-secrets-3b.md, D6 to D8).
const (
	// SecretApplied: the revocation is written where the fleet's engines read it. Only a confirmed write gives it.
	SecretApplied = "APPLIED"
	// SecretUnresolved: the revocation is not known to be written (no revoker, a failed write, or a write whose outcome
	// is unknown).
	SecretUnresolved = "UNRESOLVED"
)

// revokeTimeout bounds one write, so that a database that does not answer cannot hold the agent loop. A write cut off by
// it has an unknown outcome and is tried again.
const revokeTimeout = 30 * time.Second

// SecretRevoker writes a secret revocation where the fleet's engines read it (the fleet's data database). Revoke must be
// idempotent: the agent calls it again for the same revocation after any error, including an error that says the outcome
// is unknown, and only a nil error counts as written. An error must not carry the reference, an id or a value.
type SecretRevoker interface {
	Revoke(ctx context.Context, r SecretRevocation) error
}

// secretEntry is what the agent knows of one revocation.
type secretEntry struct {
	applied bool          // a write was confirmed; never undone
	backoff time.Duration // the wait after the next failure
	nextAt  time.Time     // when the next write is due, while not applied
}

// secretSet is the agent's revocations: everything it took from an accepted snapshot or from its cache since it started.
// It only grows. An entry is pending until a write is confirmed, then applied for good; one that leaves the snapshot is
// kept, because a revocation is never taken back.
type secretSet struct {
	mu      sync.Mutex
	entries map[SecretRevocation]*secretEntry
	order   []SecretRevocation // in the order first seen, for stable reports
}

// takeSecrets adds the revocations of an accepted snapshot to the set. A new one is due at once.
func (a *Agent) takeSecrets(rs []SecretRevocation) {
	a.sec.mu.Lock()
	defer a.sec.mu.Unlock()
	if a.sec.entries == nil {
		a.sec.entries = map[SecretRevocation]*secretEntry{}
	}
	now := time.Now()
	for _, r := range rs {
		if _, ok := a.sec.entries[r]; ok {
			continue
		}
		a.sec.entries[r] = &secretEntry{backoff: a.opts.RevokeMinBackoff, nextAt: now}
		a.sec.order = append(a.sec.order, r)
	}
}

// dueSecrets returns the pending revocations whose write is due at now.
func (a *Agent) dueSecrets(now time.Time) []SecretRevocation {
	a.sec.mu.Lock()
	defer a.sec.mu.Unlock()
	var due []SecretRevocation
	for _, r := range a.sec.order {
		if e := a.sec.entries[r]; !e.applied && !now.Before(e.nextAt) {
			due = append(due, r)
		}
	}
	return due
}

// writeSecrets writes every pending revocation that is due. Without a revoker it writes nothing. A failed write, or one
// whose outcome is unknown, stays pending and is due again after its own backoff; a write cut off because ctx ended is
// neither and is due again at once on the next run.
func (a *Agent) writeSecrets(ctx context.Context) {
	rv := a.opts.SecretRevoker
	if rv == nil {
		return
	}
	failed := 0
	var lastErr error
	for _, r := range a.dueSecrets(time.Now()) {
		if ctx.Err() != nil {
			return
		}
		wctx, cancel := context.WithTimeout(ctx, revokeTimeout)
		err := rv.Revoke(wctx, r)
		cancel()
		a.sec.mu.Lock()
		e := a.sec.entries[r]
		switch {
		case e.applied: // confirmed meanwhile; applied is never left
		case err == nil:
			e.applied = true
		case ctx.Err() != nil: // stopping: not a result
		default:
			e.nextAt = time.Now().Add(e.backoff)
			e.backoff = min(e.backoff*2, a.opts.RevokeMaxBackoff)
			failed++
			lastErr = err
		}
		a.sec.mu.Unlock()
	}
	if failed > 0 {
		// The revoker's errors name no reference, id or value, and neither does this line.
		a.opts.Logger.WarnContext(ctx, "secret revocations were not written; they are tried again", "count", failed, "error", lastErr)
	}
}

// untilSecretDue says how long until the next pending write is due, when there is one and a revoker to write it.
func (a *Agent) untilSecretDue() (time.Duration, bool) {
	if a.opts.SecretRevoker == nil {
		return 0, false
	}
	a.sec.mu.Lock()
	defer a.sec.mu.Unlock()
	var next time.Time
	found := false
	for _, e := range a.sec.entries {
		if !e.applied && (!found || e.nextAt.Before(next)) {
			next, found = e.nextAt, true
		}
	}
	if !found {
		return 0, false
	}
	return time.Until(next), true
}

// SecretStates returns the state of every secret revocation the agent knows: SecretApplied after a confirmed write,
// SecretUnresolved otherwise.
func (a *Agent) SecretStates() map[SecretRevocation]string {
	a.sec.mu.Lock()
	defer a.sec.mu.Unlock()
	out := make(map[SecretRevocation]string, len(a.sec.entries))
	for r, e := range a.sec.entries {
		out[r] = secretState(e)
	}
	return out
}

func secretState(e *secretEntry) string {
	if e.applied {
		return SecretApplied
	}
	return SecretUnresolved
}
