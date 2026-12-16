// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Issue #522, part 3a: a message is flagged with the key of a guessed value only when it asks for the values (NEEDS_INPUT) and the model
// reports, for that value, the passage of the text that states it, and the passage is in the text word for word.

// askingModel writes text. With asks it asserts NEEDS_INPUT for every plan.needs_input fact, else REPLY for the user's message. With
// quoteAll it says every guess that has a ref and reports it with its passage; confirms are reported as given.
type askingModel struct {
	asks     bool
	text     string
	quoteAll bool
	confirms []narrator.Confirm
}

func (m askingModel) Generate(_ context.Context, req narrator.Request) (json.RawMessage, error) {
	asserts := []narrator.Assertion{}
	var text strings.Builder
	text.WriteString(m.text)
	if m.text == "" {
		text.WriteString("Where should it pick you up?")
	}
	confirms := slices.Clone(m.confirms)
	for _, f := range req.Facts {
		if !m.asks && f.Kind == narrator.KindUserMessage {
			asserts = append(asserts, narrator.Assertion{Kind: narrator.AssertReply, Fact: f.ID})
		}
		if !m.asks || f.Kind != narrator.KindPlanNeedsInput {
			continue
		}
		asserts = append(asserts, narrator.Assertion{Kind: narrator.AssertNeedsInput, Fact: f.ID})
		if !m.quoteAll {
			continue
		}
		raw, _ := json.Marshal(f.Data["ask"])
		var entries []map[string]any
		_ = json.Unmarshal(raw, &entries)
		for _, e := range entries {
			if ref, ok := e["ref"].(string); ok {
				said := fmt.Sprint(e["assumed"])
				text.WriteString(" I would take " + said + ".")
				confirms = append(confirms, narrator.Confirm{Ref: ref, Quote: said})
			}
		}
	}
	// A turn with nothing to ask still answers the person's message.
	for _, f := range req.Facts {
		if len(asserts) == 0 && f.Kind == narrator.KindUserMessage {
			asserts = append(asserts, narrator.Assertion{Kind: narrator.AssertReply, Fact: f.ID})
		}
	}
	out, err := json.Marshal(map[string]any{"text": text.String(), "asserts": asserts, "confirms": confirms})
	if err != nil {
		return nil, fmt.Errorf("write the answer: %w", err)
	}
	return out, nil
}

// posted returns the content of the message e.
func posted(t *testing.T, st store.Store) protocol.MessageContent {
	t.Helper()
	var mc protocol.MessageContent
	if err := st.View(store.WithAccount(t.Context(), "acct_test"), "c", func(rd store.Reader) error {
		ev, ok := rd.Event("e")
		if !ok {
			t.Fatal("nothing was posted")
		}
		return json.Unmarshal(ev.Event.Content, &mc)
	}); err != nil {
		t.Fatal(err)
	}
	return mc
}

// twoGuesses is a report that asks two guesses (a time and a number of seats, refs g1 and g2) and a missing address.
func twoGuesses(withRefs bool) map[string]any {
	user := narrator.Fact{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": "book a taxi"}}
	needs := narrator.Fact{ID: "f2", Kind: narrator.KindPlanNeedsInput, Data: map[string]any{"ask": []any{
		map[string]any{"field": "time", "reason": "CONFIRM", "assumed": "18:30", "ref": "g1"},
		map[string]any{"field": "seats", "reason": "CONFIRM", "assumed": 4, "ref": "g2"},
		map[string]any{"field": "address", "reason": "MISSING"},
	}}}
	in := map[string]any{"conversation_id": "c", "agent_id": "a", "event_id": "e", "facts": []narrator.Fact{user, needs}}
	if withRefs {
		in["confirm_refs"] = map[string]string{"g1": "cfm_time", "g2": "cfm_seats"}
	}
	return in
}

func TestTheReportIsFlaggedOnlyForTheGuessesItQuotes(t *testing.T) {
	for _, c := range []struct {
		name  string
		model askingModel
		refs  bool
		want  []string
	}{
		{"the text asks only the address", askingModel{asks: true, text: "Where should the taxi pick you up?"}, true, nil},
		{"one guess is quoted", askingModel{
			asks: true, text: "I would book it for 18:30. Where should it pick you up?",
			confirms: []narrator.Confirm{{Ref: "g1", Quote: "for 18:30"}},
		}, true, []string{"cfm_time"}},
		{"both guesses are quoted", askingModel{
			asks: true, text: "I would book it for 18:30 for 4 people. Right?",
			confirms: []narrator.Confirm{{Ref: "g2", Quote: "4 people"}, {Ref: "g1", Quote: "18:30"}},
		}, true, []string{"cfm_seats", "cfm_time"}},
		{"the quote is not in the text", askingModel{
			asks: true, text: "Where should it pick you up?",
			confirms: []narrator.Confirm{{Ref: "g1", Quote: "18:30"}},
		}, true, nil},
		{"the quote is blank", askingModel{
			asks: true, text: "I would book it for 18:30.",
			confirms: []narrator.Confirm{{Ref: "g1", Quote: " "}},
		}, true, nil},
		{"the ref is unknown", askingModel{
			asks: true, text: "I would book it for 18:30.",
			confirms: []narrator.Confirm{{Ref: "g9", Quote: "18:30"}},
		}, true, nil},
		{"the message does not ask", askingModel{
			asks: false, text: "I would book it for 18:30.",
			confirms: []narrator.Confirm{{Ref: "g1", Quote: "18:30"}},
		}, true, nil},
		{"an input stored before the refs", askingModel{
			asks: true, text: "I would book it for 18:30.",
			confirms: []narrator.Confirm{{Ref: "g1", Quote: "18:30"}},
		}, false, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := conversationWithAgent(t)
			r := Reporter{Conversations: st, Narrator: &narrator.Narrator{Model: c.model}}
			in, err := json.Marshal(twoGuesses(c.refs))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.Invoke(t.Context(), engine.Call{AccountID: "acct_test", Input: in}); err != nil {
				t.Fatalf("invoke: %v", err)
			}
			if got := posted(t, st).AsksConfirmation; !slices.Equal(got, c.want) {
				t.Fatalf("asks_confirmation %v, want %v", got, c.want)
			}
		})
	}
}

// The fixed sentence of a report is never flagged, even when the input carries refs.
func TestAFixedSentenceIsNeverFlaggedToConfirm(t *testing.T) {
	st := conversationWithAgent(t)
	r := Reporter{Conversations: st, Narrator: &narrator.Narrator{Model: writingModel{failing: true}}}
	approval := narrator.Fact{ID: "f1", Kind: narrator.KindApprovalRequested, Data: map[string]any{"what": "Cancels a table."}}
	in, err := json.Marshal(map[string]any{"conversation_id": "c", "agent_id": "a", "event_id": "e", "facts": []narrator.Fact{approval}, "confirm_refs": map[string]string{"g1": "cfm_a"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Invoke(t.Context(), engine.Call{AccountID: "acct_test", Input: in}); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if got := posted(t, st).AsksConfirmation; got != nil {
		t.Fatalf("the fixed sentence has asks_confirmation %v", got)
	}
}

// guessed is a question of task that asks to confirm a guess for field and asks for missing.
func guessed(task, field, guess, missing string) engine.Obligation {
	return engine.Obligation{ID: "wait_" + task, Task: task, Asks: []taskplanner.Ask{
		{Capability: "x", Field: field, Reason: taskplanner.AskConfirm, Assumed: json.RawMessage(guess)},
		{Capability: "x", Field: missing, Reason: taskplanner.AskMissing},
	}}
}

// The open question asked again gives each guess a ref in its entry (never the key or the question's id), and the ref maps to the key.
func TestTheOpenQuestionAskedAgainGivesItsGuessesRefs(t *testing.T) {
	facts, refs := stillAskingRefs([]engine.Obligation{guessed("a", "time", `"18:30"`, "name"), asks("b", "date")})
	if len(facts) != 1 || len(refs) != 1 || refs["b1"] != engine.ConfirmationKey("wait_a", "time", json.RawMessage(`"18:30"`)) {
		t.Fatalf("facts %+v refs %v", facts, refs)
	}
	raw, _ := json.Marshal(facts[0].Data)
	if !strings.Contains(string(raw), `"ref":"b1"`) || strings.Contains(string(raw), "cfm_") || strings.Contains(string(raw), "wait_a") ||
		strings.Count(string(raw), `"ref"`) != 1 {
		t.Fatalf("fact %s", raw)
	}
	if _, refs := stillAskingRefs([]engine.Obligation{asks("b", "date")}); len(refs) != 0 {
		t.Fatalf("refs of a question without a guess %v", refs)
	}
}

// A turn carries the key of a guess only when it asserts NEEDS_INPUT for the fact that names the guess's ref and quotes it; the open
// question counts only when it was given to the narrator (not on the retry without it).
func TestATurnCarriesTheKeysOnlyOfTheGuessesItQuotes(t *testing.T) {
	n1, n2 := map[string]string{"a1": "cfm_1", "a2": "cfm_3"}, map[string]string{"b1": "cfm_2"}
	msg := func(confirms []narrator.Confirm, facts ...string) narrator.Message {
		m := narrator.Message{Confirms: confirms}
		for _, f := range facts {
			m.Asserts = append(m.Asserts, narrator.Assertion{Kind: narrator.AssertNeedsInput, Fact: f})
		}
		return m
	}
	all := []narrator.Confirm{{Ref: "a1", Quote: "x"}, {Ref: "b1", Quote: "y"}}
	for _, c := range []struct {
		name    string
		msg     narrator.Message
		n2Asked bool
		want    []string
	}{
		{"asks and quotes both", msg(all, "n1", stillAskingID), true, []string{"cfm_1", "cfm_2"}},
		{"asks both, quotes none", msg(nil, "n1", stillAskingID), true, nil},
		{"asks only the partial answer's question", msg(all, "n1"), true, []string{"cfm_1"}},
		{"asks only the open question", msg(all, stillAskingID), true, []string{"cfm_2"}},
		{"an unknown ref", msg([]narrator.Confirm{{Ref: "z9", Quote: "x"}}, "n1"), true, nil},
		{"asks nothing", narrator.Message{Confirms: all}, true, nil},
		{"the retry without the question", msg(all, stillAskingID), false, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := confirmationFor(c.msg, n1, n2, c.n2Asked); !slices.Equal(got, c.want) {
				t.Fatalf("keys %v, want %v", got, c.want)
			}
		})
	}
}

// A plan.needs_input fact whose asks cannot be read as entries names no ref: nothing is flagged for it (fail closed).
func TestAFactWhoseAsksCannotBeReadNamesNoRef(t *testing.T) {
	for name, ask := range map[string]any{
		"not a list":      "time",
		"no ask":          nil,
		"entries without": []any{map[string]any{"field": "time"}},
		"a ref not text":  []any{map[string]any{"field": "time", "ref": 1}},
		"not encodable":   []any{map[string]any{"field": "time", "ref": "g1", "assumed": math.NaN()}},
	} {
		f := narrator.Fact{ID: "f2", Kind: narrator.KindPlanNeedsInput, Data: map[string]any{"ask": ask}}
		if refs := factRefs(f); len(refs) != 0 {
			t.Errorf("%s: refs %v, want none", name, refs)
		}
		msg := narrator.Message{
			Asserts:  []narrator.Assertion{{Kind: narrator.AssertNeedsInput, Fact: "f2"}},
			Confirms: []narrator.Confirm{{Ref: "g1", Quote: "x"}},
		}
		if keys := quotedKeys(msg, []narrator.Fact{f}, map[string]string{"g1": "cfm_1"}); keys != nil {
			t.Errorf("%s: keys %v, want none", name, keys)
		}
	}
}

// Refs are given only for guesses, and only when entries and keys pair up one to one: anything else is left unmarked (fail closed).
func TestGuessRefsMarkOnlyGuessesThatPairUp(t *testing.T) {
	refs := newGuessRefs(partialRefPrefix)
	entries := []map[string]any{{"field": "time"}, {"field": "name"}}
	refs.markAll(entries, []string{"cfm_1"}) // one key for two entries
	if len(refs.keys) != 0 || entries[0]["ref"] != nil || entries[1]["ref"] != nil {
		t.Fatalf("a mismatched pairing marked %v / %v", refs.keys, entries)
	}
	refs.markAll(entries, []string{"cfm_1", ""})
	if entries[0]["ref"] != "a1" || entries[1]["ref"] != nil || len(refs.keys) != 1 || refs.keys["a1"] != "cfm_1" {
		t.Fatalf("refs %v, entries %v", refs.keys, entries)
	}
	if k := confirmKey(guessed("x", "time", `"18:30"`, "name"), taskplanner.Ask{Field: "name", Reason: taskplanner.AskMissing}); k != "" {
		t.Errorf("a missing value has key %q", k)
	}
	if facts, keys := stillAskingRefs(nil); facts != nil || keys != nil {
		t.Errorf("nothing asked: %v %v", facts, keys)
	}
}
