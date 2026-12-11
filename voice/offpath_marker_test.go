// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// The heard markers of a session without barge-in (issue #381, A4c), and the markers of a message cut by the end of the call, with and
// without barge-in.

// Acceptance 2 and 3: a message whose speech failed is marked as cut, with what the playout counted as played. Any message, not only a
// question.
func TestWithoutBargeInAMessageWhoseSpeechFailedIsMarkedWithWhatWasPlayed(t *testing.T) {
	for name, playback := range map[string]bool{"synthesis failed": false, "playback failed": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, j, _ := offMarkRig(t)
				if playback {
					r.call.mu.Lock()
					r.call.failOn, r.call.failErr = r.call.calls+10, errors.New("the track is gone")
					r.call.mu.Unlock()
				}
				r.deliver(agentSaid("ev1", longAnswer))
				c := r.next(longAnswer)
				if err := c.emit(tagged(2, 500*testMS)); err != nil {
					t.Fatal(err)
				}
				if playback {
					c.finish <- nil
				} else {
					sleep(200 * time.Millisecond)
					c.finish <- errors.New("voice service said no")
				}
				sleep(2 * time.Second)
				m := j.marks()
				if len(m) != 1 || m[0].eventID != "ev1" || m[0].err != nil {
					t.Fatalf("markers %+v, want one for ev1", m)
				}
				h := m[0].heard
				// The playout's counter: all 500 ms when the synthesis failed after them; when the tenth frame could not be played,
				// what of nine frames handed to the call was played by then (80 ms), not the 180 ms handed over.
				want := 500
				if playback {
					want = 80
				}
				if !h.Interrupted || h.PlayedMs != want || h.HeardText != estimateHeard(longAnswer, time.Duration(want)*time.Millisecond, false).HeardText {
					t.Errorf("marker %+v, want a cut one with %d ms played", h, want)
				}
			})
		})
	}
}

// peopleCall is a session's call that also reports how many people are in it.
type peopleSessionCall struct {
	*sessionCall
	people chan int
}

func (c *peopleSessionCall) People() <-chan int { return c.people }

const (
	testGrace = 5 * time.Second
	// longQuestion takes longer than the second played in the tests at the speaking rate, so that played_ms is not capped by total_ms.
	longQuestion = "Which one do you want, tea or coffee?"
)

// Acceptance 4, with the owner's decision of 2026-12-11: a message playing when the last person leaves is marked with what was played
// until that moment, also when it plays on, or out, during the grace. The marker is sent after the session ended, on a context of its
// own. With and without barge-in.
func TestTheCallEndingCutsTheMessageThatPlays(t *testing.T) {
	for _, bargeIn := range []bool{false, true} {
		for name, tc := range map[string]struct {
			id, text string
			question bool
			audio    time.Duration
		}{
			"a question playing past the grace":  {id: "ev-q", text: longQuestion, question: true, audio: 10 * time.Second},
			"a question played out in the grace": {id: "ev-q", text: longQuestion, question: true, audio: 2 * time.Second},
			"an ordinary message":                {id: "ev1", text: longAnswer, audio: 10 * time.Second},
		} {
			t.Run(name+map[bool]string{false: ", barge-in off", true: ", barge-in on"}[bargeIn], func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					j := &markJournal{choiceConversation: &choiceConversation{}}
					var call *peopleSessionCall
					r := newBargeRig(t, bargeIn, func(r *bargeRig) {
						j.chanConversation = r.conv
						call = &peopleSessionCall{sessionCall: r.call, people: make(chan int, 1)}
						r.s.Conversation, r.s.Transport, r.s.Grace = j, call, testGrace
					})
					call.people <- 1
					if tc.question {
						j.openQuestion(tc.id)
					}
					r.deliver(agentSaid(tc.id, tc.text))
					r.speak(tc.text, tagged(2, int(tc.audio/time.Millisecond)*testMS))
					sleep(time.Second)
					left := time.Now()
					call.people <- 0
					sleep(testGrace + time.Second)
					m := j.marks()
					if len(m) != 1 || m[0].eventID != tc.id || m[0].err != nil {
						t.Fatalf("markers %+v, want one for %s, sent", m, tc.id)
					}
					h := m[0].heard
					if !h.Interrupted || h.PlayedMs != 1000 || h.HeardText != estimateHeard(tc.text, time.Second, false).HeardText {
						t.Errorf("marker %+v, want a cut one with the 1000 ms played until the person left", h)
					}
					// A message that plays out in the grace is settled then; one that still plays when the session ends, after it.
					want := testGrace
					if tc.audio < testGrace {
						want = tc.audio - time.Second
					}
					if at := m[0].at.Sub(left); at != want {
						t.Errorf("the marker was sent %v after the person left, want %v", at, want)
					}
				})
			})
		}
	}
}

// A marker that does not come back at the end of the call holds the end of the session for heardWait at most, and is not written as a
// question heard in full.
func TestAStuckMarkerAtTheEndOfTheCallHoldsTheSessionTwoSecondsAtMost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j, _ := offMarkRig(t)
		j.configure(func(j *markJournal) { j.delay = time.Hour })
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev-q", teaOrCoffee))
		r.speak(teaOrCoffee, tagged(2, 10_000*testMS))
		sleep(time.Second)
		stopped := time.Now()
		r.stop()
		if took := time.Since(stopped); took != heardWait {
			t.Errorf("the session ended %v after it was stopped, want %v", took, heardWait)
		}
		m := j.marks()
		if len(m) != 1 || m[0].err == nil || !m[0].heard.Interrupted {
			t.Errorf("markers %+v, want the cut marker, timed out", m)
		}
	})
}

// Acceptance 6: the marker of a question is sent after its audio, and the next message's first audio reaches the call at once, while
// that marker is still on its way.
func TestWithoutBargeInTheNextMessageDoesNotWaitForAMarker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j, _ := offMarkRig(t)
		stuck := make(chan struct{})
		defer close(stuck)
		j.configure(func(j *markJournal) { j.stuck = stuck })
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev-q", teaOrCoffee))
		r.speak(teaOrCoffee, tagged(2, 500*testMS))
		sleep(time.Second)
		r.deliver(agentSaid("ev2", "Next."))
		c := r.next("Next.")
		emitted := time.Since(r.call.start)
		if err := c.emit(tagged(3, 200*testMS)); err != nil {
			t.Fatal(err)
		}
		c.finish <- nil
		synctest.Wait()
		i := slices.IndexFunc(r.call.written(), func(w playoutWrite) bool { return w.pcm[0] == 3 })
		if i < 0 {
			t.Fatal("the next message did not reach the call")
		}
		if at := r.call.written()[i].at; at != emitted {
			t.Errorf("the next message reached the call %v after its first audio, want at once", at-emitted)
		}
		if m := j.marks(); len(m) != 0 {
			t.Fatalf("setup: markers %+v, want the question's still on its way", m)
		}
	})
}

// Acceptance 7: an answer waits for the marker of its question up to heardWait, as with barge-in; it goes out after a late marker, and
// is sent when the wait ends, and logged, when the marker does not come back (issue #432, acceptance 2).
func TestWithoutBargeInAnAnswerWaitsForItsQuestionsMarker(t *testing.T) {
	for name, stuck := range map[string]bool{"marker late": false, "marker stuck": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, j, stt := offMarkRig(t)
				release := make(chan struct{})
				defer close(release)
				j.configure(func(j *markJournal) {
					j.delay = 1500 * time.Millisecond
					if stuck {
						j.stuck = release
					}
				})
				j.openQuestion("ev-q")
				r.deliver(agentSaid("ev-q", teaOrCoffee))
				r.speak(teaOrCoffee, tagged(2, 500*testMS))
				sleep(600 * time.Millisecond) // played; its marker is on its way until 2 s
				heard := time.Now()
				stt.ch <- Transcript{Text: "tea", Final: true}
				sleep(DefaultQuiet + heardWait + 100*time.Millisecond)
				s := j.sends()
				if stuck {
					if len(s) != 1 || s[0].at.Sub(heard) != DefaultQuiet+heardWait {
						t.Errorf("turns %+v, want the answer sent when the wait ended (%v)", s, heard.Add(DefaultQuiet+heardWait))
					}
					if p := r.log.problems(); strings.Count(p, "turn is sent although") != 1 || !strings.Contains(p, "ev-q") {
						t.Errorf("the answer sent without its question's marker was not logged: %q", p)
					}
					return
				}
				if got, want := j.order(), []string{"mark ev-q", "tea"}; !slices.Equal(got, want) {
					t.Fatalf("journal %q, want %q", got, want)
				}
				if m := j.marks()[0]; s[0].at != m.at {
					t.Errorf("the answer went out %v after the marker, want at once", s[0].at.Sub(m.at))
				}
			})
		})
	}
}

// Without barge-in a message longer than the playout holds is not failed: its synthesis waits for room instead. With barge-in the limit
// stays (TestBargeInLogsFailuresAndGoesOn).
func TestWithoutBargeInALongMessageWaitsForRoomInsteadOfFailing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j, _ := offMarkRig(t)
		r.deliver(agentSaid("ev1", longAnswer))
		c := r.next(longAnswer)
		if err := c.emit(tagged(2, 100*TTSRate)); err != nil {
			t.Fatal(err)
		}
		emitted := make(chan error, 1)
		go func() { emitted <- c.emit(tagged(3, 30*TTSRate)) }()
		sleep(time.Second)
		select {
		case err := <-emitted:
			t.Fatalf("30 s more were taken with 99 s waiting: %v", err)
		default:
		}
		sleep(15 * time.Second)
		if err := <-emitted; err != nil {
			t.Fatalf("emit = %v, want the audio taken once there is room", err)
		}
		c.finish <- nil
		sleep(120 * time.Second)
		if got, want := len(r.call.samples()), 130*TTSRate; got != want {
			t.Errorf("the call got %d samples, want all %d", got, want)
		}
		if p := r.log.problems(); strings.Contains(p, "could not") {
			t.Errorf("logged: %s", p)
		}
		if m := j.marks(); len(m) != 0 {
			t.Errorf("markers %+v, want none for a message played in full", m)
		}
	})
}

// synctest fails the test when a goroutine of the session is left behind: a synthesis waiting for room in the playout, and a marker on
// its way, at the end of the session.
func TestWithoutBargeInSessionEndLeavesNothingRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j, _ := offMarkRig(t)
		j.configure(func(j *markJournal) { j.delay = time.Hour })
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev-q", teaOrCoffee))
		r.speak(teaOrCoffee, tagged(2, 500*testMS))
		sleep(time.Second) // the question's marker is on its way
		r.deliver(agentSaid("ev1", longAnswer))
		c := r.next(longAnswer)
		if err := c.emit(tagged(3, 100*TTSRate)); err != nil {
			t.Fatal(err)
		}
		emitted := make(chan error, 1)
		go func() { emitted <- c.emit(tagged(3, 30*TTSRate)) }()
		sleep(time.Second)
		r.stop()
		if err := <-emitted; err == nil {
			t.Error("the waiting audio was taken by a stopped session")
		}
	})
}

// Every message in the playout when the session ends gets its marker: the one playing and the question queued behind it, with nothing
// of it played. Neither is lost between the goroutine that follows the playback and the end of the session.
func TestTheSessionEndMarksEveryMessageInThePlayout(t *testing.T) {
	for _, bargeIn := range []bool{false, true} {
		t.Run(map[bool]string{false: "barge-in off", true: "barge-in on"}[bargeIn], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				j := &markJournal{choiceConversation: &choiceConversation{}}
				r := newBargeRig(t, bargeIn, func(r *bargeRig) {
					j.chanConversation = r.conv
					r.s.Conversation = j
				})
				j.openQuestion("ev-q")
				r.deliver(agentSaid("ev1", longAnswer), agentSaid("ev-q", longQuestion))
				r.speak(longAnswer, tagged(2, 10_000*testMS))
				r.speak(longQuestion, tagged(3, 1000*testMS))
				sleep(time.Second)
				r.stop()
				m := j.marks()
				slices.SortFunc(m, func(a, b journalEntry) int { return strings.Compare(a.eventID, b.eventID) })
				if len(m) != 2 || m[0].eventID != "ev-q" || m[1].eventID != "ev1" {
					t.Fatalf("markers %+v, want one each for ev1 and ev-q", m)
				}
				if q, a := m[0].heard, m[1].heard; !q.Interrupted || q.PlayedMs != 0 || !a.Interrupted || a.PlayedMs != 1000 {
					t.Errorf("markers %+v and %+v, want the question cut with nothing played and the answer after 1000 ms", q, a)
				}
			})
		})
	}
}

// peopleRig is a session whose call reports people, with one person in it, and whose conversation is a markJournal.
func peopleRig(t *testing.T, bargeIn bool) (*bargeRig, *markJournal, *peopleSessionCall) {
	t.Helper()
	j := &markJournal{choiceConversation: &choiceConversation{}}
	var call *peopleSessionCall
	r := newBargeRig(t, bargeIn, func(r *bargeRig) {
		j.chanConversation = r.conv
		call = &peopleSessionCall{sessionCall: r.call, people: make(chan int, 1)}
		r.s.Conversation, r.s.Transport, r.s.Grace = j, call, testGrace
	})
	call.people <- 1
	synctest.Wait()
	return r, j, call
}

// A person who leaves and comes back hears what starts after that as usual: only the message that was playing when they left keeps
// its cap. The question queued behind it starts after the return and is a question heard in full.
func TestAPersonWhoComesBackHearsWhatStartsAfterwards(t *testing.T) {
	for _, bargeIn := range []bool{false, true} {
		t.Run(map[bool]string{false: "barge-in off", true: "barge-in on"}[bargeIn], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, j, call := peopleRig(t, bargeIn)
				j.openQuestion("ev-q")
				r.deliver(agentSaid("ev1", longAnswer), agentSaid("ev-q", longQuestion))
				r.speak(longAnswer, tagged(2, 3000*testMS))
				r.speak(longQuestion, tagged(3, 1000*testMS))
				sleep(time.Second)
				call.people <- 0 // leaves while ev1 plays and before ev-q starts
				sleep(time.Second)
				call.people <- 1 // back before ev-q starts
				sleep(3 * time.Second)
				m := j.marks()
				slices.SortFunc(m, func(a, b journalEntry) int { return strings.Compare(a.eventID, b.eventID) })
				if len(m) != 2 || m[0].eventID != "ev-q" || m[1].eventID != "ev1" {
					t.Fatalf("markers %+v, want one each for ev-q and ev1", m)
				}
				wantFullMarker(t, m[0], longQuestion)
				if h := m[1].heard; !h.Interrupted || h.PlayedMs != 1000 {
					t.Errorf("marker of ev1 %+v, want it cut at the 1000 ms played when the person left", h)
				}
			})
		})
	}
}

// A question that plays while the person is away and comes back keeps the cap of the moment they left.
func TestAQuestionPlayingWhenThePersonLeftKeepsItsCapAfterTheReturn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j, call := peopleRig(t, false)
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev-q", longQuestion))
		r.speak(longQuestion, tagged(3, 2000*testMS))
		sleep(time.Second)
		call.people <- 0
		sleep(500 * time.Millisecond)
		call.people <- 1
		sleep(2 * time.Second)
		m := j.marks()
		if len(m) != 1 || !m[0].heard.Interrupted || m[0].heard.PlayedMs != 1000 {
			t.Errorf("markers %+v, want ev-q cut at the 1000 ms played when the person left", m)
		}
	})
}

// A queued question that starts while the person is away, who does not come back, counts nothing as played.
func TestAQuestionThatStartsWhileNobodyIsThereIsMarkedWithNothingPlayed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j, call := peopleRig(t, false)
		j.openQuestion("ev-q")
		r.deliver(agentSaid("ev1", longAnswer), agentSaid("ev-q", longQuestion))
		r.speak(longAnswer, tagged(2, 2000*testMS))
		r.speak(longQuestion, tagged(3, 1000*testMS))
		sleep(time.Second)
		call.people <- 0 // ev-q starts at 2 s, ends at 3 s, all within the grace
		sleep(testGrace + time.Second)
		m := j.marks()
		slices.SortFunc(m, func(a, b journalEntry) int { return strings.Compare(a.eventID, b.eventID) })
		if len(m) != 2 || m[0].eventID != "ev-q" || m[1].eventID != "ev1" {
			t.Fatalf("markers %+v, want one each for ev-q and ev1", m)
		}
		if q := m[0].heard; !q.Interrupted || q.PlayedMs != 0 || q.HeardText != "" {
			t.Errorf("marker of ev-q %+v, want it cut with nothing played", q)
		}
		if a := m[1].heard; a.PlayedMs != 1000 {
			t.Errorf("marker of ev1 %+v, want 1000 ms played", a)
		}
	})
}
