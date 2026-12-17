// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// direction is the way of one sender's tone to one listener.
type direction struct {
	name string
	tone int
	from *Endpoint
	ear  *listener
	late []int // where the late frames after the first ones with the tone end, nil before those came
	// heard and sent are the counts when the window began, lastHeard and lastSent those when it ended.
	began               bool
	heard, sent         int
	lastHeard, lastSent int
	// missing is how many frames that were sent in the window were not heard in it.
	missing int
	// since is what was sent when the frames began that the window waits for. It is sent, unless an event came later.
	since int
	// betweenReads is called between the two reads of a count. Only a test sets it.
	betweenReads func(*direction)
}

// count returns how many frames the sender sent and how many of them the listener heard. It reads the second number
// first, so a pause between the two reads lets more frames count as sent.
func (d *direction) count() (sent, heard int, err error) {
	streams, err := d.ear.heard(nil)
	heard = longest(withTone(streams, d.tone))
	if d.betweenReads != nil {
		d.betweenReads(d)
	}
	return int(d.from.sent.Load()), heard, err
}

// start begins the window with the counts of now. A pause between the two reads of count makes more frames count as sent
// before the window, so it can hide a loss and not fake one.
func (d *direction) start() (err error) {
	d.sent, d.heard, err = d.count()
	d.since, d.began = d.sent, err == nil
	return err
}

// finish ends the window with the counts of now. A pause between the two reads of count can only add missing frames, so
// it hides no loss. When everybody goes on sending, reread takes such frames out again.
func (d *direction) finish() (err error) {
	d.lastSent, d.lastHeard, err = d.count()
	d.missing = d.lastSent - d.sent - (d.lastHeard - d.heard)
	return err
}

// reread counts again after the end of the window, while the sender goes on, and keeps the smallest number of missing
// frames. Both counts go on, so a lost frame is missing in every reading, and one that was only late is not. The exception
// is a backend that repeats frames after it lost some: those fill the number up.
func (d *direction) reread() error {
	sent, heard, err := d.count()
	d.missing = min(d.missing, sent-d.sent-(heard-d.heard))
	return err
}

// startWhenHeard begins the window once the tone came in some frames in a row and the late frames after those are over.
func (d *direction) startWhenHeard() error {
	if d.late == nil {
		streams, err := d.ear.heard(nil)
		if err == nil && holds(streams, d.tone) {
			d.late = d.ear.position(lateFrames)
		}
		return err
	}
	streams, err := d.ear.heard(d.late)
	if err != nil || slices.ContainsFunc(streams, func(s []heardFrame) bool { return len(s) == 0 }) {
		return err
	}
	return d.start()
}

// lastTime returns when the last frame with the tone came in any stream, and not a time before the given one.
func (d *direction) lastTime(last time.Time) time.Time {
	streams, _ := d.ear.heard(nil)
	for _, frames := range withTone(streams, d.tone) {
		if n := len(frames); n > 0 && frames[n-1].at.After(last) {
			last = frames[n-1].at
		}
	}
	return last
}

// watch is one endpoint in a window: the tones that it must hear, and those that it must not.
type watch struct {
	name     string
	endpoint *Endpoint
	ear      *listener
	ways     []*direction
	absent   map[int]float64 // by tone, the level that no frame may reach
	from     []int           // where the frames start that are judged for the absent tones
	sent     int             // frames of the endpoint itself when the window began
}

// watches are all endpoints that one window judges.
type watches []*watch

func (ws watches) stop() {
	for _, w := range ws {
		w.ear.stop()
	}
}

func (ws watches) ways() (ways []*direction) {
	for _, w := range ws {
		ways = append(ways, w.ways...)
	}
	return ways
}

// each calls do for every way until one fails.
func (ws watches) each(do func(*direction) error) error {
	for _, d := range ws.ways() {
		if err := do(d); err != nil {
			return err
		}
	}
	return nil
}

// name returns what a message calls the endpoint.
func (r *room) name(e *Endpoint) string {
	switch e {
	case r.a:
		return "person A"
	case r.b:
		return "person B"
	default:
		return "the assistant"
	}
}

func (r *room) tone(e *Endpoint) int {
	switch e {
	case r.a:
		return ToneA
	case r.b:
		return ToneB
	default:
		return assistantTone
	}
}

// watch listens to one endpoint, which must hear the tones of the given senders. The caller stops the listener.
func (r *room) watch(e *Endpoint, senders ...*Endpoint) *watch {
	return r.watchOn(listen(e), r.name(e), e, senders...)
}

// watchOn is watch on a listener that runs already. Without senders it is judged from the first frame of the listener on,
// unless beginNow sets a later start.
func (r *room) watchOn(ear *listener, name string, e *Endpoint, senders ...*Endpoint) *watch {
	w := &watch{name: name, endpoint: e, ear: ear, absent: map[int]float64{}}
	for _, from := range senders {
		w.ways = append(w.ways, &direction{name: "from " + r.name(from) + " to " + w.name, tone: r.tone(from), from: from, ear: w.ear, betweenReads: r.betweenReads})
	}
	return w
}

// not adds tones that the endpoint must not hear at all.
func (w *watch) not(tones ...int) *watch {
	for _, hz := range tones {
		w.absent[hz] = absentLevel
	}
	return w
}

// watchPeople lets each person hear the other and not themselves, and none of the other tones.
func (r *room) watchPeople(absent ...int) watches {
	return watches{r.watch(r.a, r.b).not(ToneA).not(absent...), r.watch(r.b, r.a).not(ToneB).not(absent...)}
}

// watchSpeakingAssistant lets each person hear the other and the assistant, and not themselves.
func (r *room) watchSpeakingAssistant() watches {
	return watches{r.watch(r.a, r.b, r.assistant).not(ToneA), r.watch(r.b, r.a, r.assistant).not(ToneB)}
}

// watchAssistant lets the assistant hear both people and not itself.
func (r *room) watchAssistant() *watch { return r.watch(r.assistant, r.a, r.b).not(assistantTone) }

// judgeSteady judges one window in which nothing changes. Nobody sends any more after it.
func (r *room) judgeSteady(ws watches) error {
	if err := r.begin(ws); err != nil {
		return err
	}
	return r.end(ws, judgedFrames, hearsLimit)
}

// begin waits until every tone arrives, and starts its count after the late frames.
func (r *room) begin(ws watches) error {
	return r.startEach(ws, func(w *watch, d *direction) error {
		err := d.startWhenHeard()
		if d.began && w.from == nil {
			w.from, w.sent = d.late, int(w.endpoint.sent.Load())
		}
		return err
	})
}

// startEach asks start for every way that has not begun until all have. A tone that does not arrive is a failure.
func (r *room) startEach(ws watches, start func(*watch, *direction) error) error {
	for _, d := range ws.ways() {
		if !d.began {
			d.sent = int(d.from.sent.Load())
		}
	}
	err := poll(r.ctx, hearsLimit, func() (bool, error) {
		all := true
		for _, w := range ws {
			for _, d := range w.ways {
				if d.began {
					continue
				}
				if err := start(w, d); err != nil {
					return false, err
				}
				all = all && d.began
			}
		}
		return all, nil
	})
	if !errors.Is(err, errPollBound) {
		return err
	}
	var failed error
	for _, d := range ws.ways() {
		if d.began {
			continue
		}
		if sent := int(d.from.sent.Load()) - d.sent; sent < judgedFrames {
			return tooFew(r.name(d.from), sent, judgedFrames, hearsLimit)
		}
		if failed == nil {
			failed = failf("%s: tone %d does not arrive: %w", d.name, d.tone, err)
		}
	}
	return failed
}

// beginNow starts the window at an event. The tones that stay count from here on, and those that must be absent may
// still be in the late frames.
func (r *room) beginNow(ws watches) error {
	for _, w := range ws {
		w.from, w.sent = w.ear.position(lateFrames), int(w.endpoint.sent.Load())
		for _, d := range w.ways {
			if err := d.start(); err != nil {
				return err
			}
		}
	}
	return nil
}

// tooFew is an error of the fixture: so little was sent that the audio says nothing about the backend.
func tooFew(name string, sent, want int, limit time.Duration) error {
	return fmt.Errorf("%s sent only %d frames in %v, want %d to judge the audio", name, sent, limit, want)
}

// awaitSent waits until every judged sender sent that many frames in the window. These are the senders of the tones
// that must arrive, and each endpoint that must not hear itself. It calls each, unless that is nil, about once per frame
// while it waits.
func (r *room) awaitSent(ws watches, frames int, limit time.Duration, each func() error) error {
	var short error
	enough := func(e *Endpoint, before int) bool {
		sent := int(e.sent.Load()) - before
		if sent < frames {
			short = tooFew(r.name(e), sent, frames, limit)
		}
		return sent >= frames
	}
	err := poll(r.ctx, limit, func() (bool, error) {
		if each != nil {
			if err := each(); err != nil {
				return false, err
			}
		}
		for _, w := range ws {
			if _, own := w.absent[r.tone(w.endpoint)]; own && !enough(w.endpoint, w.sent) {
				return false, nil
			}
			for _, d := range w.ways {
				if !enough(d.from, d.since) {
					return false, nil
				}
			}
		}
		return true, nil
	})
	if errors.Is(err, errPollBound) {
		return short
	}
	return err
}

// end waits for the frames that the window needs, stops the judged senders and judges what arrived.
func (r *room) end(ws watches, frames int, limit time.Duration) error {
	if err := r.awaitSent(ws, frames, limit, nil); err != nil {
		return err
	}
	return r.stopAndJudge(ws)
}

// stopAndJudge stops the senders of the tones that must arrive, so that the number of sent frames is final, and judges
// once the last ones had time to arrive.
func (r *room) stopAndJudge(ws watches) error {
	ways := ws.ways()
	for _, d := range ways {
		d.from.Stop()
	}
	if err := r.awaitLast(ways); err != nil {
		return err
	}
	if err := ws.each((*direction).finish); err != nil {
		return err
	}
	return r.judge(ws)
}

// judgeAgain repeats the attach and judges what is lost from then on, while everybody goes on sending. Each way compares
// two moments. At both, about as many frames are on their way, so these cancel out and newer frames hide no loss.
//
// The people were in the call all the time, so every frame between them counts from before the attach until the window
// ends, about a second later. A way to or from
// the assistant counts from when its tone is there again: a backend that joins the assistant anew cannot deliver what
// was sent meanwhile.
//
// A stall of a busy machine at the second moment makes frames late, and late frames look missing. So the ways are read
// again while lateFrames more frames are sent, and the smallest number of missing frames counts. The wait is for frames
// that were sent and not for received ones, so a stall that is longer than about 0.5 s still fails. So does a right
// mixer whose delay grows by about 300 ms with the second attach: about 16 frames are then missing in every reading.
func (r *room) judgeAgain(ws watches, attach func() error) error {
	joining := map[*watch][]*direction{}
	for _, w := range ws {
		for _, d := range w.ways {
			if d.from == r.assistant || w.endpoint == r.assistant {
				joining[w] = append(joining[w], d)
			} else if err := d.start(); err != nil {
				return err
			}
		}
	}
	if err := attach(); err != nil {
		return err
	}
	changed := map[*watch][]int{}
	for _, w := range ws {
		changed[w] = w.ear.position(0)
		w.from, w.sent = w.ear.position(lateFrames), int(w.endpoint.sent.Load())
		for _, d := range w.ways {
			d.since = int(d.from.sent.Load())
		}
		for _, d := range joining[w] {
			d.began = false
		}
	}
	err := r.startEach(ws, func(w *watch, d *direction) error {
		streams, err := d.ear.heard(changed[w])
		if err != nil || !holds(streams, d.tone) {
			return err
		}
		return d.start()
	})
	if err != nil {
		return err
	}
	return r.judgeSending(ws, judgedFrames, hearsLimit)
}

// judgeGoingOn is judgeSteady for a window that does not end the call: everybody goes on sending after it.
func (r *room) judgeGoingOn(ws watches) error {
	if err := r.begin(ws); err != nil {
		return err
	}
	return r.judgeSending(ws, judgedFrames, hearsLimit)
}

// judgeSending ends a window that has begun, once every judged sender sent that many frames, and stops nobody. As
// judgeAgain says, it reads every way again while lateFrames more frames are sent.
func (r *room) judgeSending(ws watches, frames int, limit time.Duration) error {
	if err := r.awaitSent(ws, frames, limit, nil); err != nil {
		return err
	}
	if err := ws.each((*direction).finish); err != nil {
		return err
	}
	// The tones that must be absent are judged after the late frames, so they need some frames more.
	err := r.awaitSent(ws, lateFrames+frames, hearsLimit, func() error { return ws.each((*direction).reread) })
	if err != nil {
		return err
	}
	return r.judge(ws)
}

// awaitLast waits for the frames that are still on their way after the senders stopped. It ends when every way is
// complete, or has had no frame with the tone for idleTime. Waiting longer can only find more frames, so the end of
// idleLimit is no failure: the caller judges what is missing then.
func (r *room) awaitLast(ways []*direction) error {
	stopped := time.Now()
	err := poll(r.ctx, idleLimit, func() (bool, error) {
		for _, d := range ways {
			sent, heard, err := d.count()
			if err != nil {
				return false, err
			}
			if sent-d.sent > heard-d.heard && time.Since(d.lastTime(stopped)) < idleTime {
				return false, nil
			}
		}
		return true, nil
	})
	if errors.Is(err, errPollBound) {
		r.logf("the wait for the last frames reached its bound of %v", idleLimit)
		return nil
	}
	return err
}

// judge compares what was sent with what was heard on every way, and looks for the absent tones in every judged frame.
// It logs all numbers and returns the first failure.
//
// Audio that arrives twice gives a surplus of heard frames. Its bound is lateFrames and not maxMissing, because the
// frames that were on their way at the first moment are heard in the window too and count as surplus. So a backend that
// repeats only a part of the packets, up to 25 of 50, is not found. And a stall of more than about 0.5 s at the first
// moment of a window puts more frames on their way than that, so a right backend then fails.
func (r *room) judge(ws watches) error {
	var failed error
	for _, w := range ws {
		streams, err := w.ear.heard(nil)
		if err != nil {
			return err
		}
		for _, d := range w.ways {
			sent, heard := d.lastSent-d.sent, d.lastHeard-d.heard
			r.logf("%s: sent %d, heard %d, missing %d, bound %d; %s", d.name, sent, heard, d.missing, maxMissing, gaps(streams, d.tone))
			if d.missing > maxMissing && failed == nil {
				failed = failf("%s: %d of %d frames are missing, more than %d", d.name, d.missing, sent, maxMissing)
			}
			if heard-sent > lateFrames && failed == nil {
				failed = failf("%s: %d frames arrived and only %d were sent, a surplus of more than %d", d.name, heard, sent, lateFrames)
			}
		}
		judged, _ := w.ear.heard(w.from)
		for _, hz := range []int{ToneA, ToneB, assistantTone} {
			bound, absent := w.absent[hz]
			if !absent {
				continue
			}
			highest := 0.0
			for _, f := range slices.Concat(judged...) {
				highest = max(highest, f.levels[hz])
			}
			r.logf("%s: tone %d at most at level %.0f, bound %.0f", w.name, hz, highest, bound)
			if highest >= bound && failed == nil {
				failed = failf("%s hears tone %d at level %.0f, which must be under %.0f", w.name, hz, highest, bound)
			}
		}
	}
	return failed
}
