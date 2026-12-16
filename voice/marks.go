// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

const (
	// heardWait bounds the sending of one heard marker, and how long the person's turn waits for markers in all.
	heardWait = 2 * time.Second
	// markMemory bounds the messages whose marker state a session remembers, and the messages played in full whose choice is not known.
	markMemory = 256
)

// markState is what became of the marker of a message.
type markState int

const (
	markPending markState = iota // not sent yet, or no answer yet: unknown
	markSent
	markFailed
)

// ending is how a message left the session's speech, and so which marker it gets.
type ending int

const (
	endedQuietly ending = iota // the session ended before the message reached the playout: no marker
	endedCut                   // interrupted, dropped, its synthesis or playback failed, or the call ended or nobody listened: a marker of what was played
	endedInFull                // synthesized and played out: a marker only if it is a choice question (ADR 0038 M6)
)

type markJob struct {
	eventID string
	epoch   uint64 // of the message; a turn of a later epoch waits for it
	heard   protocol.HeardContent
	// spoke is set for an approval question played in full (ADR 0038 M14): the marker gets spoke_before_end for the window from
	// spokeFrom to notBefore, and is not sent before notBefore.
	spoke     bool
	spokeFrom time.Time
	notBefore time.Time
}

type markedMessage struct {
	eventID string
	state   markState
}

// playedInFull is a message played in full that is not known to be a choice question; it gets its marker if its choice becomes known.
type playedInFull struct {
	m      spoken
	played time.Duration
}

// heardMarks sends the heard markers of a session, with or without barge-in, one at a time, and lets the person's turn wait for them
// (ADR 0038 M12). A message gets a marker when it is cut off (interrupted, dropped, not spoken to its end, or cut by the end of the
// call), and when it is a choice question played in full; every event ID gets one marker at most. A message counts from the moment it
// is stamped (stampEpoch) until it is settled: played out, cut off, or dropped as the session ends. After an interrupt every message stamped before it is settled soon,
// so a turn waits for those and for their markers. A message also counts as speaking, by its event ID, from the moment it is read
// until it is settled, so that an answer can wait for the marker of its question.
//
// Locks are taken in the order Session.choicesMu, Session.mu, heardMarks.mu; heardMarks takes no other lock.
type heardMarks struct {
	conv Conversation
	log  *slog.Logger
	wake chan struct{}

	mu        sync.Mutex
	changed   chan struct{}       // closed and replaced at every change
	open      map[uint64]int      // stamped and not yet settled messages, by epoch
	speaking  map[string]struct{} // event IDs of the messages read and not yet settled
	questions []string            // the question messages of the open choices, as last read
	full      []playedInFull      // the latest messages played in full that are not known questions, oldest first
	queue     []markJob           // markers to send; the first is being sent
	marked    []markedMessage     // the latest messages given a marker, oldest first
	approvals []string            // the approval questions read whose marker is not yet sent or failed, oldest first

	// watch tells whether the person spoke while an approval question played; feature whether the server takes spoke_before_end.
	// Both are set before run.
	watch   *speechWatch
	feature func() bool
}

func newHeardMarks(conv Conversation, log *slog.Logger) *heardMarks {
	return &heardMarks{
		conv: conv, log: log, wake: make(chan struct{}, 1), changed: make(chan struct{}), open: map[uint64]int{}, speaking: map[string]struct{}{},
	}
}

// reading counts the message id as speaking from the moment it is read, before the choices are read for it. An approval question
// (ADR 0038 M14) is also kept until its marker is sent or failed, so that a turn waits for it. h is nil before Run.
func (h *heardMarks) reading(id string, approval bool) {
	if h == nil || id == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.speaking[id] = struct{}{}
	if approval && !slices.Contains(h.approvals, id) {
		if len(h.approvals) == markMemory {
			h.approvals = slices.Delete(h.approvals, 0, 1)
		}
		h.approvals = append(h.approvals, id)
	}
	h.changedLocked()
}

// forgetApprovalLocked ends the wait of the turns for the approval question id.
func (h *heardMarks) forgetApprovalLocked(id string) {
	h.approvals = slices.DeleteFunc(h.approvals, func(a string) bool { return a == id })
}

// approvalsPending are the approval questions read whose marker is neither sent nor failed.
func (h *heardMarks) approvalsPending() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.approvals)
}

// notSpoken ends the count of a message read but neither spoken nor marked.
func (h *heardMarks) notSpoken(id string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.speaking, id)
	h.forgetApprovalLocked(id)
	h.changedLocked()
}

// opened counts a message stamped with epoch.
func (h *heardMarks) opened(epoch uint64) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.open[epoch]++
}

// settled ends the count of a message and queues its marker, if how calls for one; played is what of it was heard.
func (h *heardMarks) settled(m spoken, how ending, played time.Duration) {
	h.settledPlayed(m, how, played, time.Time{}, time.Time{})
}

// settledPlayed is settled with the times the message's playout began and ended. An approval question, or a question that asks to
// confirm a guess, played in full gets a marker with spoke_before_end for the window from start to end plus spokeMargin, sent once that window is over (ADR 0038 M14).
func (h *heardMarks) settledPlayed(m spoken, how ending, played time.Duration, start, end time.Time) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.open[m.epoch]--
	if h.open[m.epoch] <= 0 {
		delete(h.open, m.epoch)
	}
	delete(h.speaking, m.eventID)
	switch {
	case how == endedInFull && (m.approval || m.confirm):
		h.queueJobLocked(m, markJob{
			eventID: m.eventID, epoch: m.epoch, heard: estimateHeard(m.text, played, true),
			spoke: true, spokeFrom: start, notBefore: end.Add(spokeMargin),
		})
	case how == endedQuietly:
		h.forgetApprovalLocked(m.eventID)
	case how == endedCut:
		h.queueLocked(m, played, false)
	case how == endedInFull && slices.Contains(h.questions, m.eventID):
		h.queueLocked(m, played, true)
	case how == endedInFull:
		h.rememberFullLocked(playedInFull{m: m, played: played})
	}
	h.changedLocked()
}

// cutUnstamped gives a message that was dropped before it was stamped its marker, with nothing played; turns of an epoch after
// m.epoch wait for it.
func (h *heardMarks) cutUnstamped(m spoken) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.speaking, m.eventID)
	h.queueLocked(m, 0, false)
	h.changedLocked()
}

// questionsOpen takes the question messages of the open choices. A question already played in full gets its marker now.
func (h *heardMarks) questionsOpen(ids []string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.questions = slices.Clone(ids)
	h.full = slices.DeleteFunc(h.full, func(p playedInFull) bool {
		if !slices.Contains(ids, p.m.eventID) {
			return false
		}
		h.queueLocked(p.m, p.played, true)
		return true
	})
	h.changedLocked()
}

// queueLocked queues the marker of a message with an event ID, once per ID; full is a message played in full.
func (h *heardMarks) queueLocked(m spoken, played time.Duration, full bool) {
	h.queueJobLocked(m, markJob{eventID: m.eventID, epoch: m.epoch, heard: estimateHeard(m.text, played, full)})
}

// queueJobLocked queues the marker job of the message m, once per event ID.
func (h *heardMarks) queueJobLocked(m spoken, job markJob) {
	if m.eventID == "" || h.indexLocked(m.eventID) >= 0 {
		h.forgetApprovalLocked(m.eventID) // it has its marker already, or gets none
		return
	}
	if len(h.marked) == markMemory {
		h.marked = slices.Delete(h.marked, 0, 1)
	}
	h.marked = append(h.marked, markedMessage{eventID: m.eventID})
	h.queue = append(h.queue, job)
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func (h *heardMarks) rememberFullLocked(p playedInFull) {
	if p.m.eventID == "" || h.indexLocked(p.m.eventID) >= 0 {
		return
	}
	if len(h.full) == markMemory {
		h.full = slices.Delete(h.full, 0, 1)
	}
	h.full = append(h.full, p)
}

func (h *heardMarks) indexLocked(id string) int {
	return slices.IndexFunc(h.marked, func(c markedMessage) bool { return c.eventID == id })
}

func (h *heardMarks) changedLocked() {
	close(h.changed)
	h.changed = make(chan struct{})
}

// run sends the markers until ctx ends. The end of ctx does not cancel a marker on its way: that keeps its own limit of heardWait, which
// ends within the limit flush is given. The markers still queued then are sent by flush.
func (h *heardMarks) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.wake:
		}
		for job, ok := h.head(); ok && ctx.Err() == nil; job, ok = h.head() {
			if !due(ctx, job.notBefore) {
				return // flush sends it
			}
			h.sent(job.eventID, h.send(context.WithoutCancel(ctx), job))
		}
	}
}

// due waits until at, and reports false when ctx ended first.
func due(ctx context.Context, at time.Time) bool {
	wait := time.Until(at)
	if wait <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// flush sends the markers still queued when the session has ended, among them those of the messages the end of the call cut, all
// within ctx. A marker whose turn comes after ctx ended is not sent, and is logged.
func (h *heardMarks) flush(ctx context.Context) {
	for job, ok := h.head(); ok; job, ok = h.head() {
		due(ctx, job.notBefore) // an approval question's window is over first, within ctx
		if err := ctx.Err(); err != nil {
			h.log.Warn("voice: the heard marker could not be sent before the session ended", "event", job.eventID, "error", err)
			h.sent(job.eventID, err)
			continue
		}
		h.sent(job.eventID, h.send(ctx, job))
	}
}

func (h *heardMarks) head() (markJob, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.queue) == 0 {
		return markJob{}, false
	}
	return h.queue[0], true
}

func (h *heardMarks) send(ctx context.Context, job markJob) error {
	limit, heard := heardWait, job.heard
	if job.spoke {
		// The turn waits heardWait at most, and the margin has passed since the playout end: the send gets the rest.
		limit = heardWait - spokeMargin
		if h.feature != nil && h.feature() {
			heard.SpokeBeforeEnd = h.watch.judge(job.spokeFrom, job.notBefore)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	err := h.conv.MarkHeard(ctx, job.eventID, heard)
	if err != nil && !errors.Is(ctx.Err(), context.Canceled) {
		h.log.Warn("voice: the heard marker could not be sent", "event", job.eventID, "error", err)
	}
	return err
}

// sent records the outcome of the first marker of the queue. A failed marker is not sent again (ADR 0038 M12).
func (h *heardMarks) sent(id string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.queue = slices.Delete(h.queue, 0, 1)
	h.forgetApprovalLocked(id)
	if i := h.indexLocked(id); i >= 0 {
		h.marked[i].state = markSent
		if err != nil {
			h.marked[i].state = markFailed
		}
	}
	h.changedLocked()
}

// wait returns when every message stamped before epoch is settled and its marker is sent or failed, or when ctx ends; the caller sets
// the limit on ctx.
func (h *heardMarks) wait(ctx context.Context, epoch uint64) {
	h.waitUntil(ctx, func() bool { return h.settledBeforeLocked(epoch) })
}

// waitFor returns when none of the messages ids is speaking and none has a marker that is still unknown, or when ctx ends.
func (h *heardMarks) waitFor(ctx context.Context, ids []string) {
	h.waitUntil(ctx, func() bool { return !slices.ContainsFunc(ids, h.pendingLocked) })
}

func (h *heardMarks) waitUntil(ctx context.Context, done func() bool) {
	for {
		h.mu.Lock()
		ok, changed := done(), h.changed
		h.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return
		}
	}
}

func (h *heardMarks) settledBeforeLocked(epoch uint64) bool {
	for e := range h.open {
		if e < epoch {
			return false
		}
	}
	return !slices.ContainsFunc(h.queue, func(j markJob) bool { return j.epoch < epoch })
}

func (h *heardMarks) pendingLocked(id string) bool {
	if _, ok := h.speaking[id]; ok {
		return true
	}
	i := h.indexLocked(id)
	return i >= 0 && h.marked[i].state == markPending
}

// unconfirmed returns the first of the messages ids that is speaking, or has a marker not known to be sent. A message this session
// did not speak, or spoke in full while it was not a known question, has neither and is not returned.
func (h *heardMarks) unconfirmed(ids []string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range ids {
		if _, ok := h.speaking[id]; ok {
			return id, true
		}
		if i := h.indexLocked(id); i >= 0 && h.marked[i].state != markSent {
			return id, true
		}
	}
	return "", false
}

// forwardTurn sends the person's turn. The turns go out one after another, in the order they ended, with or without barge-in. Each reads the open
// choices again, then waits for the markers of the messages cut before it (heardMarks.wait) and for those of the open choices'
// questions that this session is speaking or marking (heardMarks.waitFor), both within one limit of heardWait. The wait only orders a
// late marker before the answer; afterwards the turn is always sent (ADR 0038 M12). A turn while such a question is still speaking, or
// its marker is not known to be sent, is sent too and logged by the question's id: the server judges whether the question was heard,
// refuses the answer as not heard if it cannot tell, and the agent may ask again (issue #432). A turn whose session ended during the
// wait is not sent.
func (s *Session) forwardTurn(ctx context.Context, text string, log *slog.Logger) {
	s.mu.Lock()
	marks, choices := s.marks, s.choices
	s.mu.Unlock()
	if marks != nil {
		prev, mine := s.turnSlot()
		defer close(mine)
		select {
		case <-prev:
		case <-ctx.Done():
		}
		waitCtx, cancel := context.WithTimeout(ctx, heardWait)
		if choices != nil {
			s.refreshChoices(choices)
		}
		marks.wait(waitCtx, s.currentEpoch())
		// The approval questions this session speaks or marks count like open choice questions (ADR 0038 M14).
		questions := append(s.openQuestions(), marks.approvalsPending()...)
		marks.waitFor(waitCtx, questions)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if id, held := marks.unconfirmed(questions); held {
			log.Warn("voice: the turn is sent although its question's heard marker is not confirmed; the server judges it", "question", id)
		}
	}
	if err := s.Conversation.Send(ctx, text); err != nil && ctx.Err() == nil {
		log.Warn("voice: the turn could not be sent", "error", err)
	}
}

// turnSlot returns the channel that is closed when the turn before is forwarded, and the one to close when this turn is.
func (s *Session) turnSlot() (prev <-chan struct{}, mine chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mine = make(chan struct{})
	if s.lastTurn == nil {
		s.lastTurn = make(chan struct{})
		close(s.lastTurn)
	}
	prev, s.lastTurn = s.lastTurn, mine
	return prev, mine
}

func (s *Session) currentEpoch() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.epoch
}

// openQuestions are the question messages of the choices open now, as far as the choices were last read.
func (s *Session) openQuestions() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	var ids []string
	for _, q := range s.questions {
		if now.Before(q.until) {
			ids = append(ids, q.eventID)
		}
	}
	return ids
}
