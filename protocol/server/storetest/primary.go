// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package storetest

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// primaries returns the store's store.Primaries, or skips the test of a store that keeps no personal conversations.
func primaries(t *testing.T, s store.Store) store.Primaries {
	t.Helper()
	p, ok := s.(store.Primaries)
	if !ok {
		t.Skip("the store keeps no conversations of personal agents")
	}
	return p
}

// createWith returns the function that writes a new conversation's first event.
func createWith(id string) func(store.Tx) error {
	return func(tx store.Tx) error {
		_, err := tx.Append("par_owner", "create-"+id, []protocol.Event{
			ev(id, protocol.TypeConversation, "par_owner", new(""), protocol.ConversationContent{Kind: "direct"}),
		})
		return err
	}
}

// Devices that create the conversation of one assistant at the same time get one conversation: one creates it, the others get its id.
func testPrimaryRace(t *testing.T, s store.Store) {
	t.Helper()
	p := primaries(t, s)
	inst := store.Instance{Environment: "env", AgentID: "agent", Principal: "par_owner"}
	const n = 30
	got := make([]string, n)
	var created atomic.Int32
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			id := fmt.Sprintf("conv_primary_%d", i)
			primary, isNew, err := p.CreatePrimary(ctx(t), inst, id, createWith(id))
			if err != nil {
				t.Errorf("create primary: %v", err)
				return
			}
			if isNew {
				created.Add(1)
				if primary != id {
					t.Errorf("a created primary is named %s, want %s", primary, id)
				}
			}
			got[i] = primary
		})
	}
	wg.Wait()
	if created.Load() != 1 {
		t.Fatalf("%d conversations were created, want 1", created.Load())
	}
	for _, id := range got {
		if id != got[0] {
			t.Fatalf("devices got different conversations: %v", got)
		}
	}
	if err := s.View(ctx(t), got[0], func(store.Reader) error { return nil }); err != nil {
		t.Fatalf("the primary conversation does not exist: %v", err)
	}
}

// Each part of the instance (account, environment, agent, principal) makes an assistant of its own (ADR 0063).
func testPrimaryPerInstance(t *testing.T, s store.Store) {
	t.Helper()
	p := primaries(t, s)
	base := store.Instance{Environment: "env", AgentID: "agent", Principal: "par_owner"}
	others := []store.Instance{
		{Environment: "staging", AgentID: "agent", Principal: "par_owner"},
		{Environment: "env", AgentID: "other", Principal: "par_owner"},
		{Environment: "env", AgentID: "agent", Principal: "par_other"},
	}
	first, _, err := p.CreatePrimary(ctx(t), base, "conv_inst_base", createWith("conv_inst_base"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{first: true}
	for i, inst := range others {
		id := fmt.Sprintf("conv_inst_%d", i)
		got, isNew, err := p.CreatePrimary(ctx(t), inst, id, createWith(id))
		if err != nil || !isNew || seen[got] {
			t.Fatalf("instance %+v got %s (new %v, %v); want a conversation of its own", inst, got, isNew, err)
		}
		seen[got] = true
	}
	got, isNew, err := p.CreatePrimary(otherCtx(t), base, "conv_inst_other_account", createWith("conv_inst_other_account"))
	if err != nil || !isNew || seen[got] {
		t.Fatalf("the same instance in another account got %s (new %v, %v); want a conversation of its own", got, isNew, err)
	}
	if again, isNew, err := p.CreatePrimary(ctx(t), base, "conv_inst_again", createWith("conv_inst_again")); err != nil || isNew || again != first {
		t.Fatalf("the first instance again got %s (new %v, %v); want %s", again, isNew, err, first)
	}
}

// A create that fails leaves no assistant behind: the next create makes the conversation.
func testPrimaryRollback(t *testing.T, s store.Store) {
	t.Helper()
	p := primaries(t, s)
	inst := store.Instance{Environment: "env", AgentID: "agent", Principal: "par_owner"}
	boom := errors.New("boom")
	if _, _, err := p.CreatePrimary(ctx(t), inst, "conv_failed", func(tx store.Tx) error {
		if err := createWith("conv_failed")(tx); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("a failing create returned %v, want %v", err, boom)
	}
	if err := s.View(ctx(t), "conv_failed", func(store.Reader) error { return nil }); err == nil {
		t.Fatal("the failed conversation exists")
	}
	got, isNew, err := p.CreatePrimary(ctx(t), inst, "conv_after", createWith("conv_after"))
	if err != nil || !isNew || got != "conv_after" {
		t.Fatalf("the create after a failure got %s (new %v, %v); want conv_after, new", got, isNew, err)
	}
}

// A stale primary is replaced once: the call that names it creates the new one, a call that names a primary that was already replaced
// gets the new one, and a call that names nothing keeps it.
func testPrimaryReplace(t *testing.T, s store.Store) {
	t.Helper()
	p := primaries(t, s)
	inst := store.Instance{Environment: "env", AgentID: "agent", Principal: "par_owner"}
	old, _, err := p.CreatePrimary(ctx(t), inst, "conv_old", createWith("conv_old"))
	if err != nil {
		t.Fatal(err)
	}
	got, isNew, err := p.ReplacePrimary(ctx(t), inst, old, "conv_new", createWith("conv_new"))
	if err != nil || !isNew || got != "conv_new" {
		t.Fatalf("replacing the stale primary got %s (new %v, %v); want conv_new", got, isNew, err)
	}
	if got, isNew, err := p.ReplacePrimary(ctx(t), inst, old, "conv_third", createWith("conv_third")); err != nil || isNew || got != "conv_new" {
		t.Fatalf("replacing it again got %s (new %v, %v); want conv_new, not new", got, isNew, err)
	}
	if got, isNew, err := p.CreatePrimary(ctx(t), inst, "conv_fourth", createWith("conv_fourth")); err != nil || isNew || got != "conv_new" {
		t.Fatalf("a later create got %s (new %v, %v); want conv_new", got, isNew, err)
	}
}
