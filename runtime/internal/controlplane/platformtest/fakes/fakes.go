// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package fakes holds the deterministic stand-ins that control plane tests need next to a real
// PostgreSQL: a data plane runtime that records what it was asked to activate and can be
// told to refuse, an infrastructure backend, and a link to the control plane that can be cut.
// No fake here stores control plane state; that always lives in PostgreSQL.
package fakes

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
)

// ErrUnreachable is what a cut Link returns.
var ErrUnreachable = errors.New("control plane unreachable")

// Loaded is a release the fake runtime serves.
type Loaded struct {
	Digest     string
	Generation int64
	// CandidateDigest and CandidatePercent are the split served next to the stable release.
	CandidateDigest  string
	CandidatePercent int
}

// Execution is work started against a release; it keeps that release for its whole life.
type Execution struct {
	Key    string
	Digest string
}

// Runtime is a deterministic data plane runtime.
type Runtime struct {
	mu          sync.Mutex
	loaded      map[string]Loaded
	calls       []string
	reject      map[string]bool
	probeFails  map[string]bool
	failLoads   int
	delay       time.Duration
	unloadFails bool
}

var _ fleet.CandidateRuntime = (*Runtime)(nil)

// ServesCandidates marks the runtime as one that serves a candidate.
func (r *Runtime) ServesCandidates() {}

// NewRuntime returns an empty runtime.
func NewRuntime() *Runtime {
	return &Runtime{loaded: map[string]Loaded{}, reject: map[string]bool{}, probeFails: map[string]bool{}}
}

// RejectDigest makes Load refuse any release with this digest.
func (r *Runtime) RejectDigest(digest string) { r.mu.Lock(); r.reject[digest] = true; r.mu.Unlock() }

// FailProbe makes Probe of key fail (or succeed again).
func (r *Runtime) FailProbe(key string, fail bool) {
	r.mu.Lock()
	r.probeFails[key] = fail
	r.mu.Unlock()
}

// FailNextLoads makes the next n Loads fail.
func (r *Runtime) FailNextLoads(n int) { r.mu.Lock(); r.failLoads = n; r.mu.Unlock() }

// FailUnloads makes Unload fail (or succeed again).
func (r *Runtime) FailUnloads(fail bool) { r.mu.Lock(); r.unloadFails = fail; r.mu.Unlock() }

// SetLoadDelay makes every Load take d.
func (r *Runtime) SetLoadDelay(d time.Duration) { r.mu.Lock(); r.delay = d; r.mu.Unlock() }

// Load implements fleet.Runtime.
func (r *Runtime) Load(ctx context.Context, item fleetsync.Item) error {
	r.mu.Lock()
	delay := r.delay
	r.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, fmt.Sprintf("load %s %s", item.Key(), item.Digest))
	if r.failLoads > 0 {
		r.failLoads--
		return errors.New("runtime unavailable")
	}
	if r.reject[item.Digest] {
		return errors.New("release rejected by the runtime")
	}
	l := Loaded{Digest: item.Digest, Generation: item.Generation}
	if c := item.Candidate; c != nil {
		if r.reject[c.Digest] {
			return errors.New("candidate rejected by the runtime")
		}
		l.CandidateDigest, l.CandidatePercent = c.Digest, c.Percent
	}
	r.loaded[item.Key()] = l
	return nil
}

// Probe implements fleet.Runtime.
func (r *Runtime) Probe(_ context.Context, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, "probe "+key)
	if r.probeFails[key] {
		return errors.New("probe failed")
	}
	if _, ok := r.loaded[key]; !ok {
		return errors.New("nothing loaded for this key")
	}
	return nil
}

// Unload implements fleet.Runtime.
func (r *Runtime) Unload(_ context.Context, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, "unload "+key)
	if r.unloadFails {
		return errors.New("unload failed")
	}
	delete(r.loaded, key)
	return nil
}

// Loaded returns what the runtime serves for key.
func (r *Runtime) Loaded(key string) (Loaded, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	l, ok := r.loaded[key]
	return l, ok
}

// Keys returns the keys the runtime serves, sorted.
func (r *Runtime) Keys() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	keys := make([]string, 0, len(r.loaded))
	for k := range r.loaded {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Calls returns every call so far, in order.
func (r *Runtime) Calls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// StartExecution starts work on whatever release is loaded for key now. The execution keeps
// that release even when a newer one is loaded afterwards, as the data plane does.
func (r *Runtime) StartExecution(key string) (Execution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	l, ok := r.loaded[key]
	if !ok {
		return Execution{}, errors.New("no release is loaded for this key")
	}
	return Execution{Key: key, Digest: l.Digest}, nil
}

// Infra is a deterministic infrastructure backend: it "converges" at once.
type Infra struct {
	mu         sync.Mutex
	pools      []fleetsync.Pool
	failEnsure bool
}

var _ fleet.Infra = (*Infra)(nil)

// NewInfra returns an empty backend.
func NewInfra() *Infra { return &Infra{} }

// FailEnsure makes Ensure fail (or succeed again), as an unreachable Kubernetes API would.
func (i *Infra) FailEnsure(fail bool) { i.mu.Lock(); i.failEnsure = fail; i.mu.Unlock() }

// Ensure implements fleet.Infra.
func (i *Infra) Ensure(_ context.Context, pools []fleetsync.Pool) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.failEnsure {
		return errors.New("infrastructure API unavailable")
	}
	i.pools = append([]fleetsync.Pool(nil), pools...)
	return nil
}

// Observe implements fleet.Infra.
func (i *Infra) Observe(_ context.Context) ([]fleetsync.PoolStatus, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	out := make([]fleetsync.PoolStatus, 0, len(i.pools))
	for _, p := range i.pools {
		out = append(out, fleetsync.PoolStatus{PoolID: p.ID, ObservedGeneration: p.Generation, SourceDigest: p.Digest, ReadyReplicas: p.ReplicasMin})
	}
	return out, nil
}

// Pools returns the pools last projected.
func (i *Infra) Pools() []fleetsync.Pool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append([]fleetsync.Pool(nil), i.pools...)
}

// Link connects an agent to a real coordinator in the same process and can be cut.
type Link struct {
	coord  *fleetsync.Coordinator
	fleet  string
	down   atomic.Bool
	failed atomic.Int32
	// Reports counts the status reports that reached the coordinator.
	Reports atomic.Int64
}

var _ fleet.Control = (*Link)(nil)

// NewLink returns a connection for one authenticated fleet.
func NewLink(coord *fleetsync.Coordinator, fleetID string) *Link {
	return &Link{coord: coord, fleet: fleetID}
}

// SetDown cuts or restores the connection.
func (l *Link) SetDown(down bool) { l.down.Store(down) }

// FailReports makes the next n status reports fail.
func (l *Link) FailReports(n int) { l.failed.Store(int32(n)) }

func (l *Link) check() error {
	if l.down.Load() {
		return ErrUnreachable
	}
	return nil
}

// WaitRevision implements fleet.Control.
func (l *Link) WaitRevision(ctx context.Context, after int64, maxWait time.Duration) (int64, error) {
	if err := l.check(); err != nil {
		return 0, err
	}
	return l.coord.WaitRevision(ctx, l.fleet, after, maxWait)
}

// Snapshot implements fleet.Control.
func (l *Link) Snapshot(ctx context.Context) (fleetsync.Snapshot, error) {
	if err := l.check(); err != nil {
		return fleetsync.Snapshot{}, err
	}
	return l.coord.Snapshot(ctx, l.fleet)
}

// ReportStatus implements fleet.Control.
func (l *Link) ReportStatus(ctx context.Context, reports []fleetsync.StatusReport) error {
	if err := l.check(); err != nil {
		return err
	}
	if l.failed.Load() > 0 {
		l.failed.Add(-1)
		return errors.New("report lost")
	}
	l.Reports.Add(int64(len(reports)))
	return l.coord.ReportStatus(ctx, l.fleet, reports)
}

// ReportPools implements fleet.Control.
func (l *Link) ReportPools(ctx context.Context, reports []fleetsync.PoolStatus) error {
	if err := l.check(); err != nil {
		return err
	}
	return l.coord.ReportPools(ctx, l.fleet, reports)
}

var _ fleet.SequencedReporter = (*Link)(nil)

// ReportStatusSeq implements fleet.SequencedReporter: the same cut and the same loss as ReportStatus, with the order of
// the observation stream.
func (l *Link) ReportStatusSeq(ctx context.Context, epoch string, seq int64, reports []fleetsync.StatusReport) error {
	if err := l.check(); err != nil {
		return err
	}
	if l.failed.Load() > 0 {
		l.failed.Add(-1)
		return errors.New("report lost")
	}
	l.Reports.Add(int64(len(reports)))
	_, err := l.coord.ReportStatusSeq(ctx, l.fleet, epoch, seq, reports)
	return err
}

// ReportPoolsSeq implements fleet.SequencedReporter.
func (l *Link) ReportPoolsSeq(ctx context.Context, epoch string, seq int64, reports []fleetsync.PoolStatus) error {
	if err := l.check(); err != nil {
		return err
	}
	_, err := l.coord.ReportPoolsSeq(ctx, l.fleet, epoch, seq, reports)
	return err
}
