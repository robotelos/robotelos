// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package fleet is the fleet protocol and the process that runs next to a fleet: the agent. It always dials out to the
// control plane, never the other way round. It learns that its desired state changed,
// fetches one verified snapshot, writes it atomically to a local cache before acting on it,
// activates the compiled releases through a RuntimeConfig adapter, projects shared runtime
// pools through an Infra adapter, and reports what it observed. With the control plane
// unreachable it keeps serving the last snapshot it accepted, also after a restart. It never
// writes desired state, never activates a snapshot older than one it accepted, and never
// reports Ready from a delivery acknowledgement: Applied means the data plane verified and
// activated the exact digest, Ready that a probe passed.
package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand"
	"sort"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Control is the control plane as the agent sees it. The in-process coordinator and a gRPC
// client both satisfy it.
type Control interface {
	WaitRevision(ctx context.Context, after int64, maxWait time.Duration) (int64, error)
	Snapshot(ctx context.Context) (Snapshot, error)
	ReportStatus(ctx context.Context, reports []StatusReport) error
	ReportPools(ctx context.Context, reports []PoolStatus) error
}

// Runtime activates compiled releases in the data plane. A release in use by a running
// execution stays pinned by that execution; Load only changes what new work starts on.
type Runtime interface {
	// Load verifies and activates one release, replacing the previous one for the same key.
	Load(ctx context.Context, item Item) error
	// Probe runs a check against the activated release.
	Probe(ctx context.Context, key string) error
	// Unload stops serving the key.
	Unload(ctx context.Context, key string) error
}

// CandidateRuntime is implemented by a Runtime that can serve a candidate release next to the
// stable one. An agent never reports a split applied by a runtime that does not implement it: it
// activates the stable release alone and reports Degraded.
type CandidateRuntime interface {
	Runtime
	// ServesCandidates marks the runtime; it does nothing.
	ServesCandidates()
}

// SequencedReporter is implemented by a Control that reports with an epoch and a sequence number, as the observation
// stream does: the coordinator ignores a report that is not newer than the last it applied in the epoch, removes what is
// no longer in the set, and counts the fleet as alive. A connection that holds no stream (the HTTP/1.1 endpoint) has
// the same meaning this way.
type SequencedReporter interface {
	ReportStatusSeq(ctx context.Context, epoch string, seq int64, reports []StatusReport) error
	ReportPoolsSeq(ctx context.Context, epoch string, seq int64, pools []PoolStatus) error
}

// Infra projects shared runtime pools into the fleet's infrastructure (a Kubernetes custom
// resource, or another backend) and observes them.
type Infra interface {
	Ensure(ctx context.Context, pools []Pool) error
	Observe(ctx context.Context) ([]PoolStatus, error)
}

// Cache keeps the last accepted snapshot across restarts.
type Cache interface {
	Load() (Snapshot, bool, error)
	Store(Snapshot) error
}

// Options tunes the agent loop. The zero value is usable.
type Options struct {
	// WaitTimeout bounds one wait for a revision change (default 30 s).
	WaitTimeout time.Duration
	// ResyncEvery forces a full snapshot comparison even without a revision change, the
	// anti-entropy that does not depend on notifications (default 5 min).
	ResyncEvery time.Duration
	// ObserveEvery is how often the agent re-reads the status of its runtime pools between
	// revisions and reports it when it changed (default 10 s). A pool becomes ready some time
	// after it was projected, and no revision change announces that.
	ObserveEvery time.Duration
	// MinBackoff and MaxBackoff bound the wait after a failure (default 1 s and 30 s).
	MinBackoff, MaxBackoff time.Duration
	Logger                 *slog.Logger
	// HeartbeatEvery is how often an idle agent tells the control plane it is alive on the
	// observation stream (default 10 s).
	HeartbeatEvery time.Duration
	// StreamObserveEvery is how often the agent samples its pools while it has an observation
	// stream (default 2 s). A sample costs nothing on the stream, because only a change is sent,
	// so the control plane learns of a pool becoming ready sooner than ObserveEvery.
	StreamObserveEvery time.Duration
	// LocalResyncEvery is how often the agent re-applies the snapshot it accepted when it cannot
	// reach the control plane: a release that was not activated is tried again, and one whose probe
	// fails is activated again (default 30 s). It needs nothing from the control plane.
	LocalResyncEvery time.Duration
	// DisableStreams makes the agent use the long poll and the unary reports even when its
	// connection can hold streams.
	DisableStreams bool
	// SecretRevoker writes the secret revocations of the snapshot into the fleet's data database. Nil means the fleet
	// has none: every revocation is reported UNRESOLVED, never APPLIED.
	SecretRevoker SecretRevoker
	// RevokeMinBackoff and RevokeMaxBackoff bound the wait before a failed revocation write is tried again
	// (default 1 s and 30 s). The retry runs in the agent loop, whether or not the control plane is reachable.
	RevokeMinBackoff, RevokeMaxBackoff time.Duration
	// RevokePassBudget bounds one pass over the due revocation writes, however many there are, so a database that does
	// not answer holds the agent loop for at most this long. The pass stops at the first write that runs out of it; the
	// rest stay pending and UNRESOLVED and are tried again on their backoff. It defaults to HeartbeatEvery and is never
	// longer. The control plane counts a fleet connected only while it heard from it recently (30 s), so the agent says it
	// is alive on its observation stream right before a pass that writes, unless it sent anything within a tenth of
	// HeartbeatEvery (the floor). The worst case in the idle loop: the agent sent something just under the floor before a
	// pass, so the pass sends no heartbeat; the pass uses its whole budget; the next send comes at the next wake, which
	// is at most min(HeartbeatEvery, WaitTimeout, the time until the next pending write is due) away, that time being the
	// write's current backoff (RevokeMinBackoff, doubling up to RevokeMaxBackoff). The silence is then at most
	// HeartbeatEvery/10 + RevokePassBudget + HeartbeatEvery, 21 s with the defaults. That wake sends when a write is due
	// or when the budget plus the wait reach HeartbeatEvery. With a small budget and a wake shorter than HeartbeatEvery
	// (WaitTimeout or the pool sampling interval below it), that wake can send nothing and the silence can approach
	// HeartbeatEvery plus that wake, up to twice HeartbeatEvery. The apply in Reconcile and the sleep while the control
	// plane is unreachable are not bounded by this.
	RevokePassBudget time.Duration
	// Marks says whether a revision was stored for an agent and environment (ADR 0049, owner decision 2). Once one was,
	// the agent refuses every later item of that key without a revision; a revoke is exempt. Nil means the fleet has no
	// marks; New refuses a RevisionRuntime without them.
	Marks RevisionMarks
}

// RevisionMarks reads the marks the fleet's data database keeps: a mark exists once a revision was stored for the agent
// and environment of key (as Item.Key forms it), and it is never removed. HasMark is read on every apply of an item
// without a revision, so it must read the store, not a copy; an error is treated as a mark.
type RevisionMarks interface {
	HasMark(ctx context.Context, key string) (bool, error)
}

// Applied is what the agent has done with one key.
type Applied struct {
	Generation int64
	Digest     string
	Phase      string
	Message    string
	// CandidateDigest and CandidatePercent are the split the agent applied; empty when it serves
	// no candidate next to the stable release.
	CandidateDigest  string
	CandidatePercent int
	// EffectiveRevision and CandidateEffectiveRevision are the revisions the agent verified for what serves; empty when
	// the item carried none. They are reported only when the runtime stores them (RevisionRuntime).
	EffectiveRevision          string
	CandidateEffectiveRevision string
}

// RevisionRuntime is implemented by a Runtime that stores the effective revisions of the items it loads. An agent
// reports a revision only for such a runtime: a verified revision that was not stored is never reported.
type RevisionRuntime interface {
	Runtime
	// StoresEffectiveRevisions marks the runtime; it does nothing.
	StoresEffectiveRevisions()
}

// Agent reconciles one fleet.
type Agent struct {
	control Control
	rt      Runtime
	infra   Infra
	cache   Cache
	opts    Options

	mu       sync.Mutex
	accepted int64 // revision of the last accepted snapshot
	snapshot Snapshot
	applied  map[string]Applied
	// reportedPools is the last pool status sent, to report only changes between revisions.
	reportedPools string
	st            streams
	sec           secretSet
}

// New constructs an agent. infra and cache may be nil (no pools; no persistence).
func New(control Control, rt Runtime, infra Infra, cache Cache, opts Options) (*Agent, error) {
	if control == nil || rt == nil {
		return nil, errors.New("a control connection and a runtime adapter are required")
	}
	if _, stores := rt.(RevisionRuntime); stores && opts.Marks == nil {
		return nil, errors.New("a runtime that stores effective revisions needs the revision marks")
	}
	if opts.WaitTimeout <= 0 {
		opts.WaitTimeout = 30 * time.Second
	}
	if opts.ResyncEvery <= 0 {
		opts.ResyncEvery = 5 * time.Minute
	}
	if opts.ObserveEvery <= 0 {
		opts.ObserveEvery = 10 * time.Second
	}
	if opts.HeartbeatEvery <= 0 {
		opts.HeartbeatEvery = 10 * time.Second
	}
	if opts.StreamObserveEvery <= 0 {
		opts.StreamObserveEvery = 2 * time.Second
	}
	if opts.LocalResyncEvery <= 0 {
		opts.LocalResyncEvery = 30 * time.Second
	}
	if opts.MinBackoff <= 0 {
		opts.MinBackoff = time.Second
	}
	if opts.MaxBackoff < opts.MinBackoff {
		opts.MaxBackoff = 30 * time.Second
	}
	if opts.RevokeMinBackoff <= 0 {
		opts.RevokeMinBackoff = time.Second
	}
	if opts.RevokeMaxBackoff < opts.RevokeMinBackoff {
		opts.RevokeMaxBackoff = max(30*time.Second, opts.RevokeMinBackoff)
	}
	if opts.RevokePassBudget <= 0 || opts.RevokePassBudget > opts.HeartbeatEvery {
		opts.RevokePassBudget = opts.HeartbeatEvery
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Agent{control: control, rt: rt, infra: infra, cache: cache, opts: opts, applied: map[string]Applied{}}, nil
}

// Accepted returns the revision of the last snapshot the agent accepted.
func (a *Agent) Accepted() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.accepted
}

// State returns what the agent has done with each key.
func (a *Agent) State() map[string]Applied {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]Applied, len(a.applied))
	maps.Copy(out, a.applied)
	return out
}

// Restore applies the cached snapshot, if there is a valid one, without the control plane.
// It is how a restarted agent serves while the control plane is down.
func (a *Agent) Restore(ctx context.Context) error {
	if a.cache == nil {
		return nil
	}
	snap, ok, err := a.cache.Load()
	if err != nil {
		a.opts.Logger.WarnContext(ctx, "ignoring an unreadable snapshot cache", "error", err)
		return nil
	}
	if !ok {
		return nil
	}
	if err := snap.Verify(); err != nil {
		a.opts.Logger.WarnContext(ctx, "ignoring a cached snapshot that does not verify", "error", err)
		return nil
	}
	a.mu.Lock()
	a.accepted, a.snapshot = snap.Revision, snap
	a.mu.Unlock()
	// Revocations first: a revoked version is closed before releases that may refer to it are activated.
	a.takeSecrets(snap.SecretRevocations)
	a.writeSecrets(ctx)
	a.apply(ctx, snap)
	return nil
}

// Reconcile fetches the current snapshot, accepts it if it is not older than the last one,
// persists it, applies it and reports. It is safe to call repeatedly.
func (a *Agent) reconcile(ctx context.Context) error {
	snap, err := a.control.Snapshot(ctx)
	if err != nil {
		return fmt.Errorf("fetch snapshot: %w", err)
	}
	if err := snap.Verify(); err != nil {
		return fmt.Errorf("refusing a snapshot that does not match its digest: %w", err)
	}
	trace.SpanFromContext(ctx).SetAttributes(attrRevision.Int64(snap.Revision), attrItems.Int(len(snap.Items)))
	a.mu.Lock()
	if snap.ControlEpoch == a.snapshot.ControlEpoch && snap.Revision < a.accepted {
		a.mu.Unlock()
		return nil // within one epoch an older snapshot never replaces a newer one; a new epoch is taken whatever its revision
	}
	a.accepted, a.snapshot = snap.Revision, snap
	a.mu.Unlock()
	if a.cache != nil {
		if err := a.cache.Store(snap); err != nil {
			return fmt.Errorf("persist snapshot: %w", err)
		}
	}
	a.takeSecrets(snap.SecretRevocations)
	a.writeSecrets(ctx)
	reports := a.apply(ctx, snap)
	var errs []error
	if err := a.reportStatus(ctx, reports); err != nil {
		errs = append(errs, fmt.Errorf("report status: %w", err))
	}
	if err := a.reportSecrets(ctx, true); err != nil {
		errs = append(errs, err)
	}
	if a.infra != nil {
		if err := a.infra.Ensure(ctx, snap.Pools); err != nil {
			errs = append(errs, fmt.Errorf("project pools: %w", err))
		} else if err := a.observePools(ctx, true); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// observePools reads the pools' status and reports it. Unless force is set, an unchanged
// status is not sent again.
func (a *Agent) observePools(ctx context.Context, force bool) error {
	observed, err := a.infra.Observe(ctx)
	if err != nil {
		return fmt.Errorf("observe pools: %w", err)
	}
	key, err := json.Marshal(observed)
	if err != nil {
		return fmt.Errorf("observe pools: %w", err)
	}
	a.mu.Lock()
	same := !force && a.reportedPools == string(key)
	a.mu.Unlock()
	if same {
		return nil
	}
	if err := a.reportPools(ctx, observed); err != nil {
		return fmt.Errorf("report pools: %w", err)
	}
	a.mu.Lock()
	a.reportedPools = string(key)
	a.mu.Unlock()
	return nil
}

// apply activates what the snapshot asks for and returns the reports to send. A release that
// cannot be activated leaves the previous one in place and is reported Degraded or Blocked.
func (a *Agent) apply(ctx context.Context, snap Snapshot) []StatusReport {
	var reports []StatusReport
	wanted := map[string]bool{}
	items := append([]Item(nil), snap.Items...)
	sort.Slice(items, func(i, j int) bool { return items[i].Key() < items[j].Key() })
	for _, it := range items {
		key := it.Key()
		wanted[key] = true
		it.ControlEpoch = snap.ControlEpoch
		next := a.applyItem(ctx, it)
		a.mu.Lock()
		a.applied[key] = next
		a.mu.Unlock()
		report := StatusReport{
			AccountID: it.AccountID, AgentID: it.AgentID, Environment: it.Environment,
			Generation: next.Generation, Phase: next.Phase, Digest: next.Digest, Message: next.Message,
			CandidateDigest: next.CandidateDigest, CandidatePercent: next.CandidatePercent,
		}
		if _, stores := a.rt.(RevisionRuntime); stores {
			report.EffectiveRevision, report.CandidateEffectiveRevision = next.EffectiveRevision, next.CandidateEffectiveRevision
		}
		reports = append(reports, report)
	}
	a.mu.Lock()
	var gone []string
	for key := range a.applied {
		if !wanted[key] {
			gone = append(gone, key)
		}
	}
	a.mu.Unlock()
	for _, key := range gone { // no longer asked of this fleet (for example its grant was removed)
		if err := a.rt.Unload(ctx, key); err != nil {
			a.opts.Logger.WarnContext(ctx, "unload a release the fleet no longer serves", "key", key, "error", err)
			continue
		}
		a.mu.Lock()
		delete(a.applied, key)
		a.mu.Unlock()
		a.forget(ctx, key)
	}
	return reports
}

func (a *Agent) applyItem(ctx context.Context, it Item) Applied {
	key := it.Key()
	// Read before the short-circuit, so a mark that appeared after the item was applied is seen (ADR 0049, owner decision 2).
	refusal := a.markRefusal(ctx, it)
	a.mu.Lock()
	cur, have := a.applied[key]
	a.mu.Unlock()
	// The short-circuit compares the revisions the agent verified for what serves with the item's, so a rebind at the
	// same generation and digest is applied. A revoke needs no revision.
	sameRevision := cur.EffectiveRevision == it.EffectiveRevision && cur.CandidateEffectiveRevision == it.candidateRevision()
	if refusal == "" && have && cur.Generation == it.Generation && cur.Digest == it.Digest &&
		(cur.Phase == "Ready" && sameRevision || it.State == "REVOKED" && cur.Phase == "Applied") {
		return cur
	}
	ctx, span := otel.Tracer(scope).Start(ctx, "robotelos.fleet.apply", trace.WithAttributes(
		attrAgent.String(it.AgentID), attrEnvironment.String(it.Environment), attrGeneration.Int64(it.Generation), attrState.String(it.State)))
	defer span.End()
	var out Applied
	if refusal != "" {
		out = a.fail(ctx, it, "Degraded", refusal)
	} else {
		out = a.activate(ctx, it)
	}
	span.SetAttributes(attrPhase.String(out.Phase))
	if out.Phase != "Ready" && out.Phase != "Applied" {
		span.SetStatus(codes.Error, out.Message)
	}
	countApplied(ctx, it.Environment, out.Phase)
	return out
}

// markRefusal says why an item without a revision is refused because a revision was stored for its agent and
// environment, or returns "" when it is not. It reads the marks every time, never what this agent applied, so the rule
// holds after a restart. A revoke and an item that carries a revision are not checked; neither is anything without
// marks. A mark that cannot be read refuses the item: the agent cannot tell, so it keeps what serves.
func (a *Agent) markRefusal(ctx context.Context, it Item) string {
	if a.opts.Marks == nil || it.State == "REVOKED" || it.EffectiveRevision != "" {
		return ""
	}
	marked, err := a.opts.Marks.HasMark(ctx, it.Key())
	if err != nil {
		a.opts.Logger.WarnContext(ctx, "the revision mark could not be read", "key", it.Key(), "error", err)
		return "whether a revision was stored for this agent and environment could not be read; an item without one is refused and the previous release stays active"
	}
	if marked {
		return "a revision was stored for this agent and environment; an item without one is refused and the previous release stays active"
	}
	return ""
}

// fail keeps serving the previous release: the observed generation moves, and the digest is the one that serves (the
// previous release's), never the one that was refused.
func (a *Agent) fail(ctx context.Context, it Item, phase, msg string) Applied {
	key := it.Key()
	a.mu.Lock()
	prev := a.applied[key]
	a.mu.Unlock()
	out := Applied{
		Generation: it.Generation, Digest: prev.Digest, Phase: phase, Message: msg,
		EffectiveRevision: prev.EffectiveRevision, CandidateEffectiveRevision: prev.CandidateEffectiveRevision,
	}
	a.opts.Logger.WarnContext(ctx, "release not activated", "key", key, "phase", phase, "message", msg)
	return out
}

// activate loads, verifies and probes one release; it never returns an error: a release that cannot
// be activated leaves the previous one in place and is reported Degraded or Blocked.
func (a *Agent) activate(ctx context.Context, it Item) Applied {
	key := it.Key()
	fail := func(phase, msg string) Applied { return a.fail(ctx, it, phase, msg) }
	if it.State == "REVOKED" {
		if err := a.rt.Unload(ctx, key); err != nil {
			return fail("Degraded", "unload failed: "+err.Error())
		}
		return Applied{Generation: it.Generation, Digest: it.Digest, Phase: "Applied", Message: "revoked and unloaded"}
	}
	// The revisions are recomputed before anything is loaded. A mismatch refuses the whole item, candidate included:
	// the release update is blocked and what served keeps serving (ADR 0049).
	if problem := verifyRevisions(it); problem != "" {
		return fail("Degraded", problem+"; the previous release stays active")
	}
	if err := VerifyDigest([]byte(it.Artifact), it.Digest); err != nil {
		return fail("Degraded", "the artifact does not match its digest; the previous release stays active")
	}
	strategy, err := ReleaseStrategyIn(it.Environment, it.SchemaVersion, []byte(it.Artifact))
	if err != nil {
		return fail("Blocked", err.Error())
	}
	if strategy != "goal_task" {
		return fail("Blocked", fmt.Sprintf("agent strategy %q is not wired for execution", strategy))
	}
	// A candidate that cannot be served never takes the stable release down with it: the agent
	// activates the stable release alone and reports Degraded, with the reason.
	candidateProblem := checkCandidate(it.Environment, it.Candidate)
	if _, ok := a.rt.(CandidateRuntime); !ok && it.Candidate != nil && candidateProblem == "" {
		candidateProblem = "this runtime cannot serve a candidate"
	}
	load := it
	if candidateProblem != "" {
		load.Candidate = nil
	}
	if err := a.rt.Load(ctx, load); err != nil {
		if load.Candidate == nil {
			return fail("Degraded", "the runtime rejected the release: "+err.Error())
		}
		candidateProblem = "the runtime rejected the candidate: " + err.Error()
		load.Candidate = nil
		if err := a.rt.Load(ctx, load); err != nil {
			return fail("Degraded", "the runtime rejected the release: "+err.Error())
		}
	}
	if err := a.rt.Probe(ctx, key); err != nil {
		return fail("Degraded", "the release was activated but its probe failed: "+err.Error())
	}
	out := Applied{Generation: it.Generation, Digest: it.Digest, Phase: "Ready", EffectiveRevision: it.EffectiveRevision}
	if load.Candidate != nil {
		out.CandidateDigest, out.CandidatePercent = load.Candidate.Digest, load.Candidate.Percent
		out.CandidateEffectiveRevision = load.Candidate.EffectiveRevision
	}
	if candidateProblem != "" {
		out.Phase, out.Message = "Degraded", candidateProblem+"; the stable release serves alone"
		a.opts.Logger.WarnContext(ctx, "candidate not activated", "key", key, "message", out.Message)
	}
	return out
}

// verifyRevisions recomputes the effective revisions an item carries and says why they do not hold, or returns "" when
// they do or when the item carries none. With a candidate, both slots carry one or neither does.
func verifyRevisions(it Item) string {
	stable, candidate := it.EffectiveRevision != "", it.candidateRevision() != ""
	if !stable && !candidate {
		return ""
	}
	if it.Candidate != nil && stable != candidate {
		return "only one slot carries an effective revision"
	}
	if !stable {
		return "the candidate carries an effective revision without a stable one"
	}
	if got, err := it.StableRevision(); err != nil || got != it.EffectiveRevision {
		return "the effective revision of the release does not match its connections"
	}
	if it.Candidate != nil {
		if got, err := it.CandidateRevision(); err != nil || got != it.Candidate.EffectiveRevision {
			return "the effective revision of the candidate does not match its connections"
		}
	}
	return ""
}

// checkCandidate says why a candidate cannot be served, or returns "" when it can.
func checkCandidate(environment string, c *Candidate) string {
	if c == nil {
		return ""
	}
	if err := VerifyDigest([]byte(c.Artifact), c.Digest); err != nil {
		return "the candidate does not match its digest"
	}
	strategy, err := ReleaseStrategyIn(environment, c.SchemaVersion, []byte(c.Artifact))
	if err != nil {
		return err.Error()
	}
	if strategy != "goal_task" {
		return fmt.Sprintf("agent strategy %q is not wired for execution", strategy)
	}
	return ""
}

// Run restores the cache, then follows the control plane until ctx ends. A failure is
// retried with backoff and jitter; nothing about serving depends on it succeeding.
func (a *Agent) Run(ctx context.Context) error {
	if err := a.Restore(ctx); err != nil {
		return err
	}
	defer a.closeStreams()
	backoff := a.opts.MinBackoff
	lastSync, lastObserve, lastLocal := time.Time{}, time.Now(), time.Now()
	for ctx.Err() == nil {
		// Pending revocation writes are retried here, on their own backoff, whatever the control plane does.
		a.writeSecrets(ctx)
		if err := a.reportSecrets(ctx, false); err != nil && ctx.Err() == nil {
			a.opts.Logger.WarnContext(ctx, "secret states were not reported", "error", err)
		}
		wait, observeEvery := a.cadence()
		if d, ok := a.untilSecretDue(); ok {
			wait = min(wait, max(d, time.Millisecond))
		}
		due := time.Since(lastSync) >= a.opts.ResyncEvery
		if !due {
			rev, err := a.nextChange(ctx, wait)
			if err != nil {
				if ctx.Err() != nil {
					break
				}
				a.opts.Logger.WarnContext(ctx, "control plane unreachable; serving the last accepted snapshot", "error", err)
				if time.Since(lastLocal) >= a.opts.LocalResyncEvery {
					lastLocal = time.Now()
					a.ReapplyLocal(ctx)
				}
				backoff = sleep(ctx, backoff, a.opts.MaxBackoff)
				continue
			}
			due = rev != a.Accepted() // a lower revision is possible only after a restore: the snapshot says whether its epoch is new
		}
		if !due {
			a.heartbeat()
			if a.infra != nil && time.Since(lastObserve) >= observeEvery {
				lastObserve = time.Now()
				if err := a.observePools(ctx, false); err != nil && ctx.Err() == nil {
					a.opts.Logger.WarnContext(ctx, "pool status was not reported", "error", err)
				}
			}
			continue
		}
		lastObserve = time.Now()
		if err := a.Reconcile(ctx); err != nil {
			if ctx.Err() != nil {
				break
			}
			a.opts.Logger.WarnContext(ctx, "reconcile failed", "error", err)
			backoff = sleep(ctx, backoff, a.opts.MaxBackoff)
			continue
		}
		backoff, lastSync = a.opts.MinBackoff, time.Now()
	}
	return ctx.Err()
}

// sleep waits for a jittered backoff and returns the next one.
func sleep(ctx context.Context, d, limit time.Duration) time.Duration {
	wait := d/2 + time.Duration(rand.Int63n(int64(d/2)+1))
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
	if d *= 2; d > limit {
		d = limit
	}
	return d
}

// cadence says how long one wait may last and how often the pools are sampled. The agent wakes up
// often enough to sample its pools and to say it is alive; with an observation stream sampling is
// cheap, so it is faster.
func (a *Agent) cadence() (wait, observeEvery time.Duration) {
	observeEvery = a.opts.ObserveEvery
	if a.streamActive() && a.opts.StreamObserveEvery < observeEvery {
		observeEvery = a.opts.StreamObserveEvery
	}
	wait = a.opts.WaitTimeout
	if a.infra != nil {
		wait = min(wait, observeEvery)
	}
	return min(wait, a.opts.HeartbeatEvery), observeEvery
}

// ReapplyLocal converges the data plane on the snapshot the agent accepted, with no help from the control
// plane: it is the level-based local loop that keeps working through an outage. A release that is Ready is
// probed again, and one whose probe now fails is forgotten so that it is activated again; anything that was
// not activated is tried again. What it learns is reported when the control plane is back.
func (a *Agent) ReapplyLocal(ctx context.Context) {
	a.mu.Lock()
	snap := a.snapshot
	a.mu.Unlock()
	for _, it := range snap.Items {
		key := it.Key()
		a.mu.Lock()
		cur, have := a.applied[key]
		a.mu.Unlock()
		if !have || cur.Phase != "Ready" {
			continue
		}
		if err := a.rt.Probe(ctx, key); err != nil {
			a.opts.Logger.WarnContext(ctx, "a ready release no longer probes; activating it again", "key", key, "error", err)
			a.mu.Lock()
			delete(a.applied, key)
			a.mu.Unlock()
		}
	}
	a.apply(ctx, snap)
}
