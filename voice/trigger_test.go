// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// sound is ms of 16 kHz audio at a constant level.
func sound(level int16, ms int) []int16 { return slices.Repeat([]int16{level}, STTRate/1000*ms) }

// triggerRig drives a trigger and its playout as a session does: a tick every 20 ms, and audio frames only while the person makes a sound,
// as a browser sends nothing in silence.
type triggerRig struct {
	t          *testing.T
	p          *playout
	f          *playoutFake
	tr         *bargeTrigger
	tl         *Timeline
	log        *logBuffer
	busy       bool
	epoch      uint64
	interrupts int // decided by the trigger
}

// newTriggerRig is past the echo warmup: warm of agent audio has been played.
func newTriggerRig(t *testing.T, warm time.Duration) *triggerRig {
	t.Helper()
	p, f, _ := startPlayout(t)
	r := &triggerRig{t: t, p: p, f: f, tl: NewTimeline(time.Now), log: &logBuffer{}}
	r.tr = newBargeTrigger(p, r.tl, slog.New(slog.NewTextHandler(r.log, nil)))
	if warm > 0 {
		message(t, p, tagged(1, int(warm/time.Millisecond)*testMS), true)
		r.quiet(warm + time.Second)
	}
	return r
}

func warmRig(t *testing.T) *triggerRig {
	t.Helper()
	return newTriggerRig(t, 3*time.Second)
}

func (r *triggerRig) pass(d time.Duration, pcm []int16) {
	for ; d > 0; d -= 20 * time.Millisecond {
		if pcm != nil {
			r.tr.audio(time.Now(), pcm)
		}
		r.tr.tick(time.Now(), r.busy)
		sleep(20 * time.Millisecond)
	}
}

func (r *triggerRig) talk(d time.Duration)  { r.pass(d, sound(2000, 20)) }
func (r *triggerRig) quiet(d time.Duration) { r.pass(d, nil) }

// hear gives the trigger a transcript and, as the session does, interrupts when it says so.
func (r *triggerRig) hear(text string, final bool) {
	if at, cut := r.tr.transcript(time.Now(), Transcript{Text: text, Final: final}); cut {
		r.tl.interruptedAfter(at.turn, at.after)
		r.interrupts++
		r.p.discard()
		r.epoch++
		r.tr.interrupted(time.Now(), r.epoch)
	}
	synctest.Wait()
}

// reply queues and begins a message of d, as the session does for a synthesis that is done at once.
func (r *triggerRig) reply(tag int16, d time.Duration) *playoutMessage {
	r.tr.queued(time.Now(), r.epoch)
	m := message(r.t, r.p, tagged(tag, int(d/time.Millisecond)*testMS), true)
	r.tr.settled(r.epoch)
	synctest.Wait()
	return m
}

// frames is how many frames of the message with this tag have reached the call.
func (r *triggerRig) frames(tag int16) int {
	n := 0
	for _, w := range r.f.written() {
		if w.pcm[0] == tag {
			n++
		}
	}
	return n
}

// stands reports that nothing of the tag reaches the call during d of the given sound.
func (r *triggerRig) stands(tag int16, d time.Duration, pcm []int16) bool {
	before := r.frames(tag)
	r.pass(d, pcm)
	return r.frames(tag) == before
}

func (r *triggerRig) flows(tag int16) bool {
	before := r.frames(tag)
	r.quiet(100 * time.Millisecond)
	return r.frames(tag) > before
}

func TestTriggerSpeechPausesWithinTheThreshold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.reply(2, 10*time.Second)
		r.quiet(500 * time.Millisecond)
		r.talk(200 * time.Millisecond)
		if !r.stands(2, 500*time.Millisecond, sound(2000, 20)) {
			t.Error("the speech goes on while the person talks")
		}
		if r.interrupts != 0 || r.f.interrupted() != 0 {
			t.Error("sound alone interrupted")
		}
	})
}

func TestTriggerQuietSoundDoesNotPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.reply(2, 10*time.Second)
		if r.stands(2, time.Second, sound(499, 20)) {
			t.Error("audio below the level paused the speech")
		}
		r.pass(200*time.Millisecond, sound(500, 20))
		if !r.stands(2, 500*time.Millisecond, sound(500, 20)) {
			t.Error("audio at the level did not pause the speech")
		}
	})
}

// A transport need not deliver 20 ms at a time.
func TestTriggerCollectsShortChunksIntoFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.reply(2, 10*time.Second)
		for range 30 {
			r.tr.audio(time.Now(), sound(2000, 10))
			r.tr.tick(time.Now(), false)
			sleep(10 * time.Millisecond)
		}
		if !r.stands(2, 200*time.Millisecond, sound(2000, 20)) {
			t.Error("10 ms chunks did not pause the speech")
		}
		r.quiet(1500 * time.Millisecond) // an onset was recognized: not before 2 s of quiet
		if r.frames(2) > 0 && r.flows(2) {
			t.Error("resumed before 2 s")
		}
	})
}

func TestTriggerTwoWordsInterruptOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, final := range []bool{false, true} {
			r := warmRig(t)
			m := r.reply(2, 10*time.Second)
			r.talk(400 * time.Millisecond)
			r.hear("stop", true)
			if r.interrupts != 0 {
				t.Fatalf("final %v: one word interrupted", final)
			}
			r.hear("wait please", final)
			r.hear("wait please stop", final)
			if r.interrupts != 1 || r.f.interrupted() != 1 {
				t.Errorf("final %v: interrupts %d, Interrupt calls %d, want 1", final, r.interrupts, r.f.interrupted())
			}
			wantOutcome(t, m, playoutDiscarded)
		}
	})
}

func TestTriggerNoiseWithoutWordsResumesAtTheSamePosition(t *testing.T) {
	for name, between := range map[string][]int16{"audio stops": nil, "quiet frames": sound(0, 20)} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := warmRig(t)
				in := audio(0, 4000*testMS)
				warm := len(r.f.samples())
				r.tr.queued(time.Now(), 0)
				m := message(t, r.p, in, true)
				r.tr.settled(0)
				r.quiet(time.Second)
				r.talk(400 * time.Millisecond)
				// Sound ends 300 ms after the last loud frame; 2 s later the speech goes on.
				if !allStand(r, 2200*time.Millisecond, between) {
					t.Fatal("resumed before 2 s had passed since the sound ended")
				}
				r.pass(300*time.Millisecond, between)
				n := len(r.f.samples())
				r.pass(100*time.Millisecond, between)
				if len(r.f.samples()) == n {
					t.Fatal("not resumed after the noise")
				}
				r.quiet(5 * time.Second)
				if got := r.f.samples()[warm:]; !slices.Equal(got, in) {
					t.Errorf("%d samples written, want the message once and in order (%d)", len(got), len(in))
				}
				wantOutcome(t, m, playoutPlayed)
				if r.interrupts != 0 {
					t.Error("noise interrupted")
				}
			})
		})
	}
}

// allStand reports that nothing at all reaches the call during d.
func allStand(r *triggerRig, d time.Duration, pcm []int16) bool {
	before := len(r.f.written())
	r.pass(d, pcm)
	return len(r.f.written()) == before
}

func wantOutcome(t *testing.T, m *playoutMessage, outcome playoutOutcome) {
	t.Helper()
	if got := m.result().outcome; got != outcome {
		t.Errorf("outcome %d, want %d", got, outcome)
	}
}

func TestTriggerShortNoiseDoesNotPauseAudibleSpeech(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.reply(2, 10*time.Second)
		r.quiet(500 * time.Millisecond)
		if r.stands(2, 100*time.Millisecond, sound(2000, 20)) {
			t.Error("a 100 ms noise paused the speech")
		}
		if !r.flows(2) {
			t.Error("the speech did not go on after the noise")
		}
		if n := r.f.interrupted(); n != 0 {
			t.Errorf("Interrupt was called %d times", n)
		}
	})
}

// A message whose synthesis stalls is still being said: what was written of it may be followed at once.
func TestTriggerShortNoiseDoesNotPauseAStalledMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		m := message(t, r.p, tagged(2, 100*testMS), false)
		r.quiet(500 * time.Millisecond)
		r.talk(40 * time.Millisecond)
		if err := m.append(tagged(2, 1000*testMS)); err != nil {
			t.Fatal(err)
		}
		if r.stands(2, 60*time.Millisecond, sound(2000, 20)) {
			t.Error("a short noise paused a message that had begun")
		}
	})
}

// The sound began over speech, too short to pause it; the speech ended and the sound went on.
func TestTriggerASoundThatOutlastsTheMessageHoldsTheNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.reply(2, 500*time.Millisecond)
		r.quiet(400 * time.Millisecond)
		r.talk(140 * time.Millisecond) // the message is over after 100 ms of it
		r.reply(3, time.Second)
		if !r.stands(3, 500*time.Millisecond, sound(2000, 20)) || r.frames(3) != 0 {
			t.Errorf("%d frames of a message that started over a person who is talking", r.frames(3))
		}
		r.quiet(500 * time.Millisecond)
		if r.frames(3) == 0 {
			t.Error("the next message was not released")
		}
	})
}

// The warmup is about echo: a message that has not started cannot have made the sound.
func TestTriggerHoldsAMessageThatHasNotStartedDuringTheWarmup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newTriggerRig(t, 0)
		r.talk(500 * time.Millisecond)
		r.reply(2, time.Second)
		if !r.stands(2, 200*time.Millisecond, sound(2000, 20)) || r.frames(2) != 0 {
			t.Fatalf("%d frames of a message that started over a person who is talking", r.frames(2))
		}
		r.hear("two words", false)
		if r.interrupts != 0 {
			t.Error("interrupted during the warmup")
		}
		r.quiet(3 * time.Second)
		if r.frames(2) == 0 {
			t.Error("not released after the sound")
		}
	})
}

func TestTriggerAnInterimHoldsAWaitingMessageDuringTheWarmup(t *testing.T) {
	for _, text := range []string{"so", "two words"} {
		t.Run(text, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newTriggerRig(t, 0)
				r.tr.queued(time.Now(), 0)
				r.hear(text, false) // no sound above the level
				message(t, r.p, tagged(2, testFrame), true)
				synctest.Wait()
				if r.frames(2) != 0 || r.interrupts != 0 {
					t.Errorf("%d frames, %d interrupts; want it held", r.frames(2), r.interrupts)
				}
			})
		})
	}
}

func TestTriggerSlowFinalTranscriptDoesNotResumeFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.reply(2, 20*time.Second)
		r.talk(400 * time.Millisecond)
		r.busy = true
		if !allStand(r, 5*time.Second, nil) {
			t.Fatal("resumed while an utterance was being recognized")
		}
		r.busy = false
		r.hear("please stop now", true)
		r.quiet(3 * time.Second)
		if r.interrupts != 1 {
			t.Errorf("interrupts %d, want 1", r.interrupts)
		}

		r.reply(3, 10*time.Second)
		r.talk(400 * time.Millisecond)
		r.busy = true
		r.quiet(5 * time.Second)
		r.busy = false
		r.hear("hm", true)
		r.quiet(200 * time.Millisecond)
		if !r.flows(3) {
			t.Error("not resumed after recognition ended with one word")
		}
	})
}

func TestTriggerInterimPausesAndKeepsThePauseAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.reply(2, 20*time.Second)
		r.quiet(200 * time.Millisecond)
		r.hear("so", false) // no sound above the level at all
		for range 4 {
			if !allStand(r, 1500*time.Millisecond, nil) {
				t.Fatal("an interim did not pause, or did not restart the 2 s")
			}
			r.hear("so", false)
		}
		r.quiet(2100 * time.Millisecond)
		if !r.flows(2) {
			t.Error("not resumed 2 s after the last interim")
		}
	})
}

func TestTriggerWordlessTimeoutResumesAndIgnoresTheSameSound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.reply(2, 60*time.Second)
		r.talk(200 * time.Millisecond)
		if !r.stands(2, 9500*time.Millisecond, sound(2000, 20)) {
			t.Fatal("resumed before the upper bound")
		}
		r.talk(time.Second)
		if r.stands(2, 3*time.Second, sound(2000, 20)) {
			t.Error("the same sound paused again after the upper bound")
		}
		if p := r.log.problems(); !strings.Contains(p, "without words") {
			t.Errorf("the timeout was not logged: %q", p)
		}
		r.quiet(500 * time.Millisecond)
		r.talk(200 * time.Millisecond)
		if !r.stands(2, 500*time.Millisecond, sound(2000, 20)) {
			t.Error("a new sound did not pause")
		}
		r.talk(10 * time.Second) // ignored again; words still count
		r.hear("stop that now", true)
		if r.interrupts != 1 {
			t.Errorf("interrupts %d: two words were lost after the upper bound", r.interrupts)
		}
	})
}

// The upper bound is for speech that is kept back: a person who talks while there is nothing to say does not use it up.
func TestTriggerUpperBoundCountsOnlyWhileSpeechWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.talk(12 * time.Second)
		r.reply(2, time.Second)
		if !r.stands(2, 9*time.Second, sound(2000, 20)) || r.frames(2) != 0 {
			t.Fatal("a reply started over a person who is talking")
		}
		r.talk(2 * time.Second)
		if r.frames(2) == 0 {
			t.Error("a sound without end keeps the agent silent for ever")
		}
	})
}

func TestTriggerSecondOnsetDuringOneReplyInterruptsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.reply(2, 20*time.Second)
		r.talk(300 * time.Millisecond)
		r.quiet(time.Second)
		r.talk(300 * time.Millisecond)
		r.hear("no wait", false)
		r.quiet(500 * time.Millisecond)
		r.talk(300 * time.Millisecond)
		r.hear("no wait a moment", true)
		if r.interrupts != 1 || r.f.interrupted() != 1 {
			t.Errorf("interrupts %d, Interrupt calls %d, want 1", r.interrupts, r.f.interrupted())
		}
	})
}

// Nothing is playing yet, so the hold ends as soon as the sound does.
func TestTriggerIdleHoldIsReleasedWhenTheSoundEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.talk(500 * time.Millisecond)
		r.reply(2, time.Second)
		if !r.stands(2, 200*time.Millisecond, sound(2000, 20)) || r.frames(2) != 0 {
			t.Fatalf("%d frames of a message that arrived while the person talked", r.frames(2))
		}
		r.quiet(200 * time.Millisecond)
		if r.frames(2) != 0 {
			t.Fatal("released before the sound had ended")
		}
		r.quiet(200 * time.Millisecond)
		if r.frames(2) == 0 {
			t.Error("not released when the sound ended")
		}
	})
}

// The pause is set where the sound is detected: not one frame of what arrives afterwards reaches the call.
func TestTriggerNoFrameReachesTheCallAfterTheFirstLoudFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.tr.audio(time.Now(), sound(2000, 20))
		r.reply(2, time.Second)
		if r.frames(2) != 0 {
			t.Errorf("%d frames reached the call", r.frames(2))
		}
	})
}

func TestTriggerAHeldMessageIsDroppedByTwoWords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.talk(500 * time.Millisecond)
		m := r.reply(2, time.Second)
		r.busy = true
		r.quiet(time.Second)
		r.busy = false
		r.hear("one more thing", true)
		if r.interrupts != 1 || r.frames(2) != 0 {
			t.Errorf("interrupts %d, %d frames; want the held message dropped unheard", r.interrupts, r.frames(2))
		}
		wantOutcome(t, m, playoutDiscarded)
	})
}

// A message that is still waiting for its synthesis counts as speaking.
func TestTriggerAWaitingMessageCountsAsSpeaking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.hear("two words", true)
		if r.interrupts != 0 {
			t.Fatal("words interrupted a silent agent")
		}
		r.tr.queued(time.Now(), 0)
		r.talk(400 * time.Millisecond)
		r.quiet(time.Second)
		m := message(t, r.p, tagged(2, testFrame), true)
		synctest.Wait()
		if r.frames(2) != 0 {
			t.Fatal("a message that waited when the person began was resumed before 2 s")
		}
		r.hear("two words", true)
		if r.interrupts != 1 {
			t.Errorf("interrupts %d, want 1", r.interrupts)
		}
		wantOutcome(t, m, playoutDiscarded)
		r.tr.queued(time.Now(), 0) // of the interrupted epoch: it does not count
		r.hear("two words", true)
		if r.interrupts != 1 {
			t.Fatal("a message of the interrupted epoch counts as speaking")
		}
		r.tr.queued(time.Now(), r.epoch)
		r.tr.settled(0) // nor does it count against a later message
		r.hear("two words", true)
		if r.interrupts != 2 {
			t.Errorf("interrupts %d: a message queued after the interrupt does not count", r.interrupts)
		}
	})
}

func TestTriggerKeepsHoldingAfterAnInterruptWhileThePersonTalks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.reply(2, 10*time.Second)
		r.talk(300 * time.Millisecond)
		r.hear("stop that please", false)
		if r.interrupts != 1 {
			t.Fatalf("interrupts %d", r.interrupts)
		}
		r.reply(3, time.Second)
		if !r.stands(3, 500*time.Millisecond, sound(2000, 20)) || r.frames(3) != 0 {
			t.Fatal("the next message started over a person who is talking")
		}
		r.quiet(500 * time.Millisecond)
		if r.frames(3) == 0 {
			t.Error("the next message was not released")
		}
	})
}

func TestTriggerNoInterruptionDuringTheEchoWarmup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newTriggerRig(t, 0)
		r.reply(2, 20*time.Second)
		r.quiet(2 * time.Second)
		before := r.frames(2)
		r.talk(500 * time.Millisecond)
		r.hear("wait a moment", false)
		r.hear("wait a moment", true)
		if r.interrupts != 0 || r.frames(2)-before < 20 {
			t.Fatalf("interrupts %d, %d frames: the agent was stopped within its first 3 s", r.interrupts, r.frames(2)-before)
		}
		r.quiet(time.Second)
		r.talk(200 * time.Millisecond)
		if !r.stands(2, 300*time.Millisecond, sound(2000, 20)) {
			t.Error("no pause after 3 s of agent audio")
		}
		r.hear("wait a moment", true)
		if r.interrupts != 1 {
			t.Errorf("interrupts %d after the warmup", r.interrupts)
		}
	})
}

// Audio that was dropped unheard is not audio the browser's echo cancellation could have settled on.
func TestTriggerWarmupCountsWhatWasPlayed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newTriggerRig(t, 0)
		for range 3 {
			r.reply(2, 10*time.Second)
			r.quiet(900 * time.Millisecond)
			r.p.discard()
		}
		r.reply(3, 10*time.Second)
		r.talk(200 * time.Millisecond) // an onset
		if r.stands(3, 40*time.Millisecond, sound(2000, 20)) {
			t.Error("paused before 3 s of agent audio")
		}
		r.quiet(400 * time.Millisecond)
		r.talk(200 * time.Millisecond)
		if !r.stands(3, 300*time.Millisecond, sound(2000, 20)) {
			t.Error("not paused after more than 3 s")
		}
	})
}

func TestTriggerTimings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		turn := func() {
			r.tl.FinalTranscript()
			r.tl.TurnSent()
			n := r.tl.AgentReply()
			r.tr.queued(time.Now(), r.epoch)
			m := message(t, r.p, tagged(2, 20_000*testMS), true)
			m.setTurn(n)
			r.tr.settled(r.epoch)
			synctest.Wait()
		}
		turn()
		for range 2 { // two noises long enough to be an onset
			r.talk(400 * time.Millisecond)
			r.quiet(3 * time.Second)
		}
		r.talk(100 * time.Millisecond) // too short to count
		r.quiet(time.Second)
		r.talk(600 * time.Millisecond)
		r.hear("stop it now", false)
		s := r.tl.Stages()[0]
		if s.ResumedPauses != 2 || s.OnsetToInterruptMS != 600 || s.OnsetToPauseMS < 180 || s.OnsetToPauseMS > 200 {
			t.Errorf("%+v, want 2 resumed pauses, an interrupt 600 ms after the onset, a pause after 200 ms of sound", s)
		}

		// An interim during a pause by sound does not move the onset.
		turn()
		r.quiet(time.Second)
		r.talk(300 * time.Millisecond)
		r.hear("er", false)
		r.talk(200 * time.Millisecond)
		r.hear("er stop", false)
		if s := r.tl.Stages()[1]; s.OnsetToInterruptMS != 500 || s.ResumedPauses != 0 {
			t.Errorf("%+v, want an interrupt 500 ms after the onset", s)
		}
	})
}

// The audio path runs for every frame of the call.
func TestTriggerAudioDoesNotAllocate(t *testing.T) {
	p := newPlayout(&playoutFake{})
	tr := newBargeTrigger(p, nil, slog.New(slog.DiscardHandler))
	loud, silent := sound(2000, 10), sound(0, 20)
	if n := testing.AllocsPerRun(200, func() {
		tr.audio(time.Now(), loud)
		tr.audio(time.Now(), silent)
	}); n != 0 {
		t.Errorf("%v allocations per frame", n)
	}
}
