// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// A report whose model hangs is ended by the reporter's own limit, over all of Compose's attempts,
// and the failure path of Compose still runs with the caller's context alive.
func TestAReportOfAHangingModelEndsAtItsLimit(t *testing.T) {
	st := memstore.New()
	created, err := json.Marshal(protocol.ConversationContent{Kind: "direct", ConversationVersion: 1, HomeAccount: "acct"})
	if err != nil {
		t.Fatal(err)
	}
	stateKey := ""
	if _, err := st.Create(store.WithAccount(context.Background(), "acct_test"), store.ReceiptKey{Sender: "s", CommandID: "c"}, "c", func(tx store.Tx) error {
		_, err := tx.Append("s", "c", []protocol.Event{{
			EventID: "c_c", ConversationID: "c", Type: protocol.TypeConversation, Sender: "s",
			CreatedAt: "2026-01-01T00:00:00Z", Content: created, StateKey: &stateKey,
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r := Reporter{
		Conversations:  st,
		Narrator:       &narrator.Narrator{Model: gate{release: make(chan struct{})}},
		ComposeTimeout: 100 * time.Millisecond,
	}
	call := func(kind string) engine.Call {
		in, err := json.Marshal(postInput{
			ConversationID: "c", AgentID: "a", EventID: "e",
			Facts: []narrator.Fact{{ID: "p1", Kind: kind, Data: map[string]any{"step": "reserve"}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return engine.Call{AccountID: "acct_test", Input: in}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second) // bounds a failing test
	defer cancel()
	_, err = r.Invoke(ctx, call(narrator.KindProgressStep))
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Errorf("invoke returned %v with the caller's context %v, want the report's own limit", err, ctx.Err())
	}

	// A report that has a fixed sentence reaches the posting with a live context: here it fails there
	// only because the agent is not a member.
	_, err = r.Invoke(ctx, call(narrator.KindWorkResumed))
	if err == nil || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Errorf("invoke returned %v, want the posting to have been tried", err)
	}
}

// When no model writes the question for a step about a booking, the fixed sentence states the booking's facts; without them nothing is asked.
func TestTheFixedQuestionForABookingStatesItsFacts(t *testing.T) {
	booking := narrator.Fact{ID: "f2", Kind: narrator.KindApprovalRequested, Data: map[string]any{
		"what": "Cancels a table.", "booking": true,
		"details": map[string]any{"type": "reservation", "starts": "2030-06-15T19:00", "values": map[string]any{"party_size": float64(2), "restaurant_name": "Lindenhof"}},
	}}
	text, ok := fixedSentence([]narrator.Fact{{ID: "f1", Kind: narrator.KindUserMessage}, booking})
	if !ok || !strings.Contains(text, "2030-06-15T19:00, reservation, 2, Lindenhof") {
		t.Errorf("the fixed question is %q, %v; want the booking's facts", text, ok)
	}
	booking.Data["details"] = map[string]any{}
	if text, ok := fixedSentence([]narrator.Fact{booking}); ok {
		t.Errorf("a booking without facts is asked about: %q", text)
	}
}

// A report reaches the conversation only in the run's account: a call of another account finds
// no conversation and a call without an account is refused, and neither posts anything.
func TestAReportOfAnotherAccountOrNoAccountPostsNothing(t *testing.T) {
	st := memstore.New()
	stateKey := ""
	if _, err := st.Create(store.WithAccount(context.Background(), "acct_home"), store.ReceiptKey{Sender: "s", CommandID: "c"}, "c", func(tx store.Tx) error {
		_, err := tx.Append("s", "c", []protocol.Event{{
			EventID: "c_c", ConversationID: "c", Type: protocol.TypeConversation, Sender: "s",
			CreatedAt: "2026-01-01T00:00:00Z", Content: json.RawMessage(`{"kind":"direct","conversation_version":1}`), StateKey: &stateKey,
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	r := Reporter{Conversations: st, Narrator: &narrator.Narrator{Model: gate{release: make(chan struct{})}}, ComposeTimeout: 50 * time.Millisecond}
	in, err := json.Marshal(postInput{
		ConversationID: "c", AgentID: "a", EventID: "e",
		Facts: []narrator.Fact{{ID: "p1", Kind: narrator.KindWorkResumed}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for account, want := range map[string]error{"acct_other": store.ErrNotFound, "": store.ErrNoAccount} {
		if _, err := r.Invoke(t.Context(), engine.Call{AccountID: account, Input: in}); !errors.Is(err, want) {
			t.Errorf("invoke for account %q = %v, want %v", account, err, want)
		}
		if _, found, err := r.Lookup(t.Context(), engine.Call{AccountID: account, Input: in}); found || !errors.Is(err, want) {
			t.Errorf("lookup for account %q = %v, %v; want %v", account, found, err, want)
		}
	}
	if err := st.View(store.WithAccount(t.Context(), "acct_home"), "c", func(r store.Reader) error {
		if r.Head() != 1 {
			t.Errorf("the conversation has %d events, want 1: nothing posted", r.Head())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
