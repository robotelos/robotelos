// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

// The speaking of a session (docs/architecture/design-voice-barge-in.md, 3.1 and 3.4): each message is synthesized into the playout
// without waiting for its playback and, with barge-in, can be interrupted until it is played out. Without barge-in the same path runs,
// so that what was played is counted for the heard markers (issue #381), but nothing interrupts it.
//
// Session.mu makes an interrupt one step against the taking over of a message. Locks are taken in the order Session.choicesMu, then
// Session.mu, then playout.out, bargeTrigger.mu or heardMarks.mu, then playout.mu; nothing in the playout, the trigger or the markers takes
// Session.mu, and the trigger does not take playout.out.

// speakQueue bounds the messages that wait to be synthesized, and those synthesized whose playback is not yet recorded.
const speakQueue = 32

// spoken is an agent message that waits to be spoken.
type spoken struct {
	text    string
	eventID string // of the message in the conversation, for its heard marker
	turn    int    // the turn of the person that this message answers first, or 0
	epoch   uint64 // the interrupts before it was queued; a later one drops it
	// approval is an approval question (ADR 0038 M14): played in full it gets a marker with spoke_before_end, and it is not paused or
	// interrupted during its own playout.
	approval bool
	// confirm is a question that asks to confirm a guessed value (issue #522): played in full it gets the same marker, but it is
	// interruptible like any reply, and cut it gets the plain cut marker.
	confirm bool
}

// awaited is a synthesized message whose playback is to be recorded.
type awaited struct {
	message     *playoutMessage
	next        spoken
	interrupted bool // an interrupt cancelled its synthesis
	failed      bool // its synthesis ended with an error: it was not spoken to its end
}

// openQuestion is the question message of an open choice, and until when the choice is open.
type openQuestion struct {
	eventID string
	until   time.Time
}

// ownMessage is a message of the person, with the interrupts before it was read.
type ownMessage struct {
	id    string
	epoch uint64
}

const (
	// ownLimit bounds the own messages a session remembers. A reply to an older one is spoken.
	ownLimit = 256
	// staleWait is how long a message that would not be spoken waits for the obligation that would make it a choice question.
	staleWait = 500 * time.Millisecond
	// noExpiry is how far ahead a choice that does not expire is taken to be open; the next message reads the choices again.
	noExpiry = 100 * 365 * 24 * time.Hour
)

// admit does what the markers and barge-in need with a message of the conversation before it is shown: it reads the open choices, lets
// typed text interrupt, and decides whether a message of the agent is spoken (say). A reply to a message the person had sent before an
// interrupt is not, unless a choice is open or catching up timed out. Without barge-in t is nil: nothing interrupts, CatchUp never
// waits, and every message of the agent is spoken. choices is nil when the conversation reports none. It is called from the goroutine
// that reads the conversation.
func (s *Session) admit(ctx context.Context, t *bargeTrigger, choices ChoiceReporter, m client.Message, log *slog.Logger) (next spoken, say bool, err error) {
	agent := !m.Mine && m.Type == protocol.TypeMessage && m.Text != ""
	if agent {
		// Speaking from now on, before its choice can be read: an answer to it waits for its marker (forwardTurn).
		s.mu.Lock()
		s.marks.reading(m.EventID, heardQuestion(m))
		s.mu.Unlock()
	}
	for {
		stale := agent && s.isStale(m.ReplyTo)
		late, choiceOpen := false, false
		if choices != nil {
			var wait time.Duration
			if stale {
				wait = staleWait
			}
			if err := choices.CatchUp(ctx, wait); errors.Is(err, robotelos.ErrNotCaughtUp) {
				late = true
			} else if err != nil {
				return spoken{}, false, err
			}
			choiceOpen = s.refreshChoices(choices)
		}
		if m.Mine && t != nil {
			// Typed text interrupts, before it is remembered: its own reply is spoken.
			if m.Modality != protocol.ModalityVoice && t.speaking() && s.interrupt() {
				log.Info("voice: the person interrupted the agent by typing")
			}
			s.remember(m.EventID)
		}
		if !agent {
			return spoken{}, false, nil
		}
		// While a choice is open nothing is dropped. A message that may be a question, because not everything has arrived, is spoken.
		keep := stale && (late || choiceOpen)
		next, nowStale := s.stampEpoch(spoken{text: m.Text, eventID: m.EventID, approval: m.AsksApproval, confirm: len(m.AsksConfirmation) > 0}, m.ReplyTo, keep)
		switch {
		case !nowStale || keep:
			return next, true, nil
		case stale || choices == nil:
			s.dropUnspoken(spoken{text: m.Text, eventID: m.EventID, approval: m.AsksApproval, confirm: len(m.AsksConfirmation) > 0})
			return spoken{}, false, nil
		}
		// An interrupt came after CatchUp was asked without a wait: ask again, with one.
	}
}

func (s *Session) remember(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.own) == ownLimit {
		s.own = slices.Delete(s.own, 0, 1)
	}
	s.own = append(s.own, ownMessage{id: id, epoch: s.epoch})
}

// isStale reports whether replyTo is a message of the person that an interrupt has passed.
func (s *Session) isStale(replyTo string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.staleLocked(replyTo)
}

func (s *Session) staleLocked(replyTo string) bool {
	for _, m := range slices.Backward(s.own) {
		if m.id == replyTo {
			return m.epoch < s.epoch
		}
	}
	return false
}

// setChoices tells the trigger until when a choice is open and reports whether one is open now. Under mu, so that an interrupt is either
// done before or sees it. It keeps the question messages of the choices for the turns (see forwardTurn) and tells the markers.
// Call it through refreshChoices.
func (s *Session) setChoices(open []robotelos.OpenChoice) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	var until time.Time
	s.questions = s.questions[:0]
	var ids []string
	for _, c := range open {
		expires := c.ExpiresAt
		if expires.IsZero() {
			expires = now.Add(noExpiry)
		}
		if expires.After(until) {
			until = expires
		}
		if c.QuestionEventID != "" {
			s.questions = append(s.questions, openQuestion{eventID: c.QuestionEventID, until: expires})
			ids = append(ids, c.QuestionEventID)
		}
	}
	s.marks.questionsOpen(ids)
	if s.trigger != nil {
		s.trigger.choice(now, until)
	}
	return now.Before(until)
}

// refreshChoices reads the open choices and sets them, both under choicesMu. The conversation's goroutine (admit) and the turns
// (forwardTurn) both read them, and an older snapshot set after a newer one could close a choice that is open. OpenChoices does no I/O,
// so nothing waits long for choicesMu.
func (s *Session) refreshChoices(choices ChoiceReporter) bool {
	s.choicesMu.Lock()
	defer s.choicesMu.Unlock()
	return s.setChoices(choices.OpenChoices())
}

// dropUnspoken gives a message that is not spoken because an interrupt passed the message it replies to its heard marker, with nothing
// played. It counts as cut by the latest interrupt, so a turn that ends after it waits for the marker.
func (s *Session) dropUnspoken(m spoken) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.epoch == 0 { // not stale without an interrupt; kept for safety
		s.marks.notSpoken(m.eventID)
		return
	}
	m.epoch = s.epoch - 1
	s.marks.cutUnstamped(m)
}

// stampEpoch marks a message that is about to be queued. stale reports that it answers a message an interrupt has passed; such a message
// is queued only with keep. Both are one step against an interrupt.
func (s *Session) stampEpoch(m spoken, replyTo string, keep bool) (_ spoken, stale bool) {
	s.mu.Lock()
	stale = s.staleLocked(replyTo)
	if stale && !keep {
		s.mu.Unlock()
		return spoken{}, true
	}
	m.epoch = s.epoch
	s.marks.opened(m.epoch)
	if s.trigger != nil {
		s.trigger.queued(time.Now(), m.epoch) // under mu: an interrupt sees the message counted, or the message sees the interrupt
	}
	s.mu.Unlock()
	if s.afterStamp != nil {
		s.afterStamp()
	}
	return m, stale
}

// interrupt stops the agent's speech: the synthesis that runs, the messages that wait and the audio not yet played. It reports whether it
// did: without barge-in (no trigger), and while a choice is open, it does nothing, so nothing is cancelled or discarded.
func (s *Session) interrupt() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.trigger == nil || s.trigger.choiceOpen(time.Now()) || s.po.protectedPlaying(time.Now()) {
		return false
	}
	s.epoch++
	if s.cancelSpeech != nil {
		s.cancelSpeech()
	}
drain:
	for {
		select {
		case m := <-s.queued:
			s.Timeline.playedOut(m.turn, 0, true)
			s.marks.settled(m, endedCut, 0)
		default:
			break drain
		}
	}
	s.po.discard()
	// discard ends a pause. The person may still be talking, and no message can be taken over before mu is released.
	s.trigger.interrupted(time.Now(), s.epoch)
	return true
}

// takeOver registers a queued message for speaking; ok is false when it is not to be spoken any more.
func (s *Session) takeOver(ctx context.Context, next spoken) (msgCtx context.Context, cancel context.CancelFunc, m *playoutMessage, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next.epoch != s.epoch {
		s.Timeline.playedOut(next.turn, 0, true)
		s.marks.settled(next, endedCut, 0)
		return nil, nil, nil, false
	}
	m, err := s.po.begin()
	if err != nil { // errPlayoutStopped: the session is ending
		s.marks.settled(next, endedQuietly, 0)
		return nil, nil, nil, false
	}
	m.setTurn(next.turn)
	m.setProtected(next.approval)
	msgCtx, cancel = context.WithCancel(ctx)
	s.cancelSpeech = cancel
	return msgCtx, cancel, m, true
}

// speakBuffered synthesizes one message into the playout.
func (s *Session) speakBuffered(ctx context.Context, next spoken, played chan<- awaited, log *slog.Logger) {
	msgCtx, cancel, m, ok := s.takeOver(ctx, next)
	if !ok {
		return
	}
	defer cancel()
	started := time.Now()
	log.Info("voice: speaking", "chars", len(next.text))
	s.Timeline.SpeakStarted(next.turn)
	err := s.TTS.Synthesize(msgCtx, next.text, s.TTSOptions, func(pcm []int16) error {
		s.Timeline.FirstAudio(next.turn)
		return m.append(pcm)
	})
	m.end()

	s.mu.Lock()
	// The error of a cancelled synthesis can be anything, so it is not what tells an interrupt apart.
	interrupted := msgCtx.Err() != nil && s.epoch != next.epoch
	s.cancelSpeech = nil
	s.mu.Unlock()
	switch {
	case interrupted || ctx.Err() != nil:
	case errors.Is(err, errPlayoutDropped): // the playback failed; recordPlayback reports why
	case err != nil:
		log.Warn("voice: the agent's message could not be spoken", "error", err)
	default:
		s.Timeline.Spoken(next.turn)
		log.Info("voice: spoke", "took", time.Since(started).Round(time.Millisecond).String())
	}
	a := awaited{message: m, next: next, interrupted: interrupted, failed: err != nil}
	select {
	case played <- a:
	case <-ctx.Done():
		// The session ends: the playout stops and gives the message its result at once.
		<-m.done
		s.settlePlayback(a, log)
	}
}

// watchSpeech gives the trigger, when there is one (barge-in), its ticks, each with whether the recognizer still owes a transcript, and
// tells the speech watch the same, with or without barge-in (ADR 0038 M14).
func watchSpeech(ctx context.Context, t *bargeTrigger, w *speechWatch, stt STTStream) {
	reporter, _ := stt.(BusyReporter)
	w.recognizer(reporter != nil)
	tick := time.NewTicker(triggerTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			busy := reporter != nil && reporter.Busy() // outside the trigger's mutex
			now := time.Now()
			w.busyAt(now, busy)
			if t != nil {
				t.tick(now, busy)
			}
		}
	}
}

// recordPlayback waits for each message to be played out, or not, and records what became of it. A message's result is known at the
// latest when the playout stops, which the end of ctx makes it do; what is left in played then is settled by settleEnded.
func (s *Session) recordPlayback(ctx context.Context, played <-chan awaited, log *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case a := <-played:
			<-a.message.done
			s.settlePlayback(a, log)
		}
	}
}

// settleEnded settles the messages left in played when the session's goroutines have stopped; the playout has stopped too, so each has
// its result.
func (s *Session) settleEnded(played <-chan awaited, log *slog.Logger) {
	for {
		select {
		case a := <-played:
			s.settlePlayback(a, log)
		default:
			return
		}
	}
}

// settlePlayback records what became of a message whose playout result is known, and gives it its marker.
//
// Played in full only when the synthesis ended well, the playout played it out and nobody left the call while it played. A synthesis cut
// before its first audio can end before the discard and count as played: the interrupt cut it all the same. A failed synthesis or
// playback is cut too, with what was played, and so is a message that the end of the call cut (issue #381) or that played while nobody
// was in the call. played includes the padding of the last frame; see heardMargin.
func (s *Session) settlePlayback(a awaited, log *slog.Logger) {
	res := a.message.result()
	s.Timeline.playedOut(a.next.turn, res.played, res.outcome == playoutDiscarded)
	how := endedCut
	if res.outcome == playoutPlayed && !a.interrupted && !a.failed && !res.left {
		how = endedInFull
	}
	s.marks.settledPlayed(a.next, how, res.played, res.start, res.end)
	if res.outcome == playoutFailed {
		log.Warn("voice: the agent's message could not be played", "error", res.err)
	}
}

// heardQuestion reports whether an agent message is a question whose hearing a yes is judged by (ADR 0038 M14, issue #522): one that
// asks for an approval, or one that asks to confirm a guessed value. Such a message gets a marker with spoke_before_end when
// played in full, a plain marker when cut, and a turn that waits for its marker. Only an approval question is protected from barge-in.
func heardQuestion(m client.Message) bool {
	return m.AsksApproval || len(m.AsksConfirmation) > 0
}
