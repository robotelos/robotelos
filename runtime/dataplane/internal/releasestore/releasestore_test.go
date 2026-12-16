//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releasestore_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type rig struct {
	db     *platformtest.DataDB
	writer *releasestore.Writer
	reader *releasestore.Reader
}

func newRig(t *testing.T) rig {
	t.Helper()
	db := platformtest.NewDataDB(t)
	w, err := releasestore.NewWriter(db.Writer)
	if err != nil {
		t.Fatal(err)
	}
	r, err := releasestore.NewReader(db.App)
	if err != nil {
		t.Fatal(err)
	}
	return rig{db: db, writer: w, reader: r}
}

func item(account, agent, env string, generation int64, artifact string) fleet.Item {
	return fleet.Item{
		AccountID: account, AgentID: agent, Environment: env, Generation: generation, State: "ACTIVE",
		ReleaseID: uuid.NewString(), Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: 1, Artifact: artifact,
	}
}

var ctx = context.Background()

func TestALoadedReleaseIsAdmittedWithTheExactTextItWasPublishedWith(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	it := item(acct, agent, "dev", 1, `{"agent":"support","v":1}`)
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := r.writer.Probe(ctx, it.Key()); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	got, err := r.reader.Admit(ctx, acct, agent, "dev")
	if err != nil {
		t.Fatalf("Admit: %v", err)
	}
	if got.Artifact != it.Artifact || got.Digest != it.Digest || got.ReleaseID != it.ReleaseID || got.Generation != 1 || got.SchemaVersion != 1 {
		t.Fatalf("admitted %+v, want the loaded release", got)
	}
}

func TestLoadingTheSameReleaseAgainOrAnOlderGenerationChangesNothing(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	v1 := item(acct, agent, "dev", 1, `{"v":1}`)
	v2 := item(acct, agent, "dev", 2, `{"v":2}`)
	for i, it := range []fleet.Item{v1, v2, v2, v1} { // a duplicate and a reordered older message
		err := r.writer.Load(ctx, it)
		if i == 3 { // the older message is refused, never reported as applied
			if !errors.Is(err, releasestore.ErrSuperseded) {
				t.Fatalf("Load of an older generation: err = %v, want ErrSuperseded", err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("Load generation %d: %v", it.Generation, err)
		}
	}
	got, err := r.reader.Admit(ctx, acct, agent, "dev")
	if err != nil || got.Generation != 2 || got.Digest != v2.Digest {
		t.Fatalf("admitted %+v, %v, want generation 2: an older message must not move the pointer back", got, err)
	}
}

func TestAReleaseThatDoesNotMatchItsDigestIsRefusedAndStoresNothing(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	bad := item(acct, agent, "dev", 1, `{"v":1}`)
	bad.Artifact = `{"v":"tampered"}`
	if err := r.writer.Load(ctx, bad); err == nil {
		t.Fatal("a release whose text does not match its digest was loaded")
	}
	if _, err := r.reader.Admit(ctx, acct, agent, "dev"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("Admit after a refused load = %v, want ErrNotActive", err)
	}
	var n int
	if err := r.db.Admin.QueryRow(ctx, `SELECT count(*) FROM compiled_releases`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("stored releases = %d, %v, want none", n, err)
	}
}

func TestTheSameReleaseIdWithAnotherDigestIsAConflictAndNeverOverwritten(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	first := item(acct, agent, "dev", 1, `{"v":1}`)
	if err := r.writer.Load(ctx, first); err != nil {
		t.Fatal(err)
	}
	clash := item(acct, agent, "dev", 2, `{"v":"other"}`)
	clash.ReleaseID = first.ReleaseID
	if err := r.writer.Load(ctx, clash); !errors.Is(err, releasestore.ErrDigestConflict) {
		t.Fatalf("a release id with a different digest = %v, want ErrDigestConflict", err)
	}
	got, _ := r.reader.Admit(ctx, acct, agent, "dev")
	if got.Digest != first.Digest {
		t.Fatalf("the conflicting release replaced the stored one: %+v", got)
	}
}

func TestUnloadRevokesAndAdmissionRefuses(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	it := item(acct, agent, "prod", 1, `{"v":1}`)
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatal(err)
	}
	if err := r.writer.Unload(ctx, it.Key()); err != nil {
		t.Fatalf("Unload: %v", err)
	}
	if err := r.writer.Unload(ctx, it.Key()); err != nil {
		t.Fatalf("a second Unload must be harmless: %v", err)
	}
	if _, err := r.reader.Admit(ctx, acct, agent, "prod"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("Admit of a revoked release = %v, want ErrNotActive", err)
	}
	if err := r.writer.Probe(ctx, it.Key()); err == nil {
		t.Fatal("Probe of a revoked release succeeded")
	}
	// The release stays stored: a run that pinned it can still be replayed.
	var n int
	if err := r.db.Admin.QueryRow(ctx, `SELECT count(*) FROM compiled_releases`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("stored releases = %d, %v, want the revoked one kept", n, err)
	}
	// A new deployment at a higher generation serves again.
	again := item(acct, agent, "prod", 2, `{"v":2}`)
	if err := r.writer.Load(ctx, again); err != nil {
		t.Fatal(err)
	}
	if got, err := r.reader.Admit(ctx, acct, agent, "prod"); err != nil || got.Generation != 2 {
		t.Fatalf("after redeploy = %+v, %v", got, err)
	}
}

func TestAdmissionSeesOnlyItsOwnAccountAndEnvironment(t *testing.T) {
	r := newRig(t)
	a, b, agent := uuid.NewString(), uuid.NewString(), uuid.NewString()
	if err := r.writer.Load(ctx, item(a, agent, "dev", 1, `{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.reader.Admit(ctx, b, agent, "dev"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("another account's admission = %v, want ErrNotActive", err)
	}
	if _, err := r.reader.Admit(ctx, a, agent, "prod"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("an environment nothing was loaded to = %v, want ErrNotActive", err)
	}
}

func TestKeysAreValidatedBeforeTheyReachTheDatabase(t *testing.T) {
	r := newRig(t)
	for _, key := range []string{"", "a/b", "a/b/c", "x/y/z/w", uuid.NewString() + "/" + uuid.NewString() + "/qa"} {
		if err := r.writer.Unload(ctx, key); err == nil {
			t.Errorf("Unload(%q) was accepted", key)
		}
		if err := r.writer.Probe(ctx, key); err == nil {
			t.Errorf("Probe(%q) was accepted", key)
		}
	}
	if _, err := r.reader.Admit(ctx, "not-a-uuid", uuid.NewString(), "dev"); err == nil || errors.Is(err, releasestore.ErrNotActive) {
		t.Errorf("Admit with a malformed account = %v, want an invalid argument", err)
	}
}

func TestTheDataDatabaseIsAnotherDatabaseWithNoControlPlaneTables(t *testing.T) {
	r := newRig(t)
	if name := platformtest.CurrentDatabase(t, r.db.Writer); name != r.db.Name {
		t.Fatalf("connected to %q, want the data database %q", name, r.db.Name)
	}
	for _, table := range []string{"agents", "agent_releases", "agent_rollouts", "agent_rollout_revisions", "accounts", "outbox_events", "fleets"} {
		if platformtest.TableExists(t, r.db.Admin, table) {
			t.Errorf("the data database has the control plane table %s", table)
		}
	}
	for _, table := range []string{"compiled_releases", "serving_releases"} {
		if !platformtest.TableExists(t, r.db.Admin, table) {
			t.Errorf("the data database lacks %s", table)
		}
	}
}

// seedMark stores a revision document and marks it for the agent and environment, as the release writer does.
func seedMark(t *testing.T, r rig, account, agent, env string) {
	t.Helper()
	document := `{"schema":1,"account":"` + account + `","agent":"` + agent + `","environment":"` + env + `"}`
	sum := sha256.Sum256([]byte(document))
	revision := "sha256:" + hex.EncodeToString(sum[:])
	if _, err := r.db.Writer.Exec(ctx, `INSERT INTO effective_revisions (account_id, revision, document) VALUES ($1, $2, $3)`,
		account, revision, document); err != nil {
		t.Fatalf("store the revision document: %v", err)
	}
	if _, err := r.db.Writer.Exec(ctx, `INSERT INTO effective_revision_marks (account_id, agent_id, environment, first_revision)
		VALUES ($1, $2, $3, $4)`, account, agent, env, revision); err != nil {
		t.Fatalf("mark the revision: %v", err)
	}
}

func hasMark(t *testing.T, r rig, account, agent, env string) bool {
	t.Helper()
	marked, err := r.writer.HasMark(ctx, account+"/"+agent+"/"+env)
	if err != nil {
		t.Fatalf("HasMark: %v", err)
	}
	return marked
}

func TestHasMarkSaysWhetherARevisionWasStoredForTheAgentAndEnvironment(t *testing.T) {
	r := newRig(t)
	acct, other, agent, otherAgent := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if hasMark(t, r, acct, agent, "dev") {
		t.Fatal("a mark was found where none was stored")
	}
	seedMark(t, r, acct, agent, "dev")
	if !hasMark(t, r, acct, agent, "dev") {
		t.Fatal("a stored mark was not found")
	}
	for name, k := range map[string][3]string{
		"another account":     {other, agent, "dev"},
		"another agent":       {acct, otherAgent, "dev"},
		"another environment": {acct, agent, "prod"},
	} {
		if hasMark(t, r, k[0], k[1], k[2]) {
			t.Errorf("%s: the mark of another key was found", name)
		}
	}
	if _, err := r.writer.HasMark(ctx, "not/a/key"); err == nil {
		t.Error("a malformed key was accepted")
	}
}

// A writer that stores no revision (one built before revisions) moves the pointer and revokes it; the mark stays, so
// the fleet keeps refusing items without a revision.
func TestAMarkSurvivesAnOldWriterPointerMoveAndUnload(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	if err := r.writer.Load(ctx, item(acct, agent, "stg", 1, `{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	seedMark(t, r, acct, agent, "stg")
	next := item(acct, agent, "stg", 2, `{"v":2}`)
	// This Writer refuses an item without a revision once a mark exists; a writer built before revisions does not.
	if err := r.writer.Load(ctx, next); !errors.Is(err, releasestore.ErrRevisionRequired) {
		t.Fatalf("Load without a revision after a mark: err = %v, want ErrRevisionRequired", err)
	}
	oldWriterMove(t, r, next)
	if err := r.writer.Unload(ctx, next.Key()); err != nil {
		t.Fatal(err)
	}
	if !hasMark(t, r, acct, agent, "stg") {
		t.Fatal("the mark did not survive a pointer move and an unload")
	}
}
