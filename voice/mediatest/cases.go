// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

var cases = []testCase{
	{"people-hear-each-other-before", peopleAlone},
	{"assistant-hears-both-and-not-itself", assistantHearsBoth},
	{"both-hear-assistant", bothHearAssistant},
	{"people-hear-each-other-during", peopleDuring},
	{"nothing-of-the-assistant-after-remove", nothingAfterRemove},
	{"people-hear-each-other-after", peopleAfter},
	{"same-id-attached-twice-makes-one-resource", attachedTwice},
	{"remove-twice", removedTwice},
	{"assistant-stops-sending-and-the-people-go-on", assistantStops},
	{"people-are-not-interrupted", peopleNotInterrupted},
}

const (
	// removalLimit is how long the backend may show the resource after Remove. Activation.Remove waits as long.
	removalLimit = 5 * time.Second
	// maxLevelRatio bounds the change of each tone's level at each listener over a second Attach, up and down. A doubled
	// resource gives 2, a halved one 0.5. One resource gives 1, apart from rounding in the codec.
	maxLevelRatio = 1.5
	// maxMissing is how many frames of one person may not reach the other over a whole case. It is 0.2 s of audio: right
	// mixers on a busy machine lose a few single frames, and a lost word is longer. Frames on their way at the first moment
	// of a window hide as many lost ones, so with a latency of 100 ms up to 15 lost frames can pass.
	maxMissing = 10
	// holdTime is how long the people are watched while the assistant speaks, and again after it left. It is 50 frames,
	// so a fault that takes a quarter of the audio goes over maxMissing.
	holdTime = time.Second
	// lateFrames is how many frames may still hold a tone after it ended. They were on their way: 0.5 s of audio covers
	// the buffers of a media server and of the sockets.
	lateFrames = 25
	// quietFrames is how many frames after those must be without the tone. It is 3 s of audio, so a source that ends late
	// or comes back shows.
	quietFrames = 150
	// quietLimit is how long the two may take together. They are 3.5 s of audio; the rest is for a busy machine.
	quietLimit = 7 * time.Second
	// maxLateRatio is the level of a removed tone that counts as silence, against its level before. A copy of 10 % is
	// 20 dB down; what the codec and the other tones leave in the measurement is lower.
	maxLateRatio = 0.1
	// idleTime is how long after the last frame of a stopped tone another one may still come. A stall of a busy machine is
	// shorter.
	idleTime = 3 * time.Second
	// idleLimit ends the wait for the last frames of a tone that never pauses for idleTime.
	idleLimit = 10 * time.Second
	// levelFrames is how many frames with a tone give its level. It is odd for the median, and more than a change can cut.
	levelFrames = 9
	// judgedFrames is how many frames each judged sender sends in a window in which nothing changes. A fault that takes a
	// quarter of the audio goes over maxMissing.
	judgedFrames = 50
)

func (r *room) attach() error {
	assistant, err := r.call.Attach(r.ctx, r.id, assistantTone)
	if err != nil {
		return fmt.Errorf("attach the assistant: %w", err)
	}
	r.assistant = assistant
	return nil
}

// attachHeard attaches the assistant and waits until person A hears it. The answer to Attach does not prove that it is
// in the call, and without the proof an absence after it would prove nothing. The drain discards what nobody has read yet:
// old frames that a window counts as heard would hide a loss.
func (r *room) attachHeard() error {
	if err := r.attach(); err != nil {
		return err
	}
	if err := r.a.Hears([]int{assistantTone}, nil); err != nil {
		return fmt.Errorf("person A does not hear the assistant: %w", err)
	}
	return Drain(r.a, r.b, r.assistant)
}

// remove removes the assistant, which somebody heard, and waits until the backend shows no resource. The assistant keeps
// sending. A backend that never shows the resource proves nothing when it shows none, so it must show it first.
func (r *room) remove() error {
	exists, err := r.call.Exists(r.ctx, r.id)
	if err != nil {
		return fmt.Errorf("look up the assistant before the removal: %w", err)
	}
	if !exists {
		return failf("the backend shows no resource for the assistant that is in the call")
	}
	if err := r.call.Remove(r.ctx, r.id); err != nil {
		return fmt.Errorf("remove the assistant: %w", err)
	}
	return r.gone()
}

func (r *room) gone() error {
	err := poll(r.ctx, removalLimit, func() (bool, error) {
		exists, err := r.call.Exists(r.ctx, r.id)
		return !exists, err
	})
	if errors.Is(err, errPollBound) {
		return failf("assistant resource still present: %w", err)
	}
	if err != nil {
		return fmt.Errorf("look up the assistant: %w", err)
	}
	return nil
}

var errPollBound = errors.New("not within the bound")

// poll asks until the answer is yes. It returns errPollBound when the bound ends first.
func poll(ctx context.Context, bound time.Duration, done func() (bool, error)) error {
	tick := time.NewTicker(frameTime)
	defer tick.Stop()
	end := time.NewTimer(bound)
	defer end.Stop()
	for {
		ok, err := done()
		if ok || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-end.C:
			return fmt.Errorf("%w of %v", errPollBound, bound)
		case <-tick.C:
		}
	}
}

// peopleAlone checks that each person hears the other, and neither themselves nor the assistant.
func peopleAlone(r *room) error {
	people := r.watchPeople(assistantTone)
	defer people.stop()
	return r.judgeSteady(people)
}

func assistantHearsBoth(r *room) error {
	if err := r.attachHeard(); err != nil {
		return err
	}
	assistant := watches{r.watchAssistant()}
	defer assistant.stop()
	return r.judgeSteady(assistant)
}

func bothHearAssistant(r *room) error {
	if err := r.attachHeard(); err != nil {
		return err
	}
	people := watches{r.watch(r.a, r.assistant).not(ToneA), r.watch(r.b, r.assistant).not(ToneB)}
	defer people.stop()
	return r.judgeSteady(people)
}

func peopleDuring(r *room) error {
	if err := r.attachHeard(); err != nil {
		return err
	}
	people := r.watchSpeakingAssistant()
	defer people.stop()
	return r.judgeSteady(people)
}

func nothingAfterRemove(r *room) error {
	if err := r.attachHeard(); err != nil {
		return err
	}
	return r.silentAfter(r.remove)
}

// silentAfter checks that a removal takes the assistant out in both directions, while everybody sends: the people stop
// hearing the assistant and still hear each other, and the assistant stops hearing the people. Each absence counts only
// because the same tone was there before.
func (r *room) silentAfter(removal func() error) error {
	assistant := r.watch(r.assistant)
	ws := watches{r.watch(r.a, r.b), r.watch(r.b, r.a), assistant}
	defer ws.stop()
	for i, ends := range [][]int{{assistantTone}, {assistantTone}, {ToneA, ToneB}} {
		if err := r.mustEnd(ws[i], nil, ends...); err != nil {
			return fmt.Errorf("%s before the removal: %w", ws[i].name, err)
		}
	}
	if err := removal(); err != nil {
		return err
	}
	if err := r.beginNow(ws); err != nil {
		return err
	}
	if err := r.awaitSent(ws, lateFrames+quietFrames, quietLimit, nil); err != nil {
		return err
	}
	// The late frames could hide an assistant that stopped sending with the removal.
	if err := r.assistantWasSending(assistant.sent); err != nil {
		return err
	}
	if err := r.stopAndJudge(ws); err != nil {
		return fmt.Errorf("after the removal: %w", err)
	}
	return nil
}

// mustEnd measures how loud the endpoint hears the tones, after the frames to skip. From then on it must not hear them.
func (r *room) mustEnd(w *watch, skip []int, tones ...int) error {
	for _, hz := range tones {
		level, err := r.toneLevel(w.ear, skip, hz)
		if err != nil {
			return err
		}
		w.absent[hz] = maxLateRatio * level
	}
	return nil
}

// assistantWasSending checks that the assistant sent past the late frames since its count was before.
func (r *room) assistantWasSending(before int) error {
	if sent := int(r.assistant.sent.Load()) - before; sent < lateFrames+toneFrames {
		return tooFew(r.name(r.assistant), sent, lateFrames+toneFrames, quietLimit)
	}
	return nil
}

// toneLevel waits until a listener has heard the tone often enough, after the frames to skip, and returns its usual
// level. The median of an odd count ignores frames that a change cut.
func (r *room) toneLevel(l *listener, skip []int, hz int) (float64, error) {
	var found []heardFrame
	err := r.waitFor(l, skip, fmt.Sprintf("does not hear tone %d", hz), func(streams [][]heardFrame) bool {
		if !holds(streams, hz) {
			return false
		}
		found = slices.Concat(withTone(streams, hz)...)
		return len(found) >= levelFrames
	})
	if err != nil {
		return 0, err
	}
	levels := make([]float64, levelFrames)
	for i, f := range found[:levelFrames] {
		levels[i] = f.levels[hz]
	}
	slices.Sort(levels)
	return levels[levelFrames/2], nil
}

// waitFor waits until a listener has heard what it should, and returns a Failure with the text when it does not.
func (r *room) waitFor(l *listener, skip []int, text string, met func([][]heardFrame) bool) error {
	err := poll(r.ctx, hearsLimit, func() (bool, error) {
		streams, err := l.heard(skip)
		return met(streams), err
	})
	if errors.Is(err, errPollBound) {
		return failf("%s: %w", text, err)
	}
	return err
}

func peopleAfter(r *room) error {
	if err := r.attachHeard(); err != nil {
		return err
	}
	people := r.watchPeople()
	defer people.stop()
	if err := r.remove(); err != nil {
		return err
	}
	if err := r.beginNow(people); err != nil {
		return err
	}
	return r.end(people, lateFrames+quietFrames, quietLimit)
}

func attachedTwice(r *room) error {
	if err := r.attachHeard(); err != nil {
		return err
	}
	if err := r.attachAgain(); err != nil {
		return err
	}
	return r.silentAfter(r.remove)
}

// attachAgain repeats the attach and checks that everybody hears the same as before, each tone as loud and no frame twice.
// Everybody goes on sending. Between the people every frame counts from the second attach on until the window
// ends, about a second later. The assistant may need up to
// hearsLimit until it hears and is heard again: a slow second joining is no failure here.
func (r *room) attachAgain() error {
	ws := append(r.watchSpeakingAssistant(), r.watchAssistant())
	defer ws.stop()
	if err := r.begin(ws); err != nil {
		return fmt.Errorf("before the second attach: %w", err)
	}
	ways := ws.ways()
	once, late := make([]float64, len(ways)), make([][]int, len(ways))
	for i, d := range ways {
		var err error
		if once[i], err = r.toneLevel(d.ear, nil, d.tone); err != nil {
			return fmt.Errorf("%s before the second attach: %w", d.name, err)
		}
	}
	err := r.judgeAgain(ws, func() error {
		first := r.assistant
		if err := r.attach(); err != nil {
			return err
		}
		if r.assistant != first {
			return failf("it returned another endpoint for %s", r.id)
		}
		for i, d := range ways {
			late[i] = d.ear.position(lateFrames)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("the second attach: %w", err)
	}
	for i, d := range ways {
		again, err := r.toneLevel(d.ear, late[i], d.tone)
		if err != nil {
			return fmt.Errorf("%s after the second attach: %w", d.name, err)
		}
		ratio := again / once[i]
		r.logf("%s: level after the second attach: %.2f of the first", d.name, ratio)
		if ratio > maxLevelRatio || ratio < 1/maxLevelRatio {
			return failf("%s: the second attach changed the level by %.2f, more than %.1f up or down", d.name, ratio, maxLevelRatio)
		}
	}
	return nil
}

func removedTwice(r *room) error {
	if err := r.attachHeard(); err != nil {
		return err
	}
	return r.silentAfter(func() error {
		if err := r.remove(); err != nil {
			return err
		}
		if err := r.call.Remove(r.ctx, r.id); err != nil {
			return failf("the second remove: %w", err)
		}
		return r.gone()
	})
}

func assistantStops(r *room) error {
	if err := r.attachHeard(); err != nil {
		return err
	}
	people := r.watchPeople(assistantTone)
	defer people.stop()
	r.assistant.Stop()
	if err := r.beginNow(people); err != nil {
		return err
	}
	return r.end(people, lateFrames+quietFrames, quietLimit)
}

// peopleNotInterrupted counts every frame that the people send each other while the assistant comes, speaks and leaves.
func peopleNotInterrupted(r *room) error {
	people := watches{r.watch(r.a, r.b), r.watch(r.b, r.a)}
	defer people.stop()
	if err := r.countFromNow(people); err != nil {
		return err
	}
	if err := r.comeAndGo(people.ways()); err != nil {
		return err
	}
	return r.stopAndJudge(people)
}

// countFromNow starts the count of every way at once, when its tone arrives.
func (r *room) countFromNow(ws watches) error {
	return ws.each(func(d *direction) error {
		err := r.waitFor(d.ear, nil, d.name+": the tone does not arrive", func(s [][]heardFrame) bool { return holds(s, d.tone) })
		if err != nil {
			return err
		}
		return d.start()
	})
}

// comeAndGo brings the assistant in, lets it speak and removes it.
func (r *room) comeAndGo(ways []*direction) error {
	if err := r.attach(); err != nil {
		return err
	}
	for _, d := range ways {
		err := r.waitFor(d.ear, nil, d.name+": the assistant is not heard", func(s [][]heardFrame) bool { return holds(s, assistantTone) })
		if err != nil {
			return err
		}
	}
	if err := r.hold(); err != nil {
		return err
	}
	if err := r.remove(); err != nil {
		return err
	}
	return r.hold()
}

func (r *room) hold() error {
	select {
	case <-r.ctx.Done():
		return fmt.Errorf("watch the people: %w", r.ctx.Err())
	case <-time.After(holdTime):
		return nil
	}
}
