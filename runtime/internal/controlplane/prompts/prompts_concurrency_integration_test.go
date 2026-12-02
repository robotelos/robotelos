//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package prompts_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/prompts"
)

// These tests run against the real database. They pin what the row lock guarantees: two writers that built on the same
// version never both win, a writer who waited for the lock is judged against what the writer before it stored (and not
// told that the prompt does not exist), and a forced update never loses a version number.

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

// holdWithNewVersion plays another writer that has locked the prompt and stored version 2, and has not committed yet.
// The caller commits it when the update under test is waiting.
func (f *fixture) holdWithNewVersion(t *testing.T, promptID string) pgx.Tx {
	t.Helper()
	ctx := f.env.Ctx()
	holder, err := f.env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Rollback(context.Background()) })
	if _, err := holder.Exec(ctx, `SELECT 1 FROM prompts WHERE id = $1 FOR UPDATE`, promptID); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `INSERT INTO prompt_versions (id, account_id, prompt_id, version, content, created_by) VALUES ($1, $2, $3, 2, 'stored meanwhile', $4)`,
		uuid.NewString(), f.acct.ID, promptID, f.owner.UserID); err != nil {
		t.Fatal(err)
	}
	return holder
}

// An update that is paused on the row lock, while another writer stores a new version, must be refused afterwards: it
// saw version 1 before it waited, and the lock must make it look again (a joined FOR UPDATE would have called the
// prompt missing, because the version it had joined to was no longer the current one).
func TestAnUpdateThatWaitsForTheRowLockSeesTheVersionStoredMeanwhile(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id := created.ID
	holder := f.holdWithNewVersion(t, id)

	late := spec("greeter")
	late.Content = "built on version 1"
	result := make(chan error, 1)
	go func() {
		_, err := f.svc.Update(f.env.Ctx(), f.developer, id, late, prompts.ExpectVersion(1))
		result <- err
	}()

	f.waitUntilBlocked(t)
	select {
	case err := <-result:
		t.Fatalf("the update finished while the row was locked: %v", err)
	default:
	}
	if err := holder.Commit(f.env.Ctx()); err != nil {
		t.Fatal(err)
	}

	var conflict *core.VersionConflict
	if err := <-result; !errors.As(err, &conflict) || conflict.Current != 2 || conflict.Attempted != 1 {
		t.Fatalf("the paused update = %v, want a VersionConflict naming version 2", err)
	}
	if n := f.versions(id); n != 2 {
		t.Fatalf("versions = %d, want 2: the refused update stored one", n)
	}
	if got := f.get(t, f.owner, id, 0); got.Content != "stored meanwhile" {
		t.Fatalf("current content = %q, want the content stored meanwhile", got.Content)
	}
}

// A delete that waits behind another writer is judged the same way.
func TestADeleteThatWaitsForTheRowLockSeesTheVersionStoredMeanwhile(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	holder := f.holdWithNewVersion(t, created.ID)

	result := make(chan error, 1)
	go func() { result <- f.svc.Delete(f.env.Ctx(), f.developer, created.ID, prompts.ExpectVersion(1)) }()
	f.waitUntilBlocked(t)
	if err := holder.Commit(f.env.Ctx()); err != nil {
		t.Fatal(err)
	}
	var conflict *core.VersionConflict
	if err := <-result; !errors.As(err, &conflict) || conflict.Current != 2 {
		t.Fatalf("the paused delete = %v, want a VersionConflict naming version 2", err)
	}
	if n := f.versions(created.ID); n != 2 {
		t.Fatalf("versions = %d, want 2: the refused delete removed some", n)
	}
}

// A forced update that waits behind another writer builds on the version that writer stored.
func TestAForcedUpdateThatWaitsStoresOnTopOfWhatWasStoredMeanwhile(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	holder := f.holdWithNewVersion(t, created.ID)

	forced := spec("greeter")
	forced.Content = "forced"
	type outcome struct {
		saved prompts.Saved
		err   error
	}
	result := make(chan outcome, 1)
	go func() {
		s, err := f.svc.Update(f.env.Ctx(), f.developer, created.ID, forced, prompts.ExpectVersion(1), prompts.Force())
		result <- outcome{s, err}
	}()
	f.waitUntilBlocked(t)
	if err := holder.Commit(f.env.Ctx()); err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.err != nil || got.saved.Prompt.Version != 3 || got.saved.Prompt.Content != "forced" {
		t.Fatalf("forced update = %+v, %v; want version 3 on top of version 2", got.saved.Prompt, got.err)
	}
}

// Many writers, all built on version 1: exactly one wins, all others get the conflict, nothing is stored twice.
func TestOfManyUpdatesBuiltOnTheSameVersionExactlyOneWins(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id := created.ID

	const writers = 8
	var (
		wg       sync.WaitGroup
		start    = make(chan struct{})
		mu       sync.Mutex
		won      int
		conflict int
		other    []error
	)
	for i := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := spec("greeter")
			s.Content = fmt.Sprintf("edit %d", i)
			<-start
			_, err := f.svc.Update(f.env.Ctx(), f.owner, id, s, prompts.ExpectVersion(1))
			var c *core.VersionConflict
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				won++
			case errors.As(err, &c):
				conflict++
			default:
				other = append(other, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if won != 1 || conflict != writers-1 || len(other) != 0 {
		t.Fatalf("won=%d conflicts=%d other=%v; want 1 winner and %d conflicts", won, conflict, other, writers-1)
	}
	if n := f.versions(id); n != 2 {
		t.Fatalf("versions = %d, want 2", n)
	}
}

// Many forced updates at once: every one is stored, the version numbers are 2..n+1 without a gap or a repeat.
func TestForcedUpdatesAtOnceAreAllStoredWithConsecutiveVersions(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	id := created.ID

	const writers = 8
	var (
		wg    sync.WaitGroup
		start = make(chan struct{})
		errs  = make(chan error, writers)
	)
	for i := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := spec("greeter")
			s.Content = fmt.Sprintf("forced %d", i)
			<-start
			_, err := f.svc.Update(f.env.Ctx(), f.owner, id, s, prompts.Force())
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("a forced update failed: %v", err)
		}
	}
	n := f.env.Count(`SELECT count(*) FROM prompt_versions WHERE prompt_id = $1`, id)
	highest := f.env.Count(`SELECT max(version) FROM prompt_versions WHERE prompt_id = $1`, id)
	if n != writers+1 || highest != writers+1 {
		t.Fatalf("versions = %d, highest = %d; want %d each", n, highest, writers+1)
	}
	if got := f.get(t, f.owner, id, 0); got.Version != writers+1 {
		t.Fatalf("the prompt is at version %d, want %d", got.Version, writers+1)
	}
}

// Duplicates of one prompt at once must not fail on the name: each gets a free one.
func TestDuplicatesAtOnceGetDifferentNames(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))

	const copies = 4
	var (
		wg    sync.WaitGroup
		start = make(chan struct{})
		names = make(chan string, copies)
		errs  = make(chan error, copies)
	)
	for range copies {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			p, err := f.svc.Duplicate(f.env.Ctx(), f.owner, created.ID)
			if err != nil {
				errs <- err
				return
			}
			names <- p.Name
		}()
	}
	close(start)
	wg.Wait()
	close(names)
	close(errs)
	for err := range errs {
		t.Errorf("a duplicate failed: %v", err)
	}
	seen := map[string]bool{}
	for n := range names {
		if seen[n] {
			t.Errorf("name %q was given twice", n)
		}
		seen[n] = true
	}
	if len(seen) != copies {
		t.Errorf("%d different names for %d copies", len(seen), copies)
	}
}

// A rename is no version, so two renames built on the same version both go through and the later one wins: the lock
// number is the number of the current version, as for models, and a rename does not move it.
func TestTwoRenamesBuiltOnTheSameVersionAreLastWriteWins(t *testing.T) {
	f := newFixture(t)
	created := f.create(t, f.owner, spec("greeter"))
	for _, name := range []string{"first-name", "second-name"} {
		s := spec("greeter")
		s.Name = name
		if _, err := f.svc.Update(f.env.Ctx(), f.owner, created.ID, s, prompts.ExpectVersion(1)); err != nil {
			t.Fatalf("rename to %s built on version 1: %v", name, err)
		}
	}
	got := f.get(t, f.owner, created.ID, 0)
	if got.Name != "second-name" || got.Version != 1 || f.versions(created.ID) != 1 {
		t.Fatalf("after two renames = %+v with %d versions; want the later name and still version 1", got, f.versions(created.ID))
	}
}
