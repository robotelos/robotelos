// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

// choiceConversation is a conversation that can catch up and has the choices the test sets. A real one judges expiry with the machine's
// clock, so the fake clock tests set ExpiresAt here.
type choiceConversation struct {
	chanConversation

	mu      sync.Mutex
	open    []robotelos.OpenChoice
	waits   []time.Duration
	catchUp func(ctx context.Context, wait time.Duration) error
}

func (c *choiceConversation) CatchUp(ctx context.Context, wait time.Duration) error {
	c.mu.Lock()
	c.waits = append(c.waits, wait)
	f := c.catchUp
	c.mu.Unlock()
	if f != nil {
		return f(ctx, wait)
	}
	return nil
}

func (c *choiceConversation) OpenChoices() []robotelos.OpenChoice {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.open)
}

func (c *choiceConversation) set(f func(c *choiceConversation)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(c)
}

func (c *choiceConversation) waited() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.waits)
}

func (c *choiceConversation) choice(trigger string, left time.Duration) {
	var until time.Time
	if left != 0 {
		until = time.Now().Add(left)
	}
	c.set(func(c *choiceConversation) {
		c.open = []robotelos.OpenChoice{{TriggerEventID: trigger, ExpiresAt: until}}
	})
}

func (c *choiceConversation) answered() { c.set(func(c *choiceConversation) { c.open = nil }) }

// captionedCall also keeps the agent's captions.
type captionedCall struct {
	*sessionCall
	mu    sync.Mutex
	agent []string
}

func (c *captionedCall) SendCaption(x Caption) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if x.Role == "agent" {
		c.agent = append(c.agent, x.Text)
	}
	return nil
}

func (c *captionedCall) captioned(text string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Contains(c.agent, text)
}

func said(id, modality string) client.Message {
	return client.Message{EventID: id, Type: protocol.TypeMessage, Text: "mine " + id, Mine: true, Modality: modality}
}

func replyMessage(text, replyTo string) client.Message {
	return client.Message{Type: protocol.TypeMessage, Text: text, ReplyTo: replyTo}
}

func (r *bargeRig) deliver(msgs ...client.Message) {
	for _, m := range msgs {
		r.conv.msgs <- m
		synctest.Wait()
	}
}

// choiceTalkRig is a talkRig whose conversation reports choices.
func choiceTalkRig(t *testing.T) (*talkRig, *choiceConversation, *captionedCall) {
	t.Helper()
	cc := &choiceConversation{}
	var call *captionedCall
	r := newTalkRig(t, func(r *bargeRig) {
		cc.chanConversation = r.conv
		call = &captionedCall{sessionCall: r.call}
		r.s.Conversation, r.s.Transport = cc, call
	})
	return r, cc, call
}

// talkOver makes the person talk over the agent with two words.
func (r *talkRig) talkOver() {
	r.talk(600 * time.Millisecond)
	r.hear("please stop", true)
}

// Design 6, item 11.
func TestRepliesToEarlierMessagesAreCaptionedOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, cc, call := choiceTalkRig(t)
		r.deliver(said("e1", "voice"), said("e2", "voice"))
		r.say("long")
		r.speak("long", tagged(2, 10_000*testMS))
		sleep(time.Second)
		r.talkOver()
		r.deliver(said("e3", "voice"), replyMessage("late two", "e2"), replyMessage("late one", "e1"))
		r.noSynthesis()
		r.deliver(replyMessage("new", "e3"))
		r.speak("new", tagged(3, testFrame))
		r.deliver(replyMessage("resumed", "an answer that is no message"))
		r.speak("resumed", tagged(4, testFrame))
		for _, text := range []string{"late two", "late one", "new"} {
			if !call.captioned(text) {
				t.Errorf("%q was not captioned", text)
			}
		}
		var stale int
		for _, w := range cc.waited() {
			switch w {
			case 500 * time.Millisecond:
				stale++
			case 0:
			default:
				t.Errorf("CatchUp waited %v", w)
			}
		}
		if stale != 2 {
			t.Errorf("CatchUp waited for %d messages, want only the two stale ones: %v", stale, cc.waited())
		}
		if p := r.log.problems(); p != "" {
			t.Errorf("logged: %s", p)
		}
	})
}

// Design 6, item 12.
func TestWithAChoiceOpenNothingIsPausedOrDropped(t *testing.T) {
	for name, left := range map[string]time.Duration{"expires later": time.Hour, "does not expire": 0} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, cc, _ := choiceTalkRig(t)
				cc.choice("e1", left)
				r.say("which one?", "and more")
				r.speak("which one?", tagged(2, 2000*testMS))
				r.speak("and more", tagged(3, 1000*testMS))
				sleep(500 * time.Millisecond)
				r.talk(600 * time.Millisecond)
				r.hear("please", false) // an interim alone pauses
				r.hear("please stop", true)
				r.s.interrupt() // as when the choice came between the decision and the interrupt
				r.deliver(said("typed", ""))
				before := r.written(2)
				r.talk(200 * time.Millisecond)
				if r.written(2) == before {
					t.Error("paused")
				}
				sleep(3 * time.Second)
				if r.written(2) != 100 || r.written(3) != 50 {
					t.Errorf("%d of 100 and %d of 50 frames", r.written(2), r.written(3))
				}
				if n := r.call.interrupted(); n != 0 {
					t.Errorf("Interrupt was called %d times", n)
				}
			})
		})
	}
}

func TestAChoiceQuestionReleasesAHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, cc, _ := choiceTalkRig(t)
		r.talk(400 * time.Millisecond) // nothing plays: held
		cc.choice("e1", time.Hour)
		r.say("which one?")
		r.speak("which one?", tagged(2, 1000*testMS))
		r.talk(400 * time.Millisecond)
		if r.written(2) == 0 {
			t.Error("the question was held")
		}
	})
}

func TestAnExpiredChoiceDoesNotDisableBargeIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, cc, _ := choiceTalkRig(t)
		cc.choice("e1", -time.Second)
		r.say("long")
		r.speak("long", tagged(2, 10_000*testMS))
		sleep(time.Second)
		r.talkOver()
		if n := r.call.interrupted(); n != 1 {
			t.Errorf("Interrupt was called %d times, want once", n)
		}
	})
}

func TestAnAnsweredChoiceAllowsBargeInAtTheNextMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, cc, _ := choiceTalkRig(t)
		cc.choice("e1", time.Hour)
		r.say("which one?")
		r.speak("which one?", tagged(2, 10_000*testMS))
		sleep(time.Second)
		cc.answered()
		r.deliver(said("e2", "voice"))
		r.talkOver()
		if n := r.call.interrupted(); n != 1 {
			t.Errorf("Interrupt was called %d times, want once", n)
		}
	})
}

// Pinned: the choices are read at messages only, so an answer without a following message is not seen before the choice expires.
func TestTheChoiceStaysOpenUntilItExpiresWhenNoMessageFollowsTheAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, cc, _ := choiceTalkRig(t)
		cc.choice("e1", 10*time.Second)
		r.say("which one?")
		r.speak("which one?", tagged(2, 60_000*testMS))
		sleep(time.Second)
		cc.answered()
		r.talkOver()
		if n := r.call.interrupted(); n != 0 {
			t.Fatalf("Interrupt was called %d times before the choice expired", n)
		}
		sleep(10 * time.Second)
		r.talkOver()
		if n := r.call.interrupted(); n != 1 {
			t.Errorf("Interrupt was called %d times after the choice expired, want once", n)
		}
	})
}

// Design 6, items 14 and 15, with the obligation arriving only while CatchUp waits.
func TestAStaleChoiceQuestionIsSpoken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, cc, _ := choiceTalkRig(t)
		r.deliver(said("e1", "voice"))
		r.s.interrupt()
		cc.set(func(cc *choiceConversation) {
			cc.catchUp = func(_ context.Context, wait time.Duration) error {
				if wait > 0 {
					cc.choice("e1", time.Hour)
				}
				return nil
			}
		})
		r.deliver(replyMessage("which one?", "e1"))
		r.speak("which one?", tagged(2, testFrame))
	})
}

// Design 3.6: while any choice is open nothing is dropped, whichever message it belongs to.
func TestAStaleReplyIsSpokenWhileAnyChoiceIsOpen(t *testing.T) {
	for name, tc := range map[string]struct {
		trigger string
		left    time.Duration
		spoken  bool
	}{
		"of another message":              {trigger: "another", left: time.Hour, spoken: true},
		"does not expire":                 {trigger: "another", spoken: true},
		"expired, of another message":     {trigger: "another", left: -time.Second},
		"expired, of the replied message": {trigger: "e1", left: -time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, cc, call := choiceTalkRig(t)
				r.deliver(said("e1", "voice"))
				r.s.interrupt()
				cc.choice(tc.trigger, tc.left)
				r.deliver(replyMessage("late", "e1"))
				if !call.captioned("late") {
					t.Error("not captioned")
				}
				if !tc.spoken {
					r.noSynthesis()
					return
				}
				r.speak("late", tagged(2, testFrame))
			})
		})
	}
}

// onsetToInterrupt starts a turn whose answer is playing, in a session past the echo warmup.
func onsetToInterrupt(t *testing.T) (*talkRig, *Timeline) {
	t.Helper()
	tl := NewTimeline(time.Now)
	r := newTalkRig(t, func(r *bargeRig) { r.s.Timeline = tl })
	tl.FinalTranscript()
	tl.TurnSent()
	r.say("answer")
	r.speak("answer", tagged(2, 10_000*testMS))
	sleep(500 * time.Millisecond)
	return r, tl
}

func TestAChoiceOpeningBeforeTheInterruptRecordsNoOnsetToInterrupt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, tl := onsetToInterrupt(t)
		decided := 0
		r.s.beforeInterrupt = func() {
			decided++
			r.s.setChoices([]robotelos.OpenChoice{{ExpiresAt: time.Now().Add(time.Hour)}})
		}
		r.talkOver()
		if decided != 1 || r.call.interrupted() != 0 {
			t.Fatalf("setup: %d decisions, %d interrupts", decided, r.call.interrupted())
		}
		if s := tl.Stages()[0]; s.OnsetToInterruptMS != 0 {
			t.Errorf("onset to interrupt = %d ms without an interrupt", s.OnsetToInterruptMS)
		}
	})
}

func TestATypedInterruptRecordsNoOnsetToInterrupt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, tl := onsetToInterrupt(t)
		r.talk(600 * time.Millisecond) // the person makes a sound, without words
		r.deliver(said("typed", ""))
		if n := r.call.interrupted(); n != 1 {
			t.Fatalf("setup: Interrupt was called %d times", n)
		}
		if s := tl.Stages()[0]; !s.Interrupted || s.OnsetToInterruptMS != 0 {
			t.Errorf("%+v, want interrupted without an onset to interrupt", s)
		}
	})
}

// Design 6, item 16.
func TestAMessageIsSpokenWhenCatchingUpTimesOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, cc, _ := choiceTalkRig(t)
		r.deliver(said("e1", "voice"))
		r.s.interrupt()
		cc.set(func(c *choiceConversation) {
			c.catchUp = func(context.Context, time.Duration) error { return robotelos.ErrNotCaughtUp }
		})
		r.deliver(replyMessage("late", "e1"))
		r.speak("late", tagged(2, testFrame))
		r.say("plain")
		r.speak("plain", tagged(3, testFrame))
		if p := r.log.problems(); p != "" {
			t.Errorf("logged: %s", p)
		}
	})
}

// An interrupt can come while CatchUp runs without a wait: the message is then caught up again, with the wait, before it is dropped.
func TestAnInterruptDuringCatchUpGivesTheQuestionTimeToArrive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, cc, _ := choiceTalkRig(t)
		r.deliver(said("e1", "voice"))
		var interrupted sync.Once
		cc.set(func(cc *choiceConversation) {
			cc.catchUp = func(_ context.Context, wait time.Duration) error {
				if wait > 0 {
					cc.choice("e1", time.Hour)
				}
				interrupted.Do(func() { r.s.interrupt() })
				return nil
			}
		})
		r.deliver(replyMessage("which one?", "e1"))
		r.speak("which one?", tagged(2, testFrame))
	})
}

func TestACatchUpErrorEndsTheSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		broken := errors.New("the conversation is gone")
		conv := chanConversation{msgs: make(chan client.Message)}
		cc := &choiceConversation{chanConversation: conv, catchUp: func(context.Context, time.Duration) error { return broken }}
		s := &Session{
			Conversation: cc, STT: silentSTT{}, TTS: &gateTTS{calls: make(chan *synthCall, 1)}, BargeIn: true,
			Transport: &sessionCall{playoutFake: &playoutFake{start: time.Now()}, done: make(chan struct{})},
			Log:       slog.New(slog.DiscardHandler),
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		ended := make(chan error, 1)
		go func() { ended <- s.Run(ctx) }()
		conv.msgs <- agentMessage("hello")
		if err := <-ended; !errors.Is(err, broken) {
			t.Errorf("the session ended with %v, want the error of CatchUp", err)
		}
	})
}

// A session that ends while CatchUp waits ends without an error.
func TestASessionEndingDuringCatchUpIsNoError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, cc, _ := choiceTalkRig(t)
		cc.set(func(c *choiceConversation) {
			c.catchUp = func(ctx context.Context, _ time.Duration) error {
				<-ctx.Done()
				return ctx.Err()
			}
		})
		r.say("hanging")
		r.stop() // fails the test when Run returns an error
		if p := r.log.problems(); p != "" {
			t.Errorf("logged: %s", p)
		}
	})
}

// Issue #381: without barge-in the choices are read too, so that a question is known, but CatchUp never waits.
func TestWithoutBargeInTheConversationIsCaughtUpWithoutWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cc := &choiceConversation{}
		r := newBargeRig(t, false, func(r *bargeRig) {
			cc.chanConversation = r.conv
			r.s.Conversation = cc
		})
		r.deliver(said("e1", ""), replyMessage("reply", "e1"))
		r.speak("reply", tagged(1, testFrame))
		if w := cc.waited(); !slices.Equal(w, []time.Duration{0, 0}) {
			t.Errorf("CatchUp waited %v, want once per message without a wait", w)
		}
	})
}

// A conversation that cannot report choices still has typed text and stale replies.
func TestTypedTextInterruptsAConversationWithoutChoices(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, true)
		r.deliver(said("e1", "voice"))
		r.say("long")
		r.speak("long", tagged(1, 5000*testMS))
		sleep(200 * time.Millisecond)
		r.deliver(said("e2", "")) // typed, within the echo warmup: that is for audio only
		if n := r.call.interrupted(); n != 1 {
			t.Fatalf("Interrupt was called %d times, want once", n)
		}
		r.deliver(replyMessage("late", "e1"))
		r.noSynthesis()
		r.deliver(replyMessage("to the typed", "e2"))
		r.speak("to the typed", tagged(2, testFrame))
	})
}

// A call can be long: only the latest own messages are remembered, and a reply to an older one is spoken.
func TestTheRememberedOwnMessagesAreBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, true)
		for i := range ownLimit + 1 {
			r.deliver(said(strconv.Itoa(i), "voice"))
		}
		r.s.interrupt()
		r.deliver(replyMessage("to the second", "1"))
		r.noSynthesis()
		r.deliver(replyMessage("to the first", "0"))
		r.speak("to the first", tagged(1, testFrame))
		r.s.mu.Lock()
		defer r.s.mu.Unlock()
		if n := len(r.s.own); n != ownLimit {
			t.Errorf("%d own messages are remembered", n)
		}
	})
}

// No pause is kept while a choice is open.
func TestTheTickReleasesAHoldWhileAChoiceIsOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := warmRig(t)
		r.tr.choice(time.Now(), time.Now().Add(time.Hour))
		r.tr.mu.Lock()
		r.tr.holdLocked(time.Now())
		r.tr.mu.Unlock()
		r.talk(40 * time.Millisecond) // a hold while the person makes a sound lasts
		r.tr.mu.Lock()
		defer r.tr.mu.Unlock()
		if r.tr.hold.on {
			t.Error("still held")
		}
	})
}

func TestAPauseEndedByAChoiceQuestionCountsAsResumed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tl := NewTimeline(time.Now)
		cc := &choiceConversation{}
		r := newTalkRig(t, func(r *bargeRig) {
			cc.chanConversation = r.conv
			r.s.Conversation, r.s.Timeline = cc, tl
		})
		tl.FinalTranscript()
		tl.TurnSent()
		r.say("answer")
		r.speak("answer", tagged(2, 2000*testMS))
		sleep(500 * time.Millisecond)
		r.talk(400 * time.Millisecond) // paused, no words yet
		cc.choice("e1", time.Hour)
		r.say("which one?")
		if s := tl.Stages()[0]; s.ResumedPauses != 1 {
			t.Errorf("resumed pauses = %d, want 1", s.ResumedPauses)
		}
		before := r.written(2)
		sleep(200 * time.Millisecond)
		if r.written(2) == before {
			t.Error("still paused")
		}
	})
}
