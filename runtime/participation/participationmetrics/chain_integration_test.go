//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationmetrics

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/runtime/participation"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

// goneMedia is a media server that is gone for good.
type goneMedia struct{}

var errGone = errors.New("the media server is gone")

func (goneMedia) Remove(context.Context, string) error         { return errGone }
func (goneMedia) Exists(context.Context, string) (bool, error) { return false, errGone }

// The whole chain on PostgreSQL: a process stops while its assistant is in a call, the media server is gone for good, the real sweep
// tries, and an operator writes the activation off. Only the media server is not real.
func TestTheMetricsFollowALeftoverUntilItIsWrittenOff(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	schema := pgtest.NewDatabase(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	exec := func(query string) {
		t.Helper()
		if _, err := admin.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE robotelos_participation_store SET epoch = gen_random_uuid(), rotated_at = now() - interval '1 day'`)
	as := func(role string) string { return pgtest.WithParams(t, schema.Admin, "options", "-c role="+role) }
	store, err := participationstore.New(pgtest.OpenDB(t, as("robotelos_participation"), 8), participationstore.Timing{
		Lease: 5 * time.Second, Margin: time.Second, Command: time.Second, Settle: 300 * time.Millisecond, LockTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	finder, err := participationstore.NewFinder(pgtest.OpenDB(t, as("robotelos_participation_sweeper"), 2))
	if err != nil {
		t.Fatal(err)
	}

	o := obstest.New(t)
	m, err := New(o.Providers.Meter)
	if err != nil {
		t.Fatal(err)
	}
	s := &setup{t: t, o: o, m: m}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	stop, err := m.Watch(finder, log)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	}()
	// want reads the gauges once. The age is wanted above zero exactly when something is closing.
	want := func(when string, reserved, closing, writtenOff int64) {
		t.Helper()
		states := s.states()
		if len(states) != 4 || states["reserved"] != reserved || states["active"] != 0 || states["closing"] != closing || states["written_off"] != writtenOff {
			t.Fatalf("%s: %v", when, states)
		}
		if age, ok := s.age(); !ok || (age > 0) != (closing > 0) {
			t.Fatalf("%s: the oldest closing activation has the age %v, %v", when, age, ok)
		}
	}

	want("an empty database", 0, 0, 0)
	key := participationstore.Key{Account: "account-secret", Call: "call-" + rand.Text(), Generation: 1}
	own, _, err := store.Claim(ctx, key, "stopped")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Reserve(ctx, own, participationstore.Request{
		ID: "old", Principal: "principal-secret", Other: "other-secret", Agent: "agent", Audience: "both people", Grant: "grant-secret",
		ConsentRevision: 1, Permission: time.Minute, Provider: "media", Resource: "rbt-test-" + key.Call,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Begin(ctx, own, "old", participationstore.Create); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE robotelos_participation_calls SET lease_until = clock_timestamp() - interval '1 second'`)
	want("the owner is dead and no sweep runs, so nothing says that it is stuck", 1, 0, 0) // the documented limit

	sweeper, err := participation.NewSweeper(participation.SweepConfig{
		Store: store, Finder: finder, Owner: "sweeper", Installation: "test", Provider: "media", Inventory: goneMedia{},
		Renew: time.Second, Every: time.Second, Parallel: 1, Attempt: store.LongestWait() + 5100*time.Millisecond,
		RetryFirst: time.Second, RetryMost: time.Minute, Metrics: m.Sweep(), Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	sweeping, cancel := context.WithCancel(context.WithoutCancel(ctx))
	ran := make(chan error, 1)
	go func() { ran <- sweeper.Run(sweeping) }()
	end := func() {
		cancel()
		if err := <-ran; err != nil {
			t.Error(err)
		}
	}
	const visits = "robotelos.participation.sweep.visits"
	func() {
		defer end()
		wait.Eventually(t, "a try of the sweep that failed", time.Minute, func() bool { return o.Count(visits, "robotelos.outcome", "failed") > 0 })
	}()
	want("the sweep has tried", 0, 1, 0)
	if n := o.Count("robotelos.participation.sweep.looks", "robotelos.result", "ok"); n == 0 {
		t.Error("no look of the sweep was counted")
	}
	if n := o.Count(visits, "robotelos.outcome", "cleaned"); n != 0 {
		t.Errorf("%d visits are counted as cleaned", n)
	}

	name, password := "jane_op_"+strings.ToLower(rand.Text()), rand.Text()
	exec("CREATE ROLE " + name + " LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD '" + password + "' IN ROLE robotelos_participation_operator")
	t.Cleanup(func() {
		for _, q := range []string{"DROP OWNED BY " + name, "DROP ROLE " + name} {
			if _, err := admin.ExecContext(context.WithoutCancel(ctx), q); err != nil {
				t.Errorf("%s: %v", q, err)
			}
		}
	})
	u, err := url.Parse(schema.Admin)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, password)
	operator, err := participationstore.NewOperator(pgtest.OpenDB(t, u.String(), 2))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := operator.WriteOff(ctx, participationstore.WriteOff{Key: key, ActivationID: "old", Operator: "Jane Operator", Reason: "gone for good"}); err != nil {
		t.Fatal(err)
	}
	want("written off", 0, 0, 1)
	if ok, failed := o.Count("robotelos.participation.reads", "robotelos.result", "ok"), o.Count("robotelos.participation.reads", "robotelos.result", "error"); ok == 0 || failed != 0 {
		t.Errorf("%d good and %d failed reads", ok, failed)
	}
}
