// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// writingModel answers with text that asserts what the facts support; failing makes it unavailable.
type writingModel struct{ failing bool }

func (m writingModel) Generate(_ context.Context, req narrator.Request) (json.RawMessage, error) {
	if m.failing {
		return nil, errors.New("no model today")
	}
	var asserts []narrator.Assertion
	for _, f := range req.Facts {
		if f.Kind == narrator.KindApprovalRequested {
			asserts = append(asserts, narrator.Assertion{Kind: narrator.AssertAsksApproval, Fact: f.ID})
		}
		if f.Kind == narrator.KindWorkResumed {
			asserts = append(asserts, narrator.Assertion{Kind: narrator.AssertWorkResumed, Fact: f.ID})
		}
	}
	out, err := json.Marshal(map[string]any{"text": "A sentence from the model.", "asserts": asserts})
	if err != nil {
		return nil, fmt.Errorf("write the answer: %w", err)
	}
	return out, nil
}

// conversationWithAgent is a conversation of account acct_test in which the agent "a" has joined.
func conversationWithAgent(t *testing.T) *memstore.Store {
	t.Helper()
	st := memstore.New()
	created, _ := json.Marshal(protocol.ConversationContent{Kind: "direct", ConversationVersion: 1, HomeAccount: "acct_test"})
	joined, _ := json.Marshal(protocol.ParticipantContent{Kind: "agent", Role: "participant", Membership: "join", Agent: &protocol.AgentRef{AgentID: "a"}, Verification: "authenticated"})
	convKey, agentKey := "", "par_agent"
	if _, err := st.Create(store.WithAccount(context.Background(), "acct_test"), store.ReceiptKey{Sender: "s", CommandID: "c"}, "c", func(tx store.Tx) error {
		_, err := tx.Append("s", "c", []protocol.Event{
			{EventID: "c_c", ConversationID: "c", Type: protocol.TypeConversation, Sender: "s", CreatedAt: "2026-01-01T00:00:00Z", Content: created, StateKey: &convKey},
			{EventID: "c_p", ConversationID: "c", Type: protocol.TypeParticipant, Sender: "s", CreatedAt: "2026-01-01T00:00:00Z", Content: joined, StateKey: &agentKey},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

// The message that asks for an approval says so (ADR 0038 M14), whether the model wrote it or the fixed sentence stood in;
// no other report carries the flag.
func TestTheReportThatAsksForApprovalIsFlagged(t *testing.T) {
	approval := narrator.Fact{ID: "f1", Kind: narrator.KindApprovalRequested, Data: map[string]any{"what": "Cancels a table."}}
	resumed := narrator.Fact{ID: "f2", Kind: narrator.KindWorkResumed}
	cases := []struct {
		name    string
		failing bool
		fact    narrator.Fact
		want    bool
	}{
		{"approval written by the model", false, approval, true},
		{"approval by the fixed sentence", true, approval, true},
		{"another report by the model", false, resumed, false},
		{"another report by the fixed sentence", true, resumed, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := conversationWithAgent(t)
			r := Reporter{Conversations: st, Narrator: &narrator.Narrator{Model: writingModel{failing: c.failing}}}
			in, err := json.Marshal(postInput{ConversationID: "c", AgentID: "a", EventID: "e", Facts: []narrator.Fact{c.fact}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.Invoke(t.Context(), engine.Call{AccountID: "acct_test", Input: in}); err != nil {
				t.Fatalf("invoke: %v", err)
			}
			if err := st.View(store.WithAccount(t.Context(), "acct_test"), "c", func(rd store.Reader) error {
				ev, ok := rd.Event("e")
				if !ok {
					t.Fatal("nothing was posted")
				}
				var mc protocol.MessageContent
				if err := json.Unmarshal(ev.Event.Content, &mc); err != nil {
					t.Fatal(err)
				}
				if mc.AsksApproval != c.want || mc.Agent == nil {
					t.Errorf("posted %s, want asks_approval %v", ev.Event.Content, c.want)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
