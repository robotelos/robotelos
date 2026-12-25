// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

func photoOf(words string) protocol.Part {
	return protocol.Part{Raw: append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}, words...), MediaType: protocol.MediaJPEG}
}

type posted struct {
	sender string
	agent  bool
	parts  []protocol.Part
}

// journal makes a conversation of account acct_1 with the messages, in order, and as many other messages between each as filler says.
func journal(t *testing.T, filler int, msgs ...posted) store.Store {
	t.Helper()
	st := memstore.New()
	ctx := store.WithAccount(context.Background(), "acct_1")
	n := 0
	event := func(m posted) protocol.Event {
		n++
		c := protocol.MessageContent{Parts: m.parts}
		if m.agent {
			c.Agent = &protocol.AgentRef{AgentID: "agt"}
		}
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		return protocol.Event{EventID: fmt.Sprintf("e%03d", n), ConversationID: "conv_1", Type: protocol.TypeMessage, Sender: m.sender, CreatedAt: fmt.Sprintf("2026-12-26T09:%02d:%02dZ", n/60%60, n%60), Content: raw}
	}
	var events []protocol.Event
	for _, m := range msgs {
		for range filler {
			events = append(events, event(posted{sender: "par_bob", parts: []protocol.Part{protocol.TextPart("chat")}}))
		}
		events = append(events, event(m))
	}
	if _, err := st.Create(ctx, store.ReceiptKey{Sender: "par_alice", CommandID: "c1"}, "conv_1", func(tx store.Tx) error {
		_, err := tx.Append("par_alice", "c1", events)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

func words(ps []capabilities.Photo) string {
	var out []string
	for _, p := range ps {
		out = append(out, string(p.Bytes[11:]))
	}
	return strings.Join(out, ",")
}

// Only the person's own photos are found, the latest first, and only parts that are photos Robotelos accepts: never an agent's, never
// another participant's, never a picture by link or one whose bytes are not what it claims.
func TestTheConversationsPhotosAreOnlyThePersonsOwnLatestFirst(t *testing.T) {
	st := journal(t, 0,
		posted{sender: "par_alice", parts: []protocol.Part{photoOf("a1")}},
		posted{sender: "par_alice", parts: []protocol.Part{protocol.TextPart("two"), photoOf("a2"), photoOf("a3")}},
		posted{sender: "par_bob", parts: []protocol.Part{photoOf("b1")}},
		posted{sender: "par_alice", agent: true, parts: []protocol.Part{photoOf("agent")}},
		posted{sender: "par_alice", parts: []protocol.Part{{Raw: []byte("not a picture"), MediaType: protocol.MediaJPEG}, {URL: "https://x.example/p.jpg", MediaType: protocol.MediaJPEG}}},
	)
	find := capabilities.ConversationPhotos(st)
	for back, want := range []string{"a3", "a3,a2", "a3,a2,a1", "a3,a2,a1", "a3,a2,a1"} {
		got, err := find(context.Background(), "acct_1", "conv_1", "par_alice", back)
		if err != nil || words(got) != want {
			t.Errorf("back %d: %q, %v; want %q", back, words(got), err, want)
		}
	}
	if got, _ := find(context.Background(), "acct_1", "conv_1", "par_bob", 4); words(got) != "b1" {
		t.Errorf("bob's photos %q", words(got))
	}
	if got, _ := find(context.Background(), "acct_1", "conv_1", "par_carol", 4); len(got) != 0 {
		t.Errorf("a person who shared none has %q", words(got))
	}
	if _, err := find(context.Background(), "acct_2", "conv_1", "par_alice", 0); err == nil {
		t.Error("another account read the conversation")
	}
	got, _ := find(context.Background(), "acct_1", "conv_1", "par_alice", 0)
	if got[0].EventID != "e002" || got[0].MediaType != protocol.MediaJPEG || got[0].SharedAt == "" {
		t.Errorf("photo %+v", got[0])
	}
}

// A photo far back in a long conversation is found by reading the journal back a page at a time, up to the window.
func TestAPhotoFarBackIsFoundPageByPage(t *testing.T) {
	// 120 messages before each: the old photo is three pages back.
	st := journal(t, 120, posted{sender: "par_alice", parts: []protocol.Part{photoOf("old")}}, posted{sender: "par_alice", parts: []protocol.Part{photoOf("new")}})
	got, err := capabilities.ConversationPhotos(st)(context.Background(), "acct_1", "conv_1", "par_alice", 1)
	if err != nil || words(got) != "new,old" {
		t.Errorf("%q, %v", words(got), err)
	}
	beyond := journal(t, 410, posted{sender: "par_alice", parts: []protocol.Part{photoOf("too old")}}, posted{sender: "par_bob", parts: []protocol.Part{protocol.TextPart("later")}})
	if got, _ := capabilities.ConversationPhotos(beyond)(context.Background(), "acct_1", "conv_1", "par_alice", 0); len(got) != 0 {
		t.Errorf("a photo beyond the window was found: %q", words(got))
	}
}

// Only what was read as text is typed, so that a later step can be given it; a guess has no type (ADR 0057 decision 2).
func TestOnlyFactsReadAsTextHaveAType(t *testing.T) {
	def, ok := capabilities.Registry().Lookup(capabilities.PhotosRead)
	if !ok {
		t.Fatal("photos.read is not in the catalog")
	}
	if def.OutputTypes["lines"].Type != capabilities.FactLinesType {
		t.Errorf("the lines of the facts are typed %q", def.OutputTypes["lines"].Type)
	}
	if len(def.OutputTypes) != 1 {
		t.Errorf("typed outputs %v, want only lines", def.OutputTypes)
	}
	if _, typed := def.OutputTypes["guesses"]; typed || !slices.Contains(def.Outputs, "guesses") {
		t.Errorf("guesses: typed %v, outputs %v", typed, def.Outputs)
	}
}

// Every line a read can find fits the input of drafts.write that takes it: the longest name with the longest value.
func TestTheLongestFactLineFitsWhereItIsBound(t *testing.T) {
	photos, _ := capabilities.Registry().Lookup(capabilities.PhotosRead)
	drafts, _ := capabilities.Registry().Lookup(capabilities.DraftsWrite)
	name := photos.InputSchema["properties"].(map[string]any)["facts"].(map[string]any)["items"].(map[string]any)["maxLength"].(float64)
	known := drafts.InputSchema["properties"].(map[string]any)["known"].(map[string]any)["items"].(map[string]any)["maxLength"].(float64)
	line := research.Lines([]research.PhotoFact{{Name: strings.Repeat("n", int(name)), Value: strings.Repeat("v", capabilities.MaxFactValue)}})[0]
	if float64(len([]rune(line))) > known {
		t.Errorf("a line of %d characters, and drafts.write takes at most %v", len([]rune(line)), known)
	}
}
