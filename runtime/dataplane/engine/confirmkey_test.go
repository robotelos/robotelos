// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The key of a guessed value that a message asks the person to confirm (issue #522, part 3a): one digest of the question, the field
// and the guess, the same whether the guess is read as the planner wrote it or as the database gives it back.

func TestConfirmationKeyIsTheSameForTheSameGuessInAnotherSpelling(t *testing.T) {
	for _, c := range []struct{ name, a, b string }{
		{"a string with an ampersand, escaped and with whitespace around", ` "Tom & Jerry" `, `"Tom & Jerry"`},
		{"a number with a trailing zero", `2.50`, `2.5`},
		{"a number with an exponent", `1e2`, `100`},
		{"an object with whitespace and another key order", `{ "b" : 1 ,  "a" : "x&y" }`, `{"a":"x&y","b":1}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			ka, kb := ConfirmationKey("wait_1", "time", json.RawMessage(c.a)), ConfirmationKey("wait_1", "time", json.RawMessage(c.b))
			if ka == "" || ka != kb {
				t.Fatalf("keys %q and %q, want one non-empty key", ka, kb)
			}
		})
	}
}

func TestConfirmationKeyTellsQuestionsFieldsAndGuessesApart(t *testing.T) {
	base := ConfirmationKey("wait_1", "time", json.RawMessage(`"18:30"`))
	for name, k := range map[string]string{
		"another question": ConfirmationKey("wait_2", "time", json.RawMessage(`"18:30"`)),
		"another field":    ConfirmationKey("wait_1", "date", json.RawMessage(`"18:30"`)),
		"another guess":    ConfirmationKey("wait_1", "time", json.RawMessage(`"18:31"`)),
		"a boundary moved": ConfirmationKey("wait_1t", "ime", json.RawMessage(`"18:30"`)),
	} {
		if k == base || k == "" {
			t.Errorf("%s: key %q, base %q", name, k, base)
		}
	}
	if !strings.HasPrefix(base, "cfm_") || strings.Contains(base, "18") {
		t.Errorf("key %q: want a cfm_ digest that shows nothing of the guess", base)
	}
}

// No guess, or one that is no JSON, has no key: nothing is flagged for it.
func TestConfirmationKeyOfNoGuessIsEmpty(t *testing.T) {
	for _, raw := range []string{"", "   ", "null", "{not json"} {
		if k := ConfirmationKey("wait_1", "time", json.RawMessage(raw)); k != "" {
			t.Errorf("guess %q: key %q, want none", raw, k)
		}
	}
	if k := ConfirmationKey("", "time", json.RawMessage(`"x"`)); k != "" {
		t.Errorf("no question: key %q, want none", k)
	}
}

// A guess still to confirm gets a short ref in its entry, which the model may name, and the ref maps to its key outside the facts. A
// missing value, an invalid one, a guess the contract refused (asked as INVALID) and a guess without a value get none; the refs run on
// over several questions.
func TestGuessRefsMarkOnlyTheGuessesStillToConfirm(t *testing.T) {
	asks := []taskplanner.Ask{
		{Capability: "c", Field: "a", Reason: taskplanner.AskConfirm, Assumed: json.RawMessage(`"x"`)},
		{Capability: "c", Field: "b", Reason: taskplanner.AskMissing},
		{Capability: "c", Field: "d", Reason: taskplanner.AskConfirm, Assumed: json.RawMessage(`2`)},
		{Capability: "c", Field: "e", Reason: taskplanner.AskInvalid},
		{Capability: "c", Field: "f", Reason: taskplanner.AskConfirm},
	}
	faults := []FieldFault{{Path: "/d", Code: "maximum"}}
	entries := reaskEntries(asks, faults)
	refs := guessRefs{}
	refs.mark(entries, asks, func(taskplanner.Ask) string { return "wait_1" }, faults)
	if entries[0]["ref"] != "g1" || len(refs) != 1 || refs["g1"] != ConfirmationKey("wait_1", "a", json.RawMessage(`"x"`)) {
		t.Fatalf("refs %v, entries %v", refs, entries)
	}
	for _, e := range entries[1:] {
		if _, ok := e["ref"]; ok {
			t.Errorf("entry %v has a ref", e)
		}
	}
	more := []taskplanner.Ask{{Capability: "c", Field: "z", Reason: taskplanner.AskConfirm, Assumed: json.RawMessage(`true`)}}
	next := reaskEntries(more, nil)
	refs.mark(next, more, func(taskplanner.Ask) string { return "wait_2" }, nil)
	if next[0]["ref"] != "g2" || refs["g2"] != ConfirmationKey("wait_2", "z", json.RawMessage(`true`)) {
		t.Fatalf("refs %v, entries %v", refs, next)
	}
	// Entries that are not the asks' (another count) are left alone.
	refs.mark(next[:0], more, func(taskplanner.Ask) string { return "wait_3" }, nil)
	if len(refs) != 2 {
		t.Fatalf("refs %v", refs)
	}
}

// The input of a report that asks carries the ref of each guess and its key beside the facts, never in them: the narrator is given the
// facts only. A report without refs has no member, as before.
func TestAReportInputCarriesTheRefsBesideTheFacts(t *testing.T) {
	st := &runState{ID: "run_1", Conversation: "conv_1", Request: Request{AgentID: "agent", Text: "book it"}}
	fact := narratorFact("plan.needs_input", map[string]any{"ask": []map[string]any{{"field": "time", "ref": "g1"}}})
	in, err := reportInputAsking(st, "r/ask/open", fact, guessRefs{"g1": "cfm_1"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Facts       []map[string]any  `json:"facts"`
		ConfirmRefs map[string]string `json:"confirm_refs"`
	}
	if err := json.Unmarshal(in, &got); err != nil {
		t.Fatal(err)
	}
	if got.ConfirmRefs["g1"] != "cfm_1" || len(got.ConfirmRefs) != 1 || len(got.Facts) != 2 || strings.Contains(factsJSON(t, got.Facts), "cfm_1") {
		t.Fatalf("input %s", in)
	}
	plain, err := planlessReportInput(st, "r/ask/open", fact)
	if err != nil {
		t.Fatal(err)
	}
	none, err := reportInputAsking(st, "r/ask/open", fact, nil)
	if err != nil || string(none) != string(plain) || strings.Contains(string(plain), "confirm_refs") {
		t.Fatalf("no refs: %s (%v), want %s", none, err, plain)
	}
}

func factsJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
