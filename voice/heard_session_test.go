// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

// The heard markers of a session with barge-in (ADR 0038 M6 and M12, issue #198, A4a).

// journalEntry is a marker or a turn as the conversation got it.
type journalEntry struct {
	at      time.Time
	mark    bool
	eventID string
	heard   protocol.HeardContent
	err     error
	text    string
}

// markJournal is a conversation with choices that keeps the markers and turns in the order they came.
type markJournal struct {
	*choiceConversation

	jmu     sync.Mutex
	entries []journalEntry
	markErr error
	delay   time.Duration // a marker takes this long, or until its context ends
	stuck   chan struct{} // when set, a marker waits for it and not for its context
}

func (j *markJournal) Send(_ context.Context, text string, _ ...robotelos.SendOption) error {
	j.record(journalEntry{at: time.Now(), text: text})
	return nil
}

func (j *markJournal) MarkHeard(ctx context.Context, eventID string, h protocol.HeardContent) error {
	j.jmu.Lock()
	err, delay, stuck := j.markErr, j.delay, j.stuck
	j.jmu.Unlock()
	switch {
	case stuck != nil:
		<-stuck
		err = errors.New("released")
	case delay > 0:
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	j.record(journalEntry{at: time.Now(), mark: true, eventID: eventID, heard: h, err: err})
	return err
}

func (j *markJournal) record(e journalEntry) {
	j.jmu.Lock()
	defer j.jmu.Unlock()
	j.entries = append(j.entries, e)
}

func (j *markJournal) configure(f func(j *markJournal)) {
	j.jmu.Lock()
	defer j.jmu.Unlock()
	f(j)
}

func (j *markJournal) journal() []journalEntry {
	j.jmu.Lock()
	defer j.jmu.Unlock()
	return slices.Clone(j.entries)
}

func (j *markJournal) marks() []journalEntry {
	var out []journalEntry
	for _, e := range j.journal() {
		if e.mark {
			out = append(out, e)
		}
	}
	return out
}

func (j *markJournal) sends() []journalEntry {
	var out []journalEntry
	for _, e := range j.journal() {
		if !e.mark {
			out = append(out, e)
		}
	}
	return out
}

// openQuestion opens a choice whose question is the message id.
func (j *markJournal) openQuestion(id string) {
	j.set(func(c *choiceConversation) {
		c.open = []robotelos.OpenChoice{{TriggerEventID: "trigger", QuestionEventID: id, ExpiresAt: time.Now().Add(time.Hour)}}
	})
}

// markRig is a talkRig whose conversation is a markJournal.
func markRig(t *testing.T) (*talkRig, *markJournal) {
	t.Helper()
	j := &markJournal{choiceConversation: &choiceConversation{}}
	r := newTalkRig(t, func(r *bargeRig) {
		j.chanConversation = r.conv
		r.s.Conversation = j
	})
	return r, j
}

func agentSaid(id, text string) client.Message {
	m := agentMessage(text)
	m.EventID = id
	return m
}

const longAnswer = "Here is a long answer that the person will not hear to the end, because it goes on and on."

// playLong lets the agent speak a long message with the id for a second.
func (r *talkRig) playLong(id, text string) {
	r.deliver(agentSaid(id, text))
	r.speak(text, tagged(2, 10_000*testMS))
	sleep(time.Second)
}

func estimateTotal(text string) int {
	return rateMs(utf8.RuneCountInString(strings.Join(strings.Fields(text), " ")))
}

// (a) and issue acceptance 1.
func TestAnInterruptSendsOneMarkerBeforeTheTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		r.playLong("ev1", longAnswer)
		r.talkOver()
		sleep(DefaultQuiet + 100*time.Millisecond)
		got := j.journal()
		if len(got) != 2 || !got[0].mark || got[1].mark || got[1].text != "please stop" {
			t.Fatalf("journal %+v, want one marker, then the turn", got)
		}
		m := got[0]
		h := m.heard
		if m.eventID != "ev1" || !h.Interrupted || h.TotalMs != estimateTotal(longAnswer) {
			t.Errorf("marker %q %+v, want ev1, interrupted, total %d", m.eventID, h, estimateTotal(longAnswer))
		}
		if h.PlayedMs < 1000 || h.PlayedMs > 1700 {
			t.Errorf("played %d ms, want what the call played before the interrupt", h.PlayedMs)
		}
		if want := estimateHeard(longAnswer, time.Duration(h.PlayedMs)*time.Millisecond, false).HeardText; h.HeardText == "" || h.HeardText != want {
			t.Errorf("heard %q, want %q", h.HeardText, want)
		}
		if p := r.log.problems(); p != "" {
			t.Errorf("logged: %s", p)
		}
	})
}

// (b) and issue acceptance 2: a message cut before any of it was played, and one dropped from the queue.
func TestMessagesDroppedUnplayedAreMarkedWithNothingPlayed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		r.deliver(agentSaid("ev1", "The first answer."), agentSaid("ev2", "The second answer."))
		r.next("The first answer.") // synthesizing, nothing in the call yet
		r.s.interrupt()
		sleep(time.Second)
		got := j.marks()
		slices.SortFunc(got, func(a, b journalEntry) int { return strings.Compare(a.eventID, b.eventID) })
		if len(got) != 2 || got[0].eventID != "ev1" || got[1].eventID != "ev2" {
			t.Fatalf("markers %+v, want one each for ev1 and ev2", got)
		}
		for i, text := range []string{"The first answer.", "The second answer."} {
			h := got[i].heard
			if h.PlayedMs != 0 || h.HeardText != "" || !h.Interrupted || h.TotalMs != estimateTotal(text) {
				t.Errorf("%s: %+v, want nothing played of %d ms", got[i].eventID, h, estimateTotal(text))
			}
		}
	})
}

// (c): a message played in full gets no marker, and the next turn does not wait.
func TestAFullyPlayedMessageIsNotMarked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		r.deliver(agentSaid("ev1", "A short reply."))
		r.speak("A short reply.", tagged(2, 500*testMS))
		sleep(2 * time.Second)
		heard := time.Now()
		r.hear("next question", true)
		sleep(3 * time.Second)
		if m := j.marks(); len(m) != 0 {
			t.Errorf("markers %+v, want none", m)
		}
		if s := j.sends(); len(s) != 1 || s[0].at.Sub(heard) != DefaultQuiet {
			t.Errorf("turns %+v, want one, sent when the turn ended", s)
		}
	})
}

// offMarkRig is a session without barge-in whose conversation is a markJournal and whose recognizer the test plays.
func offMarkRig(t *testing.T) (*bargeRig, *markJournal, *scriptSTT) {
	t.Helper()
	stt := &scriptSTT{ch: make(chan Transcript)}
	j := &markJournal{choiceConversation: &choiceConversation{}}
	r := newBargeRig(t, false, func(r *bargeRig) {
		j.chanConversation = r.conv
		r.s.STT, r.s.Conversation = stt, j
	})
	return r, j, stt
}

// (c) and issue #381, acceptance 5: without barge-in nothing interrupts the speech, so an ordinary message is played in full, gets no
// marker, and no turn waits. (Renamed from TestWithoutBargeInNothingIsMarked: since #381 a session without barge-in does mark.)
func TestWithoutBargeInAnOrdinaryMessageIsPlayedInFullAndNotMarked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j, stt := offMarkRig(t)
		r.deliver(agentSaid("ev1", longAnswer))
		c := r.next(longAnswer)
		if err := c.emit(tagged(1, 1000*testMS)); err != nil {
			t.Fatal(err)
		}
		if r.s.interrupt() {
			t.Error("interrupt reported that it stopped the speech")
		}
		heard := time.Now()
		stt.ch <- Transcript{Text: "please stop", Final: true}
		r.deliver(said("typed", "")) // typed text of the person
		sleep(3 * time.Second)
		if c.ctx.Err() != nil {
			t.Error("the synthesis was cancelled")
		}
		c.finish <- nil
		sleep(time.Second)
		if m := j.marks(); len(m) != 0 {
			t.Errorf("markers %+v, want none", m)
		}
		if s := j.sends(); len(s) != 1 || s[0].at.Sub(heard) != DefaultQuiet {
			t.Errorf("turns %+v, want one, sent when the turn ended", s)
		}
		if n, want := len(r.call.samples()), 1000*testMS; n != want {
			t.Errorf("the call got %d samples, want all %d", n, want)
		}
		if n := r.call.interrupted(); n != 0 {
			t.Errorf("Interrupt was called %d times", n)
		}
	})
}

// (d) and issue acceptance 4: noise pauses and resumes the speech, and nothing is marked.
func TestNoiseIsNotMarked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		r.deliver(agentSaid("ev1", "An answer."))
		r.speak("An answer.", tagged(2, 2000*testMS))
		sleep(500 * time.Millisecond)
		r.talk(400 * time.Millisecond)
		sleep(5 * time.Second)
		if r.written(2) != 100 {
			t.Fatalf("setup: %d of 100 frames", r.written(2))
		}
		if m := j.marks(); len(m) != 0 {
			t.Errorf("markers %+v, want none", m)
		}
	})
}

// (e) and issue acceptance 6: a failed marker is logged and the turn still goes out after it.
func TestAFailedMarkerIsLoggedAndTheTurnIsSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		j.configure(func(j *markJournal) { j.markErr = errors.New("the server said no") })
		r.playLong("ev1", longAnswer)
		r.talkOver()
		sleep(DefaultQuiet + 100*time.Millisecond)
		got := j.journal()
		if len(got) != 2 || !got[0].mark || got[0].err == nil || got[1].text != "please stop" {
			t.Fatalf("journal %+v, want the failed marker, then the turn", got)
		}
		if p := r.log.problems(); !strings.Contains(p, "the server said no") {
			t.Errorf("the failure was not logged: %q", p)
		}
	})
}

// (e) and issue #432, acceptance 2: an answer to a choice whose question was cut goes out when the question's marker was sent, and
// also when it failed, logged by the question id: the server judges whether the question was heard.
func TestAnAnswerToACutQuestionNeedsItsMarker(t *testing.T) {
	for name, tc := range map[string]struct {
		markErr error
		logged  bool
	}{
		"marker sent":   {},
		"marker failed": {markErr: errors.New("the server said no"), logged: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, j := markRig(t)
				j.configure(func(j *markJournal) { j.markErr = tc.markErr })
				r.playLong("ev-q", "Which one do you want, tea or coffee?")
				r.talkOver()
				j.openQuestion("ev-q")
				r.deliver(client.Message{Type: protocol.TypeObligation}) // the choice arrives
				sleep(DefaultQuiet + 100*time.Millisecond)
				if s := j.sends(); len(s) != 1 {
					t.Fatalf("turns %+v, want the answer sent", s)
				}
				want := 0
				if tc.logged {
					want = 1
				}
				if n := strings.Count(r.log.problems(), "turn is sent although"); n != want {
					t.Errorf("the answer sent without its question's marker logged %d times, want %d: %q", n, want, r.log.problems())
				}
				r.deliver(agentSaid("ev3", "Still here."))
				r.speak("Still here.", tagged(3, testFrame)) // the session goes on
			})
		})
	}
}

// (e): a choice that names no question, or a question that was not cut, puts no rule on the answer.
func TestAnAnswerToAQuestionThatWasNotCutIsSent(t *testing.T) {
	for name, question := range map[string]string{"no question id": "", "another question": "ev-other"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, j := markRig(t)
				j.configure(func(j *markJournal) { j.markErr = errors.New("the server said no") })
				r.playLong("ev1", longAnswer)
				r.talkOver()
				j.openQuestion(question)
				r.deliver(client.Message{Type: protocol.TypeObligation})
				sleep(DefaultQuiet + 100*time.Millisecond)
				if s := j.sends(); len(s) != 1 {
					t.Errorf("turns %+v, want the answer sent", s)
				}
			})
		})
	}
}

// (e) and issue #432, acceptance 1: a marker that does not come back holds the turn for 2 s at most; then the turn is sent, also an
// answer to the marker's question, which is logged by the question id.
func TestAStuckMarkerHoldsTheTurnForTwoSecondsAtMost(t *testing.T) {
	for name, choice := range map[string]bool{"plain turn": false, "choice answer": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, j := markRig(t)
				stuck := make(chan struct{})
				j.configure(func(j *markJournal) { j.stuck = stuck })
				defer close(stuck)
				r.playLong("ev1", longAnswer)
				heard := time.Now()
				r.talkOver()
				heard = heard.Add(600 * time.Millisecond) // talkOver talks for 600 ms before the words
				if choice {
					j.openQuestion("ev1")
					r.deliver(client.Message{Type: protocol.TypeObligation})
				}
				sleep(5 * time.Second)
				s := j.sends()
				if n := strings.Count(r.log.problems(), "turn is sent although"); n != map[bool]int{true: 1}[choice] || choice != strings.Contains(r.log.problems(), "question=ev1") {
					t.Errorf("the answer sent without its question's marker logged %d times (choice %v): %q", n, choice, r.log.problems())
				}
				if len(s) != 1 || s[0].at.Sub(heard) != DefaultQuiet+heardWait {
					t.Errorf("turns %+v, want one sent 2 s after the turn ended (%v)", s, heard.Add(DefaultQuiet+heardWait))
				}
			})
		})
	}
}

// (f): two cuts give two markers, and turns keep their order while they wait.
func TestTwoCutsGiveTwoMarkersAndTheTurnsKeepTheirOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		j.configure(func(j *markJournal) { j.delay = 1200 * time.Millisecond })
		r.playLong("evA", longAnswer)
		r.s.interrupt()
		r.deliver(agentSaid("evB", "Another long answer that is cut as well, before its end."))
		r.speak("Another long answer that is cut as well, before its end.", tagged(3, 10_000*testMS))
		sleep(200 * time.Millisecond)
		r.s.interrupt()
		r.hear("first", true)
		sleep(time.Second) // the first turn ends and waits for the second marker
		r.hear("second", true)
		sleep(4 * time.Second)
		var got []string
		for _, e := range j.journal() {
			if e.mark {
				got = append(got, "mark "+e.eventID)
			} else {
				got = append(got, e.text)
			}
		}
		if want := []string{"mark evA", "mark evB", "first", "second"}; !slices.Equal(got, want) {
			t.Errorf("journal %q, want %q", got, want)
		}
	})
}

// (i): synctest fails the test when the marker sender, or a turn waiting for it, is left behind.
func TestSessionEndWhileMarkersWaitLeavesNothingRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		j.configure(func(j *markJournal) { j.delay = time.Hour })
		r.playLong("evA", longAnswer)
		r.s.interrupt()
		r.deliver(agentSaid("evB", "Second."))
		r.speak("Second.", tagged(3, 10_000*testMS))
		sleep(200 * time.Millisecond)
		r.s.interrupt()
		r.hear("please wait", true)
		sleep(DefaultQuiet + 100*time.Millisecond) // the turn waits for the markers
		r.stop()
		if m := j.marks(); len(m) == 0 || m[0].err == nil {
			t.Errorf("markers %+v, want the first one ended by the session's end", m)
		}
	})
}

// A reply to a message from before the interrupt is dropped unspoken (admit): it gets a marker with nothing played, and the next turn
// waits for that marker too (ADR 0038 M6; issue #198, acceptance 2).
func TestAStaleReplyDroppedUnspokenIsMarkedBeforeTheTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := markRig(t)
		j.configure(func(j *markJournal) { j.delay = 500 * time.Millisecond })
		r.deliver(said("e1", "voice"))
		r.playLong("ev1", longAnswer)
		r.talkOver()
		late := replyMessage("A late reply to the first message.", "e1")
		late.EventID = "ev-late"
		r.deliver(late)
		r.noSynthesis()
		sleep(3 * time.Second)
		var order []string
		for _, e := range j.journal() {
			if e.mark {
				order = append(order, "mark "+e.eventID)
				if e.eventID == "ev-late" && (e.heard.PlayedMs != 0 || e.heard.HeardText != "" || !e.heard.Interrupted ||
					e.heard.TotalMs != estimateTotal(late.Text)) {
					t.Errorf("marker of the stale reply %+v, want nothing played", e.heard)
				}
			} else {
				order = append(order, e.text)
			}
		}
		if want := []string{"mark ev1", "mark ev-late", "please stop"}; !slices.Equal(order, want) {
			t.Errorf("journal %q, want %q", order, want)
		}
	})
}
