// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// Only another person who has joined reads along: an agent, a person who was only invited and one who left do not.
func TestAPersonIsAloneUntilAnotherOneJoins(t *testing.T) {
	st := memstore.New()
	for name, c := range map[string]struct {
		members map[string][2]string // kind and membership
		want    bool
	}{
		"alone":           {map[string][2]string{"ada": {"member", "join"}}, true},
		"with an agent":   {map[string][2]string{"ada": {"member", "join"}, "bot": {"agent", "join"}}, true},
		"other invited":   {map[string][2]string{"ada": {"member", "join"}, "ben": {"member", "invite"}}, true},
		"other left":      {map[string][2]string{"ada": {"member", "join"}, "ben": {"member", "leave"}}, true},
		"other joined":    {map[string][2]string{"ada": {"member", "join"}, "ben": {"member", "join"}}, false},
		"the person left": {map[string][2]string{"ada": {"member", "leave"}}, false},
	} {
		stateKey := ""
		events := []protocol.Event{{
			EventID: "created", ConversationID: name, Type: protocol.TypeConversation, Sender: "ada",
			CreatedAt: "2026-01-01T00:00:00Z", Content: json.RawMessage(`{"kind":"group","conversation_version":1}`), StateKey: &stateKey,
		}}
		for id, m := range c.members {
			content, err := json.Marshal(protocol.ParticipantContent{Kind: m[0], Membership: m[1]})
			if err != nil {
				t.Fatal(err)
			}
			events = append(events, protocol.Event{
				EventID: "of_" + id, ConversationID: name, Type: protocol.TypeParticipant, Sender: "ada",
				CreatedAt: "2026-01-01T00:00:00Z", Content: content, StateKey: &id,
			})
		}
		if _, err := st.Create(store.WithAccount(t.Context(), "acct"), store.ReceiptKey{Sender: "ada", CommandID: name}, name, func(tx store.Tx) error {
			_, err := tx.Append("ada", name, events)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if got, err := Alone(st)(t.Context(), "acct", name, "ada"); err != nil || got != c.want {
			t.Errorf("%s: alone = %v, %v; want %v", name, got, err, c.want)
		}
	}
	if got, err := Alone(st)(t.Context(), "acct", "gone", "ada"); err != nil || got {
		t.Errorf("a conversation that is gone: alone = %v, %v; want false", got, err)
	}
	if got, err := Alone(st)(t.Context(), "acct_other", "alone", "ada"); err != nil || got {
		t.Errorf("a conversation of another account: alone = %v, %v; want false", got, err)
	}
}
