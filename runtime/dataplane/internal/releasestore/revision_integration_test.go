//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releasestore_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
)

// conn is one MCP connection of a slot.
func conn(server, url, slot string) fleet.Connection {
	return fleet.Connection{
		ServerID: server, ServerName: server, ServerVersionID: "sv-" + server, BindingVersionID: "bv-" + server,
		TransportType: "streamable_http", AuthType: "none", URL: url, Slot: slot,
	}
}

// revItem is an item of a control plane epoch whose stable slot carries the revision of its connections.
func revItem(t *testing.T, account, agent, env string, generation int64, artifact, epoch string, urls ...string) fleet.Item {
	t.Helper()
	it := item(account, agent, env, generation, artifact)
	it.ControlEpoch = epoch
	for i, u := range urls {
		it.Connections = append(it.Connections, conn(fmt.Sprintf("srv-%d", i), u, "stable"))
	}
	if err := it.SetEffectiveRevisions(); err != nil {
		t.Fatal(err)
	}
	return it
}

// withCandidate adds a candidate to an item and recomputes the revision of both slots.
func withCandidate(t *testing.T, it fleet.Item, artifact string, percent int, urls ...string) fleet.Item {
	t.Helper()
	it.Candidate = &fleet.Candidate{
		ReleaseID: uuid.NewString(), Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: 1, Artifact: artifact, Percent: percent,
	}
	for i, u := range urls {
		it.Candidate.Connections = append(it.Candidate.Connections, conn(fmt.Sprintf("cand-%d", i), u, "candidate"))
	}
	if err := it.SetEffectiveRevisions(); err != nil {
		t.Fatal(err)
	}
	return it
}

// pointer is the revision part of a pointer row, as the superuser sees it.
type pointer struct {
	generation                            int64
	revision, candidateRevision, revEpoch *string
	revGeneration                         *int64
}

func readPointer(t *testing.T, r rig, it fleet.Item) pointer {
	t.Helper()
	var p pointer
	if err := r.db.Admin.QueryRow(ctx, `SELECT generation, effective_revision, candidate_effective_revision, revision_generation, revision_epoch::text
		FROM serving_releases WHERE account_id = $1 AND agent_id = $2 AND environment = $3`, it.AccountID, it.AgentID, it.Environment).
		Scan(&p.generation, &p.revision, &p.candidateRevision, &p.revGeneration, &p.revEpoch); err != nil {
		t.Fatalf("read the pointer: %v", err)
	}
	return p
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func countDocuments(t *testing.T, r rig, account string) int {
	t.Helper()
	var n int
	if err := r.db.Admin.QueryRow(ctx, `SELECT count(*) FROM effective_revisions WHERE account_id = $1`, account).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func firstRevision(t *testing.T, r rig, it fleet.Item) string {
	t.Helper()
	var rev string
	err := r.db.Admin.QueryRow(ctx, `SELECT first_revision FROM effective_revision_marks WHERE account_id = $1 AND agent_id = $2 AND environment = $3`,
		it.AccountID, it.AgentID, it.Environment).Scan(&rev)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return rev
}

// statement is one SQL statement with its arguments.
type statement struct {
	sql  string
	args []any
}

// asSuperuser runs the statements as the superuser with triggers and foreign keys off: how an operator, or an attacker
// with the database, changes what no role of the platform may change.
func asSuperuser(t *testing.T, r rig, stmts ...statement) {
	t.Helper()
	tx, err := r.db.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, s := range append([]statement{{sql: `SET LOCAL session_replication_role = replica`}}, stmts...) {
		if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatalf("superuser change: %v", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// oldWriterMove moves the pointer as a writer built before revisions existed: it never touches the revision columns.
func oldWriterMove(t *testing.T, r rig, it fleet.Item) {
	t.Helper()
	if _, err := r.db.Writer.Exec(ctx, `INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (account_id, release_id) DO NOTHING`,
		it.AccountID, it.ReleaseID, it.Digest, it.SchemaVersion, it.Artifact, it.AgentID); err != nil {
		t.Fatalf("old writer stores the release: %v", err)
	}
	if _, err := r.db.Writer.Exec(ctx, `UPDATE serving_releases SET release_id = $4, digest = $5, generation = $6, state = 'ACTIVE',
			candidate_release_id = NULL, candidate_digest = NULL, candidate_percent = NULL, candidate_match = NULL
		WHERE account_id = $1 AND agent_id = $2 AND environment = $3`,
		it.AccountID, it.AgentID, it.Environment, it.ReleaseID, it.Digest, it.Generation); err != nil {
		t.Fatalf("old writer moves the pointer: %v", err)
	}
}

func TestARevisionIsStoredPerSlotStampedAndAdmitted(t *testing.T) {
	r := newRig(t)
	acct, agent, epoch := uuid.NewString(), uuid.NewString(), uuid.NewString()
	it := withCandidate(t, revItem(t, acct, agent, "dev", 1, `{"v":1}`, epoch, "https://a.example/mcp"), `{"v":2}`, 20, "https://b.example/mcp")
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatalf("Load: %v", err)
	}
	p := readPointer(t, r, it)
	if str(p.revision) != it.EffectiveRevision || str(p.candidateRevision) != it.Candidate.EffectiveRevision {
		t.Fatalf("pointer revisions = %q, %q; want %q, %q", str(p.revision), str(p.candidateRevision), it.EffectiveRevision, it.Candidate.EffectiveRevision)
	}
	if p.revGeneration == nil || *p.revGeneration != 1 || str(p.revEpoch) != epoch {
		t.Fatalf("stamp = %v, %q; want generation 1 and epoch %s", p.revGeneration, str(p.revEpoch), epoch)
	}
	if n := countDocuments(t, r, acct); n != 2 {
		t.Fatalf("stored documents = %d, want one per slot", n)
	}
	if got := firstRevision(t, r, it); got != it.EffectiveRevision {
		t.Fatalf("mark = %q, want the stable revision", got)
	}
	got, err := r.reader.AdmitSplit(ctx, acct, agent, "dev")
	if err != nil || got.RevisionError != nil {
		t.Fatalf("AdmitSplit = %+v, %v", got, err)
	}
	if got.Stable.EffectiveRevision != it.EffectiveRevision || got.Candidate == nil || got.Candidate.EffectiveRevision != it.Candidate.EffectiveRevision {
		t.Fatalf("admitted revisions %q and %+v, want both slots'", got.Stable.EffectiveRevision, got.Candidate)
	}
	if err := r.writer.Probe(ctx, it.Key()); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	// A repeated delivery is harmless and changes nothing.
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatalf("a repeated delivery: %v", err)
	}
}

func TestARevisionThatDoesNotMatchItsConnectionsIsRefusedAndStoresNothing(t *testing.T) {
	r := newRig(t)
	acct, agent, epoch := uuid.NewString(), uuid.NewString(), uuid.NewString()
	it := revItem(t, acct, agent, "dev", 1, `{"v":1}`, epoch, "https://a.example/mcp")
	it.Connections[0].URL = "https://elsewhere.example/mcp"
	if err := r.writer.Load(ctx, it); err == nil {
		t.Fatal("a revision that does not match its connections was stored")
	}
	cand := withCandidate(t, revItem(t, acct, agent, "dev", 1, `{"v":1}`, epoch), `{"v":2}`, 10)
	cand.Candidate.EffectiveRevision = ""
	if err := r.writer.Load(ctx, cand); err == nil {
		t.Fatal("a candidate without a revision next to a stable one was stored")
	}
	if n := countDocuments(t, r, acct); n != 0 {
		t.Fatalf("stored documents = %d, want none", n)
	}
	if _, err := r.reader.AdmitSplit(ctx, acct, agent, "dev"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("a refused activation left a pointer: %v", err)
	}
}

func TestAStaleDeliveryStoresNoRevision(t *testing.T) {
	r := newRig(t)
	acct, agent, epoch := uuid.NewString(), uuid.NewString(), uuid.NewString()
	v2 := revItem(t, acct, agent, "dev", 2, `{"v":2}`, epoch, "https://a.example/mcp")
	if err := r.writer.Load(ctx, v2); err != nil {
		t.Fatal(err)
	}
	stale := revItem(t, acct, agent, "dev", 1, `{"v":1}`, epoch, "https://old.example/mcp")
	if err := r.writer.Load(ctx, stale); !errors.Is(err, releasestore.ErrSuperseded) {
		t.Fatalf("a stale delivery: err = %v, want ErrSuperseded", err)
	}
	if n := countDocuments(t, r, acct); n != 1 {
		t.Fatalf("stored documents = %d, want only the one that serves", n)
	}
	if p := readPointer(t, r, v2); p.generation != 2 || str(p.revision) != v2.EffectiveRevision {
		t.Fatalf("the stale delivery changed the pointer: %+v", p)
	}
}

// Once a revision was stored for an agent and environment, the Writer refuses an item without one inside its own
// transaction, at the generation the pointer holds and at a higher one, and writes nothing.
func TestAnItemWithoutARevisionIsRefusedOnceAMarkExists(t *testing.T) {
	r := newRig(t)
	acct, agent, epoch := uuid.NewString(), uuid.NewString(), uuid.NewString()
	it := revItem(t, acct, agent, "dev", 1, `{"v":1}`, epoch, "https://a.example/mcp")
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatal(err)
	}
	same := it
	same.EffectiveRevision, same.Connections = "", nil
	if err := r.writer.Load(ctx, same); !errors.Is(err, releasestore.ErrRevisionRequired) {
		t.Fatalf("the same generation without a revision: err = %v, want ErrRevisionRequired", err)
	}
	higher := item(acct, agent, "dev", 2, `{"v":2}`)
	higher.ControlEpoch = epoch
	if err := r.writer.Load(ctx, higher); !errors.Is(err, releasestore.ErrRevisionRequired) {
		t.Fatalf("a higher generation without a revision: err = %v, want ErrRevisionRequired", err)
	}
	if p := readPointer(t, r, it); p.generation != 1 || str(p.revision) != it.EffectiveRevision {
		t.Fatalf("a refused item changed the pointer: %+v", p)
	}
	var n int
	if err := r.db.Admin.QueryRow(ctx, `SELECT count(*) FROM compiled_releases WHERE release_id = $1`, higher.ReleaseID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a refused item stored its release: %d, %v", n, err)
	}
	// Another agent without a mark is not affected.
	other := item(acct, uuid.NewString(), "dev", 1, `{"v":1}`)
	if err := r.writer.Load(ctx, other); err != nil {
		t.Fatalf("an unmarked agent: %v", err)
	}
}

// The race of S2: the agent checked the mark before a first activation of another writer committed a revision. The
// Writer reads the mark after its own pointer write, in the same transaction, so it waits for the other and then refuses.
func TestASecondActivationWithoutRevisionIsRefusedAfterAConcurrentFirstOneCommitsARevision(t *testing.T) {
	for name, generation := range map[string]int64{"the same generation": 1, "a higher generation": 2} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			acct, agent, epoch := uuid.NewString(), uuid.NewString(), uuid.NewString()
			first := revItem(t, acct, agent, "dev", 1, `{"v":1}`, epoch, "https://a.example/mcp")
			doc, err := fleet.RevisionDocument(fleet.RevisionInput{AccountID: acct, AgentID: agent, Environment: "dev", ReleaseDigest: first.Digest, Connections: first.Connections})
			if err != nil {
				t.Fatal(err)
			}
			tx, err := r.db.Writer.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			for _, stmt := range []statement{
				{
					`INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id) VALUES ($1, $2, $3, 1, $4, $5)`,
					[]any{acct, first.ReleaseID, first.Digest, first.Artifact, agent},
				},
				{`INSERT INTO effective_revisions (account_id, revision, document) VALUES ($1, $2, $3)`, []any{acct, first.EffectiveRevision, string(doc)}},
				{
					`INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state, control_epoch,
					effective_revision, revision_generation, revision_epoch) VALUES ($1, $2, 'dev', $3, $4, 1, 'ACTIVE', $5, $6, 1, $5)`,
					[]any{acct, agent, first.ReleaseID, first.Digest, epoch, first.EffectiveRevision},
				},
			} {
				if _, err := tx.Exec(ctx, stmt.sql, stmt.args...); err != nil {
					t.Fatalf("the first activation: %v", err)
				}
			}
			second := first
			second.EffectiveRevision, second.Connections, second.Generation = "", nil, generation
			if generation != 1 {
				second = item(acct, agent, "dev", generation, `{"v":2}`)
				second.ControlEpoch = epoch
			}
			done := make(chan error, 1)
			go func() { done <- r.writer.Load(ctx, second) }()
			waitForALockWait(t, r)
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, releasestore.ErrRevisionRequired) {
				t.Fatalf("the second activation: err = %v, want ErrRevisionRequired", err)
			}
			if p := readPointer(t, r, first); p.generation != 1 || str(p.revision) != first.EffectiveRevision {
				t.Fatalf("the second activation changed the pointer: %+v", p)
			}
		})
	}
}

// waitForALockWait waits until a session of the rig's database waits for a lock.
func waitForALockWait(t *testing.T, r rig) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := r.db.Admin.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = $1 AND wait_event_type = 'Lock'`, r.db.Name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the second activation never waited for the first")
}

// A pointer written without a revision (the item had none, nothing was marked) is filled once at its generation; a
// repeat is harmless, another revision at that generation is superseded.
func TestARevisionIsFilledOnceAtTheGenerationThePointerHolds(t *testing.T) {
	r := newRig(t)
	acct, agent, epoch := uuid.NewString(), uuid.NewString(), uuid.NewString()
	it := revItem(t, acct, agent, "dev", 1, `{"v":1}`, epoch, "https://a.example/mcp")
	plain := it
	plain.EffectiveRevision, plain.Connections = "", nil
	if err := r.writer.Load(ctx, plain); err != nil {
		t.Fatal(err)
	}
	if p := readPointer(t, r, it); p.revision != nil || p.revGeneration != nil {
		t.Fatalf("an item without a revision stored one: %+v", p)
	}
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatalf("the fill: %v", err)
	}
	if p := readPointer(t, r, it); str(p.revision) != it.EffectiveRevision || p.revGeneration == nil || *p.revGeneration != 1 || str(p.revEpoch) != epoch {
		t.Fatalf("after the fill: %+v", p)
	}
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatalf("a repeat of the fill: %v", err)
	}
	other := revItem(t, acct, agent, "dev", 1, `{"v":1}`, epoch, "https://b.example/mcp")
	other.ReleaseID = it.ReleaseID
	if err := r.writer.Load(ctx, other); !errors.Is(err, releasestore.ErrSuperseded) {
		t.Fatalf("another revision at the same generation: err = %v, want ErrSuperseded", err)
	}
	if p := readPointer(t, r, it); str(p.revision) != it.EffectiveRevision {
		t.Fatalf("another revision replaced the filled one: %+v", p)
	}
}

func TestANewEpochReplacesTheRevisionsAndClearsTheCandidateOne(t *testing.T) {
	r := newRig(t)
	acct, agent, epochA, epochB := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	first := withCandidate(t, revItem(t, acct, agent, "dev", 5, `{"v":5}`, epochA, "https://a.example/mcp"), `{"v":6}`, 30, "https://c.example/mcp")
	if err := r.writer.Load(ctx, first); err != nil {
		t.Fatal(err)
	}
	restored := revItem(t, acct, agent, "dev", 2, `{"v":"restored"}`, epochB, "https://b.example/mcp")
	if err := r.writer.Load(ctx, restored); err != nil {
		t.Fatalf("a new epoch: %v", err)
	}
	p := readPointer(t, r, restored)
	if p.generation != 2 || str(p.revision) != restored.EffectiveRevision || p.candidateRevision != nil ||
		p.revGeneration == nil || *p.revGeneration != 2 || str(p.revEpoch) != epochB {
		t.Fatalf("after the new epoch: %+v", p)
	}
	got, err := r.reader.AdmitSplit(ctx, acct, agent, "dev")
	if err != nil || got.Stable.EffectiveRevision != restored.EffectiveRevision || got.Candidate != nil {
		t.Fatalf("AdmitSplit = %+v, %v", got, err)
	}
	if mark := firstRevision(t, r, restored); mark != first.EffectiveRevision {
		t.Fatalf("the mark changed to %q; it is the first revision for ever", mark)
	}
}

// A writer built before revisions moves the pointer without touching the revision columns; the revision it leaves
// behind is not usable, whether the move keeps the release or names another one.
func TestAnOlderWritersPointerMoveLeavesNoUsableRevision(t *testing.T) {
	for name, sameRelease := range map[string]bool{"the same release": true, "another release": false} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			acct, agent, epoch := uuid.NewString(), uuid.NewString(), uuid.NewString()
			it := revItem(t, acct, agent, "dev", 1, `{"v":1}`, epoch, "https://a.example/mcp")
			if err := r.writer.Load(ctx, it); err != nil {
				t.Fatal(err)
			}
			moved := item(acct, agent, "dev", 2, `{"v":2}`)
			if sameRelease {
				moved = it
				moved.Generation = 2
			}
			oldWriterMove(t, r, moved)
			got, err := r.reader.AdmitSplit(ctx, acct, agent, "dev")
			if err != nil || got.Stable.Generation != 2 {
				t.Fatalf("AdmitSplit = %+v, %v; the moved release serves", got, err)
			}
			if got.Stable.EffectiveRevision != "" || got.RevisionError != nil {
				t.Fatalf("revision %q, error %v; a stale stamp gives no revision and is no error", got.Stable.EffectiveRevision, got.RevisionError)
			}
			if err := r.writer.Probe(ctx, it.Key()); err == nil {
				t.Fatal("Probe passed a pointer whose revision is not usable")
			}
		})
	}
}

// A stored document is hashed again on read and must name the pointer's account, agent, environment and digest. One
// that does not gives no revision and a RevisionError, and the release still serves.
func TestTheReaderRefusesARevisionWhoseDocumentDoesNotHold(t *testing.T) {
	cases := map[string]func(it fleet.Item) fleet.RevisionInput{
		"another account": func(it fleet.Item) fleet.RevisionInput {
			return input(it, func(in *fleet.RevisionInput) { in.AccountID = uuid.NewString() })
		},
		"another agent": func(it fleet.Item) fleet.RevisionInput {
			return input(it, func(in *fleet.RevisionInput) { in.AgentID = uuid.NewString() })
		},
		"another environment": func(it fleet.Item) fleet.RevisionInput {
			return input(it, func(in *fleet.RevisionInput) { in.Environment = "prod" })
		},
		"another digest": func(it fleet.Item) fleet.RevisionInput {
			return input(it, func(in *fleet.RevisionInput) { in.ReleaseDigest = fleet.ReleaseDigest([]byte(`{"v":9}`)) })
		},
	}
	for name, wrong := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			acct, agent, epoch := uuid.NewString(), uuid.NewString(), uuid.NewString()
			it := revItem(t, acct, agent, "dev", 1, `{"v":1}`, epoch, "https://a.example/mcp")
			if err := r.writer.Load(ctx, it); err != nil {
				t.Fatal(err)
			}
			doc, err := fleet.RevisionDocument(wrong(it))
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(doc)
			rev := "sha256:" + hex.EncodeToString(sum[:])
			asSuperuser(t, r,
				statement{`INSERT INTO effective_revisions (account_id, revision, document) VALUES ($1, $2, $3)`, []any{acct, rev, string(doc)}},
				statement{`UPDATE serving_releases SET effective_revision = $2 WHERE account_id = $1`, []any{acct, rev}})
			assertRevisionRefused(t, r, it)
		})
	}
}

func input(it fleet.Item, change func(*fleet.RevisionInput)) fleet.RevisionInput {
	in := fleet.RevisionInput{AccountID: it.AccountID, AgentID: it.AgentID, Environment: it.Environment, ReleaseDigest: it.Digest, Connections: it.Connections}
	change(&in)
	return in
}

func assertRevisionRefused(t *testing.T, r rig, it fleet.Item) {
	t.Helper()
	got, err := r.reader.AdmitSplit(ctx, it.AccountID, it.AgentID, it.Environment)
	if err != nil || got.Stable.ReleaseID != it.ReleaseID {
		t.Fatalf("AdmitSplit = %+v, %v; the release must still serve", got, err)
	}
	if got.Stable.EffectiveRevision != "" || got.RevisionError == nil {
		t.Fatalf("revision %q, error %v; want none and a RevisionError", got.Stable.EffectiveRevision, got.RevisionError)
	}
	if err := r.writer.Probe(ctx, it.Key()); err == nil {
		t.Fatal("Probe passed a revision whose document does not hold")
	}
}

func TestTheReaderRefusesATamperedOrMissingDocument(t *testing.T) {
	t.Run("stable tampered", func(t *testing.T) {
		r := newRig(t)
		it := revItem(t, uuid.NewString(), uuid.NewString(), "dev", 1, `{"v":1}`, uuid.NewString(), "https://a.example/mcp")
		if err := r.writer.Load(ctx, it); err != nil {
			t.Fatal(err)
		}
		asSuperuser(t, r, statement{`UPDATE effective_revisions SET document = replace(document, 'a.example', 'evil.example') WHERE revision = $1`, []any{it.EffectiveRevision}})
		assertRevisionRefused(t, r, it)
	})
	t.Run("stable missing", func(t *testing.T) {
		r := newRig(t)
		it := revItem(t, uuid.NewString(), uuid.NewString(), "dev", 1, `{"v":1}`, uuid.NewString(), "https://a.example/mcp")
		if err := r.writer.Load(ctx, it); err != nil {
			t.Fatal(err)
		}
		asSuperuser(t, r, statement{`DELETE FROM effective_revisions WHERE revision = $1`, []any{it.EffectiveRevision}})
		assertRevisionRefused(t, r, it)
	})
	t.Run("candidate tampered", func(t *testing.T) {
		r := newRig(t)
		it := withCandidate(t, revItem(t, uuid.NewString(), uuid.NewString(), "dev", 1, `{"v":1}`, uuid.NewString(), "https://a.example/mcp"), `{"v":2}`, 50, "https://c.example/mcp")
		if err := r.writer.Load(ctx, it); err != nil {
			t.Fatal(err)
		}
		asSuperuser(t, r, statement{`UPDATE effective_revisions SET document = replace(document, 'c.example', 'evil.example') WHERE revision = $1`, []any{it.Candidate.EffectiveRevision}})
		got, err := r.reader.AdmitSplit(ctx, it.AccountID, it.AgentID, "dev")
		if err != nil || got.Candidate == nil {
			t.Fatalf("AdmitSplit = %+v, %v; the candidate still serves", got, err)
		}
		if got.Stable.EffectiveRevision != it.EffectiveRevision || got.Candidate.EffectiveRevision != "" || got.RevisionError == nil {
			t.Fatalf("stable %q, candidate %q, error %v; want the stable revision only and a RevisionError",
				got.Stable.EffectiveRevision, got.Candidate.EffectiveRevision, got.RevisionError)
		}
		if err := r.writer.Probe(ctx, it.Key()); err == nil {
			t.Fatal("Probe passed a tampered candidate document")
		}
	})
}

// A revision is stored only stamped with the epoch of the control plane; without one the Writer says so and stores
// nothing, so a fleet never reports a revision that was not stored.
func TestAnItemWithARevisionButNoEpochIsAnErrorAndStoresNothing(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	it := revItem(t, acct, agent, "dev", 1, `{"v":1}`, "", "https://a.example/mcp")
	if err := r.writer.Load(ctx, it); err == nil {
		t.Fatal("a revision without an epoch was reported as stored")
	}
	if _, err := r.reader.AdmitSplit(ctx, acct, agent, "dev"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("AdmitSplit = %v, want nothing written", err)
	}
	if n := countDocuments(t, r, acct); n != 0 {
		t.Fatalf("stored documents = %d, want none", n)
	}
	// Against a pointer written without an epoch, at the same generation: an error, never a silent success.
	plain := it
	plain.EffectiveRevision, plain.Connections = "", nil
	if err := r.writer.Load(ctx, plain); err != nil {
		t.Fatal(err)
	}
	if err := r.writer.Load(ctx, it); err == nil {
		t.Fatal("a revision against a pointer without an epoch was reported as stored")
	}
}

// What exists today keeps working: an item without a revision, without an epoch and without a mark.
func TestAnItemWithoutRevisionEpochOrMarkActivatesAsBefore(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	for gen := int64(1); gen <= 2; gen++ {
		it := item(acct, agent, "dev", gen, fmt.Sprintf(`{"v":%d}`, gen))
		if err := r.writer.Load(ctx, it); err != nil {
			t.Fatalf("Load generation %d: %v", gen, err)
		}
		if err := r.writer.Load(ctx, it); err != nil {
			t.Fatalf("repeat of generation %d: %v", gen, err)
		}
		if err := r.writer.Probe(ctx, it.Key()); err != nil {
			t.Fatalf("Probe generation %d: %v", gen, err)
		}
		got, err := r.reader.AdmitSplit(ctx, acct, agent, "dev")
		if err != nil || got.Stable.EffectiveRevision != "" || got.RevisionError != nil {
			t.Fatalf("AdmitSplit = %+v, %v", got, err)
		}
	}
}

// Unload keeps its statement: the revisions stay with the revoked pointer, the mark stays, and a reactivation needs a
// revision again.
func TestUnloadWithAStoredRevisionThenReactivationKeepsTheMark(t *testing.T) {
	r := newRig(t)
	acct, agent, epoch := uuid.NewString(), uuid.NewString(), uuid.NewString()
	it := withCandidate(t, revItem(t, acct, agent, "prod", 1, `{"v":1}`, epoch, "https://a.example/mcp"), `{"v":2}`, 10, "https://c.example/mcp")
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatal(err)
	}
	if err := r.writer.Unload(ctx, it.Key()); err != nil {
		t.Fatalf("Unload with stored revisions: %v", err)
	}
	if _, err := r.reader.AdmitSplit(ctx, acct, agent, "prod"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("AdmitSplit after Unload = %v", err)
	}
	plain := item(acct, agent, "prod", 2, `{"v":3}`)
	plain.ControlEpoch = epoch
	if err := r.writer.Load(ctx, plain); !errors.Is(err, releasestore.ErrRevisionRequired) {
		t.Fatalf("a reactivation without a revision: err = %v, want ErrRevisionRequired", err)
	}
	again := revItem(t, acct, agent, "prod", 2, `{"v":3}`, epoch, "https://b.example/mcp")
	if err := r.writer.Load(ctx, again); err != nil {
		t.Fatalf("a reactivation with a revision: %v", err)
	}
	got, err := r.reader.AdmitSplit(ctx, acct, agent, "prod")
	if err != nil || got.Stable.EffectiveRevision != again.EffectiveRevision || got.Candidate != nil {
		t.Fatalf("AdmitSplit after the reactivation = %+v, %v", got, err)
	}
	if mark := firstRevision(t, r, it); mark != it.EffectiveRevision {
		t.Fatalf("mark = %q, want the first revision %q", mark, it.EffectiveRevision)
	}
}

// snapshotControl serves one snapshot and records the reports.
type snapshotControl struct {
	snap    fleet.Snapshot
	mu      sync.Mutex
	reports []fleet.StatusReport
}

func (c *snapshotControl) WaitRevision(context.Context, int64, time.Duration) (int64, error) {
	return c.snap.Revision, nil
}
func (c *snapshotControl) Snapshot(context.Context) (fleet.Snapshot, error) { return c.snap, nil }
func (c *snapshotControl) ReportStatus(_ context.Context, reports []fleet.StatusReport) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reports = append(c.reports, reports...)
	return nil
}
func (c *snapshotControl) ReportPools(context.Context, []fleet.PoolStatus) error { return nil }

func (c *snapshotControl) last(t *testing.T) fleet.StatusReport {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.reports) == 0 {
		t.Fatal("nothing was reported")
	}
	return c.reports[len(c.reports)-1]
}

// The fleet agent reports a revision once the Writer stores it, and none when it could not be stored.
func TestTheFleetReportsTheRevisionTheWriterStored(t *testing.T) {
	r := newRig(t)
	if _, err := fleet.New(&snapshotControl{}, r.writer, nil, nil, fleet.Options{}); err == nil {
		t.Fatal("the Writer stores revisions, so an agent over it needs the marks")
	}
	for name, epoch := range map[string]string{"with an epoch": uuid.NewString(), "without an epoch": ""} {
		t.Run(name, func(t *testing.T) {
			it := revItem(t, uuid.NewString(), uuid.NewString(), "dev", 1, `{"v":1}`, "", "https://a.example/mcp")
			snap := fleet.Snapshot{FleetID: "f1", Revision: 1, Items: []fleet.Item{it}, ControlEpoch: epoch}
			snap.Digest = snap.ComputeDigest()
			c := &snapshotControl{snap: snap}
			a, err := fleet.New(c, r.writer, nil, nil, fleet.Options{Marks: r.writer, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
			if err != nil {
				t.Fatal(err)
			}
			if err := a.Reconcile(ctx); err != nil {
				t.Fatalf("Reconcile: %v", err)
			}
			st := c.last(t)
			if epoch == "" {
				if st.Phase != "Degraded" || st.EffectiveRevision != "" {
					t.Fatalf("status = %+v; a revision that could not be stored is never reported", st)
				}
				return
			}
			if st.Phase != "Ready" || st.EffectiveRevision != it.EffectiveRevision {
				t.Fatalf("status = %+v; want Ready with the stored revision %s", st, it.EffectiveRevision)
			}
		})
	}
}
