//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/suites/scenarios"
)

// A person who asks to hear an open approval question, or an open question of guessed values, again gets the whole question again,
// written by the model from what is stored and marked like the question itself, so that the voice gateway reports what was heard of it
// and a later yes heard in full counts (robotelos/robotelos#522). A requested repeat counts neither as a time the question was asked
// again after an unheard yes nor as a reply that asked a guess, and it works after either was given up on.

const repeatWords = "can you repeat that?"

const (
	interpretRepeatYes = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REPEAT_QUESTION"},{"key":"b","kind":"APPROVE"}]}`
	interpretRepeatNo  = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REJECT"},{"key":"b","kind":"REPEAT_QUESTION"}]}`
	// interpretRepeatAnswer asks to hear it again and gives the guessed time, unsaid, and the name in one turn.
	interpretRepeatAnswer = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REPEAT_QUESTION"},` +
		`{"key":"b","kind":"ANSWER_INPUT","values":[{"field":"time","value":"18:30"},{"field":"name","value":"Anna"}]}]}`
)

func repeatInterpreter() *scenarios.ScriptedInterpreter {
	return scenarios.NewScriptedInterpreter().On(repeatWords, scenarios.InterpretRepeat).On("repeat it, yes", interpretRepeatYes).
		On("no, and repeat it", interpretRepeatNo).On("yes", scenarios.InterpretApprove).On("no", scenarios.InterpretReject)
}

func repeatAgent(w *spokenWorld, m narrator.Model) *Agent {
	return &Agent{Conversations: w.st, DB: w.app, AgentID: "concierge", Interpreter: &interaction.Interpreter{Model: repeatInterpreter()}, Narrator: &narrator.Narrator{Model: m}}
}

// noRepeatAct says that no narrator request was given the act REPEAT_QUESTION as a fact: an unmarked copy of the question would follow it.
func noRepeatAct(t *testing.T, reqs []narrator.Request) {
	t.Helper()
	for _, req := range reqs {
		for _, f := range req.Facts {
			if f.Kind == narrator.KindUserAct && f.Data["kind"] == interaction.ActRepeatQuestion {
				t.Errorf("the narrator was given the act %s: %+v", interaction.ActRepeatQuestion, f)
			}
		}
	}
}

func textOf(t *testing.T, e protocol.Event) string {
	t.Helper()
	var mc protocol.MessageContent
	if err := json.Unmarshal(e.Content, &mc); err != nil {
		t.Fatal(err)
	}
	return protocol.MessageText(mc.Parts)
}

func TestARequestToRepeatAsksTheWholeApprovalQuestionAgain(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	turn := w.say(t, message(t, repeatWords, protocol.ModalityVoice))
	out, err := repeatAgent(w, narr).Reply(t.Context(), turn)
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	qs := w.questions(t)
	if len(qs) != 2 || qs[1].EventID != repeatEventID(w.waitID, turn[0].EventID) || qs[1].Sender != "par_agent" || len(qs[1].Relations) != 0 {
		t.Fatalf("want the question and its repeat under the id of the wait and the request, from the agent: %+v", qs)
	}
	var repeated []narrator.Fact
	for _, req := range narr.Requests() {
		for _, f := range req.Facts {
			if f.Kind == narrator.KindApprovalRepeated {
				repeated = append(repeated, f)
			}
		}
	}
	if len(repeated) != 1 || repeated[0].Data["what"] != "Book a taxi" || repeated[0].Data["objective"] != "a taxi" {
		t.Errorf("the narrator was not given the whole question to repeat: %+v", repeated)
	}
	noRepeatAct(t, narr.Requests())
	if !out.Silent {
		t.Errorf("the turn says more than the repeated question: %+v", out)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 0 {
		t.Errorf("%d approvals", n)
	}
}

// Voice scenario (a): a spoken yes over the question approves nothing and asks it again; the person asks to hear it again; a yes after
// the repeat, heard in full, approves.
func TestAYesHeardInFullAfterARepeatApproves(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	a := repeatAgent(w, narr)
	if _, err := a.Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Reply(t.Context(), w.say(t, message(t, repeatWords, protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	qs := w.questions(t)
	if len(qs) != 3 {
		t.Fatalf("%d questions, want the question, the one asked again and the repeat", len(qs))
	}
	w.heard(t, qs[2].EventID, whole(textOf(t, qs[2])))
	if _, err := a.Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 1 {
		t.Errorf("%d approvals for a yes to the repeat heard in full, want 1", n)
	}
}

// A repeat is not one of the two times the question is asked again after an unheard yes, and it works after the give-up.
func TestARepeatIsNoReaskAndWorksAfterTheGiveUp(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	a := repeatAgent(w, narr)
	for i, words := range []string{"yes", repeatWords, "yes", "yes"} {
		if _, err := a.Reply(t.Context(), w.say(t, message(t, words, protocol.ModalityVoice))); err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
		gaveUp := narr.CallsWithKind(narrator.KindSpokenYesGaveUp)
		if gaveUp != map[bool]int{true: 1, false: 0}[i == 3] {
			t.Fatalf("turn %d (%q): told %d times that nothing was approved", i, words, gaveUp)
		}
	}
	if n := len(w.questions(t)); n != 4 {
		t.Fatalf("%d questions, want the question, two asked again and the repeat", n)
	}
	if _, err := a.Reply(t.Context(), w.say(t, message(t, repeatWords, protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	qs := w.questions(t)
	if len(qs) != 5 {
		t.Fatalf("%d questions after a repeat after the give-up, want 5", len(qs))
	}
	w.heard(t, qs[4].EventID, whole(textOf(t, qs[4])))
	if _, err := a.Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 1 {
		t.Errorf("%d approvals for a heard yes after the give-up and a repeat, want 1", n)
	}
}

func TestARetryOfARepeatPostsItOnce(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	turn := w.say(t, message(t, repeatWords, protocol.ModalityVoice))
	for range 2 {
		if _, err := repeatAgent(w, narr).Reply(t.Context(), turn); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(w.questions(t)); n != 2 {
		t.Errorf("%d questions, want the question and one repeat", n)
	}
	if n := narr.CallsWithKind(narrator.KindApprovalRepeated); n != 1 {
		t.Errorf("the repeat was written %d times, want once", n)
	}
}

// A yes in the same turn as the request to repeat approves nothing, typed or spoken: the question is repeated.
func TestARepeatWithAYesApprovesNothing(t *testing.T) {
	for name, modality := range map[string]string{"typed": "", "spoken": protocol.ModalityVoice} {
		t.Run(name, func(t *testing.T) {
			w := approvalWaiting(t)
			w.heard(t, w.questionID, whole(spokenQuestion))
			if _, err := repeatAgent(w, scenarios.NewScriptedNarrator()).Reply(t.Context(), w.say(t, message(t, "repeat it, yes", modality))); err != nil {
				t.Fatal(err)
			}
			if n := w.decisions(t, engine.DecisionApprove); n != 0 {
				t.Errorf("%d approvals", n)
			}
			if n := len(w.questions(t)); n != 2 {
				t.Errorf("%d questions, want the question and its repeat", n)
			}
		})
	}
}

func TestARepeatWithANoRejects(t *testing.T) {
	w := approvalWaiting(t)
	if _, err := repeatAgent(w, scenarios.NewScriptedNarrator()).Reply(t.Context(), w.say(t, message(t, "no, and repeat it", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if n := w.decisions(t, engine.DecisionReject); n != 1 {
		t.Errorf("%d rejections, want 1", n)
	}
	if n := len(w.questions(t)); n != 1 {
		t.Errorf("%d questions, want no repeat of a question that was declined", n)
	}
}

// Only the person who started the work hears its question again on request.
func TestARepeatFromAnotherMemberRepeatsNothing(t *testing.T) {
	w := approvalWaiting(t)
	guest := "par_guest"
	w.append(t, "par_owner", protocol.Event{EventID: "evt_guest_joins", Type: protocol.TypeParticipant, StateKey: &guest, Content: mustRaw(t, protocol.ParticipantContent{
		Kind: "member", Role: "member", Membership: "join", Verification: "authenticated",
	})})
	narr := scenarios.NewScriptedNarrator()
	theirs := []protocol.Event{w.append(t, guest, protocol.Event{EventID: "evt_guest_repeat", Type: protocol.TypeMessage, Content: message(t, repeatWords, protocol.ModalityVoice)})}
	if _, err := repeatAgent(w, narr).Reply(t.Context(), theirs); err != nil {
		t.Fatal(err)
	}
	if n := len(w.questions(t)); n != 1 || narr.CallsWithKind(narrator.KindApprovalRepeated) != 0 {
		t.Errorf("%d questions after another member's request, want no repeat", n)
	}
	noRepeatAct(t, narr.Requests())
}

// whichAsked says that the person was asked which work they mean, and nothing was repeated.
func whichAsked(t *testing.T, w *spokenWorld, narr *scenarios.ScriptedNarrator, questions int) {
	t.Helper()
	if n := narr.CallsWithKind(narrator.KindWhichWork); n != 1 {
		t.Errorf("asked %d times which work, want once", n)
	}
	if n := narr.CallsWithKind(narrator.KindApprovalRepeated); n != 0 {
		t.Errorf("a question was repeated %d times without knowing which", n)
	}
	if n := len(w.questions(t)); n != questions {
		t.Errorf("%d questions, want %d", n, questions)
	}
}

// With two approvals open the person is asked which question they mean; none is picked.
func TestARepeatWithTwoApprovalsOpenAsksWhich(t *testing.T) {
	w := approvalWaiting(t)
	runID, _, err := engine.Submit(t.Context(), w.app, engine.Request{
		AgentID: "agent", AccountID: "acct_1", ConversationID: "conv_b", TriggerEventID: "evt_b2", Text: "book a table", Origin: engine.Origin{Principal: "par_owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(t.Context(), `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, node_key)
		VALUES ('wait_ap2', 'acct_1', 'conv_b', $1, 'APPROVAL', 'book a table', '{"objective":"a table","what":"Book a table","details":{"time":"20:00"}}', 1,
		        now() + interval '1 hour', 'await:table')`, runID); err != nil {
		t.Fatal(err)
	}
	narr := scenarios.NewScriptedNarrator()
	if _, err := repeatAgent(w, narr).Reply(t.Context(), w.say(t, message(t, repeatWords, protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	whichAsked(t, w, narr, 1)
}

// An approval and a question of guessed values open together: the person is asked which, too.
func TestARepeatWithAnApprovalAndAGuessOpenAsksWhich(t *testing.T) {
	w := approvalWaiting(t)
	_, _ = guessWorld(t, w, "wait_sg", "book", "")
	narr := scenarios.NewScriptedNarrator()
	if _, err := repeatAgent(w, narr).Reply(t.Context(), w.say(t, message(t, repeatWords, protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	whichAsked(t, w, narr, 1)
	if n := len(w.guessQuestions(t)); n != 1 {
		t.Errorf("%d guess questions, want no repeat", n)
	}
}

// The question a spoken yes answers is found only by the ids of the approval's own questions: another agent message that is marked as
// asking for an approval names no approval, and a marker of it approves nothing.
func TestAnUnkeyedMessageThatAsksAnApprovalIsNotTheQuestion(t *testing.T) {
	w := approvalWaiting(t)
	w.append(t, "par_agent", protocol.Event{EventID: "evt_other_question", Type: protocol.TypeMessage, Content: mustRaw(t, protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart(spokenQuestion)}, Agent: &protocol.AgentRef{AgentID: "concierge"}, AsksApproval: true,
	})})
	w.heard(t, "evt_other_question", whole(spokenQuestion))
	if _, err := repeatAgent(w, scenarios.NewScriptedNarrator()).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 0 {
		t.Errorf("%d approvals for a yes after a message that is none of the approval's questions", n)
	}
}

// guessQuestions are the agent messages that ask to confirm a guess, in order.
func (w *spokenWorld) guessQuestions(t *testing.T) []protocol.Event {
	t.Helper()
	var out []protocol.Event
	if err := w.st.View(store.WithAccount(t.Context(), "acct_1"), "conv_b", func(r store.Reader) error {
		for _, e := range r.Messages(r.Head()) {
			var mc protocol.MessageContent
			if json.Unmarshal(e.Content, &mc) == nil && mc.Agent != nil && len(mc.AsksConfirmation) > 0 {
				out = append(out, e)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func guessRepeatAgent(w *spokenWorld, m narrator.Model) *Agent {
	interp := scenarios.NewScriptedInterpreter().On(repeatWords, scenarios.InterpretRepeat).On("yes", scenarios.InterpretValues("time", "18:30")).
		On("repeat that, yes, Anna", interpretRepeatAnswer)
	return guessTurnAgent(w, interp, m)
}

func TestARequestToRepeatAsksTheGuessAgainMarkedAndAHeardYesTakesIt(t *testing.T) {
	w, key, _ := newGuessWorld(t, "")
	m := newGuessModel(true)
	a := guessRepeatAgent(w, m)
	turn := w.say(t, message(t, repeatWords, protocol.ModalityVoice))
	out, err := a.Reply(t.Context(), turn)
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if !out.Silent {
		t.Errorf("the turn says more than the repeated question: %+v", out)
	}
	qs := w.guessQuestions(t)
	if len(qs) != 2 || qs[1].EventID != guessRepeatEventID(w.runOf(t, w.waitID), turn[0].EventID) || len(qs[1].Relations) != 0 || qs[1].Sender != "par_agent" {
		t.Fatalf("want the question and its repeat, unrelated, under the id of the wait and the request: %+v", qs)
	}
	var mc protocol.MessageContent
	if err := json.Unmarshal(qs[1].Content, &mc); err != nil || !slices.Equal(mc.AsksConfirmation, []string{key}) {
		t.Fatalf("the repeat is not marked with the guess: %+v %v", mc, err)
	}
	for _, facts := range *m.facts {
		for _, f := range facts {
			if f.Kind == narrator.KindUserAct && f.Data["kind"] == interaction.ActRepeatQuestion {
				t.Errorf("the narrator was given the act %s", interaction.ActRepeatQuestion)
			}
			// The repeat is the question alone: the person's words are no fact of it (with them, the lab model quoted the guess at
			// the first attempt in 0 of 6 runs, without them in 6 of 6).
			if f.Kind == narrator.KindUserMessage {
				t.Errorf("the narrator was given the person's words for the repeat: %+v", f)
			}
		}
	}
	w.heard(t, qs[1].EventID, whole(protocol.MessageText(mc.Parts)))
	if _, err := a.Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if kept := w.keptOn(t, w.waitID); kept["time"] != "18:30" {
		t.Errorf("a yes to the repeat heard in full was not taken: %v", kept)
	}
}

// A repeat is no reply to a spoken message: it does not count toward the replies after which a spoken guess is given up on, and it
// works after the give-up.
func TestARepeatOfAGuessDoesNotCountAndWorksAfterTheGiveUp(t *testing.T) {
	w, _, _ := newGuessWorld(t, "")
	m := newGuessModel(true)
	a := guessRepeatAgent(w, m)
	for i, words := range []string{"yes", repeatWords, "yes", "yes"} {
		msg := w.say(t, message(t, words, protocol.ModalityVoice))
		out, err := a.Reply(t.Context(), msg)
		if err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
		gaveUp := len(m.last(narrator.KindGuessSpokenGaveUp)) == 1
		if words == "yes" && gaveUp != (i == 3) {
			t.Fatalf("turn %d: gave up %v", i, gaveUp)
		}
		if !out.Silent {
			w.reply(t, msg[0], out)
		}
	}
	if _, err := a.Reply(t.Context(), w.say(t, message(t, repeatWords, protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	qs := w.guessQuestions(t)
	last := qs[len(qs)-1]
	if len(last.Relations) != 0 {
		t.Fatalf("the last guess question is not the repeat: %+v", last)
	}
	w.heard(t, last.EventID, whole(textOf(t, last)))
	if _, err := a.Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if kept := w.keptOn(t, w.waitID); kept["time"] != "18:30" {
		t.Errorf("a heard yes after the give-up and a repeat was not taken: %v", kept)
	}
}

// A repeat whose text does not state an open guess (the model quotes no passage for it, also after being told) is still posted, so the
// person gets the question, and is marked only with the guesses it states. A guess it does not state cannot be taken by a spoken answer
// after it, even when an earlier question that stated the guess was heard in full: the repeat, found by its id, blocks it. A typed yes
// still takes it.
func TestARepeatThatDoesNotStateTheGuessIsPostedAndBlocksIt(t *testing.T) {
	for name, modality := range map[string]string{"spoken": protocol.ModalityVoice, "typed": ""} {
		t.Run(name, func(t *testing.T) {
			w, _, q := newGuessWorld(t, "")
			w.heard(t, q, whole(guessQuestionText))
			turn := w.say(t, message(t, repeatWords, protocol.ModalityVoice))
			out, err := guessRepeatAgent(w, newGuessModel(false)).Reply(t.Context(), turn)
			if err != nil {
				t.Fatalf("Reply: %v", err)
			}
			if !out.Silent {
				t.Errorf("the turn says more than the repeat: %+v", out)
			}
			id := guessRepeatEventID(w.runOf(t, w.waitID), turn[0].EventID)
			var repeat protocol.Event
			for _, e := range w.agentMessages(t) {
				if e.EventID == id {
					repeat = e
				}
			}
			if repeat.EventID == "" {
				t.Fatal("the repeat was not posted")
			}
			w.heard(t, id, whole(textOf(t, repeat)))
			if _, err := guessRepeatAgent(w, newGuessModel(true)).Reply(t.Context(), w.say(t, message(t, "yes", modality))); err != nil {
				t.Fatal(err)
			}
			kept := w.keptOn(t, w.waitID)["time"]
			if want := map[string]string{"spoken": "", "typed": "18:30"}[name]; kept != want {
				t.Errorf("kept time %q, want %q", kept, want)
			}
		})
	}
}

// agentMessages are the agent's messages that are not marked as an approval question.
func (w *spokenWorld) agentMessages(t *testing.T) []protocol.Event {
	t.Helper()
	var out []protocol.Event
	if err := w.st.View(store.WithAccount(t.Context(), "acct_1"), "conv_b", func(r store.Reader) error {
		for _, e := range r.Messages(r.Head()) {
			var mc protocol.MessageContent
			if e.Sender == "par_agent" && json.Unmarshal(e.Content, &mc) == nil && !mc.AsksApproval {
				out = append(out, e)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestARetryOfAGuessRepeatPostsItOnce(t *testing.T) {
	w, _, _ := newGuessWorld(t, "")
	turn := w.say(t, message(t, repeatWords, protocol.ModalityVoice))
	for range 2 {
		if _, err := guessRepeatAgent(w, newGuessModel(true)).Reply(t.Context(), turn); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(w.guessQuestions(t)); n != 2 {
		t.Errorf("%d guess questions, want the question and one repeat", n)
	}
}

// A request to repeat with an answer takes no guess the words do not show, typed or spoken: the reply asks it again.
func TestARepeatWithAnAnswerTakesNoUnshownGuess(t *testing.T) {
	for name, modality := range map[string]string{"typed": "", "spoken": protocol.ModalityVoice} {
		t.Run(name, func(t *testing.T) {
			w, _, q := newGuessWorld(t, "")
			w.heard(t, q, whole(guessQuestionText))
			out, err := guessRepeatAgent(w, newGuessModel(true)).Reply(t.Context(), w.say(t, message(t, "repeat that, yes, Anna", modality)))
			if err != nil {
				t.Fatalf("Reply: %v", err)
			}
			if kept := w.keptOn(t, w.waitID); kept["name"] != "Anna" {
				t.Errorf("kept %v, want the name", kept)
			}
			if n := w.decisions(t, "ANSWER"); n != 0 {
				t.Errorf("%d answers recorded", n)
			}
			if out.Silent || len(out.AsksConfirmation) == 0 {
				t.Errorf("turn %+v, want a reply that asks the guess again", out)
			}
		})
	}
}

// twoApprovals seeds a second run of the owner, "a table", whose approval wait_ap2 is open beside the taxi's.
func twoApprovals(t *testing.T) *spokenWorld {
	t.Helper()
	w := approvalWaiting(t)
	runID, _, err := engine.Submit(t.Context(), w.app, engine.Request{
		AgentID: "agent", AccountID: "acct_1", ConversationID: "conv_b", TriggerEventID: "evt_b2", Text: "book a table", Origin: engine.Origin{Principal: "par_owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(t.Context(), `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, node_key)
		VALUES ('wait_ap2', 'acct_1', 'conv_b', $1, 'APPROVAL', 'book a table', '{"objective":"a table","what":"Book a table","details":{"time":"20:00"}}', 1,
		        now() + interval '1 hour', 'await:table')`, runID); err != nil {
		t.Fatal(err)
	}
	return w
}

// With two questions open, the person's words decide which is repeated: a request that names none is asked which, and the answer that
// names one (the follow-up turn) repeats that one.
func TestTheAnswerToWhichRepeatsTheQuestionItNames(t *testing.T) {
	w := twoApprovals(t)
	narr := scenarios.NewScriptedNarrator()
	const named = "repeat the table question"
	a := repeatAgent(w, narr)
	a.Interpreter = &interaction.Interpreter{Model: repeatInterpreter().On(named, scenarios.InterpretRepeat)}
	a.Chooser = &interaction.Chooser{Model: scenarios.NewScriptedChooser().On(named, "g2")}
	if _, err := a.Reply(t.Context(), w.say(t, message(t, repeatWords, protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	whichAsked(t, w, narr, 1)
	turn := w.say(t, message(t, named, protocol.ModalityVoice))
	if _, err := a.Reply(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	qs := w.questions(t)
	if len(qs) != 2 || qs[1].EventID != repeatEventID("wait_ap2", turn[0].EventID) {
		t.Fatalf("want the table's question repeated: %+v", qs)
	}
	var what []any
	for _, req := range narr.Requests() {
		for _, f := range req.Facts {
			if f.Kind == narrator.KindApprovalRepeated {
				what = append(what, f.Data["what"])
			}
		}
	}
	if len(what) != 1 || what[0] != "Book a table" {
		t.Errorf("repeated %v, want the table's question", what)
	}
}

// The fact of an acknowledgement never shares its id with the fact of an act, whatever the place of the request among eight acts.
func TestTheAcknowledgementOfAnotherMembersRepeatHasAnIdOfItsOwn(t *testing.T) {
	w := approvalWaiting(t)
	guest := "par_guest"
	w.append(t, "par_owner", protocol.Event{EventID: "evt_guest_joins", Type: protocol.TypeParticipant, StateKey: &guest, Content: mustRaw(t, protocol.ParticipantContent{
		Kind: "member", Role: "member", Membership: "join", Verification: "authenticated",
	})})
	var acts strings.Builder
	acts.WriteString(`{"key":"a","kind":"REPEAT_QUESTION"}`)
	for _, k := range "bcdefgh" {
		acts.WriteString(`,{"key":"` + string(k) + `","kind":"SOCIAL"}`)
	}
	narr := scenarios.NewScriptedNarrator()
	a := repeatAgent(w, narr)
	a.Interpreter = &interaction.Interpreter{Model: scenarios.NewScriptedInterpreter().On("again please, hi", `{"format":"interaction-v1","disposition":"RESPOND","acts":[`+acts.String()+`]}`)}
	theirs := []protocol.Event{w.append(t, guest, protocol.Event{EventID: "evt_guest_many", Type: protocol.TypeMessage, Content: message(t, "again please, hi", protocol.ModalityVoice)})}
	if _, err := a.Reply(t.Context(), theirs); err != nil {
		t.Fatal(err)
	}
	for _, req := range narr.Requests() {
		seen := map[string]bool{}
		for _, f := range req.Facts {
			if seen[f.ID] {
				t.Errorf("two facts with the id %s: %+v", f.ID, req.Facts)
			}
			seen[f.ID] = true
		}
	}
}

// runOf is the run of the question wait.
func (w *spokenWorld) runOf(t *testing.T, wait string) string {
	t.Helper()
	var runID string
	if err := w.admin.QueryRowContext(t.Context(), `SELECT run_id FROM robotelos_engine_waits WHERE wait_id = $1`, wait).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	return runID
}

// plainWait seeds the open question wait_plain of the run of wait_sg, step "ride": a missing phone number and no guess.
func plainWait(t *testing.T, w *spokenWorld) {
	t.Helper()
	payload := `{"ask":[{"step":"ride","capability":"taxi.book","field":"phone","reason":"MISSING","description":"your phone number"}],"round":1,"zone":"UTC",` +
		`"schema":{"type":"object","properties":{"phone":{"type":"string"}}}}`
	if _, err := w.admin.ExecContext(t.Context(), `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, version, responders)
		VALUES ('wait_plain', 'acct_1', 'conv_b', $1, 'INPUT', 'book a taxi', $2, 1, now() + interval '1 hour', 'ride', 1, '{par_owner}')`, w.runOf(t, "wait_sg"), payload); err != nil {
		t.Fatal(err)
	}
}

// A repeat that did not state the guess is found by the run and the request, not by the questions open: after a plain question of the
// run is answered by voice (the open questions change) and an earlier question that stated the guess was heard in full, a spoken yes
// still does not take the guess.
func TestAnUnstatedRepeatBlocksTheGuessAfterTheOpenQuestionsChange(t *testing.T) {
	w, key, q := newGuessWorld(t, "")
	w.heard(t, q, whole(guessQuestionText))
	plainWait(t, w)
	interp := scenarios.NewScriptedInterpreter().On(repeatWords, scenarios.InterpretRepeat).On("yes", scenarios.InterpretValues("time", "18:30")).
		On("my phone is 123", scenarios.InterpretValues("phone", "123"))
	if _, err := guessTurnAgent(w, interp, newGuessModel(false)).Reply(t.Context(), w.say(t, message(t, repeatWords, protocol.ModalityVoice))); err != nil {
		t.Fatalf("repeat: %v", err)
	}
	// The reply to the plain answer does not state the guess, so it lists no key: the repeat stays the latest question of the guess.
	phone := w.say(t, message(t, "my phone is 123", protocol.ModalityVoice))
	out, err := guessTurnAgent(w, interp, newGuessModel(false)).Reply(t.Context(), phone)
	if err != nil {
		t.Fatalf("plain answer: %v", err)
	}
	if slices.Contains(out.AsksConfirmation, key) {
		t.Fatalf("the reply to the plain answer lists the guess: %+v", out)
	}
	if !out.Silent {
		w.reply(t, phone[0], out)
	}
	if n := w.decisions(t, "ANSWER"); n != 1 {
		t.Fatalf("%d answers recorded, want the plain one", n)
	}
	// The engine resolves the answered question (no engine runs here): the open questions change.
	if _, err := w.admin.ExecContext(t.Context(), `UPDATE robotelos_engine_waits SET status = 'RESOLVED', resolution = 'ANSWERED' WHERE wait_id = 'wait_plain'`); err != nil {
		t.Fatal(err)
	}
	if _, err := guessTurnAgent(w, interp, newGuessModel(true)).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if kept := w.keptOn(t, w.waitID)["time"]; kept != "" {
		t.Errorf("the guess the repeat did not state was taken: %q", kept)
	}
}

// A repeat of a run's guesses also asks the plain questions of that run: none of its open questions goes unasked.
func TestAGuessRepeatAlsoAsksThePlainQuestionsOfItsRun(t *testing.T) {
	w, _, _ := newGuessWorld(t, "")
	plainWait(t, w)
	m := newGuessModel(true)
	if _, err := guessRepeatAgent(w, m).Reply(t.Context(), w.say(t, message(t, repeatWords, protocol.ModalityVoice))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	var descriptions []string
	for _, facts := range *m.facts {
		for _, e := range askEntries(t, facts, "ask") {
			if d, ok := e["description"].(string); ok {
				descriptions = append(descriptions, d)
			}
		}
	}
	if !slices.Contains(descriptions, "your phone number") {
		t.Errorf("the plain question of the run was not asked: %v", descriptions)
	}
}
