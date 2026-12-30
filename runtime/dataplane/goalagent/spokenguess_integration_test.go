//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/suites/scenarios"
)

// A spoken answer takes a guessed value, or a part of it, without the person's words showing it, only when the latest agent message
// before it that asks to confirm that guess was heard in full (robotelos/robotelos#522, part 3b). Typed answers, a "no", other values and
// other fields are taken as before.

const guessQuestionText = "I would book it for 18:30, is that right? And what is your name?"

// guessSchema is the contract of the step "book": a local time and a name.
const guessSchema = `"schema":{"type":"object","properties":{"time":{"type":"string","format":"local-time"},"name":{"type":"string"}}}`

// guessWorld seeds a run of the owner and the open question waitID of its step task: the guessed time 18:30 to confirm and a missing
// name; given is what it keeps already, or "". It posts the engine's question that asks to confirm the guess (no reply to any message)
// and returns the key of the guess and the id of the question.
func guessWorld(t *testing.T, w *spokenWorld, waitID, task, given string) (key, question string) {
	t.Helper()
	runID, _, err := engine.Submit(t.Context(), w.app, engine.Request{
		AgentID: "agent", AccountID: "acct_1", ConversationID: "conv_b", TriggerEventID: "evt_" + waitID, Text: "book a taxi", Origin: engine.Origin{Principal: "par_owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(t.Context(), `UPDATE robotelos_engine_runs SET status = 'RUNNING' WHERE run_id = $1`, runID); err != nil {
		t.Fatal(err)
	}
	payload := `{"ask":[{"step":"` + task + `","capability":"taxi.book","field":"time","reason":"CONFIRM","assumed":"18:30","description":"pick-up time"},` +
		`{"step":"` + task + `","capability":"taxi.book","field":"name","reason":"MISSING","description":"your name"}],"round":1,"zone":"UTC",` + guessSchema
	if given != "" {
		payload += `,"given":` + given
	}
	if _, err := w.admin.ExecContext(t.Context(), `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, version, responders)
		VALUES ($2, 'acct_1', 'conv_b', $1, 'INPUT', 'book a taxi', $3, 1, now() + interval '1 hour', $4, 1, '{par_owner}')`, runID, waitID, payload+"}", task); err != nil {
		t.Fatal(err)
	}
	key = engine.ConfirmationKey(waitID, "time", json.RawMessage(`"18:30"`))
	question = "evt_q_" + waitID
	w.append(t, "par_agent", protocol.Event{EventID: question, Type: protocol.TypeMessage, Content: mustRaw(t, protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart(guessQuestionText)}, Agent: &protocol.AgentRef{AgentID: "concierge"}, AsksConfirmation: []string{key},
	})})
	return key, question
}

func newGuessWorld(t *testing.T, given string) (*spokenWorld, string, string) {
	t.Helper()
	w := &spokenWorld{lineageWorld: newLineageWorld(t)}
	w.seed(t, "conv_b", "")
	key, q := guessWorld(t, w, "wait_sg", "book", given)
	w.waitID = "wait_sg"
	return w, key, q
}

// guessModel writes as askingModel does and declares GUESS_SPOKEN_GAVE_UP and SPOKEN_YES_GAVE_UP for their facts. It records the facts
// of every request.
type guessModel struct {
	askingModel
	mu    *sync.Mutex
	facts *[][]narrator.Fact
}

func newGuessModel(quote bool) guessModel {
	return guessModel{askingModel: askingModel{asks: true, quoteAll: quote}, mu: &sync.Mutex{}, facts: &[][]narrator.Fact{}}
}

func (m guessModel) Generate(ctx context.Context, req narrator.Request) (json.RawMessage, error) {
	m.mu.Lock()
	*m.facts = append(*m.facts, req.Facts)
	m.mu.Unlock()
	raw, err := m.askingModel.Generate(ctx, req)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	asserts, _ := out["asserts"].([]any)
	for _, f := range req.Facts {
		switch f.Kind {
		case narrator.KindGuessSpokenGaveUp:
			asserts = append(asserts, map[string]any{"kind": narrator.AssertGuessSpokenGaveUp, "fact": f.ID})
			out["text"] = "Nothing of it was taken by voice; please type it. " + out["text"].(string)
		case narrator.KindSpokenYesGaveUp:
			asserts = append(asserts, map[string]any{"kind": narrator.AssertSpokenYesGaveUp, "fact": f.ID})
		case narrator.KindWorkAccepted:
			asserts = append(asserts, map[string]any{"kind": narrator.AssertWorkAccepted, "fact": f.ID})
		}
	}
	out["asserts"] = asserts
	return json.Marshal(out)
}

// last is the facts of the latest request, by kind.
func (m guessModel) last(kind string) []narrator.Fact {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []narrator.Fact
	if n := len(*m.facts); n > 0 {
		for _, f := range (*m.facts)[n-1] {
			if f.Kind == kind {
				out = append(out, f)
			}
		}
	}
	return out
}

func guessTurnAgent(w *spokenWorld, interp *scenarios.ScriptedInterpreter, m narrator.Model) *Agent {
	return &Agent{Conversations: w.st, DB: w.app, AgentID: "concierge", Interpreter: &interaction.Interpreter{Model: interp}, Narrator: &narrator.Narrator{Model: m}}
}

// keptOn is what the question keeps, by field, as stored.
func (w *spokenWorld) keptOn(t *testing.T, wait string) map[string]string {
	t.Helper()
	var raw string
	if err := w.admin.QueryRowContext(t.Context(), `SELECT coalesce(payload->'given', '{}')::text FROM robotelos_engine_waits WHERE wait_id = $1`, wait).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var given map[string]struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal([]byte(raw), &given); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for f, v := range given {
		var s string
		_ = json.Unmarshal(v.Value, &s)
		out[f] = s
	}
	return out
}

// reply commits the agent's turn as its reply to the message it answers, as the server does.
func (w *spokenWorld) reply(t *testing.T, to protocol.Event, turn protocol.AgentTurn) protocol.Event {
	t.Helper()
	return w.append(t, "par_agent", protocol.Event{
		EventID: "evt_reply_" + to.EventID, Type: protocol.TypeMessage,
		Content:   mustRaw(t, protocol.MessageContent{Parts: turn.Parts, Agent: &protocol.AgentRef{AgentID: "concierge"}, AsksConfirmation: turn.AsksConfirmation}),
		Relations: []protocol.Relation{{EventID: to.EventID, RelType: protocol.RelReply}},
	})
}

// askEntries are the entries of "ask" of the facts.
func askEntries(t *testing.T, facts []narrator.Fact, member string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, f := range facts {
		raw, err := json.Marshal(f.Data[member])
		if err != nil {
			t.Fatal(err)
		}
		var entries []map[string]any
		_ = json.Unmarshal(raw, &entries)
		out = append(out, entries...)
	}
	return out
}

func notHeardFields(t *testing.T, facts []narrator.Fact, member string) []string {
	t.Helper()
	var out []string
	for _, e := range askEntries(t, facts, member) {
		if e["not_heard"] == true {
			out = append(out, e["field"].(string))
		}
	}
	return out
}

var yesAnna = scenarios.InterpretValues("time", "18:30", "name", "Anna")

func TestASpokenYesToAGuessNotHeardIsNotTaken(t *testing.T) {
	w, key, _ := newGuessWorld(t, "")
	m := newGuessModel(true)
	turn, err := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes, Anna", yesAnna), m).Reply(t.Context(), w.say(t, message(t, "yes, Anna", protocol.ModalityVoice)))
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, "ANSWER"); n != 0 {
		t.Errorf("%d answers were recorded for a guess the person was not shown to have heard", n)
	}
	if kept := w.keptOn(t, w.waitID); kept["name"] != "Anna" || kept["time"] != "" {
		t.Errorf("kept %v, want the name and not the time", kept)
	}
	if turn.Silent || !slices.Equal(turn.AsksConfirmation, []string{key}) {
		t.Errorf("turn %+v, want a reply that asks the guess again", turn)
	}
	if got := notHeardFields(t, m.last(narrator.KindPlanNeedsInput), "ask"); !slices.Equal(got, []string{"time"}) {
		t.Errorf("not heard %v, want the time", got)
	}
}

func TestASpokenYesToAGuessHeardInFullIsTaken(t *testing.T) {
	w, _, q := newGuessWorld(t, "")
	w.heard(t, q, whole(guessQuestionText))
	m := newGuessModel(true)
	if _, err := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes, Anna", yesAnna), m).Reply(t.Context(), w.say(t, message(t, "yes, Anna", protocol.ModalityVoice))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, "ANSWER"); n != 1 {
		t.Errorf("%d answers were recorded, want 1", n)
	}
}

// A question heard only in part, or one the person spoke over, is not heard in full.
func TestAGuessHeardInPartIsNotTaken(t *testing.T) {
	w, _, q := newGuessWorld(t, "")
	cut := whole(guessQuestionText)
	cut.SpokeBeforeEnd = protocol.SpokeYes
	w.heard(t, q, cut)
	if _, err := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes, Anna", yesAnna), newGuessModel(true)).Reply(t.Context(), w.say(t, message(t, "yes, Anna", protocol.ModalityVoice))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, "ANSWER"); n != 0 {
		t.Errorf("%d answers were recorded", n)
	}
}

func TestATypedYesToAGuessIsTaken(t *testing.T) {
	w, _, _ := newGuessWorld(t, "")
	if _, err := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes, Anna", yesAnna), newGuessModel(true)).Reply(t.Context(), w.say(t, message(t, "yes, Anna", ""))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, "ANSWER"); n != 1 {
		t.Errorf("%d answers were recorded for a typed yes, want 1", n)
	}
}

// Words that say the value show it, and another value is no guess: both are taken from a spoken answer.
func TestASpokenAnswerThatSaysTheValueOrAnotherIsTaken(t *testing.T) {
	for text, values := range map[string]string{
		"at 18:30, Anna": yesAnna,
		"at 19:00, Anna": scenarios.InterpretValues("time", "19:00", "name", "Anna"),
	} {
		t.Run(text, func(t *testing.T) {
			w, _, _ := newGuessWorld(t, "")
			if _, err := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On(text, values), newGuessModel(true)).Reply(t.Context(), w.say(t, message(t, text, protocol.ModalityVoice))); err != nil {
				t.Fatalf("Reply: %v", err)
			}
			if n := w.decisions(t, "ANSWER"); n != 1 {
				t.Errorf("%d answers were recorded, want 1", n)
			}
		})
	}
}

// A spoken unheard turn that completes the remaining field and corrects a kept field to the guess holds back the whole answer of the
// question, as a refused correction does: no answer, nothing kept, the question open, and the reply names the correction as not taken.
func TestAWithheldCorrectionHoldsBackTheWholeAnswer(t *testing.T) {
	w, _, _ := newGuessWorld(t, `{"time":{"value":"19:00","at":"2026-11-26T09:00:00Z","trigger":"evt_earlier"}}`)
	m := newGuessModel(true)
	turn, err := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes, Anna", yesAnna), m).Reply(t.Context(), w.say(t, message(t, "yes, Anna", protocol.ModalityVoice)))
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, "ANSWER"); n != 0 {
		t.Errorf("%d answers were recorded", n)
	}
	if kept := w.keptOn(t, w.waitID); kept["time"] != "19:00" || kept["name"] != "" {
		t.Errorf("kept %v, want the old time and no name", kept)
	}
	asked := m.last(narrator.KindPlanNeedsInput)
	if got := notHeardFields(t, asked, "refused"); !slices.Equal(got, []string{"time"}) {
		t.Errorf("refused as not heard %v, want the time", got)
	}
	if e := askEntries(t, asked, "ask"); len(e) != 1 || e[0]["field"] != "name" {
		t.Errorf("asked %v, want the name again", e)
	}
	if turn.Silent {
		t.Error("the turn is silent")
	}
}

// The reply must ask the withheld guess again: one that does not ask fails the turn, and nothing is recorded for the guess.
func TestAReplyThatDoesNotAskTheWithheldGuessFailsTheTurn(t *testing.T) {
	w, _, _ := newGuessWorld(t, "")
	_, err := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes, Anna", yesAnna), askingModel{asks: false}).Reply(t.Context(), w.say(t, message(t, "yes, Anna", protocol.ModalityVoice)))
	if err == nil {
		t.Fatal("the turn did not fail")
	}
	if kept := w.keptOn(t, w.waitID); kept["time"] != "" || w.decisions(t, "ANSWER") != 0 {
		t.Errorf("the guess was taken: %v", kept)
	}
}

// unstatedReask is the agent message posted, related to no message, for a reply to the answer that asks again but does not state the
// withheld guess, or the zero event.
func (w *spokenWorld) unstatedReask(t *testing.T, answer protocol.Event) protocol.Event {
	t.Helper()
	id := guessReaskEventID(answer.EventID)
	for _, e := range w.agentMessages(t) {
		if e.EventID == id {
			return e
		}
	}
	return protocol.Event{}
}

// A reply that asks the withheld guess again but does not state it, also when written again, is not an ordinary reply: it is posted as
// the agent's own message, marked with no guess it does not state, and the turn is silent. A marker of the earlier question that comes
// after the first answer (late) does not make the guess heard: the posted message is the latest question of the guess, and was not heard
// for it.
func TestAnUnstatedReplyIsPostedAndALateMarkerDoesNotTakeTheGuess(t *testing.T) {
	w, key, q := newGuessWorld(t, "")
	interp := scenarios.NewScriptedInterpreter().On("yes", scenarios.InterpretValues("time", "18:30"))
	first := w.say(t, message(t, "yes", protocol.ModalityVoice))
	out, err := guessTurnAgent(w, interp, newGuessModel(false)).Reply(t.Context(), first)
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if !out.Silent {
		t.Errorf("an unstated reply was given as an ordinary reply: %+v", out)
	}
	reask := w.unstatedReask(t, first[0])
	if reask.EventID == "" || len(reask.Relations) != 0 {
		t.Fatalf("the unstated reply was not posted as the agent's own message: %+v", reask)
	}
	var mc protocol.MessageContent
	if err := json.Unmarshal(reask.Content, &mc); err != nil || slices.Contains(mc.AsksConfirmation, key) {
		t.Fatalf("the unstated reply lists the guess it does not state: %+v %v", mc, err)
	}
	w.heard(t, q, whole(guessQuestionText)) // late: after the first answer
	w.heard(t, reask.EventID, whole(textOf(t, reask)))
	if _, err := guessTurnAgent(w, interp, newGuessModel(true)).Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if kept := w.keptOn(t, w.waitID)["time"]; kept != "" {
		t.Errorf("a late marker of the earlier question took the guess: %q", kept)
	}
}

// Unstated replies count toward the replies after which a spoken guess is given up on: the third spoken yes is given up.
func TestThreeUnstatedRepliesEndInAGiveUp(t *testing.T) {
	w, _, _ := newGuessWorld(t, "")
	m := newGuessModel(false)
	a := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes", scenarios.InterpretValues("time", "18:30")), m)
	for i := range 3 {
		msg := w.say(t, message(t, "yes", protocol.ModalityVoice))
		out, err := a.Reply(t.Context(), msg)
		if err != nil {
			t.Fatalf("Reply %d: %v", i, err)
		}
		if gaveUp := len(m.last(narrator.KindGuessSpokenGaveUp)) == 1; gaveUp != (i == 2) {
			t.Fatalf("turn %d: gave up %v", i, gaveUp)
		}
		if posted := w.unstatedReask(t, msg[0]).EventID != ""; posted != (i < 2) || out.Silent != (i < 2) {
			t.Fatalf("turn %d: posted %v, silent %v", i, posted, out.Silent)
		}
		if !out.Silent {
			w.reply(t, msg[0], out)
		}
	}
	if kept := w.keptOn(t, w.waitID)["time"]; kept != "" {
		t.Errorf("the guess was taken: %q", kept)
	}
}

// A turn processed again finds the unstated reply it posted and posts nothing more: the narrator is not asked again.
func TestAReprocessedUnstatedReplyIsPostedOnce(t *testing.T) {
	w, _, _ := newGuessWorld(t, "")
	m := newGuessModel(false)
	a := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes", scenarios.InterpretValues("time", "18:30")), m)
	turn := w.say(t, message(t, "yes", protocol.ModalityVoice))
	if _, err := a.Reply(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	asked := len(*m.facts)
	before := len(w.agentMessages(t))
	out, err := a.Reply(t.Context(), turn)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Silent || len(w.agentMessages(t)) != before || len(*m.facts) != asked {
		t.Errorf("the turn processed again: %+v, %d messages (want %d), %d narrator calls (want %d)", out, len(w.agentMessages(t)), before, len(*m.facts), asked)
	}
}

// A turn tried again finds what it kept and does the same: the name is kept once, the guess is still not taken.
func TestARetryOfAWithheldGuessIsTheSame(t *testing.T) {
	w, key, _ := newGuessWorld(t, "")
	a := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes, Anna", yesAnna), newGuessModel(true))
	turn := w.say(t, message(t, "yes, Anna", protocol.ModalityVoice))
	for i := range 2 {
		out, err := a.Reply(t.Context(), turn)
		if err != nil {
			t.Fatalf("Reply %d: %v", i, err)
		}
		if !slices.Equal(out.AsksConfirmation, []string{key}) {
			t.Errorf("attempt %d: %+v", i, out)
		}
	}
	if kept := w.keptOn(t, w.waitID); kept["name"] != "Anna" || kept["time"] != "" || w.decisions(t, "ANSWER") != 0 {
		t.Errorf("kept %v", kept)
	}
}

// After two of the agent's replies to spoken messages asked the guess, the next unheard one is given up: the person is told that nothing
// was taken by voice. The give-up reply still asks the open question, and lists the key when it says the guess. A spoken yes after that
// reply, heard in full, is taken.
func TestAGuessIsGivenUpAfterTwoSpokenRepliesAndAHeardYesIsTakenAfter(t *testing.T) {
	w, key, _ := newGuessWorld(t, "")
	m := newGuessModel(true)
	a := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes", scenarios.InterpretValues("time", "18:30")), m)
	var last protocol.AgentTurn
	var lastReply protocol.Event
	for i := range 3 {
		msg := w.say(t, message(t, "yes", protocol.ModalityVoice))
		out, err := a.Reply(t.Context(), msg)
		if err != nil {
			t.Fatalf("Reply %d: %v", i, err)
		}
		gaveUp := len(m.last(narrator.KindGuessSpokenGaveUp)) == 1
		if gaveUp != (i == 2) {
			t.Fatalf("turn %d: gave up %v", i, gaveUp)
		}
		last, lastReply = out, w.reply(t, msg[0], out)
	}
	if !strings.Contains(*last.Parts[0].Text, "please type it") || !slices.Equal(last.AsksConfirmation, []string{key}) {
		t.Errorf("the give-up reply %+v", last)
	}
	if n := w.decisions(t, "ANSWER"); n != 0 {
		t.Fatalf("%d answers", n)
	}
	var mc protocol.MessageContent
	if err := json.Unmarshal(lastReply.Content, &mc); err != nil {
		t.Fatal(err)
	}
	w.heard(t, lastReply.EventID, whole(protocol.MessageText(mc.Parts)))
	if _, err := a.Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if kept := w.keptOn(t, w.waitID); kept["time"] != "18:30" {
		t.Errorf("the heard yes was not taken: %v", kept)
	}
}

// Replies to typed messages and the engine's own question do not count toward the limit.
func TestRepliesToTypedMessagesDoNotCount(t *testing.T) {
	w, _, _ := newGuessWorld(t, "")
	m := newGuessModel(true)
	a := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("hello", scenarios.InterpretChat()).On("yes", scenarios.InterpretValues("time", "18:30")), m)
	for range 3 {
		msg := w.say(t, message(t, "hello", ""))
		out, err := a.Reply(t.Context(), msg)
		if err != nil || len(out.AsksConfirmation) != 1 {
			t.Fatalf("Reply: %+v %v", out, err)
		}
		w.reply(t, msg[0], out)
	}
	if _, err := a.Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if len(m.last(narrator.KindGuessSpokenGaveUp)) != 0 {
		t.Error("replies to typed messages were counted")
	}
}

// Of two questions, the one heard in full takes its guess and the other does not.
func TestEachQuestionIsJudgedByItsOwnMessage(t *testing.T) {
	w := &spokenWorld{lineageWorld: newLineageWorld(t)}
	w.seed(t, "conv_b", "")
	_, q1 := guessWorld(t, w, "wait_a", "book", "")
	_, _ = guessWorld(t, w, "wait_b", "ride", "")
	w.heard(t, q1, whole(guessQuestionText))
	values := scenarios.InterpretValues("book.time", "18:30", "book.name", "Anna", "ride.time", "18:30", "ride.name", "Bo")
	if _, err := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("yes to both", values), newGuessModel(true)).Reply(t.Context(), w.say(t, message(t, "yes to both", protocol.ModalityVoice))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, "ANSWER"); n != 1 {
		t.Errorf("%d answers, want the heard question's", n)
	}
	if kept := w.keptOn(t, "wait_b"); kept["name"] != "Bo" || kept["time"] != "" {
		t.Errorf("the second question keeps %v", kept)
	}
}

// A yes and values in one message: the interpreter refuses a yes beside an answer, and a model that writes the values on a change has
// its yes dropped (interaction.Decide: the change closes the step that waited for a yes). So the approval is not recorded, the guess the
// values give is judged as any answer's and not taken, and the turn replies. A spoken yes to the approval heard in full that follows is
// recorded, and still takes no guess.
func TestAnApprovalAndAWithheldGuessInOneMessage(t *testing.T) {
	w := approvalWaiting(t)
	w.heard(t, w.questionID, whole(spokenQuestion))
	key, _ := guessWorld(t, w, "wait_sg", "book", "")
	values := `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"APPROVE"},{"key":"b","kind":"AMEND_WORK","values":[{"field":"time","value":"18:30"}]}]}`
	interp := scenarios.NewScriptedInterpreter().On("yes", values).On("yes, go ahead", scenarios.InterpretApprove)
	a := guessTurnAgent(w, interp, newGuessModel(true))
	turn, err := a.Reply(t.Context(), w.say(t, message(t, "yes", protocol.ModalityVoice)))
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 0 {
		t.Errorf("%d approvals beside values, want none", n)
	}
	if kept := w.keptOn(t, "wait_sg"); kept["time"] != "" {
		t.Errorf("the guess was taken: %v", kept)
	}
	if turn.Silent || !slices.Equal(turn.AsksConfirmation, []string{key}) {
		t.Errorf("turn %+v", turn)
	}
	if _, err := a.Reply(t.Context(), w.say(t, message(t, "yes, go ahead", protocol.ModalityVoice))); err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if n := w.decisions(t, engine.DecisionApprove); n != 1 {
		t.Errorf("%d approvals after the heard yes, want 1", n)
	}
	if kept := w.keptOn(t, "wait_sg"); kept["time"] != "" {
		t.Errorf("the approval took the guess: %v", kept)
	}
}

// A spoken "no" with another value is taken: it is no guess.
func TestASpokenNoWithAnotherValueIsTaken(t *testing.T) {
	w, _, _ := newGuessWorld(t, "")
	if _, err := guessTurnAgent(w, scenarios.NewScriptedInterpreter().On("no, Anna", scenarios.InterpretValues("name", "Anna")), newGuessModel(true)).Reply(t.Context(), w.say(t, message(t, "no, Anna", protocol.ModalityVoice))); err != nil {
		t.Fatal(err)
	}
	if kept := w.keptOn(t, w.waitID); kept["name"] != "Anna" {
		t.Errorf("kept %v", kept)
	}
}
