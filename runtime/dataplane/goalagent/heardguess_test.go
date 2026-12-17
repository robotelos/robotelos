// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A typed answer judges no guess (robotelos/robotelos#522, part 3b): its judge is nil, and a nil judge takes everything.
func TestATypedAnswerJudgesNoGuess(t *testing.T) {
	a := &Agent{}
	typedMsg := protocol.Event{EventID: "e", Content: json.RawMessage(`{"parts":[{"text":"yes"}]}`)}
	if g := a.spokenGuessesFor("acct", typedMsg, false, nil); g != nil {
		t.Fatalf("a typed answer has a judge: %+v", g)
	}
	var g *spokenGuesses
	held, err := g.judge(t.Context(), engine.Obligation{}, map[string]json.RawMessage{"time": json.RawMessage(`"18:30"`)}, time.Now())
	if err != nil || held != nil || g.held() || g.mustAsk(map[string]string{"a1": "cfm_1"}) != nil {
		t.Fatalf("a nil judge held %v %v", held, err)
	}
	g.count(t.Context()) // records nothing and does not fail
	spoken := protocol.Event{EventID: "e", Content: json.RawMessage(`{"parts":[{"text":"yes"}],"modality":"voice"}`)}
	if g := a.spokenGuessesFor("acct", spoken, false, nil); g == nil || g.words != "yes" {
		t.Fatalf("a spoken answer: %+v", g)
	}
	// With a request to repeat the question, a typed answer is judged too, and holds every unshown guess (robotelos/robotelos#522).
	if g := a.spokenGuessesFor("acct", typedMsg, true, nil); g == nil || !g.hold {
		t.Fatalf("a typed answer with a repeat has no holding judge: %+v", g)
	}
}

// The reply must ask again only the withheld guesses that the question asked again carries a ref for, each once.
func TestTheReplyMustAskTheWithheldGuessesWithARef(t *testing.T) {
	g := &spokenGuesses{withheld: map[string]bool{"cfm_1": true, "cfm_9": true}}
	if got := g.mustAsk(map[string]string{"a1": "cfm_1", "a2": "cfm_2", "a3": "cfm_1"}); !slices.Equal(got, []string{"cfm_1"}) {
		t.Fatalf("must ask %v", got)
	}
	if !g.held() || !(&spokenGuesses{gaveUp: true}).held() || (&spokenGuesses{}).held() {
		t.Fatal("held")
	}
}

// A value that takes no guess needs no look at the conversation: nothing is read, and nothing is held.
func TestAValueWithoutAGuessIsNotJudged(t *testing.T) {
	g := &spokenGuesses{words: "yes", withheld: map[string]bool{}}
	held, err := g.judge(t.Context(), guessed("book", "time", `"18:30"`, "name"), map[string]json.RawMessage{"name": json.RawMessage(`"Anna"`)}, time.Now())
	if err != nil || len(held) != 0 || g.hearing != nil {
		t.Fatalf("held %v %v, read %v", held, err, g.hearing)
	}
}

// A guess without a key cannot have been asked, so it is not taken (fail closed), and the turn must still reply: held() reports it.
func TestAGuessWithoutAKeyIsHeldAndForcesAReply(t *testing.T) {
	o := guessed("book", "at", `"19:15"`, "who")
	o.ID = "" // no question id: engine.ConfirmationKey is empty
	g := &spokenGuesses{words: "yes", withheld: map[string]bool{}, hearing: map[string]guessHearing{}}
	held, err := g.judge(t.Context(), o, map[string]json.RawMessage{"at": json.RawMessage(`"19:15"`)}, time.Now())
	if err != nil || !held["at"] {
		t.Fatalf("held %v %v, want the guessed field", held, err)
	}
	if !g.held() {
		t.Fatal("a guess without a key was not taken, but the turn is not made to reply")
	}
}
