//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/suites/scenarios"
)

// A spoken yes approves only a question the person heard in full (robotelos/robotelos#522): the latest question of the approval, asked
// before the yes, with the person's first heard marker of it saying it was played whole, not cut, and nobody spoke before its end. Any
// other yes that was not typed approves nothing: the question is asked again in full, at most twice, and then the person is told that
// nothing was approved. A typed yes and any no are recorded as they always were.

const spokenQuestion = "Shall I book the taxi for 18:30?"

// spokenWorld is a conversation of the owner with one run that waits for the owner's yes, and the question that asked it, posted with
// the event id the engine gives it.
type spokenWorld struct {
	*lineageWorld
	runID, waitID, questionID string
	n                         int // messages of the owner so far
}

// approvalWaiting seeds the conversation, the run, its open approval of the step "ride" and the question.
func approvalWaiting(t *testing.T) *spokenWorld {
	t.Helper()
	w := &spokenWorld{lineageWorld: newLineageWorld(t)}
	w.seed(t, "conv_b", "")
	runID, _, err := engine.Submit(t.Context(), w.app, engine.Request{
		AgentID: "agent", AccountID: "acct_1", ConversationID: "conv_b", TriggerEventID: "evt_b", Text: "book a taxi", Origin: engine.Origin{Principal: "par_owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// The names the engine gives the first approval of the step and its question (engine.approvalWaitID, engine.reportEventID).
	w.runID, w.waitID, w.questionID = runID, hashed("wait_", runID+"/approval/await:ride"), hashed("evt_", runID+"/r/approval/ride")
	if _, err := w.admin.ExecContext(t.Context(), `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, node_key)
		VALUES ($2, 'acct_1', 'conv_b', $1, 'APPROVAL', 'book a taxi', '{"objective":"a taxi","what":"Book a taxi","details":{"time":"18:30"}}', 1,
		        now() + interval '1 hour', 'await:ride')`, runID, w.waitID); err != nil {
		t.Fatal(err)
	}
	w.append(t, "par_agent", protocol.Event{EventID: w.questionID, Type: protocol.TypeMessage, Content: mustRaw(t, protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart(spokenQuestion)}, Agent: &protocol.AgentRef{AgentID: "concierge"}, AsksApproval: true,
	})})
	return w
}

func hashed(prefix, name string) string {
	sum := sha256.Sum256([]byte(name))
	return prefix + hex.EncodeToString(sum[:12])
}

func mustRaw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// append commits one event of sender to the conversation and returns it as stored.
func (w *spokenWorld) append(t *testing.T, sender string, e protocol.Event) protocol.Event {
	t.Helper()
	e.ConversationID, e.Sender, e.CreatedAt = "conv_b", sender, "2026-01-01T00:01:00Z"
	if err := w.st.Update(store.WithAccount(t.Context(), "acct_1"), "conv_b", func(tx store.Tx) error {
		_, err := tx.Append(sender, "cmd_"+e.EventID, []protocol.Event{e})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return e
}

// say commits a message of the owner with the given raw content and returns the turn that answers it.
func (w *spokenWorld) say(t *testing.T, content json.RawMessage) []protocol.Event {
	t.Helper()
	w.n++
	return []protocol.Event{w.append(t, "par_owner", protocol.Event{EventID: "evt_turn" + string(rune('a'+w.n)), Type: protocol.TypeMessage, Content: content})}
}

// heard commits the owner's heard marker of a message.
func (w *spokenWorld) heard(t *testing.T, target string, hc protocol.HeardContent) {
	t.Helper()
	w.append(t, "par_owner", protocol.Event{
		EventID: "evt_heard_" + target + "_" + string(rune('a'+w.n)), Type: protocol.TypeHeard, Content: mustRaw(t, hc),
		Relations: []protocol.Relation{{EventID: target, RelType: protocol.RelAnnotation}},
	})
}

func whole(text string) protocol.HeardContent {
	return protocol.HeardContent{PlayedMs: 3000, TotalMs: 3000, HeardText: text, Method: protocol.HeardMethodEstimate, SpokeBeforeEnd: protocol.SpokeNo}
}

// questions are the agent messages that ask for an approval, in order: the question and every time it was asked again.
func (w *spokenWorld) questions(t *testing.T) []protocol.Event {
	t.Helper()
	var out []protocol.Event
	if err := w.st.View(store.WithAccount(t.Context(), "acct_1"), "conv_b", func(r store.Reader) error {
		for _, e := range r.Messages(r.Head()) {
			var mc protocol.MessageContent
			if json.Unmarshal(e.Content, &mc) == nil && mc.Agent != nil && mc.AsksApproval {
				out = append(out, e)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func (w *lineageWorld) decisions(t *testing.T, kind string) int {
	t.Helper()
	var n int
	if err := w.admin.QueryRowContext(t.Context(), `SELECT count(*) FROM robotelos_engine_commands WHERE kind = $1`, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func message(t *testing.T, text, modality string) json.RawMessage {
	t.Helper()
	return mustRaw(t, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(text)}, Modality: modality})
}

func spokenAgent(w *spokenWorld, narr *scenarios.ScriptedNarrator) *Agent {
	interp := scenarios.NewScriptedInterpreter().On("yes", scenarios.InterpretApprove).On("no", scenarios.InterpretReject).On("", scenarios.InterpretApprove)
	return &Agent{
		Conversations: w.st, DB: w.app, AgentID: "concierge",
		Interpreter: &interaction.Interpreter{Model: interp},
		Narrator:    &narrator.Narrator{Model: narr},
	}
}

// askedAgainWith returns the facts of the narrator's calls that asked the question again.
func askedAgainWith(narr *scenarios.ScriptedNarrator) []narrator.Fact {
	var out []narrator.Fact
	for _, req := range narr.Requests() {
		for _, f := range req.Facts {
			if f.Kind == narrator.KindApprovalAskedAgain {
				out = append(out, f)
			}
		}
	}
	return out
}

func TestAYesThatWasNotShownHeardAsksTheWholeQuestionAgain(t *testing.T) {
	for name, content := range map[string]func(t *testing.T) json.RawMessage{
		"spoken":           func(t *testing.T) json.RawMessage { t.Helper(); return message(t, "yes", protocol.ModalityVoice) },
		"unknown modality": func(t *testing.T) json.RawMessage { t.Helper(); return message(t, "yes", "phone") },
		"unreadable":       func(*testing.T) json.RawMessage { return json.RawMessage(`["yes"]`) },
	} {
		t.Run(name, func(t *testing.T) {
			w := approvalWaiting(t)
			narr := scenarios.NewScriptedNarrator()
			turnOut, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, content(t)))
			if err != nil {
				t.Fatalf("Reply: %v", err)
			}
			if n := w.decisions(t, engine.DecisionApprove); n != 0 {
				t.Errorf("%d approvals were recorded for a yes to a question not shown heard", n)
			}
			qs := w.questions(t)
			if len(qs) != 2 || qs[1].Sender != "par_agent" || qs[1].EventID == w.questionID {
				t.Fatalf("want the question and one more that asks it again, from the agent: %+v", qs)
			}
			asked := askedAgainWith(narr)
			if len(asked) != 1 || asked[0].Data["what"] != "Book a taxi" || asked[0].Data["objective"] != "a taxi" {
				t.Errorf("the narrator was not given the whole question to ask again: %+v", asked)
			}
			if !turnOut.Silent {
				t.Errorf("the turn says more than the question asked again: %+v", turnOut)
			}
		})
	}
}

// The question asked again is posted once for a turn: a retry of the same turn finds it and writes nothing more.
func TestARetryOfTheTurnDoesNotAskAgainTwice(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	turn := w.say(t, message(t, "yes", protocol.ModalityVoice))
	for range 2 {
		if _, err := spokenAgent(w, narr).Reply(t.Context(), turn); err != nil {
			t.Fatalf("Reply: %v", err)
		}
	}
	if qs := w.questions(t); len(qs) != 2 {
		t.Errorf("%d questions, want the question and one more", len(qs))
	}
	if n := len(askedAgainWith(narr)); n != 1 {
		t.Errorf("the question asked again was written %d times, want once", n)
	}
}

// A yes that follows the whole question, heard to its end without the person speaking over it, approves the step.
func TestASpokenYesToAQuestionHeardInFullIsRecorded(t *testing.T) {
	w := approvalWaiting(t)
	w.heard(t, w.questionID, whole(spokenQuestion))
	narr := scenarios.NewScriptedNarrator()
	turnOut, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice)))
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 1 {
		t.Errorf("%d approvals were recorded, want 1", n)
	}
	if qs := w.questions(t); len(qs) != 1 || len(askedAgainWith(narr)) != 0 {
		t.Errorf("a heard question was asked again: %+v", qs)
	}
	if !turnOut.Silent {
		t.Errorf("a recorded yes is told by the run, not the turn: %+v", turnOut)
	}
}

// The question is asked again twice at most. The third yes that does not follow a question heard in full is told plainly that nothing
// was approved, and nothing is asked again.
func TestTheQuestionIsAskedAgainTwiceAndThenNothingIsApproved(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	var last protocol.AgentTurn
	for i := range 3 {
		out, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice)))
		if err != nil {
			t.Fatalf("Reply %d: %v", i, err)
		}
		last = out
	}
	if qs := w.questions(t); len(qs) != 3 {
		t.Errorf("%d questions, want the question and two more", len(qs))
	}
	if n := narr.CallsWithKind(narrator.KindSpokenYesGaveUp); n != 1 {
		t.Errorf("the person was told %d times that nothing was approved, want once", n)
	}
	if last.Silent || len(last.Parts) == 0 || !strings.Contains(*last.Parts[0].Text, "Nothing was approved") {
		t.Errorf("the third yes is not told that nothing was approved: %+v", last)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 0 {
		t.Errorf("%d approvals were recorded", n)
	}
}

// After the question was asked again, a marker of the first question does not count: the yes answers the newest question.
func TestAYesToTheOldQuestionAfterItWasAskedAgainDoesNotCount(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	if _, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	w.heard(t, w.questionID, whole(spokenQuestion))
	if _, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 0 {
		t.Errorf("%d approvals were recorded for a yes to a question that was asked again since", n)
	}
	qs := w.questions(t)
	if len(qs) != 3 {
		t.Fatalf("%d questions, want the question and two more", len(qs))
	}
	// The newest question, heard in full, is what a yes approves.
	var mc protocol.MessageContent
	if err := json.Unmarshal(qs[2].Content, &mc); err != nil {
		t.Fatal(err)
	}
	w.heard(t, qs[2].EventID, whole(protocol.MessageText(mc.Parts)))
	if _, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 1 {
		t.Errorf("%d approvals were recorded for a yes to the newest question heard in full, want 1", n)
	}
}

func TestATypedYesIsRecorded(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	if _, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", ""))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 1 {
		t.Errorf("%d approvals were recorded for a typed yes, want 1", n)
	}
	if len(askedAgainWith(narr)) != 0 || len(w.questions(t)) != 1 {
		t.Error("a typed yes was asked again")
	}
}

func TestASpokenNoIsRecorded(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	if _, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "no", protocol.ModalityVoice))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, engine.DecisionReject); n != 1 {
		t.Errorf("%d rejections were recorded for a spoken no, want 1", n)
	}
	if len(askedAgainWith(narr)) != 0 || len(w.questions(t)) != 1 {
		t.Error("a spoken no was asked again")
	}
}

// A spoken yes that is asked again leaves the turn undecided, so a question that could not be told is told with the turn's reply, and
// marked told by this turn.
func TestAnUnheardSpokenYesCarriesAnUntoldQuestion(t *testing.T) {
	w := approvalWaiting(t)
	runID, _, err := engine.Submit(t.Context(), w.app, engine.Request{
		AgentID: "agent", AccountID: "acct_1", ConversationID: "conv_b", TriggerEventID: "evt_q", Text: "book a table", Origin: engine.Origin{Principal: "par_owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(t.Context(), `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, task_key, request, payload, asked, expires_at, untold_since)
		VALUES ('wait_q', 'acct_1', 'conv_b', $1, 'INPUT', 'ask', 'book a table', '{"ask":[{"field":"party_size","description":"how many people"}]}', 1,
		        now() + interval '1 hour', now())`, runID); err != nil {
		t.Fatal(err)
	}
	narr := scenarios.NewScriptedNarrator()
	turn := w.say(t, message(t, "yes", protocol.ModalityVoice))
	turnOut, err := spokenAgent(w, narr).Reply(t.Context(), turn)
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 0 {
		t.Errorf("%d approvals were recorded for a spoken yes", n)
	}
	if len(w.questions(t)) != 2 {
		t.Error("the approval question was not asked again")
	}
	if turnOut.Silent || len(turnOut.Parts) == 0 {
		t.Fatalf("the untold question is not told: %+v", turnOut)
	}
	var state string
	if err := w.admin.QueryRowContext(t.Context(),
		`SELECT (untold_since IS NOT NULL)::text || ':' || coalesce(untold_trigger, '') FROM robotelos_engine_waits WHERE wait_id = 'wait_q'`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "false:"+turn[0].EventID {
		t.Errorf("the question's marks are %s, want told by %s", state, turn[0].EventID)
	}
}

// A spoken yes from a member who did not start the work is refused as it always was: it is not checked, asks nothing again and uses up
// none of the times the starter's question may be asked again.
func TestASpokenYesFromAnotherMemberAsksNothingAgain(t *testing.T) {
	w := approvalWaiting(t)
	guest := "par_guest"
	w.append(t, "par_owner", protocol.Event{EventID: "evt_guest_joins", Type: protocol.TypeParticipant, StateKey: &guest, Content: mustRaw(t, protocol.ParticipantContent{
		Kind: "member", Role: "member", Membership: "join", Verification: "authenticated",
	})})
	narr := scenarios.NewScriptedNarrator()
	if _, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if n := len(w.questions(t)); n != 2 {
		t.Fatalf("%d questions after the starter's yes, want the question and one more", n)
	}
	w.n++
	theirs := []protocol.Event{w.append(t, guest, protocol.Event{EventID: "evt_guest_yes", Type: protocol.TypeMessage, Content: message(t, "yes", protocol.ModalityVoice)})}
	if _, err := spokenAgent(w, narr).Reply(t.Context(), theirs); err != nil {
		t.Fatal(err)
	}
	if n := len(w.questions(t)); n != 2 {
		t.Errorf("%d questions after another member's yes, want no more", n)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 0 {
		t.Errorf("%d approvals were recorded", n)
	}
	// The starter still has the second time.
	if _, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if n := len(w.questions(t)); n != 3 || narr.CallsWithKind(narrator.KindSpokenYesGaveUp) != 0 {
		t.Errorf("%d questions and %d gave-up messages after the starter's second yes, want 3 and 0", n, narr.CallsWithKind(narrator.KindSpokenYesGaveUp))
	}
}

// A yes that is not in the conversation is a fault of the platform, not something the person said: the turn fails and is tried again,
// and the person is told nothing.
func TestAYesThatIsNotInTheConversationFailsTheTurn(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator()
	lost := []protocol.Event{{
		EventID: "evt_lost", ConversationID: "conv_b", Type: protocol.TypeMessage, Sender: "par_owner", CreatedAt: "2026-01-01T00:01:00Z",
		Content: message(t, "yes", protocol.ModalityVoice),
	}}
	if _, err := spokenAgent(w, narr).Reply(t.Context(), lost); err == nil {
		t.Fatal("a yes that is not in the conversation did not fail the turn")
	}
	if n := len(w.questions(t)); n != 1 || narr.CallsWithKind(narrator.KindSpokenYesGaveUp) != 0 || w.decisions(t, engine.DecisionApprove) != 0 {
		t.Errorf("a lost yes changed something: %d questions, told %d times", n, narr.CallsWithKind(narrator.KindSpokenYesGaveUp))
	}
}

// questionTexts are the texts of the questions, in order.
func (w *spokenWorld) questionTexts(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, e := range w.questions(t) {
		var mc protocol.MessageContent
		if err := json.Unmarshal(e.Content, &mc); err != nil {
			t.Fatal(err)
		}
		out = append(out, protocol.MessageText(mc.Parts))
	}
	return out
}

// nothingChanged checks that a turn that failed asked nothing again and recorded nothing.
func (w *spokenWorld) nothingChanged(t *testing.T) {
	t.Helper()
	if n := len(w.questions(t)); n != 1 {
		t.Errorf("%d questions, want only the first", n)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 0 {
		t.Errorf("%d approvals were recorded", n)
	}
}

// A question that cannot be read cannot be asked again: the turn fails, and nothing is posted or recorded.
func TestAnUnreadableQuestionIsNotAskedAgain(t *testing.T) {
	w := approvalWaiting(t)
	if _, err := w.admin.ExecContext(t.Context(), `UPDATE robotelos_engine_waits SET payload = '[]' WHERE wait_id = $1`, w.waitID); err != nil {
		t.Fatal(err)
	}
	narr := scenarios.NewScriptedNarrator()
	_, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice)))
	if err == nil || !strings.Contains(err.Error(), "read the approval question") {
		t.Fatalf("Reply = %v, want the question that cannot be read", err)
	}
	w.nothingChanged(t)
	if n := len(askedAgainWith(narr)); n != 0 {
		t.Errorf("the narrator was asked %d times to write a question it was not given", n)
	}
}

// The question asked again has no fixed sentence: when no model can write it the turn fails, and a retry of the same turn asks it.
func TestAQuestionNoModelCanWriteFailsTheTurnAndIsAskedOnRetry(t *testing.T) {
	w := approvalWaiting(t)
	narr := scenarios.NewScriptedNarrator().FailFor(narrator.KindApprovalAskedAgain)
	turn := w.say(t, message(t, "yes", protocol.ModalityVoice))
	_, err := spokenAgent(w, narr).Reply(t.Context(), turn)
	if err == nil || !strings.Contains(err.Error(), "write the approval question again") {
		t.Fatalf("Reply = %v, want the question that could not be written", err)
	}
	w.nothingChanged(t)
	narr.Heal(narrator.KindApprovalAskedAgain)
	if _, err := spokenAgent(w, narr).Reply(t.Context(), turn); err != nil {
		t.Fatalf("the retry: %v", err)
	}
	if n := len(w.questions(t)); n != 2 {
		t.Errorf("%d questions after the retry, want the question and one more", n)
	}
}

// postingNarrator lets another attempt of the turn post the question asked again while this one is still writing it.
type postingNarrator struct {
	*scenarios.ScriptedNarrator
	post func()
}

func (p postingNarrator) Generate(ctx context.Context, req narrator.Request) (json.RawMessage, error) {
	out, err := p.ScriptedNarrator.Generate(ctx, req)
	p.post()
	return out, err
}

// Two attempts of one turn that write the question at once post it once: the one that commits second finds it and adds nothing.
func TestTheQuestionAskedAgainIsPostedOnceWhenTwoAttemptsWriteIt(t *testing.T) {
	w := approvalWaiting(t)
	const first = "Nothing was approved yet: the other attempt asked."
	posted := false
	narr := postingNarrator{ScriptedNarrator: scenarios.NewScriptedNarrator(), post: func() {
		if posted {
			return
		}
		posted = true
		w.append(t, "par_agent", protocol.Event{EventID: reaskEventID(w.waitID, 0), Type: protocol.TypeMessage, Content: mustRaw(t, protocol.MessageContent{
			Parts: []protocol.Part{protocol.TextPart(first)}, Agent: &protocol.AgentRef{AgentID: "concierge"}, AsksApproval: true,
		})})
	}}
	a := spokenAgent(w, narr.ScriptedNarrator)
	a.Narrator = &narrator.Narrator{Model: narr}
	if _, err := a.Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	texts := w.questionTexts(t)
	if len(texts) != 2 || texts[1] != first {
		t.Errorf("questions %q, want the question and the one the other attempt posted", texts)
	}
}

// An agent that is no longer in the conversation cannot ask the question again: the turn fails, and nothing is posted or recorded.
func TestAnAgentThatLeftDoesNotAskAgain(t *testing.T) {
	w := approvalWaiting(t)
	agent := "par_agent"
	w.append(t, "par_owner", protocol.Event{EventID: "evt_agent_leaves", Type: protocol.TypeParticipant, StateKey: &agent, Content: mustRaw(t, protocol.ParticipantContent{
		Kind: "agent", Role: "participant", Membership: "leave", Verification: "authenticated", Agent: &protocol.AgentRef{AgentID: "concierge"},
	})})
	narr := scenarios.NewScriptedNarrator()
	_, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice)))
	if err == nil || !strings.Contains(err.Error(), "post the approval question again") || !strings.Contains(err.Error(), "not in the conversation") {
		t.Fatalf("Reply = %v, want the agent that is not in the conversation", err)
	}
	w.nothingChanged(t)
}

// Who started the work must be known before a spoken yes is judged: a run whose request cannot be read fails the turn, and nothing is
// asked again or recorded.
func TestAWorkWhoseStarterCannotBeReadFailsASpokenYes(t *testing.T) {
	w := approvalWaiting(t)
	if _, err := w.admin.ExecContext(t.Context(), `UPDATE robotelos_engine_runs SET request = '{"origin":7}' WHERE run_id = $1`, w.runID); err != nil {
		t.Fatal(err)
	}
	narr := scenarios.NewScriptedNarrator()
	_, err := spokenAgent(w, narr).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice)))
	if err == nil || !strings.Contains(err.Error(), "look up who started the work") {
		t.Fatalf("Reply = %v, want the starter that could not be looked up", err)
	}
	w.nothingChanged(t)
	if n := len(askedAgainWith(narr)); n != 0 {
		t.Errorf("the question was written again %d times", n)
	}
}
