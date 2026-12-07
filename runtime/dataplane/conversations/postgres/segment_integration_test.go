//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// The database clock decides when a segment has ended, and both Update and View
// report it.
func TestSegmentEndedFollowsTheDatabaseClock(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t)
	admin := openDB(t, sd.Admin, 2)

	ctx := store.WithAccount(context.Background(), "acct")
	key := store.ReceiptKey{Sender: "s", CommandID: "create"}
	if _, err := st.Create(ctx, key, "seg", func(tx store.Tx) error {
		if tx.SegmentEnded() {
			t.Error("a new conversation must not be ended")
		}
		_, err := tx.Append("s", "create", []protocol.Event{{EventID: "e1", Type: protocol.TypeMessage}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ended := func() (viewed, updated bool) {
		if err := st.View(ctx, "seg", func(r store.Reader) error { viewed = r.SegmentEnded(); return nil }); err != nil {
			t.Fatal(err)
		}
		if err := st.Update(ctx, "seg", func(tx store.Tx) error { updated = tx.SegmentEnded(); return nil }); err != nil {
			t.Fatal(err)
		}
		return
	}
	if v, u := ended(); v || u {
		t.Fatalf("before the end: view %v, update %v", v, u)
	}
	if _, err := admin.Exec(`UPDATE robotelos_conversations SET segment_ends_at = now() - interval '1 second' WHERE conversation_id = 'seg'`); err != nil {
		t.Fatal(err)
	}
	if v, u := ended(); !v || !u {
		t.Fatalf("after the end: view %v, update %v", v, u)
	}
}
