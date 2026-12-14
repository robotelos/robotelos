// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// OtherAccount is an account the suite never creates its conversations under.
const OtherAccount = "acct_other"

func otherCtx(t *testing.T) context.Context {
	t.Helper()
	return store.WithAccount(ctx(t), OtherAccount)
}

func systemCtx(t *testing.T) context.Context {
	t.Helper()
	return store.AsSystem(ctx(t))
}

func unscopedCtx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	return c
}

// testAccountScope: a conversation is reached only from its home account or from the
// system scope. Another account gets exactly the answer of a missing conversation, and a
// caller without a scope is refused before any lookup.
func testAccountScope(t *testing.T, s store.Store) {
	t.Helper()
	const id = "conv_home"
	Seed(t, s, id)
	key := store.ReceiptKey{Sender: "par_owner", ConversationID: id, CommandID: "c1"}
	if err := s.Update(ctx(t), id, func(tx store.Tx) error {
		if _, err := tx.Append("par_owner", "c1", []protocol.Event{message(id, "par_owner", "secret")}); err != nil {
			return err
		}
		tx.PutReceipt(key, store.ReceiptRecord{Digest: "d", Receipt: protocol.Receipt{ConversationID: id, ReceiptID: "rcp_1"}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A create receipt of the home account, for a second conversation.
	createKey := store.ReceiptKey{Sender: "par_owner", CommandID: "create-with-receipt"}
	if ex, err := s.Create(ctx(t), createKey, "conv_home_2", func(tx store.Tx) error {
		if _, err := tx.Append("par_owner", createKey.CommandID, []protocol.Event{message("conv_home_2", "par_owner", "first")}); err != nil {
			return err
		}
		tx.PutReceipt(createKey, store.ReceiptRecord{Digest: "d", Receipt: protocol.Receipt{ConversationID: "conv_home_2", ReceiptID: "rcp_create"}})
		return nil
	}); err != nil || ex != nil {
		t.Fatalf("create with a receipt: %+v, %v", ex, err)
	}
	if _, ok, err := s.Receipt(ctx(t), createKey); err != nil || !ok {
		t.Fatalf("the home account does not find its create receipt: %v, %v", ok, err)
	}
	head := headOf(ctx(t), t, s)

	refused := map[string]struct {
		ctx  func(*testing.T) context.Context
		want error
	}{
		"another account":  {otherCtx, store.ErrNotFound},
		"an empty account": {emptyAccountCtx, store.ErrNoAccount},
		"no scope":         {unscopedCtx, store.ErrNoAccount},
	}
	for name, c := range refused {
		t.Run(name, func(t *testing.T) {
			ran := false
			if err := s.View(c.ctx(t), id, func(store.Reader) error { ran = true; return nil }); !errors.Is(err, c.want) || ran {
				t.Errorf("view = %v, ran %v; want %v without running", err, ran, c.want)
			}
			if err := s.Update(c.ctx(t), id, func(tx store.Tx) error {
				ran = true
				_, err := tx.Append("par_owner", "intrude", []protocol.Event{message(id, "par_owner", "intrude")})
				return err
			}); !errors.Is(err, c.want) || ran {
				t.Errorf("update = %v, ran %v; want %v without running", err, ran, c.want)
			}
			if err := s.Wait(c.ctx(t), id, 0); !errors.Is(err, c.want) {
				t.Errorf("wait = %v; want %v", err, c.want)
			}
			rec, ok, err := s.Receipt(c.ctx(t), key)
			switch {
			case errors.Is(c.want, store.ErrNotFound) && (err != nil || ok):
				t.Errorf("receipt = %+v, %v, %v; want none, as for a missing conversation", rec, ok, err)
			case errors.Is(c.want, store.ErrNoAccount) && !errors.Is(err, store.ErrNoAccount):
				t.Errorf("receipt = %+v, %v, %v; want %v", rec, ok, err, store.ErrNoAccount)
			}
			if rec, ok, _ := s.Receipt(c.ctx(t), createKey); ok {
				t.Errorf("the create receipt of another account is visible: %+v", rec)
			}
			// The same answer as for a conversation that does not exist.
			if err := s.View(c.ctx(t), "conv_missing", func(store.Reader) error { return nil }); !errors.Is(err, c.want) {
				t.Errorf("view of a missing conversation = %v; want %v", err, c.want)
			}
		})
	}

	t.Run("system scope", func(t *testing.T) {
		if got := headOf(systemCtx(t), t, s); got != head {
			t.Errorf("system view head = %d, want %d", got, head)
		}
		if err := s.Wait(systemCtx(t), id, 0); err != nil {
			t.Errorf("system wait: %v", err)
		}
		if _, ok, err := s.Receipt(systemCtx(t), key); err != nil || !ok {
			t.Errorf("system receipt: %v, %v", ok, err)
		}
		if err := s.Update(systemCtx(t), id, func(store.Tx) error { return nil }); err != nil {
			t.Errorf("system update: %v", err)
		}
		if err := s.View(systemCtx(t), "conv_missing", func(store.Reader) error { return nil }); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("system view of a missing conversation = %v; want %v", err, store.ErrNotFound)
		}
	})

	t.Run("the last scope wins", func(t *testing.T) {
		if err := s.View(store.WithAccount(systemCtx(t), OtherAccount), id, func(store.Reader) error { return nil }); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("account after system = %v; want %v", err, store.ErrNotFound)
		}
		if err := s.View(store.AsSystem(otherCtx(t)), id, func(store.Reader) error { return nil }); err != nil {
			t.Errorf("system after account = %v", err)
		}
	})

	t.Run("creating an existing id from another account fails", func(t *testing.T) {
		k := store.ReceiptKey{Sender: "par_x", CommandID: "collide"}
		ex, err := s.Create(otherCtx(t), k, id, func(tx store.Tx) error {
			_, err := tx.Append("par_x", "collide", []protocol.Event{message(id, "par_x", "taken over")})
			return err
		})
		if err == nil || ex != nil {
			t.Fatalf("create of an existing id from another account = %+v, %v; want an error", ex, err)
		}
		if got := headOf(ctx(t), t, s); got != head {
			t.Errorf("head after the collision = %d, want %d", got, head)
		}
		if err := s.View(otherCtx(t), id, func(store.Reader) error { return nil }); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("the other account reaches the conversation after the collision: %v", err)
		}
	})

	if got := headOf(ctx(t), t, s); got != head {
		t.Errorf("head after the refused calls = %d, want %d", got, head)
	}
}

// headOf is the head of the conversation testAccountScope works on.
func headOf(c context.Context, t *testing.T, s store.Store) uint64 {
	t.Helper()
	const id = "conv_home"
	var head uint64
	if err := s.View(c, id, func(r store.Reader) error { head = r.Head(); return nil }); err != nil {
		t.Fatalf("view %s: %v", id, err)
	}
	return head
}

func emptyAccountCtx(t *testing.T) context.Context {
	t.Helper()
	return store.WithAccount(ctx(t), "")
}
