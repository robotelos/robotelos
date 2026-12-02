//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/models"
)

// These tests run against the real database. Updates of one model are serialized by a row lock; they pin that a
// writer who waited for the lock is judged against what the writer before it stored, instead of being told the
// model does not exist or numbering its version twice.

func (f *fixture) waitUntilBlocked(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if f.env.Count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no backend ever waited for the row lock")
}

// holdWithNewVersion plays another writer that has locked the model and stored version 2, and has not committed yet.
func (f *fixture) holdWithNewVersion(t *testing.T, modelID string) pgx.Tx {
	t.Helper()
	ctx := f.env.Ctx()
	holder, err := f.env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Rollback(context.Background()) })
	if _, err := holder.Exec(ctx, `SELECT 1 FROM ai_models WHERE id = $1 FOR UPDATE`, modelID); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `
		INSERT INTO ai_model_versions (account_id, ai_model_id, version, provider, provider_model_id, secret_ref, auth_strategy, auth_config, context_window, max_output_tokens, capabilities)
		SELECT account_id, ai_model_id, 2, provider, 'stored-meanwhile', secret_ref, auth_strategy, auth_config, context_window, max_output_tokens, capabilities
		FROM ai_model_versions WHERE ai_model_id = $1 AND version = 1`, modelID); err != nil {
		t.Fatal(err)
	}
	return holder
}

// An update that waits for the row lock while another writer stores a version used to be told that the model did
// not exist. Forced, it now goes on afterwards and stores the next version on top.
func TestAForcedUpdateThatWaitsForTheRowLockBuildsOnTheVersionStoredMeanwhile(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	holder := f.holdWithNewVersion(t, m.ID)

	late := spec("gpt")
	late.ProviderModelID = "built-on-version-1"
	type outcome struct {
		model models.Model
		err   error
	}
	result := make(chan outcome, 1)
	go func() {
		got, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, late, models.ExpectVersion(1), models.Force())
		result <- outcome{got, err}
	}()

	f.waitUntilBlocked(t)
	select {
	case got := <-result:
		t.Fatalf("the update finished while the row was locked: %+v, %v", got.model, got.err)
	default:
	}
	if err := holder.Commit(f.env.Ctx()); err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.err != nil || got.model.Version != 3 || got.model.ProviderModelID != "built-on-version-1" {
		t.Fatalf("the waiting update = %+v, %v; want version 3 on top of the stored version 2", got.model, got.err)
	}
	if n := f.versions(m.ID); n != 3 {
		t.Fatalf("versions = %d, want 3", n)
	}
}

// The same wait without force is a conflict: the writer built on version 1 and version 2 was stored meanwhile.
func TestAnUpdateThatWaitsForTheRowLockIsAVersionConflictWhenTheVersionMoved(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	holder := f.holdWithNewVersion(t, m.ID)

	late := spec("gpt")
	late.ProviderModelID = "built-on-version-1"
	result := make(chan error, 1)
	go func() {
		_, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, late, models.ExpectVersion(1))
		result <- err
	}()
	f.waitUntilBlocked(t)
	if err := holder.Commit(f.env.Ctx()); err != nil {
		t.Fatal(err)
	}
	err := <-result
	var vc *core.VersionConflict
	if !errors.As(err, &vc) || vc.Current != 2 || vc.Attempted != 1 {
		t.Fatalf("the waiting update = %v; want a VersionConflict at 2", err)
	}
	if n := f.versions(m.ID); n != 2 {
		t.Fatalf("versions = %d, want 2", n)
	}
}

// A rename that waited, on the version the other writer stored, keeps that version.
func TestARenameThatWaitsForTheRowLockKeepsTheVersionStoredMeanwhile(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")
	holder := f.holdWithNewVersion(t, m.ID)

	same := spec("gpt-renamed")
	same.ProviderModelID = "stored-meanwhile"
	result := make(chan error, 1)
	var got models.Model
	go func() {
		var err error
		got, err = f.svc.Update(f.env.Ctx(), f.owner, m.ID, same, models.ExpectVersion(2))
		result <- err
	}()
	f.waitUntilBlocked(t)
	if err := holder.Commit(f.env.Ctx()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatalf("rename: %v", err)
	}
	if got.Version != 2 || got.Name != "gpt-renamed" {
		t.Fatalf("rename = %+v, want version 2 under the new name", got)
	}
	if n := f.versions(m.ID); n != 2 {
		t.Fatalf("versions = %d, want 2", n)
	}
}

// Many writers at once, each naming the version they read: exactly one wins per version, the others are told so,
// and a forced retry of each stores them all with no gap and no repeat.
func TestUpdatesAtOnceAreAllStoredWithConsecutiveVersions(t *testing.T) {
	f := newFixture(t)
	m := f.create(t, "gpt")

	const writers = 6
	var (
		wg        sync.WaitGroup
		start     = make(chan struct{})
		conflicts = make(chan error, writers)
		forced    = make(chan error, writers)
	)
	for i := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := spec("gpt")
			s.ProviderModelID = fmt.Sprintf("model-%d", i)
			<-start
			_, err := f.svc.Update(f.env.Ctx(), f.owner, m.ID, s, models.ExpectVersion(1))
			conflicts <- err
			if err != nil {
				_, err = f.svc.Update(f.env.Ctx(), f.owner, m.ID, s, models.ExpectVersion(1), models.Force())
			}
			forced <- err
		}()
	}
	close(start)
	wg.Wait()
	close(conflicts)
	close(forced)
	won := 0
	for err := range conflicts {
		var vc *core.VersionConflict
		switch {
		case err == nil:
			won++
		case !errors.As(err, &vc):
			t.Fatalf("an update failed other than by conflict: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d writers won version 2 against one version, want exactly 1", won)
	}
	for err := range forced {
		if err != nil {
			t.Fatalf("a forced retry failed: %v", err)
		}
	}
	var n, highest int
	if err := f.env.Admin.QueryRow(f.env.Ctx(), `SELECT count(*), max(version) FROM ai_model_versions WHERE ai_model_id = $1`, m.ID).Scan(&n, &highest); err != nil {
		t.Fatal(err)
	}
	if n != writers+1 || highest != writers+1 {
		t.Fatalf("versions = %d, highest = %d; want %d each", n, highest, writers+1)
	}
}
