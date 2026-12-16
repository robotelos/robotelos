// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

// cover feeds silent 20 ms frames that arrive from from to to.
func cover(w *speechWatch, from, to time.Time) {
	for at := from; !at.After(to); at = at.Add(20 * time.Millisecond) {
		w.audio(at, sound(0, 20))
	}
}

// Whether the person spoke while an approval question played (ADR 0038 M14): the window runs from the playout start to its end plus
// spokeMargin, and the caller passes both ends. "no" needs received audio over the whole window; a gap in it gives "unknown".
func TestTheSpeechWatchJudgesTheWindow(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	start, end := t0.Add(time.Second), t0.Add(3*time.Second)
	at := t0.Add
	all := func(w *speechWatch) { cover(w, start.Add(-200*time.Millisecond), end.Add(20*time.Millisecond)) }
	cases := []struct {
		name string
		feed func(w *speechWatch)
		want string
	}{
		{"continuous silent audio", func(w *speechWatch) { w.recognizer(true); all(w) }, protocol.SpokeNo},
		{"silent audio with gaps under the tolerance", func(w *speechWatch) {
			w.recognizer(true)
			cover(w, start.Add(-200*time.Millisecond), at(2*time.Second))
			cover(w, at(2*time.Second).Add(spokeAudioGap-20*time.Millisecond), end.Add(20*time.Millisecond))
		}, protocol.SpokeNo},
		{"no audio at all", func(w *speechWatch) { w.recognizer(true) }, protocol.SpokeUnknown},
		{"a gap at the start", func(w *speechWatch) {
			w.recognizer(true)
			cover(w, start.Add(300*time.Millisecond), end.Add(20*time.Millisecond))
		}, protocol.SpokeUnknown},
		{"a gap in the middle", func(w *speechWatch) {
			w.recognizer(true)
			cover(w, start.Add(-200*time.Millisecond), at(1800*time.Millisecond))
			cover(w, at(2200*time.Millisecond), end.Add(20*time.Millisecond))
		}, protocol.SpokeUnknown},
		{"audio stops before the end", func(w *speechWatch) {
			w.recognizer(true)
			cover(w, start.Add(-200*time.Millisecond), end.Add(-300*time.Millisecond))
		}, protocol.SpokeUnknown},
		{"audio arrives late", func(w *speechWatch) {
			w.recognizer(true)
			cover(w, end.Add(time.Second), end.Add(3*time.Second))
		}, protocol.SpokeUnknown},
		{"a loud frame inside", func(w *speechWatch) {
			w.recognizer(true)
			w.audio(at(2*time.Second), sound(2000, 20))
		}, protocol.SpokeYes},
		{"a quiet frame inside", func(w *speechWatch) {
			w.recognizer(true)
			all(w)
			w.audio(at(2*time.Second), sound(100, 20))
		}, protocol.SpokeNo},
		{"a loud frame before and one after the window", func(w *speechWatch) {
			w.recognizer(true)
			all(w)
			w.audio(at(500*time.Millisecond), sound(2000, 20))
			w.audio(at(3500*time.Millisecond), sound(2000, 20))
		}, protocol.SpokeNo},
		{"a loud frame at the very end", func(w *speechWatch) {
			w.recognizer(true)
			w.audio(end, sound(2000, 20))
		}, protocol.SpokeYes},
		{"quiet speech the recognizer was busy with, transcribed late", func(w *speechWatch) {
			w.recognizer(true)
			all(w)
			w.busyAt(at(2500*time.Millisecond), true)
			w.busyAt(at(3200*time.Millisecond), false)
			w.transcript(at(4 * time.Second))
		}, protocol.SpokeYes},
		{"a transcript inside", func(w *speechWatch) {
			w.recognizer(true)
			w.transcript(at(2 * time.Second))
		}, protocol.SpokeYes},
		{"the recognizer idle inside", func(w *speechWatch) {
			w.recognizer(true)
			all(w)
			w.busyAt(at(2*time.Second), false)
		}, protocol.SpokeNo},
		{"a recognizer without Busy and silent audio", func(w *speechWatch) { w.recognizer(false); all(w) }, protocol.SpokeUnknown},
		{"a recognizer without Busy and a loud frame", func(w *speechWatch) {
			w.recognizer(false)
			w.audio(at(2*time.Second), sound(2000, 20))
		}, protocol.SpokeYes},
		{"the stream failed", func(w *speechWatch) {
			w.recognizer(true)
			all(w)
			w.failed()
		}, protocol.SpokeUnknown},
		{"no recognizer known yet", func(w *speechWatch) { all(w) }, protocol.SpokeUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newSpeechWatch()
			c.feed(w)
			if got := w.judge(start, end); got != c.want {
				t.Errorf("judged %q, want %q", got, c.want)
			}
		})
	}
}

// The watch keeps a bounded record however long the call.
func TestTheSpeechWatchIsBounded(t *testing.T) {
	w := newSpeechWatch()
	w.recognizer(true)
	t0 := time.Now()
	for i := range 10 * spokeSpans {
		w.audio(t0.Add(time.Duration(i)*time.Second), sound(2000, 20))
	}
	w.mu.Lock()
	n, m := len(w.spans), len(w.heard)
	w.mu.Unlock()
	if n > spokeSpans || m > spokeSpans {
		t.Fatalf("%d activity and %d audio spans kept, want at most %d each", n, m, spokeSpans)
	}
	last := t0.Add(time.Duration(10*spokeSpans-1) * time.Second)
	if got := w.judge(last.Add(-time.Millisecond), last.Add(time.Millisecond)); got != protocol.SpokeYes {
		t.Errorf("the latest sound was forgotten: %q", got)
	}
}

// Activity that no longer fits in the record still counts: a dropped span never turns yes into no.
func TestDroppedActivityStillReadsYes(t *testing.T) {
	w := newSpeechWatch()
	w.recognizer(true)
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	cover(w, t0.Add(-100*time.Millisecond), t0.Add(100*time.Millisecond))
	w.transcript(t0) // the only activity in the window
	for i := range 2 * spokeSpans {
		w.transcript(t0.Add(time.Hour + time.Duration(i)*time.Second))
	}
	if got := w.judge(t0.Add(-time.Millisecond), t0.Add(time.Millisecond)); got != protocol.SpokeYes {
		t.Errorf("judged %q after the span was dropped, want yes", got)
	}
}
