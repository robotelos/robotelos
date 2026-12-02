// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

// scriptSTT is a recognizer whose transcripts and busy state the test sets.
type scriptSTT struct {
	ch   chan Transcript
	busy atomic.Bool
	end  sync.Once
}

func (s *scriptSTT) Open(ctx context.Context, _ STTOptions) (STTStream, error) {
	context.AfterFunc(ctx, func() { s.end.Do(func() { close(s.ch) }) })
	return s, nil
}

func (s *scriptSTT) Write([]int16) error            { return nil }
func (s *scriptSTT) Transcripts() <-chan Transcript { return s.ch }
func (s *scriptSTT) Close() error                   { return nil }
func (s *scriptSTT) Busy() bool                     { return s.busy.Load() }

// recordingConversation also keeps what was sent.
type recordingConversation struct {
	chanConversation
	mu   sync.Mutex
	sent []string
}

func (c *recordingConversation) Send(_ context.Context, text string, _ ...robotelos.SendOption) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, text)
	return nil
}

func (c *recordingConversation) said() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sent)
}

// talkRig is a barge-in session whose person the test plays.
type talkRig struct {
	*bargeRig
	stt  *scriptSTT
	said *recordingConversation
}

// newTalkRig starts a session that is past the echo warmup.
func newTalkRig(t *testing.T, set ...func(*bargeRig)) *talkRig {
	t.Helper()
	stt := &scriptSTT{ch: make(chan Transcript)}
	said := &recordingConversation{}
	r := newBargeRig(t, true, append([]func(*bargeRig){func(r *bargeRig) {
		said.chanConversation = r.conv
		r.s.STT, r.s.Conversation = stt, said
	}}, set...)...)
	r.say("hello")
	r.speak("hello", tagged(1, 3000*testMS))
	sleep(4 * time.Second)
	return &talkRig{bargeRig: r, stt: stt, said: said}
}

// talk feeds loud audio into the call for d, in real time.
func (r *talkRig) talk(d time.Duration) {
	for ; d > 0; d -= 20 * time.Millisecond {
		r.call.hearAudio(sound(2000, 20))
		sleep(20 * time.Millisecond)
	}
}

func (r *talkRig) hear(text string, final bool) {
	r.stt.ch <- Transcript{Text: text, Final: final}
	synctest.Wait()
}

func (r *talkRig) written(tag int16) int {
	n := 0
	for _, w := range r.call.written() {
		if w.pcm[0] == tag {
			n++
		}
	}
	return n
}

// Talking over the agent stops it, and the words still become the person's turn.
func TestTalkingOverTheAgentStopsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tl := NewTimeline(time.Now)
		r := newTalkRig(t, func(r *bargeRig) { r.s.Timeline = tl })
		tl.FinalTranscript()
		tl.TurnSent()
		r.say("a long answer", "and more")
		r.speak("a long answer", tagged(2, 10_000*testMS))
		r.speak("and more", tagged(3, 1000*testMS))
		sleep(time.Second)
		r.talk(600 * time.Millisecond)
		paused := r.written(2)
		r.talk(200 * time.Millisecond)
		if r.written(2) != paused {
			t.Fatal("the agent talks on over the person")
		}
		r.hear("please stop", true)
		if n := r.call.interrupted(); n != 1 {
			t.Fatalf("Interrupt was called %d times, want once", n)
		}
		sleep(3 * time.Second)
		if r.written(2) != paused || r.written(3) != 0 {
			t.Error("interrupted speech was played later")
		}
		if got := r.said.said(); !slices.Equal(got, []string{"please stop"}) {
			t.Errorf("sent %q, want the person's words unchanged", got)
		}
		if s := tl.Stages()[0]; !s.Interrupted || s.OnsetToInterruptMS != 800 {
			t.Errorf("timings %+v", s)
		}
		r.say("sorry")
		r.speak("sorry", tagged(4, testFrame))
		sleep(time.Second)
		if all := r.call.samples(); !slices.Equal(all[len(all)-testFrame:], tagged(4, testFrame)) || r.written(4) != 1 {
			t.Error("the next reply did not start clean")
		}
		if p := r.log.problems(); p != "" {
			t.Errorf("logged: %s", p)
		}
	})
}

// stuckCaptions is a call that cannot take an interim caption until released.
type stuckCaptions struct {
	*sessionCall
	release chan struct{}
}

func (c stuckCaptions) SendCaption(x Caption) error {
	if x.Role == "user" && !x.Final {
		<-c.release
	}
	return nil
}

func TestAnInterruptDoesNotWaitForTheCaption(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		r := newTalkRig(t, func(r *bargeRig) { r.s.Transport = stuckCaptions{r.call, release} })
		defer close(release)
		r.say("a long answer")
		r.speak("a long answer", tagged(2, 10_000*testMS))
		sleep(time.Second)
		r.hear("please stop", false)
		if n := r.call.interrupted(); n != 1 {
			t.Errorf("Interrupt was called %d times while the caption was stuck, want once", n)
		}
	})
}

func TestSpeechWhileAMessageIsSynthesizedHoldsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newTalkRig(t)
		r.say("slow", "next")
		c := r.next("slow")
		r.talk(40 * time.Millisecond)
		if err := c.emit(tagged(2, 1000*testMS)); err != nil {
			t.Fatal(err)
		}
		r.talk(500 * time.Millisecond)
		if n := r.written(2); n != 0 {
			t.Fatalf("%d frames of a held message reached the call", n)
		}
		r.stt.busy.Store(true)
		sleep(3 * time.Second)
		if n := r.written(2); n != 0 {
			t.Fatalf("%d frames while the recognizer was busy", n)
		}
		r.stt.busy.Store(false)
		r.hear("never mind that", true)
		if c.ctx.Err() == nil {
			t.Fatal("the synthesis of the held message was not cancelled")
		}
		r.noSynthesis()
		sleep(time.Second)
		if n := r.written(2); n != 0 {
			t.Errorf("%d frames of a dropped message", n)
		}
	})
}

func TestSessionResumesAfterNoise(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newTalkRig(t)
		r.say("answer")
		r.speak("answer", tagged(2, 2000*testMS))
		sleep(500 * time.Millisecond)
		r.talk(400 * time.Millisecond)
		sleep(2 * time.Second)
		n := r.written(2)
		if n > 40 {
			t.Fatalf("%d frames: not paused", n)
		}
		sleep(3 * time.Second)
		if got := r.written(2); got != 100 {
			t.Errorf("%d frames of 100 after the noise", got)
		}
	})
}

// synctest fails the test when a goroutine of the session is left behind.
func TestSessionEndWhilePausedLeavesNothingRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newTalkRig(t)
		r.say("one", "two")
		r.speak("one", tagged(2, 10_000*testMS))
		sleep(200 * time.Millisecond)
		r.talk(400 * time.Millisecond)
		n := r.written(2)
		sleep(200 * time.Millisecond)
		if r.written(2) != n {
			t.Fatal("not paused")
		}
		r.stop()
		r.call.hearAudio(sound(2000, 20)) // the call may still deliver
		sleep(time.Second)
		if r.written(2) != n {
			t.Error("audio was written after the session ended")
		}
	})
}

func TestAMessageDroppedWhileQueuedIsMarkedInterrupted(t *testing.T) {
	for name, early := range map[string]bool{"in the queue": false, "not yet in the queue": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tl := NewTimeline(time.Now)
				interruptNext := false
				r := newBargeRig(t, true, func(r *bargeRig) {
					r.s.Timeline = tl
					r.s.afterStamp = func() {
						if interruptNext {
							r.s.interrupt()
						}
					}
				})
				r.say("running") // its synthesis keeps the next one waiting
				tl.FinalTranscript()
				tl.TurnSent()
				interruptNext = early
				r.say("waiting")
				if !early {
					r.s.interrupt()
				}
				synctest.Wait()
				if s := tl.Stages()[0]; !s.Interrupted || s.PlayedMS != 0 {
					t.Errorf("%+v, want it marked interrupted", s)
				}
			})
		})
	}
}

func TestAPlayFailureDuringSynthesisIsLoggedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, true)
		r.call.mu.Lock()
		r.call.failOn, r.call.failErr = 1, errors.New("the track is gone")
		r.call.mu.Unlock()
		r.say("unplayable")
		c := r.next("unplayable")
		if err := c.emit(tagged(1, testFrame)); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		err := c.emit(tagged(1, testFrame))
		if err == nil {
			t.Fatal("audio of a failed message was accepted")
		}
		c.finish <- err
		sleep(time.Second)
		p := r.log.problems()
		if !strings.Contains(p, "the track is gone") || strings.Count(p, "\n") != 0 {
			t.Errorf("want one line about the track, got:\n%s", p)
		}
	})
}
