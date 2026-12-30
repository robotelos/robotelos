// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

func photoMessage(t *testing.T, parts ...protocol.Part) protocol.Event {
	t.Helper()
	raw, err := json.Marshal(protocol.MessageContent{Parts: parts})
	if err != nil {
		t.Fatal(err)
	}
	return protocol.Event{Type: protocol.TypeMessage, Content: raw}
}

// The interpreter is told that a photo came, never its bytes; the person's words stay without the note, and the planner is given the note
// only when there are no words (ADR 0057 decision 1).
func TestAPhotoIsANoteForTheInterpreterAndNeverPartOfThePersonsWords(t *testing.T) {
	jpeg := protocol.Part{Raw: []byte{0xFF, 0xD8, 0xFF, 0xE0, 'x'}, MediaType: protocol.MediaJPEG}
	pdf := protocol.Part{Raw: []byte("%PDF-1.7"), MediaType: "application/pdf"}
	for _, tc := range []struct {
		name                 string
		parts                []protocol.Part
		words, said, request string
	}{
		{"words and a photo", []protocol.Part{protocol.TextPart("the label"), jpeg}, "the label", "the label " + PhotoNote, "the label"},
		{"a photo alone", []protocol.Part{jpeg}, "", PhotoNote, PhotoNote},
		{"words alone", []protocol.Part{protocol.TextPart("hello")}, "hello", "hello", "hello"},
		{"a document is no photo", []protocol.Part{protocol.TextPart("the bill"), pdf}, "the bill", "the bill", "the bill"},
	} {
		e := photoMessage(t, tc.parts...)
		words, said := firstText(e), turnText(e)
		if words != tc.words || said != tc.said || requestText(words, said) != tc.request {
			t.Errorf("%s: words %q, said %q, request %q", tc.name, words, said, requestText(words, said))
		}
	}
	if got := interpreterHistory([]protocol.Event{photoMessage(t, jpeg)}); len(got) != 1 || got[0].Text != PhotoNote {
		t.Errorf("history %+v", got)
	}
}
