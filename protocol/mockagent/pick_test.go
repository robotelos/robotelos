// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mockagent_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/mockagent"
)

func said(t *testing.T, text string) []protocol.Event {
	t.Helper()
	content, err := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(text)}})
	if err != nil {
		t.Fatal(err)
	}
	return []protocol.Event{{Type: protocol.TypeMessage, Content: content}}
}

func optionIDs(t *testing.T, text string) []string {
	t.Helper()
	turn, err := mockagent.Agent{}.Reply(t.Context(), said(t, text))
	if err != nil {
		t.Fatal(err)
	}
	if turn.Choice == nil {
		t.Fatalf("%q raised no choice", text)
	}
	var ids []string
	for _, o := range turn.Choice.Options {
		ids = append(ids, o.ID)
	}
	return ids
}

// "pick tea,coffee,water" raises a choice. Spoken, the same words come back from a recognizer without the commas, with capitals and with a
// full stop (measured on real speech: 3 of 12 runs of the race scenario): they are the same three options.
func TestPickRaisesTheSameChoiceForTheWordsAsATextAndAsRecognizedSpeech(t *testing.T) {
	want := []string{"tea", "coffee", "water"}
	for _, text := range []string{"pick tea,coffee,water", "Pick tea, coffee, water.", "Pick Tea Coffee Water", "pick tea coffee water."} {
		if got := optionIDs(t, text); !slices.Equal(got, want) {
			t.Errorf("%q gave the options %v, want %v", text, got, want)
		}
	}
	// An option of several words stays one when the commas are there.
	if got := optionIDs(t, "pick green tea,black coffee"); !slices.Equal(got, []string{"green tea", "black coffee"}) {
		t.Errorf("options with spaces: %v", got)
	}
}

// "longpick tea,coffee" raises the same choice as "pick tea,coffee" with a question long enough that a person on a call
// can answer before it has been played (about 20 s of the fake speech, 120 ms a word). "pick" keeps its short question.
func TestLongpickRaisesTheSameChoiceWithALongQuestion(t *testing.T) {
	for _, text := range []string{"longpick tea,coffee", "Longpick tea coffee."} {
		turn, err := mockagent.Agent{}.Reply(t.Context(), said(t, text))
		if err != nil {
			t.Fatal(err)
		}
		if turn.Choice == nil {
			t.Fatalf("%q raised no choice: %+v", text, turn)
		}
		if got := optionIDs(t, text); !slices.Equal(got, []string{"tea", "coffee"}) {
			t.Errorf("%q gave the options %v", text, got)
		}
		q := protocol.MessageText(turn.Parts)
		if n := len(strings.Fields(q)); n < 160 || n > 190 {
			t.Errorf("%q: the question has %d words, want about 170", text, n)
		}
		if strings.Contains(strings.ToLower(q), "once more") {
			t.Errorf("the long question contains the re-ask marker: %q", q)
		}
	}
	turn, err := mockagent.Agent{}.Reply(t.Context(), said(t, "pick tea,coffee"))
	if err != nil {
		t.Fatal(err)
	}
	if q := protocol.MessageText(turn.Parts); q != "Which one do you want?" {
		t.Errorf("pick asked %q", q)
	}
}

// ChoiceOptions reads the options of a "pick" or "longpick" message, as Reply raises them, and none of any other message.
func TestChoiceOptionsAreThoseOfPickAndLongpick(t *testing.T) {
	for text, want := range map[string][]string{"pick Tea,Coffee": {"Tea", "Coffee"}, "Longpick tea coffee.": {"tea", "coffee"}, "hello": nil, "pick ": nil} {
		var got []string
		for _, o := range mockagent.ChoiceOptions(text) {
			got = append(got, o.Label)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q gave the labels %v, want %v", text, got, want)
		}
	}
}
