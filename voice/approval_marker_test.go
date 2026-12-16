// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
)

// The heard marker of an approval question played in full, with spoke_before_end (ADR 0038 M14, issue #522).

const mayIBook = "May I book the table for two at seven?"

func approvalSaid(id, text string) client.Message {
	m := agentSaid(id, text)
	m.AsksApproval = true
	return m
}

// featureJournal is a markJournal whose server advertised spoke_before_end.
type featureJournal struct{ *markJournal }

func (featureJournal) HasServerFeature(name string) bool {
	return name == protocol.FeatureHeardSpokeBeforeEnd
}

// approvalRig is a session without barge-in whose conversation is a markJournal, with or without the feature, and whose recognizer is stt (nil: one
// without Busy). The turn ends after 50 ms of quiet.
func approvalRig(t *testing.T, feature bool, stt STT) (*bargeRig, *markJournal) {
	t.Helper()
	j := &markJournal{choiceConversation: &choiceConversation{}}
	r := newBargeRig(t, false, func(r *bargeRig) {
		j.chanConversation = r.conv
		r.s.Conversation = j
		if feature {
			r.s.Conversation = featureJournal{j}
		}
		if stt != nil {
			r.s.STT = stt
		}
		r.s.Quiet = 50 * time.Millisecond
	})
	return r, j
}

// playApproval delivers the approval question and lets it play 500 ms of audio; it returns when the playout started.
func playApproval(r *bargeRig) time.Time {
	r.deliver(approvalSaid("ev-a", mayIBook))
	started := time.Now()
	r.speak(mayIBook, tagged(2, 500*testMS))
	return started
}

func onlyMarker(t *testing.T, j *markJournal) journalEntry {
	t.Helper()
	m := j.marks()
	if len(m) != 1 || m[0].eventID != "ev-a" {
		t.Fatalf("markers %+v, want one of ev-a", m)
	}
	h := m[0].heard
	if h.Interrupted || h.HeardText != mayIBook || h.PlayedMs <= 0 || h.TotalMs != estimateTotal(mayIBook) {
		t.Errorf("marker %+v, want the question heard in full", h)
	}
	return m[0]
}

// Silent audio received over the whole window reads "no", sent once the margin after the playout end has passed; nothing is cut. ROBOTELOS_VOICE_BARGE_IN off.
func TestASilentApprovalQuestionIsMarkedNo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stt := &scriptSTT{ch: make(chan Transcript)}
		r, j := approvalRig(t, true, stt)
		defer silence(r)()
		started := playApproval(r)
		sleep(2 * time.Second)
		m := onlyMarker(t, j)
		if m.heard.SpokeBeforeEnd != protocol.SpokeNo {
			t.Errorf("spoke_before_end %q, want no", m.heard.SpokeBeforeEnd)
		}
		if after := m.at.Sub(started); after < 500*time.Millisecond+spokeMargin || after > 500*time.Millisecond+spokeMargin+100*time.Millisecond {
			t.Errorf("marker sent %v after the playout began, want right after its end plus the margin %v", after, spokeMargin)
		}
	})
}

// A loud frame during the playout reads "yes", and with ROBOTELOS_VOICE_BARGE_IN off nothing is interrupted or dropped.
func TestASoundDuringAnApprovalQuestionIsMarkedYes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stt := &scriptSTT{ch: make(chan Transcript)}
		r, j := approvalRig(t, true, stt)
		playApproval(r)
		sleep(200 * time.Millisecond)
		r.call.hearAudio(sound(2000, 20))
		sleep(2 * time.Second)
		if m := onlyMarker(t, j); m.heard.SpokeBeforeEnd != protocol.SpokeYes {
			t.Errorf("spoke_before_end %q, want yes", m.heard.SpokeBeforeEnd)
		}
		if n := len(r.call.samples()); n < 500*testMS || r.call.interrupted() != 0 {
			t.Errorf("the call got %d samples and %d interrupts, want all of the question and none", n, r.call.interrupted())
		}
	})
}

// Quiet speech that the recognizer was busy with near the end reads "yes", although its transcript comes after the window.
func TestQuietSpeechTranscribedLateIsMarkedYes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stt := &scriptSTT{ch: make(chan Transcript)}
		r, j := approvalRig(t, true, stt)
		playApproval(r)
		sleep(400 * time.Millisecond)
		stt.busy.Store(true)
		sleep(spokeMargin + 400*time.Millisecond)
		stt.busy.Store(false)
		stt.ch <- Transcript{Text: "hm", Final: true}
		sleep(2 * time.Second)
		if m := onlyMarker(t, j); m.heard.SpokeBeforeEnd != protocol.SpokeYes {
			t.Errorf("spoke_before_end %q, want yes", m.heard.SpokeBeforeEnd)
		}
	})
}

// A recognizer that cannot say whether it is busy gives "unknown" when nothing else was heard.
func TestARecognizerWithoutBusyGivesUnknown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, j := approvalRig(t, true, nil)
		playApproval(r)
		sleep(2 * time.Second)
		if m := onlyMarker(t, j); m.heard.SpokeBeforeEnd != protocol.SpokeUnknown {
			t.Errorf("spoke_before_end %q, want unknown", m.heard.SpokeBeforeEnd)
		}
	})
}

// A server that did not advertise the feature gets the marker in the old shape.
func TestTheApprovalMarkerHasTheOldShapeWithoutTheFeature(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stt := &scriptSTT{ch: make(chan Transcript)}
		r, j := approvalRig(t, false, stt)
		playApproval(r)
		sleep(2 * time.Second)
		if m := onlyMarker(t, j); m.heard.SpokeBeforeEnd != "" {
			t.Errorf("spoke_before_end %q, want none", m.heard.SpokeBeforeEnd)
		}
	})
}

// A yes spoken right after the question waits for the question's marker, which comes after the margin, and goes out after it.
func TestAYesWaitsForTheApprovalMarker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stt := &scriptSTT{ch: make(chan Transcript)}
		r, j := approvalRig(t, true, stt)
		j.configure(func(j *markJournal) { j.delay = 300 * time.Millisecond })
		playApproval(r)
		sleep(600 * time.Millisecond) // played out; the marker is due after the margin
		stt.ch <- Transcript{Text: "yes", Final: true}
		sleep(heardWait + time.Second)
		if got, want := j.order(), []string{"mark ev-a", "yes"}; !slices.Equal(got, want) {
			t.Fatalf("journal %q, want %q", got, want)
		}
		if m, s := j.marks()[0], j.sends()[0]; s.at != m.at || m.heard.SpokeBeforeEnd != protocol.SpokeYes {
			t.Errorf("the yes went out %v after the marker %+v, want at once and the marker yes", s.at.Sub(m.at), m.heard)
		}
	})
}

// With barge-in, the approval question is neither paused nor interrupted while it plays; the message after it is, as usual.
func TestAnApprovalQuestionIsNotInterruptedWhileItPlays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		j := &markJournal{choiceConversation: &choiceConversation{}}
		r := newTalkRig(t, func(r *bargeRig) {
			j.chanConversation = r.conv
			r.s.Conversation = featureJournal{j}
		})
		r.deliver(approvalSaid("ev-a", mayIBook))
		r.speak(mayIBook, tagged(2, 3000*testMS))
		sleep(time.Second)
		before := r.written(2)
		r.talk(600 * time.Millisecond)
		r.hear("hm", false) // an interim transcript pauses nothing either
		sleep(200 * time.Millisecond)
		if r.written(2) <= before {
			t.Error("the approval question was paused by the person's sound")
		}
		r.hear("please stop", true)
		if r.s.interrupt() || r.call.interrupted() != 0 {
			t.Fatal("the approval question was interrupted while it played")
		}
		sleep(3 * time.Second)
		if r.written(2) != 150 {
			t.Errorf("%d of 150 frames of the question played", r.written(2))
		}
		r.deliver(agentSaid("ev-b", longAnswer))
		r.speak(longAnswer, tagged(3, 10_000*testMS))
		sleep(time.Second)
		r.talkOver()
		if n := r.call.interrupted(); n != 1 {
			t.Errorf("the message after the question was interrupted %d times, want once", n)
		}
		if m := j.marks(); len(m) != 2 || m[0].eventID != "ev-a" || m[0].heard.SpokeBeforeEnd != protocol.SpokeYes || m[1].eventID != "ev-b" || !m[1].heard.Interrupted {
			t.Errorf("markers %+v, want ev-a heard with yes, then ev-b cut", m)
		}
	})
}

// A marker that gets no answer gives up so that the margin and its send fit in the turn's wait of heardWait after the playout end.
func TestAStuckApprovalMarkerGivesUpWithinTheTurnsWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stt := &scriptSTT{ch: make(chan Transcript)}
		r, j := approvalRig(t, true, stt)
		j.configure(func(j *markJournal) { j.delay = time.Hour })
		started := playApproval(r)
		sleep(500*time.Millisecond + heardWait + time.Second)
		m := j.marks()
		if len(m) != 1 || m[0].err == nil {
			t.Fatalf("markers %+v, want one that failed", m)
		}
		if after := m[0].at.Sub(started); after > 500*time.Millisecond+heardWait+50*time.Millisecond {
			t.Errorf("the marker gave up %v after the playout began, want within the playout and heardWait", after)
		}
	})
}

// silence makes the call deliver silent 20 ms frames, as a microphone without discontinuous transmission does, until the returned
// function is called.
func silence(r *bargeRig) (stop func()) {
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		for {
			r.call.hearAudio(sound(0, 20))
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	return func() {
		close(done)
		<-ended
	}
}

// A call that delivers no audio during the question cannot show silence: the marker reads "unknown", never "no".
func TestAnApprovalQuestionWithoutAudioFromTheCallIsMarkedUnknown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stt := &scriptSTT{ch: make(chan Transcript)}
		r, j := approvalRig(t, true, stt)
		playApproval(r)
		sleep(2 * time.Second)
		if m := onlyMarker(t, j); m.heard.SpokeBeforeEnd != protocol.SpokeUnknown {
			t.Errorf("spoke_before_end %q, want unknown", m.heard.SpokeBeforeEnd)
		}
	})
}
