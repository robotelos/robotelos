// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
)

// The states the agent reports for a secret revocation (docs/architecture/plan-secrets-3b.md, D6 to D8).
const (
	// SecretApplied: the revocation is written where the fleet's engines read it. Only a confirmed write gives it.
	SecretApplied = "APPLIED"
	// SecretUnresolved: the revocation is not known to be written (no revoker, a failed write, or a write whose outcome
	// is unknown).
	SecretUnresolved = "UNRESOLVED"
)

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
	// reported is the last report the control plane took (the stream carried it or the unary call returned).
	reported string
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

// writeSecrets writes the pending revocations that are due, within one time budget for the whole pass
// (Options.RevokePassBudget). Without a revoker it writes nothing. A failed write, or one whose outcome is unknown, stays
// pending and is due again after its own backoff. The pass stops at the first write that runs out of the budget: that
// write and every due write not yet tried stay pending and UNRESOLVED and are due again after their backoff, so a
// database that does not answer holds the loop for one budget per backoff, not one per entry. A write cut off because
// ctx ended is not a result and is due again at once on the next run. Before a pass that writes, the agent says it is
// alive on its observation stream (heartbeatBeforeWrite) unless it sent anything within the floor (a tenth of
// HeartbeatEvery). So a pass can still follow a recent send without a heartbeat and add its budget to a silence: in the
// idle loop with the default options that silence stays under the floor plus the budget plus HeartbeatEvery (21 s); see
// Options.RevokePassBudget for the scope of that bound.
func (a *Agent) writeSecrets(ctx context.Context) {
	rv := a.opts.SecretRevoker
	if rv == nil {
		return
	}
	due := a.dueSecrets(time.Now())
	if len(due) == 0 {
		return
	}
	a.heartbeatBeforeWrite()
	pass, cancel := context.WithTimeout(ctx, a.opts.RevokePassBudget)
	defer cancel()
	failed, timedOut := 0, false
	for i, r := range due {
		if ctx.Err() != nil {
			return
		}
		err := rv.Revoke(pass, r)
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
		}
		if err != nil && ctx.Err() == nil && pass.Err() != nil {
			timedOut = true
			for _, rest := range due[i+1:] { // not tried in this pass: due again after their backoff, not at once
				if p := a.sec.entries[rest]; !p.applied {
					p.nextAt = time.Now().Add(p.backoff)
				}
			}
		}
		a.sec.mu.Unlock()
		if timedOut {
			break
		}
	}
	if failed > 0 {
		// A fixed message: a driver's error text can name the user, database or host.
		a.opts.Logger.WarnContext(ctx, "secret revocations were not written; they are tried again", "count", failed, "pass_timed_out", timedOut)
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

// SecretStatus is a fleet-level report on one revocation: what the agent did with the version it names. It names no
// account; the control plane matches it against what it delivered to this fleet.
type SecretStatus struct {
	Environment string
	SecretRef   string
	VersionID   string
	State       string // SecretApplied or SecretUnresolved
}

// SecretReporter is implemented by a Control that takes secret reports as a unary call of their own (ReportSecrets).
// A report is always the whole set, numbered with the agent's unary epoch and sequence, which the control plane
// requires. A Control without it receives secret states only on the observation stream.
type SecretReporter interface {
	ReportSecretsSeq(ctx context.Context, epoch string, seq int64, reports []SecretStatus) error
}

var _ SecretReporter = (*GRPCControl)(nil)

// ReportSecretsSeq implements SecretReporter. A report without an epoch or with a sequence below 1 is refused here,
// as the control plane would refuse it.
func (g *GRPCControl) ReportSecretsSeq(ctx context.Context, epoch string, seq int64, reports []SecretStatus) error {
	if epoch == "" || seq < 1 {
		return errors.New("a secret report needs an epoch and a sequence of 1 or more")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req := &fleetv1.ReportSecretsRequest{Epoch: epoch, Seq: seq}
	for _, r := range reports {
		state := fleetv1.SecretRevocationState_SECRET_REVOCATION_STATE_UNRESOLVED
		if r.State == SecretApplied {
			state = fleetv1.SecretRevocationState_SECRET_REVOCATION_STATE_APPLIED
		}
		req.Reports = append(req.Reports, &fleetv1.SecretStatus{Environment: r.Environment, SecretRef: r.SecretRef, VersionId: r.VersionID, State: state})
	}
	_, err := g.client.ReportSecrets(ctx, req)
	return err //nolint:wrapcheck // the status is the caller's to inspect, as for the other reports
}

// secretReports is the agent's report on its revocations, one entry per version id in the order first seen. A version
// is APPLIED only when every revocation that names it is (the control plane takes one entry per version).
func (a *Agent) secretReports() []SecretStatus {
	a.sec.mu.Lock()
	defer a.sec.mu.Unlock()
	index := map[string]int{}
	var out []SecretStatus
	for _, r := range a.sec.order {
		state := secretState(a.sec.entries[r])
		if i, ok := index[r.VersionID]; ok {
			if state != SecretApplied {
				out[i].State = state
			}
			continue
		}
		index[r.VersionID] = len(out)
		out = append(out, SecretStatus{Environment: r.Environment, SecretRef: r.SecretRef, VersionID: r.VersionID, State: state})
	}
	return out
}

func secretObject(s SecretStatus) ObservedObject {
	return ObservedObject{Kind: "secret", Name: s.VersionID, Phase: s.State}
}

// reportSecrets sends the secret states on the observation stream, which sends only what changed, or else as the whole
// set in one unary call. Unless force is set, a set equal to the last one sent is not sent again. Nothing is sent while
// the agent knows no revocation, so a control plane without ReportSecrets is never asked.
func (a *Agent) reportSecrets(ctx context.Context, force bool) error {
	reports := a.secretReports()
	if len(reports) == 0 {
		return nil
	}
	key, err := json.Marshal(reports)
	if err != nil {
		return fmt.Errorf("report secret states: %w", err)
	}
	a.sec.mu.Lock()
	same := !force && a.sec.reported == string(key)
	a.sec.mu.Unlock()
	if same {
		return nil
	}
	objs := make([]ObservedObject, 0, len(reports))
	for _, r := range reports {
		objs = append(objs, secretObject(r))
	}
	if !a.observe(ctx, objs, nil) {
		sr, ok := a.control.(SecretReporter)
		if !ok {
			return nil // this control connection has no way to take them
		}
		epoch, seq := a.nextUnarySeq()
		if err := sr.ReportSecretsSeq(ctx, epoch, seq, reports); err != nil {
			return fmt.Errorf("report secret states: %w", err)
		}
	}
	a.sec.mu.Lock()
	a.sec.reported = string(key)
	a.sec.mu.Unlock()
	return nil
}
