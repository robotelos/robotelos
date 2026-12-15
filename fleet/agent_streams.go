// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

// streamRetryEvery is how long the agent leaves a transport alone after it said it has no stream.
const streamRetryEvery = 5 * time.Minute

// streams is what an agent keeps of the two optional streams of its control connection: the
// revision stream that replaces the long poll, and the observation stream that replaces the unary
// reports. Both are an upgrade and never a requirement: when the connection has no stream, or the
// stream breaks, the agent does what it did before and tries the stream again later.
type streams struct {
	mu sync.Mutex

	// revision stream
	watch        *watchPump
	watchRetryAt time.Time

	// observation stream
	sess         ObserveSession
	seq          int64
	known        map[string]ObservedObject // the latest state of everything observed, by kind/name
	observeRetry time.Time
	lastSend     time.Time

	// unary reports: the epoch of this run of the agent and the sequence of its last report
	unaryEpoch string
	unarySeq   int64
}

func newEpoch() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// watchPump reads a watch stream and keeps only its newest event, because only the newest
// revision matters.
type watchPump struct {
	stream WatchStream
	events chan WatchEvent
	errs   chan error
}

func startPump(s WatchStream) *watchPump {
	p := &watchPump{stream: s, events: make(chan WatchEvent, 1), errs: make(chan error, 1)}
	go func() {
		for {
			ev, err := s.Next()
			if err != nil {
				p.errs <- err
				return
			}
			select {
			case p.events <- ev:
			default:
				select { // replace the unread event by the newer one
				case <-p.events:
				default:
				}
				select {
				case p.events <- ev:
				default:
				}
			}
		}
	}()
	return p
}

func (a *Agent) streamsOn() bool { return !a.opts.DisableStreams }

// nextChange waits up to wait for the revision to go above the accepted one and returns the
// revision it learned of. It is the revision stream when the connection has one, and the long
// poll when it has not or when the stream is broken.
func (a *Agent) nextChange(ctx context.Context, wait time.Duration) (int64, error) {
	w, ok := a.control.(Watcher)
	if !ok || !a.streamsOn() {
		return a.control.WaitRevision(ctx, a.Accepted(), wait)
	}
	a.st.mu.Lock()
	if a.st.watch == nil {
		if time.Now().Before(a.st.watchRetryAt) {
			a.st.mu.Unlock()
			return a.control.WaitRevision(ctx, a.Accepted(), wait)
		}
		s, err := w.Watch(ctx, a.Accepted())
		if err != nil {
			a.st.watchRetryAt = time.Now().Add(a.retryAfter(err))
			a.st.mu.Unlock()
			return a.control.WaitRevision(ctx, a.Accepted(), wait)
		}
		a.st.watch = startPump(s)
	}
	pump := a.st.watch
	a.st.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case ev := <-pump.events:
		if ev.Revision > a.Accepted() {
			return ev.Revision, nil // a change, or a bookmark that shows one was missed
		}
		return a.Accepted(), nil
	case err := <-pump.errs:
		_ = pump.stream.Close()
		a.st.mu.Lock()
		a.st.watch = nil
		a.st.watchRetryAt = time.Now().Add(a.opts.MinBackoff)
		a.st.mu.Unlock()
		return 0, err
	case <-timer.C:
		return a.Accepted(), nil
	case <-ctx.Done():
		return a.Accepted(), ctx.Err()
	}
}

// retryAfter says how long to leave a stream alone after it failed to open.
func (a *Agent) retryAfter(err error) time.Duration {
	if errors.Is(err, ErrNoStream) {
		return streamRetryEvery
	}
	return a.opts.MaxBackoff
}

func releaseObject(r StatusReport) ObservedObject {
	return ObservedObject{
		Kind: "release", Name: r.AccountID + "/" + r.AgentID + "/" + r.Environment,
		Generation: r.Generation, Phase: r.Phase, Digest: r.Digest, Message: r.Message,
		CandidateDigest: r.CandidateDigest, CandidatePercent: r.CandidatePercent,
		EffectiveRevision: r.EffectiveRevision, CandidateEffectiveRevision: r.CandidateEffectiveRevision,
	}
}

func poolObject(p PoolStatus) ObservedObject {
	return ObservedObject{
		Kind: "pool", Name: p.PoolID, Generation: p.ObservedGeneration, Digest: p.SourceDigest,
		ReadyReplicas: p.ReadyReplicas, Conditions: p.Conditions,
	}
}

func objectKey(o ObservedObject) string { return o.Kind + "/" + o.Name }

func sameObject(a, b ObservedObject) bool {
	return a.Kind == b.Kind && a.Name == b.Name && a.Generation == b.Generation && a.Phase == b.Phase && a.Digest == b.Digest &&
		a.Message == b.Message && a.ReadyReplicas == b.ReadyReplicas && a.CandidateDigest == b.CandidateDigest && a.CandidatePercent == b.CandidatePercent &&
		a.EffectiveRevision == b.EffectiveRevision && a.CandidateEffectiveRevision == b.CandidateEffectiveRevision && string(a.Conditions) == string(b.Conditions)
}

// observe records what the agent observes and sends the changes on the observation stream. It
// reports whether the stream carried them; when it did not, the caller sends the unary reports,
// which carry everything. An unchanged object is not sent again.
func (a *Agent) observe(ctx context.Context, upserts []ObservedObject, gone []ObservedObject) bool {
	obs, ok := a.control.(Observer)
	if !ok || !a.streamsOn() {
		return false
	}
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if a.st.known == nil {
		a.st.known = map[string]ObservedObject{}
	}
	var changed, removed []ObservedObject
	for _, o := range upserts {
		if old, seen := a.st.known[objectKey(o)]; !seen || !sameObject(old, o) {
			changed = append(changed, o)
		}
		a.st.known[objectKey(o)] = o
	}
	for _, o := range gone {
		if _, seen := a.st.known[objectKey(o)]; seen {
			removed = append(removed, o)
			delete(a.st.known, objectKey(o))
		}
	}
	if a.st.sess != nil {
		select {
		case <-a.st.sess.Done():
			a.st.sess = nil
		default:
		}
	}
	if a.st.sess == nil {
		if time.Now().Before(a.st.observeRetry) {
			return false
		}
		s, err := obs.Observe(ctx, newEpoch(), "fleet-agent")
		if err != nil {
			a.st.observeRetry = time.Now().Add(a.retryAfter(err))
			return false
		}
		// A new stream starts with the state of the world, which already holds this change.
		all := make([]ObservedObject, 0, len(a.st.known))
		for _, o := range a.st.known {
			all = append(all, o)
		}
		a.st.seq = 1
		if err := s.SendState(a.st.seq, all); err != nil {
			_ = s.Close()
			a.st.observeRetry = time.Now().Add(a.opts.MaxBackoff)
			return false
		}
		a.st.sess, a.st.lastSend = s, time.Now()
		return true
	}
	for _, o := range changed {
		a.st.seq++
		if err := a.st.sess.SendUpsert(a.st.seq, o); err != nil {
			a.breakSession()
			return false
		}
	}
	for _, o := range removed {
		a.st.seq++
		if err := a.st.sess.SendDelete(a.st.seq, o.Kind, o.Name); err != nil {
			a.breakSession()
			return false
		}
	}
	if len(changed)+len(removed) > 0 {
		a.st.lastSend = time.Now()
	}
	return true
}

// breakSession drops an observation stream that failed; the next report opens a new one. The
// caller holds the lock.
func (a *Agent) breakSession() {
	if a.st.sess != nil {
		_ = a.st.sess.Close()
	}
	a.st.sess = nil
}

// reportStatus sends the release statuses on the observation stream, or as a unary report.
func (a *Agent) reportStatus(ctx context.Context, reports []StatusReport) error {
	objs := make([]ObservedObject, 0, len(reports))
	for _, r := range reports {
		objs = append(objs, releaseObject(r))
	}
	if a.observe(ctx, objs, nil) {
		return nil
	}
	if sr, ok := a.control.(SequencedReporter); ok {
		epoch, seq := a.nextUnarySeq()
		return sr.ReportStatusSeq(ctx, epoch, seq, reports)
	}
	return a.control.ReportStatus(ctx, reports)
}

// nextUnarySeq numbers the next unary report: one epoch for the run of the agent, and a sequence that only rises.
func (a *Agent) nextUnarySeq() (string, int64) {
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if a.st.unaryEpoch == "" {
		a.st.unaryEpoch = newEpoch()
	}
	a.st.unarySeq++
	return a.st.unaryEpoch, a.st.unarySeq
}

// reportPools sends the pool status on the observation stream, or as a unary report. A pool that
// is no longer observed is deleted from the observation.
func (a *Agent) reportPools(ctx context.Context, observed []PoolStatus) error {
	objs := make([]ObservedObject, 0, len(observed))
	present := map[string]bool{}
	for _, p := range observed {
		o := poolObject(p)
		objs = append(objs, o)
		present[objectKey(o)] = true
	}
	var gone []ObservedObject
	a.st.mu.Lock()
	for k, o := range a.st.known {
		if o.Kind == "pool" && !present[k] {
			gone = append(gone, o)
		}
	}
	a.st.mu.Unlock()
	if a.observe(ctx, objs, gone) {
		return nil
	}
	if sr, ok := a.control.(SequencedReporter); ok {
		epoch, seq := a.nextUnarySeq()
		return sr.ReportPoolsSeq(ctx, epoch, seq, observed)
	}
	return a.control.ReportPools(ctx, observed)
}

// forget removes a release that the fleet no longer serves from the observation.
func (a *Agent) forget(ctx context.Context, key string) {
	a.observe(ctx, nil, []ObservedObject{{Kind: "release", Name: key}})
}

// heartbeat tells the control plane the agent is alive when it has said nothing for a while.
func (a *Agent) heartbeat() { a.heartbeatAfter(a.opts.HeartbeatEvery) }

// heartbeatBeforeWrite tells the control plane the agent is alive before a pass of writes that may use its whole
// budget. It does not wait for the heartbeat interval, but it sends nothing when the agent sent anything within a tenth
// of it, so writes that fail fast and come due again and again do not flood the stream.
func (a *Agent) heartbeatBeforeWrite() { a.heartbeatAfter(a.opts.HeartbeatEvery / 10) }

// heartbeatAfter sends a heartbeat on the observation stream when the agent has one and has sent nothing for minAge.
func (a *Agent) heartbeatAfter(minAge time.Duration) {
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if a.st.sess == nil || time.Since(a.st.lastSend) < minAge {
		return
	}
	select {
	case <-a.st.sess.Done():
		a.st.sess = nil
		return
	default:
	}
	if err := a.st.sess.SendHeartbeat(); err != nil {
		a.breakSession()
		return
	}
	a.st.lastSend = time.Now()
}

// closeStreams ends both streams when the agent stops.
func (a *Agent) closeStreams() {
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if a.st.watch != nil {
		_ = a.st.watch.stream.Close()
		a.st.watch = nil
	}
	a.breakSession()
}

// streamActive reports whether an observation stream is open.
func (a *Agent) streamActive() bool {
	a.st.mu.Lock()
	defer a.st.mu.Unlock()
	if a.st.sess == nil {
		return false
	}
	select {
	case <-a.st.sess.Done():
		return false
	default:
		return true
	}
}
