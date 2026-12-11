// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

// The heard marker of a choice question played in full (ADR 0038 M6 and M12, issue #198, A4b).

const teaOrCoffee = "Tea or coffee?"

// order is the journal as "mark <id>" and the texts of the turns.
func (j *markJournal) order() []string {
	var out []string
	for _, e := range j.journal() {
		if e.mark {
			out = append(out, "mark "+e.eventID)
		} else {
			out = append(out, e.text)
		}
	}
	return out
}

func wantFullMarker(t *testing.T, e journalEntry, text string) {
	t.Helper()
	const id = "ev-q"
	h := e.heard
	if e.eventID != id || h.Interrupted || h.HeardText != text || h.TotalMs != estimateTotal(text) || h.PlayedMs <= 0 ||
		h.PlayedMs > h.TotalMs || h.Method != protocol.HeardMethodEstimate {
		t.Errorf("marker %q %+v, want %s heard in full, not interrupted, total %d", e.eventID, h, id, estimateTotal(text))
	}
}

// Issue acceptance 3: a choice question played in full gets one marker, sent before the answer.
func TestAFullyPlayedQuestionGetsOneMarkerBeforeTheAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev-q", teaOrCoffee))
		r.speak(teaOrCoffee, tagged(2, 500*testMS))
		sleep(2 * time.Second)
		r.hear("tea", true)
		sleep(DefaultQuiet + 100*time.Millisecond)
		if got, want := j.order(), []string{"mark ev-q", "tea"}; !slices.Equal(got, want) {
			t.Fatalf("journal %q, want %q", got, want)
		}
		m := j.marks()[0]
		wantFullMarker(t, m, teaOrCoffee)
		if m.heard.PlayedMs < 500 {
			t.Errorf("played %d ms, want what the call played", m.heard.PlayedMs)
		}
		if p := r.log.problems(); strings.Contains(p, "marker") || strings.Contains(p, "turn") {
			t.Errorf("logged: %s", p)
		}
	})
}

// Issue #381, acceptance 1: without barge-in a question played in full gets its marker too, before the answer, which does not wait.
func TestWithoutBargeInAFullyPlayedQuestionGetsOneMarkerBeforeTheAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j, stt := offMarkRig(t)
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev-q", longQuestion))
		r.speak(longQuestion, tagged(1, 500*testMS))
		sleep(time.Second)
		heard := time.Now()
		stt.ch <- Transcript{Text: "tea", Final: true}
		sleep(3 * time.Second)
		if got, want := j.order(), []string{"mark ev-q", "tea"}; !slices.Equal(got, want) {
			t.Fatalf("journal %q, want %q", got, want)
		}
		m := j.marks()[0]
		wantFullMarker(t, m, longQuestion)
		if m.heard.PlayedMs != 500 {
			t.Errorf("played %d ms, want what the playout counted", m.heard.PlayedMs)
		}
		if s := j.sends(); len(s) != 1 || s[0].at.Sub(heard) != DefaultQuiet {
			t.Errorf("turns %+v, want one, sent when the turn ended", s)
		}
	})
}

// A question whose choice is known only after it was played gets its marker when the choice becomes known: at a later message, or at
// the answer, which reads the choices again. It gets one marker, however often the choices are read.
func TestAQuestionKnownAfterItWasPlayedGetsOneMarker(t *testing.T) {
	for name, byMessage := range map[string]bool{"known at a later message": true, "known at the answer": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, j := markRig(t)
				r.deliver(agentSaid("ev-q", teaOrCoffee))
				r.speak(teaOrCoffee, tagged(2, 500*testMS))
				sleep(2 * time.Second)
				if m := j.marks(); len(m) != 0 {
					t.Fatalf("markers %+v before the choice is known", m)
				}
				j.openQuestion("ev-q")
				if byMessage {
					r.deliver(client.Message{Type: protocol.TypeObligation})
					sleep(time.Second)
					if m := j.marks(); len(m) != 1 {
						t.Fatalf("markers %+v, want one when the choice is read", m)
					}
				}
				r.hear("tea", true)
				sleep(DefaultQuiet + 100*time.Millisecond)
				r.deliver(client.Message{Type: protocol.TypeObligation})
				sleep(time.Second)
				if got, want := j.order(), []string{"mark ev-q", "tea"}; !slices.Equal(got, want) {
					t.Fatalf("journal %q, want %q", got, want)
				}
				wantFullMarker(t, j.marks()[0], teaOrCoffee)
			})
		})
	}
}

// An answer given while its question still plays waits for the question to end and for its marker.
func TestAnAnswerWhileTheQuestionPlaysWaitsForItsMarker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev-q", teaOrCoffee))
		r.speak(teaOrCoffee, tagged(2, 1500*testMS))
		heard := time.Now()
		r.hear("tea", true) // the turn ends after 900 ms, while the question plays for 1.5 s
		sleep(3 * time.Second)
		if got, want := j.order(), []string{"mark ev-q", "tea"}; !slices.Equal(got, want) {
			t.Fatalf("journal %q, want %q", got, want)
		}
		m, s := j.marks()[0], j.sends()[0]
		wantFullMarker(t, m, teaOrCoffee)
		if s.at.Before(m.at) || s.at.Sub(heard) < 1500*time.Millisecond {
			t.Errorf("the answer went out %v after it was heard, the marker at %v", s.at.Sub(heard), m.at.Sub(heard))
		}
	})
}

// The window between catching up and stamping counts as playing: an answer then waits for the question as well.
func TestAnAnswerWhileTheQuestionIsReadWaitsForItsMarker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		gate := make(chan struct{})
		j.set(func(c *choiceConversation) {
			c.catchUp = func(ctx context.Context, _ time.Duration) error {
				j.openQuestion("ev-q") // the obligation is taken while catching up
				select {
				case <-gate:
				case <-ctx.Done():
				}
				return nil
			}
		})
		r.deliver(agentSaid("ev-q", teaOrCoffee)) // admit waits in CatchUp
		r.hear("tea", true)
		sleep(DefaultQuiet + 100*time.Millisecond)
		if s := j.sends(); len(s) != 0 {
			t.Fatalf("turns %+v before the question was even stamped", s)
		}
		close(gate)
		r.speak(teaOrCoffee, tagged(2, 500*testMS))
		sleep(2 * time.Second)
		if got, want := j.order(), []string{"mark ev-q", "tea"}; !slices.Equal(got, want) {
			t.Fatalf("journal %q, want %q", got, want)
		}
	})
}

// An open question this session never spoke puts no wait on the answer, also while another message plays.
func TestAnAnswerToAQuestionNeverSpokenHereIsNotHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		j.openQuestion("ev-elsewhere")
		r.deliver(agentSaid("ev1", longAnswer))
		r.speak(longAnswer, tagged(2, 5000*testMS))
		heard := time.Now()
		r.hear("tea", true)
		sleep(DefaultQuiet + 100*time.Millisecond)
		if s := j.sends(); len(s) != 1 || s[0].at.Sub(heard) != DefaultQuiet {
			t.Errorf("turns %+v, want the answer sent when the turn ended", s)
		}
		if m := j.marks(); len(m) != 0 {
			t.Errorf("markers %+v, want none", m)
		}
	})
}

// Issue #432, acceptance 1 and 2: when the question's marker fails or does not come back within the wait, the answer is still sent,
// at the latest when the wait ends, and logged by its question id; the server judges it, and the session goes on.
func TestAnAnswerIsForwardedWhenTheQuestionMarkerFails(t *testing.T) {
	for name, stuck := range map[string]bool{"marker failed": false, "marker stuck": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, j := markRig(t)
				release := make(chan struct{})
				defer close(release)
				j.configure(func(j *markJournal) {
					j.markErr = errors.New("the server said no")
					if stuck {
						j.stuck = release
					}
				})
				j.openQuestion("ev-q")
				r.deliver(agentSaid("ev-q", teaOrCoffee))
				r.speak(teaOrCoffee, tagged(2, 500*testMS))
				sleep(2 * time.Second)
				heard := time.Now()
				r.hear("tea", true)
				sleep(DefaultQuiet + heardWait + 100*time.Millisecond)
				want := DefaultQuiet // a failed marker holds nothing
				if stuck {
					want += heardWait
				}
				if s := j.sends(); len(s) != 1 || s[0].text != "tea" || s[0].at.Sub(heard) != want {
					t.Fatalf("turns %+v, want the answer sent %v after it was heard", s, want)
				}
				if p := r.log.problems(); strings.Count(p, "turn is sent although") != 1 || !strings.Contains(p, "ev-q") || strings.Contains(p, "tea") || strings.Contains(p, teaOrCoffee) {
					t.Errorf("want the forwarded answer logged by its question id only: %q", p)
				}
				r.deliver(agentSaid("ev3", "Still here."))
				r.speak("Still here.", tagged(3, testFrame)) // the session goes on
			})
		})
	}
}

// A question that was cut keeps the marker of A4a: one marker, interrupted, however often the choices are read.
func TestACutQuestionGetsOnlyItsCutMarker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		const q = "Which one do you want, tea or coffee?"
		r.playLong("ev-q", q)
		r.talkOver()
		j.openQuestion("ev-q")
		r.deliver(client.Message{Type: protocol.TypeObligation})
		sleep(DefaultQuiet + 100*time.Millisecond)
		r.hear("tea", true)
		sleep(DefaultQuiet + 100*time.Millisecond)
		m := j.marks()
		if len(m) != 1 || m[0].eventID != "ev-q" || !m[0].heard.Interrupted {
			t.Fatalf("markers %+v, want the one cut marker of ev-q", m)
		}
		if got, want := j.order(), []string{"mark ev-q", "please stop", "tea"}; !slices.Equal(got, want) {
			t.Errorf("journal %q, want %q", got, want)
		}
	})
}

// A question whose speech did not end well is not heard in full: a failed synthesis or playback gives the marker of a cut message with
// what was played.
func TestAQuestionWhoseSpeechFailedIsMarkedAsCut(t *testing.T) {
	for name, playback := range map[string]bool{"synthesis failed": false, "playback failed": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, j := markRig(t)
				j.openQuestion("ev-q")
				if playback {
					r.call.mu.Lock()
					r.call.failOn, r.call.failErr = r.call.calls+10, errors.New("the track is gone")
					r.call.mu.Unlock()
				}
				r.deliver(agentSaid("ev-q", teaOrCoffee))
				c := r.next(teaOrCoffee)
				if err := c.emit(tagged(2, 500*testMS)); err != nil {
					t.Fatal(err)
				}
				if playback {
					c.finish <- nil
				} else {
					c.finish <- errors.New("voice service said no")
				}
				sleep(2 * time.Second)
				m := j.marks()
				if len(m) != 1 || m[0].eventID != "ev-q" {
					t.Fatalf("markers %+v, want one for ev-q", m)
				}
				h := m[0].heard
				want := estimateHeard(teaOrCoffee, time.Duration(h.PlayedMs)*time.Millisecond, false)
				if !h.Interrupted || h.HeardText != want.HeardText || h.TotalMs != want.TotalMs || h.PlayedMs > 500 {
					t.Errorf("marker %+v, want a cut one with what was played (%+v)", h, want)
				}
			})
		})
	}
}

// The waits for the markers before a turn and for the question share one limit of heardWait.
func TestTheWaitsOfATurnShareOneLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		stuck := make(chan struct{})
		j.configure(func(j *markJournal) { j.stuck = stuck })
		r.playLong("evA", longAnswer)
		r.s.interrupt() // evA's marker hangs
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev-q", teaOrCoffee))
		r.speak(teaOrCoffee, tagged(3, 4000*testMS)) // the question plays for 4 s
		heard := time.Now()
		r.hear("tea", true)                         // the turn ends after 900 ms
		sleep(DefaultQuiet + 1500*time.Millisecond) // 1.5 s into the wait
		j.configure(func(j *markJournal) { j.stuck = nil })
		close(stuck) // evA's marker fails; the question plays on past the limit
		sleep(5 * time.Second)
		if s := j.sends(); len(s) != 1 || s[0].text != "tea" || s[0].at.Sub(heard) != DefaultQuiet+heardWait {
			t.Fatalf("turns %+v, want the answer sent 2 s after the turn ended (%v)", s, heard.Add(DefaultQuiet+heardWait))
		}
		if p := r.log.problems(); strings.Count(p, "turn is sent although") != 1 || !strings.Contains(p, "ev-q") {
			t.Errorf("the answer forwarded without its question's marker was not logged: %q", p)
		}
	})
}

// synctest fails the test when an answer waiting for its question, or anything else of the session, is left behind.
func TestSessionEndWhileAnAnswerWaitsForItsQuestionLeavesNothingRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev-q", teaOrCoffee))
		r.speak(teaOrCoffee, tagged(2, 10_000*testMS))
		r.hear("tea", true)
		sleep(DefaultQuiet + 500*time.Millisecond) // the answer waits for the question
		r.stop()
		if s := j.sends(); len(s) != 0 {
			t.Errorf("turns %+v, want none", s)
		}
	})
}

// Issue #432: the session ends while an answer waits for its question's marker, which is still on its way. The answer is not sent and
// not logged as sent; the forwarding after the wait applies only to a session that goes on.
func TestSessionEndWhileAnAnswerWaitsForAStuckMarkerSendsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		j.configure(func(j *markJournal) { j.delay = time.Hour }) // the marker ends only with its own limit of heardWait
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev-q", teaOrCoffee))
		r.speak(teaOrCoffee, tagged(2, 500*testMS))
		sleep(600 * time.Millisecond) // played; its marker is on its way until about 2.5 s
		r.hear("tea", true)
		sleep(DefaultQuiet + 300*time.Millisecond) // the turn has ended and waits for the marker
		if s := j.sends(); len(s) != 0 {
			t.Fatalf("setup: turns %+v, want the answer still waiting", s)
		}
		if m := j.marks(); len(m) != 0 {
			t.Fatalf("setup: markers %+v, want the question's still on its way", m)
		}
		r.stop()
		if s := j.sends(); len(s) != 0 {
			t.Errorf("turns %+v, want none after the session ended", s)
		}
		if p := r.log.problems(); strings.Contains(p, "turn is sent although") {
			t.Errorf("logged as sent: %q", p)
		}
	})
}

// staleReporter returns, at its first call, a snapshot taken before the choice opened, and only when released; later calls return the
// choice.
type staleReporter struct {
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (*staleReporter) CatchUp(context.Context, time.Duration) error { return nil }

func (r *staleReporter) OpenChoices() []robotelos.OpenChoice {
	if r.calls.Add(1) == 1 {
		close(r.entered)
		<-r.release
		return nil
	}
	return []robotelos.OpenChoice{{TriggerEventID: "trigger", QuestionEventID: "ev-q", ExpiresAt: time.Now().Add(time.Hour)}}
}

// Reading the choices from the turn and from the conversation can overlap: an older snapshot must not be set after a newer one.
// Run with -race.
func TestAnOlderChoiceSnapshotDoesNotOverwriteANewerOne(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	s := &Session{trigger: newBargeTrigger(newPlayout(&playoutFake{start: time.Now()}), nil, log), marks: newHeardMarks(nil, log)}
	rep := &staleReporter{entered: make(chan struct{}), release: make(chan struct{})}
	older, newer := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(older)
		s.refreshChoices(rep) // reads the older snapshot and waits
	}()
	<-rep.entered
	go func() {
		defer close(newer)
		s.refreshChoices(rep) // reads the newer snapshot
	}()
	select {
	case <-newer: // the newer one was set first: the older one must still not win
	case <-time.After(200 * time.Millisecond): // the newer one waits for the older one
	}
	close(rep.release)
	<-older
	<-newer
	if q := s.openQuestions(); !slices.Equal(q, []string{"ev-q"}) || !s.trigger.choiceOpen(time.Now()) {
		t.Errorf("open questions %q, choice open %v: the older snapshot overwrote the newer one", q, s.trigger.choiceOpen(time.Now()))
	}
}
