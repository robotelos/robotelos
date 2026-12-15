//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

// revItem is an item of one control plane epoch whose stable slot carries the revision of one connection to url.
func (r rig) revItem(t *testing.T, epoch string, gen int64, artifact, url string) fleet.Item {
	t.Helper()
	it := r.item("dev", gen, artifact)
	it.ControlEpoch = epoch
	it.Connections = []fleet.Connection{{
		ServerID: "srv-1", ServerName: "srv-1", ServerVersionID: "sv-1", BindingVersionID: "bv-1",
		TransportType: "streamable_http", AuthType: "none", URL: url, Slot: "stable",
	}}
	if err := it.SetEffectiveRevisions(); err != nil {
		t.Fatal(err)
	}
	if it.EffectiveRevision == "" {
		t.Fatal("the item has no revision")
	}
	return it
}

// storedRevision is the revision column of the pin of conv-a as the superuser sees it; "NULL" when it is null.
func (r rig) storedRevision(t *testing.T) string {
	t.Helper()
	var rev *string
	if err := r.db.Admin.QueryRow(ctx, `SELECT effective_revision FROM conversation_releases WHERE account_id = $1 AND conversation_id = $2`, r.acct, "conv-a").Scan(&rev); err != nil {
		t.Fatal(err)
	}
	if rev == nil {
		return "NULL"
	}
	return *rev
}

func TestAPinKeepsItsRevisionAfterThePointerMovesToANewOne(t *testing.T) {
	r := newRig(t)
	epoch := uuid.NewString()
	first := r.revItem(t, epoch, 1, `{"v":1}`, "https://a.example/mcp")
	if err := r.writer.Activate(ctx, first, nil); err != nil {
		t.Fatal(err)
	}
	if got := r.route(t, "dev", "conv-a"); got.Release.EffectiveRevision != first.EffectiveRevision {
		t.Fatalf("the new pin carries %q, want %q", got.Release.EffectiveRevision, first.EffectiveRevision)
	}
	if got := r.storedRevision(t); got != first.EffectiveRevision {
		t.Fatalf("stored %q, want %q", got, first.EffectiveRevision)
	}
	second := r.revItem(t, epoch, 2, `{"v":2}`, "https://b.example/mcp")
	if second.EffectiveRevision == first.EffectiveRevision {
		t.Fatal("the two items share a revision")
	}
	if err := r.writer.Activate(ctx, second, nil); err != nil {
		t.Fatal(err)
	}
	if got := r.route(t, "dev", "conv-a"); got.Release.EffectiveRevision != first.EffectiveRevision {
		t.Fatalf("after the pointer moved the pin carries %q, want %q", got.Release.EffectiveRevision, first.EffectiveRevision)
	}
	if got := r.route(t, "dev", "conv-b"); got.Release.EffectiveRevision != second.EffectiveRevision {
		t.Fatalf("a new conversation carries %q, want %q", got.Release.EffectiveRevision, second.EffectiveRevision)
	}
	if got := r.storedRevision(t); got != first.EffectiveRevision {
		t.Fatalf("stored %q after the move, want %q", got, first.EffectiveRevision)
	}
}

// A pin made without a revision stays without one: an old conversation never gains the connections of a later
// release.
func TestAPinWithoutARevisionStaysWithout(t *testing.T) {
	r := newRig(t)
	if err := r.writer.Activate(ctx, r.item("dev", 1, `{"v":1}`), nil); err != nil {
		t.Fatal(err)
	}
	if got := r.route(t, "dev", "conv-a"); got.Release.EffectiveRevision != "" {
		t.Fatalf("a release without a revision pinned %q", got.Release.EffectiveRevision)
	}
	if got := r.storedRevision(t); got != "NULL" {
		t.Fatalf("stored %q, want NULL", got)
	}
	if err := r.writer.Activate(ctx, r.revItem(t, uuid.NewString(), 2, `{"v":2}`, "https://a.example/mcp"), nil); err != nil {
		t.Fatal(err)
	}
	if got := r.route(t, "dev", "conv-a"); got.Release.EffectiveRevision != "" {
		t.Fatalf("an old pin gained %q", got.Release.EffectiveRevision)
	}
	if got := r.storedRevision(t); got != "NULL" {
		t.Fatalf("stored %q, want NULL", got)
	}
}

// A pin may only name a revision of its own account: the foreign key refuses another account's.
func TestAPinCannotNameARevisionOfAnotherAccount(t *testing.T) {
	r := newRig(t)
	theirs := r.revItem(t, uuid.NewString(), 1, `{"v":1}`, "https://a.example/mcp")
	if err := r.writer.Activate(ctx, theirs, nil); err != nil {
		t.Fatal(err)
	}
	mine := rig{db: r.db, writer: r.writer, router: r.router, acct: uuid.NewString(), agent: uuid.NewString()}
	own := mine.item("dev", 1, `{"v":9}`)
	if err := mine.writer.Activate(ctx, own, nil); err != nil {
		t.Fatal(err)
	}
	tx, err := r.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, mine.acct); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO conversation_releases (account_id, conversation_id, agent_id, environment, release_id, digest, generation, variant, effective_revision)
		VALUES ($1, 'conv-x', $2, 'dev', $3, $4, 1, 'stable', $5)`, mine.acct, mine.agent, own.ReleaseID, own.Digest, theirs.EffectiveRevision)
	if err == nil || !strings.Contains(err.Error(), "conversation_releases_effective_revision_fk") {
		t.Fatalf("a pin naming another account's revision: %v, want the foreign key to refuse it", err)
	}
}

// The candidate's revision is pinned for a conversation on the candidate.
func TestACandidatePinCarriesTheCandidateRevision(t *testing.T) {
	r := newRig(t)
	it := r.revItem(t, uuid.NewString(), 1, `{"v":1}`, "https://a.example/mcp")
	it.Candidate = &fleet.Candidate{ReleaseID: uuid.NewString(), Digest: fleet.ReleaseDigest([]byte(`{"v":2}`)), SchemaVersion: 1, Artifact: `{"v":2}`, Percent: 100}
	if err := it.SetEffectiveRevisions(); err != nil {
		t.Fatal(err)
	}
	c := &releasestore.Candidate{ReleaseID: it.Candidate.ReleaseID, Digest: it.Candidate.Digest, SchemaVersion: 1, Artifact: `{"v":2}`, Percent: 100, EffectiveRevision: it.Candidate.EffectiveRevision}
	if err := r.writer.Activate(ctx, it, c); err != nil {
		t.Fatal(err)
	}
	got := r.route(t, "dev", "conv-a")
	if got.Variant != split.Candidate || got.Release.EffectiveRevision == "" || got.Release.EffectiveRevision != it.Candidate.EffectiveRevision {
		t.Fatalf("pinned %+v, want the candidate with its revision %q", got, it.Candidate.EffectiveRevision)
	}
	if stored := r.storedRevision(t); stored != it.Candidate.EffectiveRevision {
		t.Fatalf("stored %q", stored)
	}
}
