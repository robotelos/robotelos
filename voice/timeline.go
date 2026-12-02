// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"sync"
	"time"
)

// Timeline records, for each turn of a call, when the stages of the system were reached, so that a slow call can be said to be slow in one
// stage (voice-quality-test-plan.md, Q5). A turn goes through: the person's last words are recognized, the turn waits for the quiet that
// ends it (TurnWait), it is sent to the conversation, the agent answers (Agent), the first audio of the answer is made (TTSFirstAudio),
// and the answer is spoken (Speak). Only the first answer of a turn is a stage of it: a second message of the same turn, or an agent
// message with no turn of the person before it, is nothing here. A stage that was not reached is zero, never a guess.
//
// All times come from one clock, the session's. Stages of two processes are comparable only when their clocks are.
type Timeline struct {
	now   func() time.Time
	mu    sync.Mutex
	turns []*turnTimes
	// open is the turn whose last words were recognized and that is not sent yet; waiting is the last turn that was sent and is not
	// answered yet. Both are indexes into turns, or -1.
	open, waiting int
}

type turnTimes struct {
	final, sent, reply, speak, firstAudio, spoken time.Time

	played      time.Duration
	interrupted bool

	onsetToPause, onsetToInterrupt time.Duration
	resumedPauses                  int
}

// Stages are the durations of one turn in milliseconds, with the unix time of its last recognized words (for a caller on the same clock).
type Stages struct {
	Turn            int   `json:"turn"`
	TurnWaitMS      int64 `json:"turn_wait_ms"`       // from the last recognized words to the sending of the turn
	AgentMS         int64 `json:"agent_ms"`           // from the sending to the agent's first message
	TTSFirstAudioMS int64 `json:"tts_first_audio_ms"` // from the start of speaking it to its first audio
	SpeakMS         int64 `json:"speak_ms"`           // from the first audio to the end of the speech
	FinalAtUnixMS   int64 `json:"final_at_unix_ms"`
	PlayedMS        int64 `json:"played_ms"`   // what the person is estimated to have heard of it (barge-in only)
	Interrupted     bool  `json:"interrupted"` // it was cut off before it was played out (barge-in only)
	// Barge-in only, and only when the person's sound was heard (see bargeTrigger): from its first loud frame to the pause of the speech and
	// to the interrupt, and how often a pause ended without an interrupt.
	OnsetToPauseMS     int64 `json:"onset_to_pause_ms"`
	OnsetToInterruptMS int64 `json:"onset_to_interrupt_ms"`
	ResumedPauses      int   `json:"resumed_pauses"`
}

// Every method of a nil *Timeline does nothing, so that a session without one needs no check at each stamp.

// NewTimeline returns a timeline that reads time from now.
func NewTimeline(now func() time.Time) *Timeline {
	if now == nil {
		now = time.Now
	}
	return &Timeline{now: now, open: -1, waiting: -1}
}

// FinalTranscript says that a piece of the person's speech was recognized as final. The last piece before the turn is sent starts its wait.
func (t *Timeline) FinalTranscript() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.open < 0 {
		t.turns = append(t.turns, &turnTimes{})
		t.open = len(t.turns) - 1
	}
	t.turns[t.open].final = t.now()
}

// TurnSent says that the turn was sent to the conversation.
func (t *Timeline) TurnSent() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.open < 0 {
		return
	}
	t.turns[t.open].sent = t.now()
	t.waiting, t.open = t.open, -1
}

// AgentReply says that an agent message arrived. It returns the number of the turn it answers (from 1) when it is the first answer of a
// turn, and 0 otherwise; the number goes with the message to the stamps of its speech.
func (t *Timeline) AgentReply() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.waiting < 0 {
		return 0
	}
	i := t.waiting
	t.turns[i].reply = t.now()
	t.waiting = -1
	return i + 1
}

func (t *Timeline) stamp(turn int, set func(*turnTimes, time.Time)) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if turn >= 1 && turn <= len(t.turns) {
		set(t.turns[turn-1], t.now())
	}
}

// SpeakStarted says that the agent's answer of the turn began to be spoken, FirstAudio that its first audio was made and Spoken that it
// ended. Turn 0 is ignored.
func (t *Timeline) SpeakStarted(turn int) {
	t.stamp(turn, func(x *turnTimes, at time.Time) { x.speak = at })
}

func (t *Timeline) FirstAudio(turn int) {
	t.stamp(turn, func(x *turnTimes, at time.Time) {
		if x.firstAudio.IsZero() {
			x.firstAudio = at
		}
	})
}

func (t *Timeline) Spoken(turn int) {
	t.stamp(turn, func(x *turnTimes, at time.Time) { x.spoken = at })
}

// playedOut says how much of the agent's answer of the turn was heard and whether it was interrupted.
func (t *Timeline) playedOut(turn int, played time.Duration, interrupted bool) {
	t.stamp(turn, func(x *turnTimes, _ time.Time) { x.played, x.interrupted = played, interrupted })
}

// paused says how long after the first loud frame of the person's sound the answer of the turn was paused, interruptedAfter how long after
// it the answer was interrupted, and resumed that a pause ended without an interrupt.
func (t *Timeline) paused(turn int, after time.Duration) {
	t.stamp(turn, func(x *turnTimes, _ time.Time) { x.onsetToPause = after })
}

func (t *Timeline) interruptedAfter(turn int, after time.Duration) {
	t.stamp(turn, func(x *turnTimes, _ time.Time) { x.onsetToInterrupt = after })
}

func (t *Timeline) resumed(turn int) {
	t.stamp(turn, func(x *turnTimes, _ time.Time) { x.resumedPauses++ })
}

// Stages lists the turns that were sent, in order.
func (t *Timeline) Stages() []Stages {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []Stages
	for i, x := range t.turns {
		if x.sent.IsZero() {
			continue
		}
		s := Stages{
			Turn: i + 1, TurnWaitMS: x.sent.Sub(x.final).Milliseconds(), FinalAtUnixMS: x.final.UnixMilli(),
			PlayedMS: x.played.Milliseconds(), Interrupted: x.interrupted, OnsetToPauseMS: x.onsetToPause.Milliseconds(),
			OnsetToInterruptMS: x.onsetToInterrupt.Milliseconds(), ResumedPauses: x.resumedPauses,
		}
		if !x.reply.IsZero() {
			s.AgentMS = x.reply.Sub(x.sent).Milliseconds()
		}
		if !x.speak.IsZero() && !x.firstAudio.IsZero() {
			s.TTSFirstAudioMS = x.firstAudio.Sub(x.speak).Milliseconds()
		}
		if !x.firstAudio.IsZero() && !x.spoken.IsZero() {
			s.SpeakMS = x.spoken.Sub(x.firstAudio).Milliseconds()
		}
		out = append(out, s)
	}
	return out
}
