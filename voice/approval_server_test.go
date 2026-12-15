// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

// ADR 0038 M14 against the real in-process server: an approval question appended the way the goal agent's reporter appends it is
// spoken, and the person's yes, said right after it, goes out only after the question's marker, which carries spoke_before_end.
func TestTheServerJournalsTheApprovalMarkerBeforeTheYes(t *testing.T) {
	ms := memstore.New()
	env := protocoltest.Start(t, protocoltest.WithConfig(func(c *server.Config) { c.Store = ms }))
	late := &lateMarks{delay: 300 * time.Millisecond}
	t.Cleanup(late.wg.Wait)
	conv, err := dialAs(t, env, aliceCall, func(c transport.Conn) transport.Conn {
		late.Conn = c
		return late
	}).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	text, err := env.Connect(aliceCall).Open(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	stt := &scriptSTT{ch: make(chan Transcript)}
	call := &serverCall{done: make(chan struct{})}
	s := &Session{
		Conversation: conv, STT: stt, TTS: shortSpeech{call}, Transport: call, Quiet: 50 * time.Millisecond,
		Log: slog.New(slog.DiscardHandler),
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("the session ended with %v", err)
		}
	})

	// As the reporter posts it: a message of the agent's participant with asks_approval.
	const questionID = "evt_approval_question"
	if err := ms.Update(store.WithAccount(env.Context(), "acct_1"), conv.ID(), func(tx store.Tx) error {
		sender := ""
		for id, m := range tx.Members() {
			if m.Kind == "agent" && m.Membership == "join" {
				sender = id
			}
		}
		content, err := json.Marshal(protocol.MessageContent{
			Parts: []protocol.Part{protocol.TextPart(mayIBook)}, Agent: &protocol.AgentRef{AgentID: "mock"}, AsksApproval: true,
		})
		if err != nil {
			return fmt.Errorf("encode the question: %w", err)
		}
		_, err = tx.Append("", "", []protocol.Event{{
			EventID: questionID, ConversationID: conv.ID(), Type: protocol.TypeMessage, Sender: sender,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Content: content,
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	await(t, "the question spoken", func() bool { return slices.Contains(call.said(), mayIBook) })
	time.Sleep(1300 * time.Millisecond) // the 1.2 s of audio played out; the marker waits for the margin
	stt.ch <- Transcript{Text: "yes", Final: true}

	await(t, "the marker and the yes in the journal", func() bool {
		nctx, ncancel := context.WithTimeout(env.Context(), 50*time.Millisecond)
		defer ncancel()
		_, _ = text.Subscription().Next(nctx)
		var order []string
		for _, e := range text.Subscription().View().Timeline {
			switch {
			case e.Type == protocol.TypeHeard:
				order = append(order, "heard")
				var h protocol.HeardContent
				if err := json.Unmarshal(e.Content, &h); err != nil {
					t.Fatal(err)
				}
				if h.Interrupted || h.HeardText != mayIBook || e.Relations[0].EventID != questionID || h.SpokeBeforeEnd == "" {
					t.Fatalf("marker %+v of %+v, want the question heard in full with spoke_before_end", h, e.Relations)
				}
			case e.Type == protocol.TypeMessage && messageText(e) == "yes":
				order = append(order, "yes")
			}
		}
		if len(order) == 2 && !slices.Equal(order, []string{"heard", "yes"}) {
			t.Fatalf("journal order %q, want the marker before the yes", order)
		}
		return len(order) == 2
	})
}
