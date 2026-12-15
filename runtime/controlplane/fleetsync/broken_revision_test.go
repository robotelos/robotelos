//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

// emptyDigest empties the digest of an agent's releases, which no statement of the control plane can do: the
// constraint and the guard trigger are lifted in one transaction, in this test's private schema.
func emptyDigest(t *testing.T, r *revocationRig, agentID string) {
	t.Helper()
	ctx := r.s.Env.Ctx()
	tx, err := r.s.Env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, sql := range []string{
		`SET LOCAL session_replication_role = replica`,
		`ALTER TABLE agent_releases DROP CONSTRAINT agent_releases_digest_format`,
	} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE agent_releases SET digest = '' WHERE agent_id = $1`, agentID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("empty the digest: %d rows, %v", tag.RowsAffected(), err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// An item whose revision cannot be computed is sent without one and logged; it never fails the snapshot, and the
// sound item beside it keeps its revision (ADR 0049).
func TestAnItemWithoutAComputableRevisionDoesNotFailTheSnapshot(t *testing.T) {
	r := newRevocationRig(t)
	broken, _ := r.s.Publish(t, r.tn, "billing")
	deployDev(t, r.s, r.tn, broken.ID, 1, 0)
	emptyDigest(t, r, broken.ID)

	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	snap, err := r.s.Coordinator.Snapshot(r.s.Env.Ctx(), r.fleet.ID)
	slog.SetDefault(previous)
	if err != nil {
		t.Fatalf("one broken item failed the whole snapshot: %v", err)
	}
	if len(snap.Items) != 2 {
		t.Fatalf("items = %d, want the broken and the sound one", len(snap.Items))
	}
	var sound fleet.Item
	for _, it := range snap.Items {
		if it.AgentID != broken.ID {
			sound = it
			continue
		}
		if it.Digest != "" || it.EffectiveRevision != "" {
			t.Fatalf("broken item: digest %q, revision %q; want both empty", it.Digest, it.EffectiveRevision)
		}
		if !strings.Contains(logged.String(), "without an effective revision") || !strings.Contains(logged.String(), it.Key()) {
			t.Fatalf("log = %q, want the item named", logged.String())
		}
	}
	want, err := sound.StableRevision()
	if err != nil || sound.EffectiveRevision != want {
		t.Fatalf("sound item: revision %q, want %q (%v)", sound.EffectiveRevision, want, err)
	}
}
