// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"slices"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

// Whether the person spoke while an approval question played (ADR 0038 M14, issue #522). It is watched with and without barge-in and
// never interrupts anything.
const (
	// spokeMargin is added to the end of the playout: speech that began just before the end is still on its way through the call and the
	// recognizer then. 500 ms is an unmeasured assumption, to be measured on real calls. The margin and the marker's own send limit
	// (heardWait less spokeMargin) together fit within heardWait, the most a turn waits for the marker.
	spokeMargin = 500 * time.Millisecond
	// spokeGap joins activity less than this apart into one span.
	spokeGap = 100 * time.Millisecond
	// spokeAudioGap is the longest gap between received audio frames that still counts as audio covering the window; a frame is 20 ms.
	spokeAudioGap = 100 * time.Millisecond
	// spokeSpans bounds the spans of activity kept; the oldest go first.
	spokeSpans = 256
)

// activity is a span of time in which the person made a loud frame, was transcribed or kept the recognizer busy.
type activity struct{ from, to time.Time }

// speechWatch records when the person was active. Its inputs take the time as an argument. audio runs on the call's receive path: it
// does not allocate for a frame and waits for nothing that can block.
type speechWatch struct {
	mu     sync.Mutex
	energy int64
	filled int
	spans  []activity
	heard  []activity // spans of time in which audio frames were received
	// droppedTo is the latest end of an activity span dropped from spans: activity up to then may have fallen anywhere before it.
	droppedTo time.Time
	known     bool // the recognizer was opened and it is known whether it reports Busy
	hasBusy   bool
	broken    bool // the recognizer's stream failed
}

func newSpeechWatch() *speechWatch { return &speechWatch{} }

// recognizer says whether the recognizer reports a busy state (BusyReporter).
func (w *speechWatch) recognizer(hasBusy bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.known, w.hasBusy = true, hasBusy
}

// audio takes the person's speech (16 kHz mono PCM of any length); a frame of 20 ms at or above triggerLevel counts.
func (w *speechWatch) audio(now time.Time, pcm []int16) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, v := range pcm {
		w.energy += int64(v) * int64(v)
		w.filled++
		if w.filled == triggerFrame {
			addSpan(&w.heard, now, spokeAudioGap) // a dropped audio span can only make a window read unknown
			if w.energy >= triggerLevel*triggerLevel*triggerFrame {
				w.activeLocked(now)
			}
			w.energy, w.filled = 0, 0
		}
	}
}

// transcript says that the recognizer delivered text.
func (w *speechWatch) transcript(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.activeLocked(now)
}

// busyAt is a poll of the recognizer's busy state.
func (w *speechWatch) busyAt(now time.Time, busy bool) {
	if !busy {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.activeLocked(now)
}

// failed says that the recognizer's stream failed: from now on nothing is known for sure.
func (w *speechWatch) failed() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.broken = true
}

func (w *speechWatch) activeLocked(now time.Time) {
	if dropped, ok := addSpan(&w.spans, now, spokeGap); ok && dropped.to.After(w.droppedTo) {
		w.droppedTo = dropped.to // sticky: a dropped span still counts as activity (see judge)
	}
}

// addSpan adds the moment now to the last span of list when it is at most gap after its end, else as a new span. The list keeps
// spokeSpans spans at most; dropped is the oldest one when it had to go.
func addSpan(list *[]activity, now time.Time, gap time.Duration) (dropped activity, ok bool) {
	s := *list
	if n := len(s); n > 0 && !now.Before(s[n-1].from) && now.Sub(s[n-1].to) <= gap {
		if now.After(s[n-1].to) {
			s[n-1].to = now
		}
		return activity{}, false
	}
	if len(s) == spokeSpans {
		dropped, ok = s[0], true
		s = slices.Delete(s, 0, 1)
	}
	*list = append(s, activity{from: now, to: now})
	return dropped, ok
}

// judge is spoke_before_end for the window from start to end, both included. yes: any activity fell in it, or a dropped span may have
// (droppedTo); activity is evidence even from a recognizer without Busy. unknown: the recognizer reports no busy state, is not known or
// failed, or the audio received does not cover the whole window (no audio, a gap above spokeAudioGap, audio that stopped early or came
// late). no only otherwise: the person was heard silent over the whole window.
func (w *speechWatch) judge(start, end time.Time) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.droppedTo.IsZero() && !w.droppedTo.Before(start) {
		return protocol.SpokeYes
	}
	for _, s := range w.spans {
		if !s.to.Before(start) && !s.from.After(end) {
			return protocol.SpokeYes
		}
	}
	if !w.known || !w.hasBusy || w.broken || !w.coveredLocked(start, end) {
		return protocol.SpokeUnknown
	}
	return protocol.SpokeNo
}

// coveredLocked reports whether received audio covers the window, with gaps of at most spokeAudioGap, also at its two ends.
func (w *speechWatch) coveredLocked(start, end time.Time) bool {
	for _, s := range w.heard {
		if !s.from.After(start.Add(spokeAudioGap)) && !s.to.Before(end.Add(-spokeAudioGap)) {
			return true
		}
	}
	return false
}
