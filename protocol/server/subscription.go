// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

// subscription delivers the events of one conversation to one connection, in order, each once.
// One goroutine does the sending. It is in one of two modes:
//
//   - pull: it reads the journal itself, as the delivery loop always did, until it has sent
//     everything up to the position of the conversation's feed. Then it joins the feed.
//   - live: the feed offers it each batch of events, and the goroutine sends what has been queued.
//     When the queue overflows, or an event is missing, it goes back to pull mode from the last
//     sequence it sent. It is never disconnected for it.
type subscription struct {
	se            *session
	convID        string
	participant   string
	f             *feed // nil when no feed could be had: the subscription then only pulls
	sendCtx       context.Context
	resnapshotted bool // guarded by mu
	cancelSend    context.CancelFunc

	// Owned by the sending goroutine.
	sent         uint64 // the sequence of the last event handed to the connection
	sentUpToDate bool   // the connection has been told that it is at the head of what it has
	pullFailures int

	mu         sync.Mutex // protects what follows; taken after the feed's lock, never before
	live       bool
	memberAt   uint64 // the highest journal position at which the participant was read as a member
	removed    bool
	queue      []store.StoredEvent
	queueBytes int
	qtail      uint64 // the last sequence sent or queued, while live
	atHead     bool   // the last batch offered reached the head of the journal
	signal     chan struct{}
}

func newSubscription(se *session, convID string, next uint64, upToDate bool) *subscription {
	parent := se.ctx
	if parent == nil {
		parent = context.Background()
	}
	sendCtx, cancelSend := context.WithCancel(parent)
	return &subscription{
		se: se, convID: convID, participant: se.p.ID,
		sent: next, sentUpToDate: upToDate, signal: make(chan struct{}, 1),
		sendCtx: sendCtx, cancelSend: cancelSend,
	}
}

// eventSize estimates queue accounting as content bytes plus 256 bytes for
// event metadata, identifiers and framing. It is not a heap or wire-byte size.
func eventSize(st store.StoredEvent) int { return len(st.Event.Content) + 256 }

func (sub *subscription) wake() {
	select {
	case sub.signal <- struct{}{}:
	default:
	}
}

func (sub *subscription) isLive() bool {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	return sub.live
}

func (sub *subscription) isRemoved() bool {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	return sub.removed
}

// offer queues the events of a batch that the subscription does not hold yet. It reports whether
// the subscription is still live: a missing event or a full queue sends it back to pulling.
// Called with the feed's lock held.
func (sub *subscription) offer(batch []store.StoredEvent, reachedHead bool) bool {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	if !sub.live {
		return false
	}
	for _, st := range batch {
		if st.Seq <= sub.qtail {
			continue // held already: the subscription read ahead of the feed
		}
		if st.Seq != sub.qtail+1 {
			sub.leaveLocked("gap")
			return false
		}
		n := eventSize(st)
		if len(sub.queue) > 0 && (len(sub.queue) >= feedMaxQueuedEvents || sub.queueBytes+n > sub.se.s.feedQueue) {
			sub.leaveLocked("overflow")
			return false
		}
		if ok, reason := sub.se.reserveDeliveryQueueBytes(n); !ok {
			sub.leaveLocked(reason)
			return false
		}
		sub.queue = append(sub.queue, st)
		sub.queueBytes += n
		sub.qtail = st.Seq
	}
	sub.atHead = reachedHead
	sub.wake()
	return true
}

// seenAsMember records that the journal showed the participant as a member at a position. A
// removal up to there is history: it was followed by a rejoin.
func (sub *subscription) seenAsMember(head uint64) {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	sub.memberAt = max(sub.memberAt, head)
}

// hasUnseenRemoval checks whether a removal is beyond the position at which the participant is
// known to be a member: where the journal was last read, or, while live, the last event the feed
// offered. The caller holds the feed lock.
func (sub *subscription) hasUnseenRemoval(seq uint64) bool {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	known := sub.memberAt
	if sub.live {
		known = max(known, sub.qtail)
	}
	return seq > known
}

// remove ends the subscription because its participant is no longer a member.
func (sub *subscription) remove() {
	sub.mu.Lock()
	queued := sub.queueBytes
	// Cancel while holding the same lock used by sendBatch's removed check. A
	// sender that checked first will observe cancellation at the binding's
	// handoff boundary; a sender checking later will see removed.
	sub.cancelSend()
	sub.removed, sub.live, sub.queue, sub.queueBytes = true, false, nil, 0
	sub.mu.Unlock()
	sub.se.releaseDeliveryQueueBytes(queued)
	sub.wake()
}

// discardQueued releases the portion of the shared connection budget still
// owned by a subscription that is ending. A batch already taken by drain stays
// charged there until its send returns.
func (sub *subscription) discardQueued() {
	sub.mu.Lock()
	queued := sub.queueBytes
	sub.live, sub.queue, sub.queueBytes = false, nil, 0
	sub.mu.Unlock()
	sub.se.releaseDeliveryQueueBytes(queued)
}

// leaveLive sends a live subscription back to pulling.
func (sub *subscription) leaveLive(reason string) {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	if sub.live {
		sub.leaveLocked(reason)
	}
}

func (sub *subscription) leaveLocked(reason string) {
	queued := sub.queueBytes
	sub.live, sub.queue, sub.queueBytes = false, nil, 0
	sub.se.releaseDeliveryQueueBytes(queued)
	sub.se.s.metrics.Count(context.Background(), sub.se.s.metrics.FeedFallbacks, 1, attr(telemetry.KeyReason, reason))
	sub.wake()
}

// run is the sending goroutine.
func (sub *subscription) run(ctx context.Context) {
	parent := ctx
	runCtx, cancelRun := context.WithCancel(ctx)
	stopOnSubCancel := context.AfterFunc(sub.sendCtx, cancelRun)
	defer func() {
		stopOnSubCancel()
		cancelRun()
		sub.cancelSend()
		// A removal cancels sendCtx, and with it runCtx, so any wait or check of the loop can end
		// on the cancellation before it sees the removal. Tell the client on every exit: the notice
		// is sent once and carries only the conversation id, and no send of this goroutine is left.
		if sub.isRemoved() {
			sub.resnapshot(parent)
		}
	}()
	ctx = runCtx
	defer sub.releaseFeed()
	for ctx.Err() == nil {
		if !sub.isLive() && !sub.pull(ctx) {
			return
		}
		// If removal raced with joining the feed, drain observes it before
		// we consider falling back to pulling.
		if !sub.drain(ctx) {
			return
		}
	}
}

func (sub *subscription) releaseFeed() {
	if f := sub.f; f != nil {
		f.leave(sub)
		sub.discardQueued()
		sub.se.s.releaseFeed(f)
		sub.f = nil
	}
}

func (sub *subscription) reacquireFeed(ctx context.Context) {
	if sub.f != nil && !sub.f.isStopped() {
		return
	}
	sub.releaseFeed()
	if f, err := sub.se.s.acquireFeed(ctx, sub.convID); err == nil {
		sub.f = f
		f.register(sub)
	}
}

// pull reads the journal from sub.sent, sends what it finds, and joins the feed when it is at the
// head and has told the connection so. It reports true when it has joined, false when the
// subscription is over.
func (sub *subscription) pull(ctx context.Context) bool {
	s := sub.se.s
	for {
		// A removal cancels the subscription's context, so the removal check comes before the context check.
		if sub.isRemoved() {
			sub.resnapshot(ctx)
			return false
		}
		if ctx.Err() != nil {
			return false
		}
		sub.reacquireFeed(ctx)
		if ctx.Err() != nil || sub.isRemoved() {
			if sub.isRemoved() {
				sub.resnapshot(ctx)
			}
			return false
		}
		if sub.sentUpToDate && sub.f != nil && sub.f.tryJoin(sub, sub.sent) {
			return true
		}
		var batch []store.StoredEvent
		removed := false
		err := s.store.View(ctx, sub.convID, func(r store.Reader) error {
			if sub.se.requireMember(r) != nil {
				removed = true // left or removed: nothing more is delivered
				return nil
			}
			sub.seenAsMember(r.Head()) // before the read ends: the feed may already be handling a removal
			batch = r.Range(sub.sent, feedFetch)
			return nil
		})
		if err != nil {
			if sub.isRemoved() {
				sub.resnapshot(ctx)
				return false
			}
			if !sub.retry(ctx, err) {
				return false
			}
			continue
		}
		sub.pullFailures = 0
		if sub.isRemoved() {
			sub.resnapshot(ctx)
			return false
		}
		if removed {
			sub.resnapshot(ctx)
			return false
		}
		if len(batch) > 0 {
			reachedHead := len(batch) < feedFetch
			if !sub.sendBatch(ctx, batch, reachedHead) {
				if sub.isRemoved() {
					sub.resnapshot(ctx)
				}
				return false
			}
			sub.sentUpToDate = reachedHead
			continue // look again: events may have arrived, or the feed can take over
		}
		if !sub.sentUpToDate {
			if !sub.sendBatch(ctx, nil, true) {
				if sub.isRemoved() {
					sub.resnapshot(ctx)
				}
				return false
			}
			sub.sentUpToDate = true
			continue
		}
		// At the head, told so, and the feed did not take the subscription (there is none, it is
		// behind, or it has stopped): wait for news from the store.
		if err := sub.waitForJournal(ctx); err != nil {
			if sub.isRemoved() {
				sub.resnapshot(ctx)
				return false
			}
			if !sub.retry(ctx, err) {
				return false
			}
		}
	}
}

// waitForJournal also wakes a pulling subscription when its feed stops, even on an idle journal.
func (sub *subscription) waitForJournal(ctx context.Context) error {
	f := sub.f
	if f == nil {
		return sub.se.s.store.Wait(ctx, sub.convID, sub.sent)
	}
	wait, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(f.ctx, cancel)
	defer cancel()
	defer stop()
	err := sub.se.s.store.Wait(wait, sub.convID, sub.sent)
	if f.isStopped() {
		return nil // the pull loop will reacquire
	}
	return err
}

// retry decides what a store error means for a pulling subscription: the end of it (the context
// ended, or the conversation is gone), or a failure to wait out and try again.
func (sub *subscription) retry(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, store.ErrNotFound) {
		return false
	}
	s := sub.se.s
	sub.pullFailures++
	s.log.Warn("subscription: store failure; retrying", "conversation", sub.convID, "failures", sub.pullFailures, "error", err)
	return sleepCtx(ctx, s.backoff(sub.pullFailures))
}

// drain sends what the feed has queued until the subscription leaves live mode, which it reports
// as true so that the caller pulls, or until the subscription is over, which it reports as false.
func (sub *subscription) drain(ctx context.Context) bool {
	for {
		sub.mu.Lock()
		switch {
		case sub.removed:
			sub.mu.Unlock()
			sub.resnapshot(ctx)
			return false
		case !sub.live:
			sub.mu.Unlock()
			return true
		case len(sub.queue) == 0:
			sub.mu.Unlock()
			select {
			case <-sub.signal:
			case <-ctx.Done():
				return false
			}
			continue
		}
		batch, atHead, batchBytes := sub.queue, sub.atHead, sub.queueBytes
		sub.queue, sub.queueBytes = nil, 0
		sub.mu.Unlock()
		sent := sub.sendBatch(ctx, batch, atHead)
		sub.se.releaseDeliveryQueueBytes(batchBytes)
		if !sent {
			if sub.isRemoved() {
				sub.resnapshot(ctx)
			}
			return false
		}
		sub.sentUpToDate = atHead
	}
}

// sendBatch sends the events as pushes of frames, each within a share of the message limit, and
// marks the last push up to date when asked. An empty batch with upToDate sends the marker alone.
// It reports whether the connection took everything.
func (sub *subscription) sendBatch(ctx context.Context, batch []store.StoredEvent, upToDate bool) bool {
	se, s := sub.se, sub.se.s
	// A write that a binding can cancel stops when the caller's context ends or the subscription is removed.
	// It uses sendCtx itself, which a removal cancels before remove returns. A binding may queue the push and
	// return, so the context must outlive this call; a per-batch child canceled on return would drop the push.
	writeCtx := sub.sendCtx
	defer context.AfterFunc(ctx, sub.cancelSend)()
	budget := s.limits.MaxMessageBytes / 4
	var frames []protocol.Frame
	size := 0
	var last uint64
	flush := func(marker bool) bool {
		if len(frames) == 0 && !marker {
			return true
		}
		body, err := json.Marshal(protocol.FramesPush{ConversationID: sub.convID, Frames: frames, UpToDate: marker})
		if err != nil {
			return false
		}
		// Revocation and admission of each transport push are ordered by sub.mu.
		// A previously admitted push may reach the transport after removal.
		sub.mu.Lock()
		removed, canceled := sub.removed, ctx.Err() != nil
		sub.mu.Unlock()
		if canceled {
			return false
		}
		if removed {
			sub.resnapshot(ctx)
			return false
		}
		sent := frames
		frames, size = nil, 0
		if sub.isRemoved() {
			sub.resnapshot(ctx)
			return false
		}
		if se.sendContext(writeCtx, protocol.Push{Push: protocol.PushFrames, Body: body}, false) != nil {
			if sub.isRemoved() { // the removal canceled the blocked write: still tell the client to start over
				sub.resnapshot(ctx)
			}
			return false
		}
		if len(sent) > 0 {
			sub.sent = last
		}
		s.metrics.Count(ctx, s.metrics.StreamFrames, int64(len(sent)), attr(telemetry.KeyTransport, se.transport))
		for _, f := range sent {
			if created, err := time.Parse(time.RFC3339Nano, f.Event.CreatedAt); err == nil {
				s.metrics.Seconds(ctx, s.metrics.DeliveryLag, time.Since(created), attr(telemetry.KeyTransport, se.transport))
			}
		}
		return true
	}
	if len(batch) == 0 {
		return flush(upToDate)
	}
	for i, st := range batch {
		f := protocol.Frame{Type: "frame", Cursor: cursorAt(sub.convID, st.Seq), Event: se.deliver(st)}
		n := eventSize(st)
		if len(frames) > 0 && size+n > budget {
			if !flush(false) {
				return false
			}
		}
		frames = append(frames, f)
		size += n
		last = st.Seq
		if i == len(batch)-1 {
			return flush(upToDate)
		}
	}
	return true
}

// resnapshot tells the client once that its subscription ended by removal. Both the sender that
// notices the removal and the pull loop that sees a canceled write call it, so it is sent only once.
func (sub *subscription) resnapshot(ctx context.Context) {
	sub.mu.Lock()
	already := sub.resnapshotted
	sub.resnapshotted = true
	sub.mu.Unlock()
	if already {
		return
	}
	se := sub.se
	se.s.metrics.Count(ctx, se.s.metrics.Resnapshots, 1, attr(telemetry.KeyReason, "removed"))
	body, _ := json.Marshal(struct {
		ConversationID string `json:"conversation_id"`
	}{sub.convID})
	_ = se.sendContext(se.ctx, protocol.Push{Push: protocol.PushResnapshot, Body: body}, true)
}
