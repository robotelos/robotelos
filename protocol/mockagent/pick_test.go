// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mockagent_test

import (
	"encoding/json"
	"slices"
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
