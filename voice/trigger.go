// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"log/slog"
	"strings"
	"sync"
	"time"
)

// What the person says stops the agent's speech (docs/architecture/design-voice-barge-in.md, 3.2 to 3.4) in two stages: sound or an
// interim transcript pauses the playout, two words interrupt. All numbers are first guesses, to be measured.
const (
	triggerLevel       = 500          // RMS of a loud 20 ms frame, the default of speaches
	triggerFrame       = STTRate / 50 // samples of 20 ms
	triggerOnsetFrames = 10           // 200 ms of loud frames in a row are the onset of speech
	triggerSoundEnd    = 300 * time.Millisecond
	triggerResumeAfter = 2 * time.Second
	triggerSettle      = 100 * time.Millisecond // after the recognizer was last busy, for its last text to arrive here
	triggerMaxPause    = 10 * time.Second
	triggerWarmup      = 3 * time.Second // of agent audio, while the browser's echo cancellation settles
	triggerWords       = 2
	triggerTick        = 20 * time.Millisecond
)

// bargeTrigger decides when the playout is paused and resumed and when the speech is interrupted. The time is an argument of each input.
//
// While nothing is audible, the playout is paused from the first loud frame, so that no message starts over a person who makes a sound.
// Audible speech is paused only by an onset or an interim transcript, and not during the echo warmup. A hold that began with nothing
// playing or waiting ends as soon as the sound does and the recognizer owes nothing. One that kept speech back and reached an onset, or
// got an interim transcript, also waits triggerResumeAfter for two words.
//
// While a choice is open (see choice) nothing is paused or interrupted.
//
// mu is small: under it only the playout's mu and the Timeline's are taken. The interrupt is the caller's to carry out, outside of it.
type bargeTrigger struct {
	po  *playout
	tl  *Timeline
	log *slog.Logger

	mu sync.Mutex
	// the frame being filled
	energy int64
	filled int
	// the sound of the person: loud frames with less than triggerSoundEnd between them
	sounding                        bool
	loudRun                         int // loud frames in a row
	soundStart, lastLoud, soundOver time.Time
	ignoring                        bool // after triggerMaxPause: this sound pauses nothing any more
	// the recognizer
	busy                  bool
	lastBusy, lastInterim time.Time

	hold pauseHold
	warm bool // triggerWarmup of agent audio has been played
	// choiceUntil is until when a choice is open: nothing is paused or interrupted before.
	choiceUntil time.Time
	// pending counts the messages of the current epoch that wait or are being synthesized.
	pending int
	epoch   uint64
}

// pauseHold is the pause the trigger keeps; the zero value is none.
type pauseHold struct {
	on        bool
	idle      bool // nothing was playing or waiting when it began
	confirmed bool // speech was paused by an onset or an interim: resuming waits for words
	onsetAt   time.Time
	at        time.Time // when the playout was paused
	blocked   time.Time // since when it has kept speech back
	turn      int       // of the answer that was paused, for the Timeline
}

func newBargeTrigger(po *playout, tl *Timeline, log *slog.Logger) *bargeTrigger {
	return &bargeTrigger{po: po, tl: tl, log: log}
}

// audio takes the person's speech (16 kHz mono PCM of any length). It runs on the call's receive path: it does not allocate for a frame
// and waits for nothing that can block.
func (t *bargeTrigger) audio(now time.Time, pcm []int16) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, v := range pcm {
		t.energy += int64(v) * int64(v)
		t.filled++
		if t.filled == triggerFrame {
			loud := t.energy >= triggerLevel*triggerLevel*triggerFrame
			t.energy, t.filled = 0, 0
			t.frameLocked(now, loud)
		}
	}
}

func (t *bargeTrigger) frameLocked(now time.Time, loud bool) {
	t.endSoundLocked(now)
	if !loud {
		t.loudRun = 0
		return
	}
	if !t.sounding {
		t.sounding, t.soundStart = true, now
	}
	t.lastLoud = now
	t.loudRun++
	if t.ignoring || t.choiceOpenLocked(now) || t.po.protectedPlaying(now) { // an approval question playing is not paused (ADR 0038 M14)
		return
	}
	// Asked at every loud frame: a sound can outlast the speech it began over, and the next message must not start then.
	if !t.hold.on {
		if t.po.audible() && (t.loudRun < triggerOnsetFrames || !t.warmLocked()) {
			return
		}
		t.holdLocked(now)
	}
	if t.loudRun >= triggerOnsetFrames && !t.hold.idle {
		t.confirmLocked()
	}
}

// endSoundLocked ends the sound when its last loud frame is long enough ago. Quiet frames are not counted: a browser sends nothing while
// the person is silent.
func (t *bargeTrigger) endSoundLocked(now time.Time) {
	if t.sounding && now.Sub(t.lastLoud) >= triggerSoundEnd {
		t.sounding, t.ignoring, t.loudRun = false, false, 0
		t.soundOver = now
	}
}

func (t *bargeTrigger) speakingLocked() bool { return t.pending > 0 || t.po.speaking() }

// speaking reports whether the agent counts as speaking (3.2).
func (t *bargeTrigger) speaking() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.speakingLocked()
}

// choice says until when a choice is open, which ends a pause; a time not after now says that none is.
func (t *bargeTrigger) choice(now, until time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.choiceUntil = until
	if t.hold.on && t.choiceOpenLocked(now) {
		if t.hold.confirmed {
			t.tl.resumed(t.hold.turn)
		}
		t.releaseLocked()
	}
}

func (t *bargeTrigger) choiceOpen(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.choiceOpenLocked(now)
}

func (t *bargeTrigger) choiceOpenLocked(now time.Time) bool { return now.Before(t.choiceUntil) }

func (t *bargeTrigger) warmLocked() bool {
	if !t.warm {
		t.warm = t.po.heard() >= triggerWarmup
	}
	return t.warm
}

func (t *bargeTrigger) holdLocked(now time.Time) {
	t.hold = pauseHold{on: true, idle: !t.speakingLocked(), at: now}
	if t.sounding {
		t.hold.onsetAt = t.soundStart
	}
	if !t.hold.idle {
		t.hold.blocked = now
	}
	t.po.pause()
}

func (t *bargeTrigger) confirmLocked() {
	if t.hold.confirmed {
		return
	}
	t.hold.confirmed = true
	t.hold.turn = t.po.currentTurn()
	if !t.hold.onsetAt.IsZero() {
		t.tl.paused(t.hold.turn, t.hold.at.Sub(t.hold.onsetAt))
	}
}

func (t *bargeTrigger) releaseLocked() {
	t.hold = pauseHold{}
	t.po.resume()
}

// interruption is what the trigger knew when it decided to interrupt, for the Timeline.
type interruption struct {
	turn  int           // of the answer, or 0 when no sound of the person was heard
	after time.Duration // from the onset of that sound
}

// transcript takes what the recognizer heard. It reports whether the speech is to be interrupted now; the caller does that, and records
// at only when the speech was in fact interrupted.
func (t *bargeTrigger) transcript(now time.Time, tr Transcript) (at interruption, interrupt bool) {
	words := len(strings.Fields(tr.Text))
	if words == 0 {
		return at, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !tr.Final {
		t.lastInterim = now
	}
	if t.choiceOpenLocked(now) || !t.speakingLocked() || t.po.protectedPlaying(now) {
		return at, false
	}
	warm := t.warmLocked()
	if words >= triggerWords && warm {
		onset := t.hold.onsetAt
		if onset.IsZero() && t.sounding {
			onset = t.soundStart
		}
		if !onset.IsZero() {
			at = interruption{turn: t.po.currentTurn(), after: now.Sub(onset)} // before the discard ends the turn
		}
		return at, true
	}
	if !tr.Final && !t.ignoring && (warm || !t.po.audible()) {
		if !t.hold.on {
			t.holdLocked(now)
		}
		if !t.hold.idle {
			t.confirmLocked()
		}
	}
	return at, false
}

// tick moves the time on. busy is whether the recognizer still owes a transcript.
func (t *bargeTrigger) tick(now time.Time, busy bool) {
	if t.advance(now, busy) {
		t.log.Warn("voice: resumed after a pause without words; this sound is ignored until it ends", "paused", triggerMaxPause.String())
	}
}

// advance is tick under mu; it reports that a pause reached its upper bound.
func (t *bargeTrigger) advance(now time.Time, busy bool) (gaveUp bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.busy = busy
	if busy {
		t.lastBusy = now
	}
	t.endSoundLocked(now)
	if !t.hold.on {
		return false
	}
	if t.choiceOpenLocked(now) { // no pause is kept while a choice is open
		t.releaseLocked()
		return false
	}
	switch {
	case !t.speakingLocked():
		t.hold.blocked = time.Time{}
	case t.hold.blocked.IsZero():
		t.hold.blocked = now
	case now.Sub(t.hold.blocked) >= triggerMaxPause:
		if t.hold.confirmed {
			t.tl.resumed(t.hold.turn)
		}
		t.ignoring = t.sounding
		t.releaseLocked()
		return true
	}
	if t.sounding || busy || (!t.lastBusy.IsZero() && now.Sub(t.lastBusy) < triggerSettle) {
		return false
	}
	if t.hold.confirmed {
		quiet := t.soundOver
		if t.lastInterim.After(quiet) {
			quiet = t.lastInterim
		}
		if now.Sub(quiet) < triggerResumeAfter {
			return false
		}
		t.tl.resumed(t.hold.turn)
	}
	t.releaseLocked()
	return false
}

// queued says that a message of the epoch waits to be spoken, settled that it is in the playout now or dropped. Those of an epoch before
// the last interrupt do not count.
func (t *bargeTrigger) queued(now time.Time, epoch uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if epoch != t.epoch {
		return
	}
	t.pending++
	if t.hold.on && t.hold.blocked.IsZero() {
		t.hold.blocked = now
	}
}

func (t *bargeTrigger) settled(epoch uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if epoch == t.epoch && t.pending > 0 {
		t.pending--
	}
}

// interrupted says that the speech was discarded, which ended the pause, and that epoch began. While the person still makes a sound or the
// recognizer is busy, the playout is paused again.
func (t *bargeTrigger) interrupted(now time.Time, epoch uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.epoch, t.pending = epoch, 0
	t.endSoundLocked(now)
	if (t.sounding || t.busy) && !t.ignoring {
		t.holdLocked(now)
		return
	}
	t.releaseLocked()
}
