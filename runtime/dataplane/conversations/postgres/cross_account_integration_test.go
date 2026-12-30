//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

// A participant ID is not unique across accounts: the same ID in another
// account must not reach a conversation of the first account. Every read and
// write path answers unknown_conversation (ADR 0023 decision 4), returns no
// data, and leaves the conversation unchanged.
func TestSameParticipantIDInAnotherAccountIsRefused(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t)
	srv := newServer(t, st)
	t.Cleanup(srv.Close)
	principalA := server.Principal{ID: "par_shared", Account: "acct_a", Display: "Shared", Via: server.ViaDirect}
	principalB := server.Principal{ID: "par_shared", Account: "acct_b", Display: "Shared", Via: server.ViaDirect}
	a := connectAs(t, srv, principalA)
	b := connectAs(t, srv, principalB)

	// Control: account A creates, posts and reads its own conversation. Its
	// subscribe warms the shared snapshot cache of the server.
	created, err := a.CreateConversation(tctx(t), "cross-account-create", "mock", "account A only")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("account A create: %+v, %v", created, err)
	}
	conv := created.ConversationID
	subA, err := a.Subscribe(tctx(t), conv, nil)
	if err != nil {
		t.Fatalf("account A subscribe: %v", err)
	}
	sent, err := a.SendText(tctx(t), conv, "cross-account-msg", "secret of account A")
	if err != nil || sent.Disposition != protocol.Accepted {
		t.Fatalf("account A send: %+v, %v", sent, err)
	}
	reply := next(t, subA, func(e protocol.Event) bool { return e.Type == protocol.TypeMessage && e.Sender != principalA.ID })
	if err := subA.WaitUpToDate(tctx(t)); err != nil {
		t.Fatalf("account A wait up to date: %v", err)
	}
	viewA := subA.View()
	if !viewA.Loaded() {
		t.Fatal("account A view is not loaded")
	}
	zero := protocol.Cursor{ProjectionID: viewA.Cursor.ProjectionID, Epoch: viewA.Cursor.Epoch}
	own, err := a.ReadAfter(tctx(t), conv, zero, 200)
	if err != nil || len(own.Frames) == 0 || !own.UpToDate {
		t.Fatalf("account A read_after (control): %+v, %v", own, err)
	}
	headA := own.Cursor

	t.Run("subscribe after the snapshot is warm", func(t *testing.T) {
		sub, err := b.Subscribe(tctx(t), conv, nil)
		if !isUnknownConversation(err) {
			var got any
			if sub != nil {
				got = sub.View()
			}
			t.Fatalf("account B subscribe error = %v, view = %+v; want unknown_conversation and no data", err, got)
		}
	})

	t.Run("subscribe with a cursor (replay)", func(t *testing.T) {
		prior := viewA
		prior.Cursor = zero
		sub, err := b.Subscribe(tctx(t), conv, &prior)
		if !isUnknownConversation(err) {
			var frames []protocol.Frame
			if sub != nil {
				frames, _ = sub.NextBatch(tctx(t), 200)
			}
			t.Fatalf("account B resume error = %v, replayed frames = %+v; want unknown_conversation and no data", err, frames)
		}
	})

	t.Run("read_after", func(t *testing.T) {
		got, err := b.ReadAfter(tctx(t), conv, zero, 200)
		if !isUnknownConversation(err) || len(got.Frames) != 0 {
			t.Fatalf("account B read_after = %d frames %+v, %v; want unknown_conversation and no data", len(got.Frames), got.Frames, err)
		}
	})

	t.Run("submit a message", func(t *testing.T) {
		got, err := b.SendText(tctx(t), conv, "cross-account-intrude", "written from account B")
		if err != nil || got.Disposition != protocol.Rejected || got.Error == nil || got.Error.Code != protocol.CodeUnknownConversation {
			t.Fatalf("account B submit = %+v, %v; want rejected with unknown_conversation", got, err)
		}
		after, err := a.ReadAfter(tctx(t), conv, headA, 200)
		if err != nil || len(after.Frames) != 0 || after.Cursor.Sequence != headA.Sequence {
			t.Fatalf("conversation head moved after account B submit: from %d to %d, frames %+v, %v", headA.Sequence, after.Cursor.Sequence, after.Frames, err)
		}
	})

	t.Run("get_receipt of a command in the conversation", func(t *testing.T) {
		// The command A sent: the same sender ID, command ID and payload.
		content, err := json.Marshal(protocol.SubmitMessageContent{Parts: []protocol.Part{protocol.TextPart("secret of account A")}})
		if err != nil {
			t.Fatal(err)
		}
		cmd := protocol.Command{CommandID: "cross-account-msg", Type: protocol.CmdSubmitMessage, ConversationID: conv, Content: content}
		if own, err := a.GetReceipt(tctx(t), cmd); err != nil || own.Disposition != protocol.Accepted {
			t.Fatalf("account A get_receipt (control): %+v, %v", own, err)
		}
		got, err := b.GetReceipt(tctx(t), cmd)
		if !isUnknownConversation(err) {
			t.Fatalf("account B get_receipt = %+v, %v; want unknown_conversation and no receipt", got, err)
		}
	})

	t.Run("get_receipt of the create command", func(t *testing.T) {
		content, err := json.Marshal(protocol.CreateConversationContent{
			Kind: "direct", Title: "account A only", Participants: []protocol.ParticipantRef{{AgentID: "mock"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		cmd := protocol.Command{CommandID: "cross-account-create", Type: protocol.CmdCreateConversation, Content: content}
		if own, err := a.GetReceipt(tctx(t), cmd); err != nil || own.ConversationID != conv {
			t.Fatalf("account A get_receipt of its create (control): %+v, %v", own, err)
		}
		got, err := b.GetReceipt(tctx(t), cmd)
		var pe *protocol.Error
		if !errors.As(err, &pe) || pe.Code != protocol.CodeUnknownTarget || got.ConversationID != "" {
			t.Fatalf("account B get_receipt of A's create = %+v, %v; want unknown_target and no receipt", got, err)
		}
	})

	writes := map[string]func() (protocol.Receipt, error){
		"update_participant": func() (protocol.Receipt, error) {
			return b.UpdateParticipant(tctx(t), conv, "cross-account-leave", "", protocol.UpdateParticipantContent{Membership: "leave"})
		},
		"answer_obligation": func() (protocol.Receipt, error) {
			target, _ := json.Marshal(protocol.AnswerObligationTarget{ObligationID: "obl_none", ExpectedVersion: 1})
			content, _ := json.Marshal(protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: protocol.AnswerApprove}})
			return b.Command(tctx(t), protocol.Command{CommandID: "cross-account-answer", Type: protocol.CmdAnswerObligation, ConversationID: conv, Target: target, Content: content})
		},
		"mark_heard": func() (protocol.Receipt, error) {
			return b.MarkHeard(tctx(t), conv, "cross-account-heard", reply.EventID, protocol.HeardContent{PlayedMs: 10, TotalMs: 10})
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			got, err := write()
			if err != nil || got.Disposition != protocol.Rejected || got.Error == nil || got.Error.Code != protocol.CodeUnknownConversation {
				t.Fatalf("account B %s = %+v, %v; want rejected with unknown_conversation", name, got, err)
			}
			after, err := a.ReadAfter(tctx(t), conv, headA, 200)
			if err != nil || len(after.Frames) != 0 || after.Cursor.Sequence != headA.Sequence {
				t.Fatalf("conversation head moved after account B %s: from %d to %d, frames %+v, %v", name, headA.Sequence, after.Cursor.Sequence, after.Frames, err)
			}
		})
	}
}

// The same participant ID in another account gets no ephemeral frame of the conversation and
// leaves no presence row: it cannot subscribe, so it is never a listener.
func TestSameParticipantIDInAnotherAccountGetsNoEphemeralFrameAndNoPresence(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	presence := NewPresence(openDB(t, sd.App, 4))
	srv, err := server.New(server.Config{
		Store:         sd.newStore(t),
		Presence:      presence,
		PresenceLease: 4 * time.Second,
		Agents:        []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	principalA := server.Principal{ID: "par_shared", Account: "acct_a", Display: "Shared", Via: server.ViaDirect}
	principalB := server.Principal{ID: "par_shared", Account: "acct_b", Display: "Shared", Via: server.ViaDirect}
	connectE := func(p server.Principal) *client.Client {
		x, y := transport.Pipe()
		go func() { _ = srv.Serve(context.Background(), y, p) }()
		c := client.New(x)
		t.Cleanup(func() { _ = c.Close() })
		if _, err := c.Initialize(tctx(t), protocol.InitializeRequest{
			Client: protocol.ClientInfo{Name: "it", Kind: "voice"}, Capabilities: protocol.EphemeralCapabilities(),
		}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, b := connectE(principalA), connectE(principalB)
	created, err := a.CreateConversation(tctx(t), "cross-account-ephemeral", "mock", "account A only")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("account A create: %+v, %v", created, err)
	}
	conv := created.ConversationID
	subA, err := a.Subscribe(tctx(t), conv, nil)
	if err != nil {
		t.Fatalf("account A subscribe: %v", err)
	}
	subB, errB := b.Subscribe(tctx(t), conv, nil)

	// Wait until A's listener is recorded, then give a listener of B the same time.
	deadline := time.Now().Add(10 * time.Second)
	for {
		ls, err := presence.Listeners(tctx(t), principalA.Account, conv)
		if err != nil {
			t.Fatal(err)
		}
		if len(ls) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("account A's listener was never recorded")
		}
		time.Sleep(25 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)

	data, err := json.Marshal(protocol.ProgressData{Text: "progress of account A"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.PublishEphemeral(tctx(t), protocol.EphemeralFrame{ConversationID: conv, Kind: protocol.EphemeralProgress, Key: "run-1/plan", Data: data}); err != nil {
		t.Fatal(err)
	}
	select {
	case f := <-subA.Ephemeral():
		if f.Key != "run-1/plan" {
			t.Fatalf("account A got %+v", f)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("account A got no ephemeral frame (control)")
	}
	if !isUnknownConversation(errB) {
		t.Errorf("account B subscribe error = %v; want unknown_conversation", errB)
	}
	if subB != nil {
		select {
		case f := <-subB.Ephemeral():
			t.Errorf("account B got an ephemeral frame: %+v", f)
		case <-time.After(300 * time.Millisecond):
		}
	}
	for _, account := range []string{principalA.Account, principalB.Account} {
		ls, err := presence.Listeners(tctx(t), account, conv)
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if account == principalA.Account {
			want = 1
		}
		if len(ls) != want {
			t.Errorf("presence rows of %s for %s = %+v; want %d (account A's connection only)", account, conv, ls, want)
		}
	}
}
