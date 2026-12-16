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

// A message that asks to confirm a guessed value (asks_confirmation, issue #522 part 3a) gets the same heard marker as an approval
// question: played in full, with spoke_before_end, and the person's turn waits for it.

func confirmSaid(id, text string) client.Message {
	m := agentSaid(id, text)
	m.AsksConfirmation = []string{"cfm_one"}
	return m
}

func TestAQuestionThatAsksToConfirmIsMarkedWithSpokeBeforeEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stt := &scriptSTT{ch: make(chan Transcript)}
		r, j := approvalRig(t, true, stt)
		defer silence(r)()
		r.deliver(confirmSaid("ev-a", mayIBook))
		r.speak(mayIBook, tagged(2, 500*testMS))
		sleep(2 * time.Second)
		if m := onlyMarker(t, j); m.heard.SpokeBeforeEnd != protocol.SpokeNo {
			t.Errorf("spoke_before_end %q, want no", m.heard.SpokeBeforeEnd)
		}
	})
}

func TestAYesWaitsForTheMarkerOfAQuestionThatAsksToConfirm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stt := &scriptSTT{ch: make(chan Transcript)}
		r, j := approvalRig(t, true, stt)
		j.configure(func(j *markJournal) { j.delay = 300 * time.Millisecond })
		r.deliver(confirmSaid("ev-a", mayIBook))
		r.speak(mayIBook, tagged(2, 500*testMS))
		sleep(600 * time.Millisecond)
		stt.ch <- Transcript{Text: "yes", Final: true}
		sleep(heardWait + time.Second)
		if got, want := j.order(), []string{"mark ev-a", "yes"}; !slices.Equal(got, want) {
			t.Fatalf("journal %q, want %q", got, want)
		}
	})
}

// Unlike an approval question, a question that asks to confirm a guess is interruptible: barge-in cuts it as any reply, and its marker is
// the plain cut one, without spoke_before_end.
func TestAQuestionThatAsksToConfirmIsInterruptible(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		j := &markJournal{choiceConversation: &choiceConversation{}}
		r := newTalkRig(t, func(r *bargeRig) {
			j.chanConversation = r.conv
			r.s.Conversation = featureJournal{j}
		})
		r.deliver(confirmSaid("ev-a", longAnswer))
		r.speak(longAnswer, tagged(2, 10_000*testMS))
		sleep(time.Second)
		r.talkOver()
		if n := r.call.interrupted(); n != 1 {
			t.Fatalf("the question was interrupted %d times, want once", n)
		}
		sleep(heardWait)
		m := j.marks()
		if len(m) != 1 || m[0].eventID != "ev-a" || !m[0].heard.Interrupted || m[0].heard.SpokeBeforeEnd != "" {
			t.Fatalf("markers %+v, want ev-a cut, without spoke_before_end", m)
		}
	})
}
