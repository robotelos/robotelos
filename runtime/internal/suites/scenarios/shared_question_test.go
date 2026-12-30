//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"testing"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// A question that the assistant asks before it has a plan belongs to the person whose request it is about (issue 410). In a
// conversation that two members share, what the other member says is their own: it does not answer the question, does not put it
// aside, and their own question does not replace it. The person who was asked can still answer it, and the work runs as them.

var bob = server.Principal{ID: "par_bob", Account: alice.Account, Display: "Bob", Via: server.ViaDirect}

type sharedTalk struct {
	w     *world
	alice *robotelos.Conversation
	bob   *robotelos.Conversation
	agent string
	wait  string // alice's question
}

// sharedQuestion starts a group conversation of alice with the concierge, lets bob join it, and has alice ask for a table: the
// planner (the first of models) asks her when.
func sharedQuestion(t *testing.T, models ...string) *sharedTalk {
	t.Helper()
	w := inputWorld(t, models...)
	w.interp.On("never mind", InterpretCancel)
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv, err := w.client.StartGroup(w.ctx, "Dinner", "concierge")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Invite(w.ctx, bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	bconv, err := telephoneScenarioClient(t, w, bob, "text").Join(w.ctx, conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	s := &sharedTalk{w: w, alice: conv, bob: bconv}
	for _, p := range conv.Participants() {
		if p.Kind == "agent" {
			s.agent = p.ID
		}
	}
	if s.agent == "" {
		t.Fatal("the group has no agent")
	}
	s.send(conv, "Book a table for two")
	w.eventually("alice's question to be open", func() bool {
		return w.waits("OPEN") == 1 && w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	s.wait = w.str(`SELECT wait_id FROM robotelos_engine_waits WHERE status = 'OPEN'`)
	return s
}

func (s *sharedTalk) send(conv *robotelos.Conversation, text string) {
	s.w.t.Helper()
	if err := conv.Send(s.w.ctx, text, robotelos.Mention(s.agent)); err != nil {
		s.w.t.Fatal(err)
	}
}

// replies counts the replies the agent has written to turns with the text: it composes a reply after it has acted on the turn.
func (s *sharedTalk) replies(text string) int {
	n := 0
	for _, r := range s.w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindUserMessage && f.Data["text"] == text {
				n++
			}
		}
	}
	return n
}

// bobSays sends bob's turn, waits for the agent's reply and for every run to end, and checks that alice's question is untouched.
func (s *sharedTalk) bobSays(text string) {
	w := s.w
	w.t.Helper()
	before := s.replies(text)
	s.send(s.bob, text)
	w.eventually("the reply to bob", func() bool { return s.replies(text) > before })
	w.eventually("every run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING'`) == 0
	})
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE wait_id = $1`, s.wait); got != "OPEN" {
		w.t.Errorf("after bob said %q alice's question is %s, want OPEN", text, got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->>'wait_id' = $1`, s.wait); n != 0 {
		w.t.Errorf("after bob said %q %d runs answer alice's question, want 0", text, n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->'origin'->>'Subject' = $1`, alice.ID); n != 1 {
		w.t.Errorf("after bob said %q %d runs act for alice, want only her request", text, n)
	}
	if w.t.Failed() {
		w.t.FailNow()
	}
}

// aliceAnswers answers alice's question as her: the answer runs as alice and closes it.
func (s *sharedTalk) aliceAnswers() {
	w := s.w
	w.t.Helper()
	s.send(s.alice, "at 19:00")
	w.eventually("alice's answer to run to its end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->>'wait_id' = $1 AND status = 'COMPLETED'`, s.wait) == 1
	})
	if got := w.str(`SELECT request->'origin'->>'Subject' FROM robotelos_engine_runs WHERE request->>'wait_id' = $1`, s.wait); got != alice.ID {
		w.t.Errorf("alice's answer runs as %q, want %q", got, alice.ID)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE wait_id = $1`, s.wait); got != "RESOLVED" {
		w.t.Errorf("alice's question is %s after her answer, want RESOLVED", got)
	}
}

// Bob's "at 19:00" is not an answer to alice's question: it is a request of his own, and the planner asks him.
func TestAnotherMembersAnswerDoesNotAnswerTheQuestion(t *testing.T) {
	s := sharedQuestion(t, AskForTime, AskForTime, ReserveAnswer)
	s.bobSays("at 19:00")
	s.aliceAnswers()
}

// Bob's own request does not put alice's question aside.
func TestAnotherMembersRequestDoesNotCloseTheQuestion(t *testing.T) {
	s := sharedQuestion(t, AskForTime, ReserveAnswer, ReserveAnswer)
	s.bobSays("Book a table for two at 19:00")
	s.aliceAnswers()
}

// Bob's "never mind" does not stop alice's question: for him nothing is open.
func TestAnotherMembersNeverMindDoesNotCancelTheQuestion(t *testing.T) {
	s := sharedQuestion(t, AskForTime, ReserveAnswer)
	s.bobSays("never mind")
	if f := s.w.factOf(narrator.KindWorkCancelled); f != nil {
		t.Errorf("bob was told that alice's work was cancelled: %v", f)
	}
	s.aliceAnswers()
}

// Bob's request that the planner asks him about opens his own question and leaves alice's open.
func TestAnotherMembersQuestionDoesNotSupersedeTheQuestion(t *testing.T) {
	s := sharedQuestion(t, AskForTime, AskForTime, ReserveAnswer)
	s.bobSays("Book a table for two")
	if n := s.w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE status = 'OPEN' AND $1 = ANY(responders)`, bob.ID); n != 1 {
		t.Errorf("bob has %d open questions, want his own", n)
	}
	s.aliceAnswers()
}
