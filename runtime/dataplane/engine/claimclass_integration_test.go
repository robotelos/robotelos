//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

// classRig holds runs of both classes in one schema, each with a due time the test sets; the model fails, so a claimed run pauses
// for its retry and is not claimed again during the test.
type classRig struct {
	t     *testing.T
	ctx   context.Context
	admin *sql.DB
	sch   pgtest.Schema
	app   *sql.DB
}

func newClassRig(t *testing.T) *classRig {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	return &classRig{t: t, ctx: ctx, sch: sch, admin: pgtest.OpenDB(t, sch.Admin, 2), app: pgtest.OpenDB(t, sch.App, 2)}
}

// run submits a run of the class, due ago before now.
func (r *classRig) run(name, class string, ago time.Duration) string {
	r.t.Helper()
	id, _, err := Submit(r.ctx, r.app, Request{
		AccountID: "acct_1", ConversationID: "conv_" + name, TriggerEventID: "evt_" + name, Text: "do " + name, Class: class,
	})
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_runs SET wake_at = now() - make_interval(secs => $2) WHERE run_id = $1`,
		id, ago.Seconds()); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *classRig) engine(owner string) *Engine {
	r.t.Helper()
	e, err := New(Config{
		DB: pgtest.OpenDB(r.t, r.sch.Engine, 4), Owner: owner, Model: staleModel{}, Policy: staleAllow{}, Catalog: staleCatalog{},
		Progress: ProgressPolicy{Off: true},
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return e
}

func (r *classRig) epoch(id string) int {
	r.t.Helper()
	var n int
	if err := r.admin.QueryRowContext(r.ctx, `SELECT epoch FROM robotelos_engine_runs WHERE run_id = $1`, id).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// claimOne claims and processes one run and reports which of ids it was.
func (r *classRig) claimOne(e *Engine, ids ...string) string {
	r.t.Helper()
	before := make([]int, len(ids))
	for i, id := range ids {
		before[i] = r.epoch(id)
	}
	if _, err := e.RunOnce(r.ctx); err != nil {
		r.t.Fatal(err)
	}
	claimed := ""
	for i, id := range ids {
		if r.epoch(id) != before[i] {
			if claimed != "" {
				r.t.Fatalf("one claim took %s and %s", claimed, id)
			}
			claimed = id
		}
	}
	return claimed
}

// A due interactive run is claimed before a due background run that is due earlier, and the background run is claimed next.
func TestADueInteractiveRunIsClaimedBeforeABackgroundRun(t *testing.T) {
	r := newClassRig(t)
	bg := r.run("bg", ClassBackground, 5*time.Second)
	person := r.run("person", ClassInteractive, time.Second)
	e := r.engine("engine-A")
	if got := r.claimOne(e, bg, person); got != person {
		t.Fatalf("the first claim took %q, want the interactive run %s", got, person)
	}
	if got := r.claimOne(e, bg, person); got != bg {
		t.Fatalf("the second claim took %q, want the background run %s", got, bg)
	}
}

// A background run that has been due longer than the bound is claimed by its due time, even while interactive runs are due.
func TestABackgroundRunIsClaimedWithinTheFairnessBound(t *testing.T) {
	r := newClassRig(t)
	bg := r.run("bg", ClassBackground, DefaultBackgroundWait+5*time.Second)
	person := r.run("person", ClassInteractive, time.Second)
	if got := r.claimOne(r.engine("engine-A"), bg, person); got != bg {
		t.Fatalf("the first claim took %q, want the background run past its bound %s", got, bg)
	}
}

// With only background runs due, they are claimed in due-time order as before.
func TestBackgroundRunsAloneAreClaimedByDueTime(t *testing.T) {
	r := newClassRig(t)
	later := r.run("later", ClassBackground, time.Second)
	earlier := r.run("earlier", ClassBackground, 3*time.Second)
	e := r.engine("engine-A")
	if got := r.claimOne(e, later, earlier); got != earlier {
		t.Fatalf("the first claim took %q, want the earlier run %s", got, earlier)
	}
	if got := r.claimOne(e, later, earlier); got != later {
		t.Fatalf("the second claim took %q, want %s", got, later)
	}
}

// Eight workers claim a mix of both classes at once: every run is claimed exactly once.
func TestEightWorkersClaimEveryRunOfBothClassesOnce(t *testing.T) {
	r := newClassRig(t)
	var ids []string
	for i := range 12 {
		class := ClassInteractive
		if i%2 == 0 {
			class = ClassBackground
		}
		ids = append(ids, r.run("mix"+strconv.Itoa(i), class, time.Duration(i)*time.Second))
	}
	var wg sync.WaitGroup
	for w := range 8 {
		e := r.engine("engine-" + strconv.Itoa(w))
		wg.Go(func() {
			for {
				worked, err := e.RunOnce(r.ctx)
				if err != nil {
					t.Error(err)
					return
				}
				if !worked {
					return
				}
			}
		})
	}
	wg.Wait()
	for _, id := range ids {
		if n := r.epoch(id); n != 1 {
			t.Errorf("run %s was claimed %d times, want once", id, n)
		}
	}
}

// Submit refuses a class outside the closed set.
func TestSubmitRefusesAnUnknownClass(t *testing.T) {
	r := newClassRig(t)
	if _, _, err := Submit(r.ctx, r.app, Request{AccountID: "acct_1", ConversationID: "c", TriggerEventID: "e", Text: "x", Class: "batch"}); err == nil {
		t.Fatal("a request of an unknown class was accepted")
	}
}
