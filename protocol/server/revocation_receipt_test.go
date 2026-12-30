// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

type legacyReceiptView struct{ store.Reader }

type legacyReceiptStore struct {
	store.Store
	updates atomic.Int64
}

type cancelAwareReceiptStore struct {
	store.Store
	entered  chan struct{}
	canceled chan struct{}
	once     sync.Once
	block    atomic.Bool
}

type recordingConn struct{ sends atomic.Int64 }

func (c *recordingConn) Recv(context.Context) ([]byte, error) { return nil, io.EOF }
func (c *recordingConn) Send(context.Context, []byte) error   { c.sends.Add(1); return nil }
func (*recordingConn) Close() error                           { return nil }

type canceledReceiptStore struct{ store.Store }

func (s *canceledReceiptStore) Receipt(context.Context, store.ReceiptKey) (store.ReceiptRecord, bool, error) {
	return store.ReceiptRecord{}, false, context.Canceled
}

func (s *cancelAwareReceiptStore) Receipt(ctx context.Context, key store.ReceiptKey) (store.ReceiptRecord, bool, error) {
	if !s.block.Load() {
		return s.Store.Receipt(ctx, key)
	}
	s.once.Do(func() { close(s.entered) })
	<-ctx.Done()
	close(s.canceled)
	return store.ReceiptRecord{}, false, ctx.Err()
}

func (s *legacyReceiptStore) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	return s.Store.View(ctx, id, func(r store.Reader) error { return fn(legacyReceiptView{Reader: r}) })
}

func (s *legacyReceiptStore) Update(ctx context.Context, id string, fn func(store.Tx) error) error {
	s.updates.Add(1)
	return s.Store.Update(ctx, id, fn)
}

func TestRemovedMemberCannotRecoverOrReplayReceipt(t *testing.T) {
	r := newFeedRig(t, nil)
	ctx := context.Background()
	owner := r.dial(Principal{ID: "par_owner", Account: "acct", Via: ViaDirect})
	bobID := "par_bob"
	bob := r.dial(Principal{ID: bobID, Account: "acct", Via: ViaDirect})
	created, err := owner.CreateGroup(ctx, "create", "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	conv := created.ConversationID
	if _, err := owner.UpdateParticipant(ctx, conv, "invite", bobID, protocol.UpdateParticipantContent{Membership: "invite"}); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.UpdateParticipant(ctx, conv, "join", "", protocol.UpdateParticipantContent{Membership: "join"}); err != nil {
		t.Fatal(err)
	}

	cmdID := "bob-message"
	content, err := json.Marshal(protocol.SubmitMessageContent{Parts: []protocol.Part{protocol.TextPart("private after removal")}})
	if err != nil {
		t.Fatal(err)
	}
	cmd := protocol.Command{CommandID: cmdID, Type: protocol.CmdSubmitMessage, ConversationID: conv, Content: content}
	original, err := bob.Command(ctx, cmd)
	if err != nil || original.Disposition != protocol.Accepted {
		t.Fatalf("initial command receipt = %+v, %v", original, err)
	}
	if _, err := owner.UpdateParticipant(ctx, conv, "remove", bobID, protocol.UpdateParticipantContent{Membership: "leave"}); err != nil {
		t.Fatal(err)
	}

	// A removed member must not use either idempotent command replay or the
	// explicit receipt recovery operation to regain access to conversation state.
	replayed, err := bob.Command(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Disposition != protocol.Rejected || replayed.Error == nil || replayed.Error.Code != protocol.CodeUnknownConversation {
		t.Errorf("removed member replayed receipt %+v; want unknown conversation", replayed)
	}

	_, err = bob.GetReceipt(ctx, cmd)
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeUnknownConversation {
		t.Errorf("removed member recovered receipt with err %v; want unknown conversation", err)
	}
}

func TestSelfLeaveReceiptRemainsRecoverable(t *testing.T) {
	r := newFeedRig(t, nil)
	ctx := context.Background()
	owner := r.dial(Principal{ID: "par_owner", Account: "acct", Via: ViaDirect})
	bobID := "par_bob"
	bob := r.dial(Principal{ID: bobID, Account: "acct", Via: ViaDirect})
	created, err := owner.CreateGroup(ctx, "create", "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	conv := created.ConversationID
	if _, err := owner.UpdateParticipant(ctx, conv, "invite", bobID, protocol.UpdateParticipantContent{Membership: "invite"}); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.UpdateParticipant(ctx, conv, "join", "", protocol.UpdateParticipantContent{Membership: "join"}); err != nil {
		t.Fatal(err)
	}

	const commandID = "self-leave"
	change := protocol.UpdateParticipantContent{Membership: "leave"}
	original, err := bob.UpdateParticipant(ctx, conv, commandID, "", change)
	if err != nil || original.Disposition != protocol.Accepted {
		t.Fatalf("initial leave receipt = %+v, %v", original, err)
	}
	content, err := json.Marshal(change)
	if err != nil {
		t.Fatal(err)
	}
	cmd := protocol.Command{CommandID: commandID, Type: protocol.CmdUpdateParticipant, ConversationID: conv, Content: content}

	recovered, err := bob.GetReceipt(ctx, cmd)
	if err != nil || recovered.ReceiptID != original.ReceiptID {
		t.Fatalf("self-leave receipt recovery = %+v, %v; want original receipt %q", recovered, err, original.ReceiptID)
	}
	replayed, err := bob.Command(ctx, cmd)
	if err != nil || replayed.ReceiptID != original.ReceiptID {
		t.Fatalf("self-leave command retry = %+v, %v; want original receipt %q", replayed, err, original.ReceiptID)
	}
	if _, err := owner.UpdateParticipant(ctx, conv, "reinvite", bobID, protocol.UpdateParticipantContent{Membership: "invite"}); err != nil {
		t.Fatal(err)
	}
	_, err = bob.GetReceipt(ctx, cmd)
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeUnknownConversation {
		t.Errorf("re-invited member recovered a stale self-leave receipt with err %v; want unknown conversation", err)
	}
	replayed, err = bob.Command(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Disposition != protocol.Rejected || replayed.Error == nil || replayed.Error.Code != protocol.CodeUnknownConversation {
		t.Errorf("re-invited member replayed a stale self-leave receipt %+v; want unknown conversation", replayed)
	}
}

func TestInvitedMemberCanDeclineAndRecoverThatReceipt(t *testing.T) {
	r := newFeedRig(t, nil)
	ctx := context.Background()
	owner := r.dial(Principal{ID: "par_owner", Account: "acct", Via: ViaDirect})
	bobID := "par_bob"
	bob := r.dial(Principal{ID: bobID, Account: "acct", Via: ViaDirect})
	created, err := owner.CreateGroup(ctx, "create", "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	conv := created.ConversationID
	if _, err := owner.UpdateParticipant(ctx, conv, "invite", bobID, protocol.UpdateParticipantContent{Membership: "invite"}); err != nil {
		t.Fatal(err)
	}

	const commandID = "decline-invite"
	change := protocol.UpdateParticipantContent{Membership: "leave"}
	original, err := bob.UpdateParticipant(ctx, conv, commandID, "", change)
	if err != nil || original.Disposition != protocol.Accepted {
		t.Fatalf("invitation decline = %+v, %v; want accepted receipt", original, err)
	}
	content, err := json.Marshal(change)
	if err != nil {
		t.Fatal(err)
	}
	cmd := protocol.Command{CommandID: commandID, Type: protocol.CmdUpdateParticipant, ConversationID: conv, Content: content}
	recovered, err := bob.GetReceipt(ctx, cmd)
	if err != nil || recovered.ReceiptID != original.ReceiptID {
		t.Fatalf("invitation decline receipt recovery = %+v, %v; want %q", recovered, err, original.ReceiptID)
	}
}

func TestGetReceiptFallsBackForLegacyStoreReader(t *testing.T) {
	backing := memstore.New()
	legacy := &legacyReceiptStore{Store: backing}
	srv, err := New(limitCfg(func(c *Config) {
		c.Store = legacy
		c.MaxConnectionsPerPrincipal, c.MaxSubscriptionsPerConnection, c.CommandRate = -1, -1, -1
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ctx := context.Background()
	owner, err := dial(t, srv, Principal{ID: "par_owner", Account: "acct", Via: ViaDirect})
	if err != nil {
		t.Fatal(err)
	}
	created, err := owner.CreateGroup(ctx, "create", "group", "mock")
	if err != nil {
		t.Fatal(err)
	}
	conv := created.ConversationID
	content, err := json.Marshal(protocol.SubmitMessageContent{Parts: []protocol.Part{protocol.TextPart("recover")}})
	if err != nil {
		t.Fatal(err)
	}
	cmd := protocol.Command{CommandID: "legacy-receipt", Type: protocol.CmdSubmitMessage, ConversationID: conv, Content: content}
	original, err := owner.Command(ctx, cmd)
	if err != nil || original.Disposition != protocol.Accepted {
		t.Fatalf("initial command receipt = %+v, %v", original, err)
	}
	legacy.updates.Store(0)
	recovered, err := owner.GetReceipt(ctx, cmd)
	if err != nil || recovered.ReceiptID != original.ReceiptID {
		t.Fatalf("legacy store receipt recovery = %+v, %v; want %q", recovered, err, original.ReceiptID)
	}
	if got := legacy.updates.Load(); got != 1 {
		t.Fatalf("legacy receipt recovery used %d updates, want one atomic compatibility read", got)
	}
}

func TestCreateReceiptReadUsesSessionContext(t *testing.T) {
	blocking := &cancelAwareReceiptStore{
		Store: memstore.New(), entered: make(chan struct{}), canceled: make(chan struct{}),
	}
	srv, err := New(limitCfg(func(c *Config) {
		c.Store = blocking
		c.MaxConnectionsPerPrincipal, c.MaxSubscriptionsPerConnection, c.CommandRate = -1, -1, -1
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	owner, err := dial(t, srv, Principal{ID: "par_owner", Account: "acct", Via: ViaDirect})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const commandID = "create-for-context"
	created, err := owner.CreateGroup(ctx, commandID, "context", "mock")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create group: %+v, %v", created, err)
	}
	blocking.block.Store(true)
	content, err := json.Marshal(protocol.CreateConversationContent{Kind: "group", Title: "context", Participants: []protocol.ParticipantRef{{AgentID: "mock"}}})
	if err != nil {
		t.Fatal(err)
	}
	cmd := protocol.Command{CommandID: commandID, Type: protocol.CmdCreateConversation, Content: content}
	got := make(chan struct{})
	go func() {
		defer close(got)
		_, _ = owner.GetReceipt(ctx, cmd)
	}()
	select {
	case <-blocking.entered:
	case <-time.After(time.Second):
		t.Fatal("create receipt lookup did not start")
	}
	srv.Drain()
	select {
	case <-blocking.canceled:
	case <-time.After(time.Second):
		t.Fatal("draining the session did not cancel its create receipt lookup")
	}
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("receipt request did not end after its session was drained")
	}
}

func TestCanceledCreateReceiptReadDoesNotReply(t *testing.T) {
	srv, err := New(limitCfg(func(c *Config) { c.Store = &canceledReceiptStore{Store: memstore.New()} }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	conn := &recordingConn{}
	se := &session{s: srv, conn: conn, p: Principal{ID: "par_owner", Account: "acct", Via: ViaDirect}, ctx: ctx}
	body, err := json.Marshal(protocol.GetReceiptRequest{Command: protocol.Command{CommandID: "create-canceled"}})
	if err != nil {
		t.Fatal(err)
	}
	err = se.getReceipt(protocol.Envelope{ID: "get-receipt", Body: body})
	if got := conn.sends.Load(); got != 0 {
		t.Fatalf("canceled receipt lookup attempted %d reply sends, want 0", got)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("getReceipt() error = %v, want context.Canceled", err)
	}
}
