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
	// heardWait bounds the sending of one heard marker, and how long the person's turn waits for the markers before it.
	heardWait = 2 * time.Second
	// cutMemory bounds the cut messages whose marker state a session remembers.
	cutMemory = 256
)

// markState is what became of the marker of a cut message.
type markState int

const (
	markPending markState = iota // not sent yet, or no answer yet: unknown
	markSent
	markFailed
)

type markJob struct {
	eventID string
	epoch   uint64 // of the message; a turn of a later epoch waits for it
	heard   protocol.HeardContent
}

type cutMessage struct {
	eventID string
	state   markState
}

// heardMarks sends the heard marker of every message a session with barge-in cut off, one at a time, and lets the person's turn wait
// for the markers of the messages cut before it (ADR 0038 M12). A message counts from the moment it is stamped (stampEpoch) until it is
// settled: played out, cut off, or dropped as the session ends. After an interrupt every message stamped before it is settled soon,
// so a turn waits for those and for their markers, never longer than heardWait. Its mutex is taken after Session.mu, never before.
type heardMarks struct {
	conv Conversation
	log  *slog.Logger
	wake chan struct{}

	mu      sync.Mutex
	changed chan struct{}  // closed and replaced at every change
	open    map[uint64]int // stamped and not yet settled messages, by epoch
	queue   []markJob      // markers to send; the first is being sent
	cut     []cutMessage   // the latest cut messages, oldest first
}

func newHeardMarks(conv Conversation, log *slog.Logger) *heardMarks {
	return &heardMarks{conv: conv, log: log, wake: make(chan struct{}, 1), changed: make(chan struct{}), open: map[uint64]int{}}
}

// opened counts a message stamped with epoch. Without barge-in h is nil and nothing is counted.
func (h *heardMarks) opened(epoch uint64) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.open[epoch]++
}

// settled ends the count of a message. A cut message with an event ID gets a marker, once per ID; played is what of it was heard.
func (h *heardMarks) settled(m spoken, cut bool, played time.Duration) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.open[m.epoch]--
	if h.open[m.epoch] <= 0 {
		delete(h.open, m.epoch)
	}
	if cut {
		h.queueLocked(m, played)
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
	h.queueLocked(m, 0)
	h.changedLocked()
}

// queueLocked queues the marker of a cut message with an event ID, once per ID.
func (h *heardMarks) queueLocked(m spoken, played time.Duration) {
	if m.eventID == "" || h.indexLocked(m.eventID) >= 0 {
		return
	}
	h.rememberLocked(m.eventID)
	h.queue = append(h.queue, markJob{eventID: m.eventID, epoch: m.epoch, heard: estimateHeard(m.text, played)})
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func (h *heardMarks) rememberLocked(id string) {
	if len(h.cut) == cutMemory {
		h.cut = slices.Delete(h.cut, 0, 1)
	}
	h.cut = append(h.cut, cutMessage{eventID: id})
}

func (h *heardMarks) indexLocked(id string) int {
	return slices.IndexFunc(h.cut, func(c cutMessage) bool { return c.eventID == id })
}

func (h *heardMarks) changedLocked() {
	close(h.changed)
	h.changed = make(chan struct{})
}

// run sends the markers until ctx ends; markers not sent by then are dropped.
func (h *heardMarks) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.wake:
		}
		for job, ok := h.head(); ok && ctx.Err() == nil; job, ok = h.head() {
			h.sent(job.eventID, h.send(ctx, job))
		}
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
	ctx, cancel := context.WithTimeout(ctx, heardWait)
	defer cancel()
	err := h.conv.MarkHeard(ctx, job.eventID, job.heard)
	if err != nil && !errors.Is(ctx.Err(), context.Canceled) {
		h.log.Warn("voice: the heard marker could not be sent", "event", job.eventID, "error", err)
	}
	return err
}

// sent records the outcome of the first marker of the queue.
func (h *heardMarks) sent(id string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.queue = slices.Delete(h.queue, 0, 1)
	if i := h.indexLocked(id); i >= 0 {
		h.cut[i].state = markSent
		if err != nil {
			h.cut[i].state = markFailed
		}
	}
	h.changedLocked()
}

// wait returns when every message stamped before epoch is settled and its marker is sent or failed, after heardWait, or when ctx ends.
func (h *heardMarks) wait(ctx context.Context, epoch uint64) {
	timer := time.NewTimer(heardWait)
	defer timer.Stop()
	for {
		h.mu.Lock()
		done, changed := h.settledBeforeLocked(epoch), h.changed
		h.mu.Unlock()
		if done {
			return
		}
		select {
		case <-changed:
		case <-timer.C:
			return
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

// forwardTurn sends the person's turn. With barge-in the turns go out one after another, in the order they ended; each waits for the
// markers of the messages cut before it (heardMarks.wait). An answer to an open choice whose question was cut is held back, and logged,
// unless that marker is known to be sent (ADR 0038 M12); a re-ask is not built yet. A failed marker does not hold any other turn.
func (s *Session) forwardTurn(ctx context.Context, text string, log *slog.Logger) {
	s.mu.Lock()
	marks := s.marks
	s.mu.Unlock()
	if marks != nil {
		prev, mine := s.turnSlot()
		defer close(mine)
		select {
		case <-prev:
		case <-ctx.Done():
		}
		marks.wait(ctx, s.currentEpoch())
		if id, held := marks.unconfirmed(s.openQuestions()); held {
			log.Warn("voice: the turn was not sent: it may answer a cut question whose heard marker is not confirmed", "question", id)
			return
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

// openQuestions are the question messages of the choices open now, as far as the last message read said.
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

// unconfirmed returns the first of the messages ids that was cut and whose marker is not known to be sent.
func (h *heardMarks) unconfirmed(ids []string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range ids {
		if i := h.indexLocked(id); i >= 0 && h.cut[i].state != markSent {
			return id, true
		}
	}
	return "", false
}
