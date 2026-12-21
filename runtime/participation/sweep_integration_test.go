//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/voice/participation"
)

// finder is on a connection of its own, as the role that only reads.
func (b *base) finder() *participationstore.Finder {
	b.t.Helper()
	url := pgtest.WithParams(b.t, b.url, "options", "-c role=robotelos_participation_sweeper")
	f, err := participationstore.NewFinder(pgtest.OpenDB(b.t, url, 2))
	if err != nil {
		b.t.Fatal(err)
	}
	return f
}

// sweeps runs a sweeper with the lab values and returns what ends it. The end of the test ends it too.
func (b *base) sweeps(store *participationstore.Store, inventory participation.ResourceInventory) (stop func()) {
	b.t.Helper()
	l := &logs{}
	config := sweepConfig(nil, l)
	config.Store, config.Finder, config.Inventory = store, b.finder(), inventory
	config.Log = slog.New(slog.NewTextHandler(l, nil))
	s, err := NewSweeper(config)
	if err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(b.t.Context()))
	ran := make(chan error, 1)
	go func() { ran <- s.Run(ctx) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-ran:
			if err != nil {
				b.t.Error(err)
			}
		case <-time.After(time.Minute):
			b.t.Error("Run does not return within a minute after the end of its context")
		}
		noSecret(b.t, "the log", l.String())
	}
	b.t.Cleanup(stop)
	return stop
}

func (b *base) count(query string, args ...any) (n int) {
	b.t.Helper()
	if err := b.admin.QueryRowContext(b.t.Context(), query, args...).Scan(&n); err != nil {
		b.t.Fatalf("%s: %v", query, err)
	}
	return n
}

// rows is the content of both tables, to show that nothing was written.
func (b *base) rows() (all string) {
	b.t.Helper()
	if err := b.admin.QueryRowContext(b.t.Context(), `
		SELECT (SELECT string_agg(c::text, E'\n' ORDER BY c::text) FROM robotelos_participation_calls c) || E'\n' ||
		       (SELECT string_agg(p::text, E'\n' ORDER BY p::text) FROM robotelos_participations p)`).Scan(&all); err != nil {
		b.t.Fatal(err)
	}
	return all
}

// strand leaves a call behind as a stopped owner does: an assistant was created, and nobody renews the lease.
func (b *base) strand(store *participationstore.Store, key participationstore.Key, p *provider) (resource string) {
	b.t.Helper()
	ctx := b.t.Context()
	own, _, err := store.Claim(ctx, key, "stopped")
	if err != nil {
		b.t.Fatal(err)
	}
	resource = fmt.Sprintf("rbt-test-%s-%d", key.Call, len(key.Account))
	if _, _, err := store.Reserve(ctx, own, participationstore.Request{
		ID: "old", Principal: "principal-secret", Other: "other-secret", Agent: "agent", Audience: "both people", Grant: "grant-secret",
		ConsentRevision: 1, Permission: time.Minute, Provider: "media", Resource: resource,
	}); err != nil {
		b.t.Fatal(err)
	}
	if _, err := store.Begin(ctx, own, "old", participationstore.Create); err != nil {
		b.t.Fatal(err)
	}
	p.set(resource, true)
	return resource
}

const notEnded = `SELECT count(*) FROM robotelos_participations WHERE state <> 'ended'`

// The acceptance of issue #533: two processes sweep at once, and a second sweep over the same calls changes nothing.
func TestTwoSweepersCleanEachCallUpOnce(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	store, media := b.open(b.url), newProvider()
	media.set("person", true)
	var resources []string
	for n := range 40 {
		key := callNumber(n / 2)
		key.Account += []string{"", "-two"}[n%2] // the same call in two accounts
		resources = append(resources, b.strand(store, key, media))
	}
	stopOne, stopTwo := b.sweeps(b.open(b.url), media), b.sweeps(b.open(b.url), media)
	wait.Eventually(t, "the end of every activation and no owner", time.Minute, func() bool {
		return b.count(notEnded) == 0 && b.count(`SELECT count(*) FROM robotelos_participation_calls WHERE owner <> ''`) == 0
	})
	stopOne()
	stopTwo()
	// Each try is counted before its cleanup, and only while something is open. So one check means that one try found the activation open,
	// and that this one ended it. The epoch can be higher than 2: a sweeper claims on an old answer of the finder, after the other one
	// has cleaned the call up and given it back. Such a claim finds nothing, and TestAClaimAfterAnotherSweeperHasCleanedUpFindsNothing
	// shows that it sends nothing.
	if n := b.count(`SELECT count(*) FROM robotelos_participations WHERE checks = 1 AND ended_at >= settle_after`); n != 40 {
		t.Errorf("%d of 40 activations were tried once and ended after their settle time", n)
	}
	if n := b.count(`SELECT count(*) FROM robotelos_participation_calls WHERE epoch >= 2`); n != 40 {
		t.Errorf("%d of 40 calls were taken over", n)
	}
	removed := map[string]int{}
	for _, c := range media.asked("remove") {
		removed[c.id]++
	}
	for _, resource := range resources {
		if media.has(resource) || removed[resource] != 1 {
			t.Errorf("%s is there: %t, after %d removals, want one", resource, media.has(resource), removed[resource])
		}
	}

	before, asked := b.rows(), len(media.asked(""))
	stop := b.sweeps(store, media)
	time.Sleep(3 * time.Second) // three looks
	stop()
	if b.rows() != before || len(media.asked("")) != asked {
		t.Error("the second sweep changed something")
	}
	for _, c := range media.asked("") {
		if !slices.Contains(resources, c.id) {
			t.Errorf("%s of %s", c.op, c.id)
		}
	}
	if !media.has("person") {
		t.Error("a person is gone")
	}
}

// The backup can be older than the last command, so a call of the older life waits for the longest time of the store.
func TestTheSweepAfterARestoreWaitsLonger(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	store, media := b.open(b.url), newProvider()
	resource := b.strand(store, newKey(), media)
	// Without this the lease would hide the wait: both are about as long.
	if _, err := b.admin.ExecContext(t.Context(),
		`UPDATE robotelos_participation_calls SET lease_until = clock_timestamp() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	b.rotatedAt("clock_timestamp()")
	b.sweeps(store, media)
	wait.Eventually(t, "the end of the activation", time.Minute, func() bool { return b.count(notEnded) == 0 })
	if n := b.count(`
		SELECT count(*) FROM robotelos_participations p, robotelos_participation_store s
		 WHERE p.ended_at >= s.rotated_at + $1 * interval '1 microsecond' AND p.observed = 'absent'`, store.LongestWait().Microseconds()); n != 1 {
		t.Errorf("the activation ended before %v had passed after the restore", store.LongestWait())
	}
	if media.has(resource) {
		t.Error("the assistant is still there")
	}
}

// swept waits for the sweep after the child was killed, and compares what the media server saw with the rules.
func (c *stoppedCall) swept(resource string) {
	c.t.Helper()
	c.b.sweeps(c.b.openWith(c.b.url, labTiming), newMediaClient(c.media.url, replacementName))
	wait.Eventually(c.t, "the end of the activation and no owner", processWait, func() bool {
		return c.b.count(notEnded) == 0 && c.b.count(`SELECT count(*) FROM robotelos_participation_calls WHERE owner <> ''`) == 0
	})
	requests, _ := c.media.log()
	removed, looked := false, false
	earliest := c.goTime.Add(labTiming.Command + labTiming.Settle)
	for _, r := range requests {
		look := r.op == "look" && r.caller == childCaller // of its own invitation; it names no resource
		if r.name != resource && !look {
			c.t.Errorf("a request for something else: %+v", r)
		}
		if r.caller != replacementName {
			continue
		}
		switch r.op {
		case "remove":
			removed = true
		case "exists":
			looked = true
			if r.at.Before(earliest) {
				c.t.Errorf("a look %v after the go, before the command time and the settle time", r.at.Sub(c.goTime))
			}
		default:
			c.t.Errorf("the sweep sent %s", r.op)
		}
	}
	if !removed || !looked || c.media.has(resource) || !c.media.has(c.human) {
		c.t.Errorf("removed: %t, looked: %t, the assistant is there: %t, the person: %t", removed, looked, c.media.has(resource),
			c.media.has(c.human))
	}
	if old := c.old(); old.State != participationstore.StateEnded || old.Observed != participationstore.Absent {
		c.t.Errorf("the activation is %s, observed %s", old.State, old.Observed)
	}
}

// The owner process is killed, and nobody invites again. Only the sweep cleans up.
func TestTheSweepCleansUpAfterAKilledProcess(t *testing.T) {
	t.Parallel()
	for name, mode := range map[string]string{
		"after the create was written down and before it was sent": modeBeforeCreate,
		"after the create":       modeAfterCreate,
		"while its removal runs": modeInRemoval,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newStoppedCall(t, mode)
			switch mode {
			case modeBeforeCreate:
				c.child.Expect(t, "CREATE-HELD", processWait)
			case modeAfterCreate:
				c.child.Expect(t, "CREATED", processWait)
			case modeInRemoval:
				c.media.holdRemovals(childCaller)
				c.child.Expect(t, "ACTIVE", processWait)
				c.send("remove")
				select {
				case <-c.media.held:
				case <-time.After(processWait):
					t.Fatal("no removal reached the media server")
				}
			}
			resource := c.old().Resource
			c.kill()
			if there := c.media.has(resource); there != (mode != modeBeforeCreate) {
				t.Fatalf("the assistant is there: %t: the test did not prepare what it names", there)
			}
			c.swept(resource)
		})
	}
}
