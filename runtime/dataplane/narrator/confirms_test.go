// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"slices"
	"strings"
	"testing"
)

// Issue #522, part 3a: the model reports, per guessed value, the passage of its text that states it. Code keeps a passage only when it
// is in the text word for word; a missing, blank or invented passage is dropped and never rejects the message.

func TestDecodeKeepsOnlyConfirmsWhoseQuoteIsInTheText(t *testing.T) {
	facts := []Fact{{ID: "f2", Kind: KindPlanNeedsInput, Data: map[string]any{"ask": []any{}}}}
	raw := `{"text":"I would book it for 18:30 at Main Street 5. Is that right?","asserts":[{"kind":"NEEDS_INPUT","fact":"f2"}],` +
		`"confirms":[{"ref":"g1","quote":"18:30"},{"ref":"g2","quote":"  "},{"ref":"g3","quote":"19:00"},{"ref":"","quote":"Main Street 5"},{"ref":"g4","quote":"Main Street 5"}]}`
	msg, err := Decode([]byte(raw), facts)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	want := []Confirm{{Ref: "g1", Quote: "18:30"}, {Ref: "g4", Quote: "Main Street 5"}}
	if !slices.Equal(msg.Confirms, want) {
		t.Fatalf("confirms %+v, want %+v", msg.Confirms, want)
	}
}

// A message without confirms, or with null as strict structured output sends for a member left out, is read as before.
func TestDecodeTakesNoOrNullConfirms(t *testing.T) {
	facts := []Fact{{ID: "f1", Kind: KindUserMessage}}
	for _, raw := range []string{
		`{"text":"Hello.","asserts":[{"kind":"REPLY","fact":"f1"}]}`,
		`{"text":"Hello.","asserts":[{"kind":"REPLY","fact":"f1"}],"confirms":null}`,
	} {
		msg, err := Decode([]byte(raw), facts)
		if err != nil || msg.Confirms != nil {
			t.Fatalf("%s: %+v %v", raw, msg, err)
		}
	}
}

// QuotedRefs are the refs whose passage was kept, each once, in the order the model gave them.
func TestQuotedRefs(t *testing.T) {
	m := Message{Confirms: []Confirm{{Ref: "g2", Quote: "a"}, {Ref: "g1", Quote: "b"}, {Ref: "g2", Quote: "c"}}}
	if got := m.QuotedRefs(); !slices.Equal(got, []string{"g2", "g1"}) {
		t.Fatalf("refs %v", got)
	}
}

// A model that reports more confirms than any question asks is read with the first MaxConfirms only; the message is kept.
func TestDecodeKeepsAtMostMaxConfirms(t *testing.T) {
	facts := []Fact{{ID: "f2", Kind: KindPlanNeedsInput, Data: map[string]any{"ask": []any{}}}}
	parts := make([]string, 0, MaxConfirms+4)
	for i := range MaxConfirms + 4 {
		parts = append(parts, `{"ref":"g`+string(rune('a'+i))+`","quote":"18:30"}`)
	}
	confirms := strings.Join(parts, ",")
	raw := `{"text":"I would book it for 18:30.","asserts":[{"kind":"NEEDS_INPUT","fact":"f2"}],"confirms":[` + confirms + `]}`
	msg, err := Decode([]byte(raw), facts)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(msg.Confirms) != MaxConfirms || msg.Confirms[0].Ref != "ga" || msg.Confirms[MaxConfirms-1].Ref != "g"+string(rune('a'+MaxConfirms-1)) {
		t.Fatalf("confirms %+v, want the first %d", msg.Confirms, MaxConfirms)
	}
}
