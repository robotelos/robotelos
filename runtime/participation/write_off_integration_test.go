//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/voice/participation"
)

// Issue #533, part 3: an operator writes off an activation whose assistant nobody can prove gone, because the media server never
// answers. These tests run the real engine against PostgreSQL and show what the write-off does to the processes around it.

const (
	operatorGroup = "robotelos_participation_operator"
	offReason     = "the media server is gone for good"
)

// silentUntil makes the media server ignore every request until answers is set: nothing takes effect, and nobody answers.
func silentUntil(p *provider, answers *atomic.Bool) {
	p.plan = func(context.Context, string, string) fate { return fate{lost: !answers.Load()} }
}

// operator makes a login of its own in the operator group, and drops it at the end. An administrator with SET ROLE is refused on
// purpose, so the login of the record would name nobody.
func (b *base) operator() (*participationstore.Operator, string) {
	b.t.Helper()
	ctx := b.t.Context()
	name, password := "jane_op_"+strings.ToLower(rand.Text()), rand.Text()
	if _, err := b.admin.ExecContext(ctx, "CREATE ROLE "+name+" LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD '"+password+"' IN ROLE "+operatorGroup); err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() {
		for _, q := range []string{"DROP OWNED BY " + name, "DROP ROLE " + name} {
			if _, err := b.admin.ExecContext(context.WithoutCancel(ctx), q); err != nil {
				b.t.Errorf("%s: %v", q, err)
			}
		}
	})
	u, err := url.Parse(b.url)
	if err != nil {
		b.t.Fatal(err)
	}
	q := u.Query()
	q.Del("options") // the role of the controller
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	u.User = url.UserPassword(name, password)
	o, err := participationstore.NewOperator(pgtest.OpenDB(b.t, u.String(), 2))
	if err != nil {
		b.t.Fatal(err)
	}
	return o, name
}

// state is the state of one activation, as the administrator sees it.
func (b *base) state(key participationstore.Key, id string) (state string) {
	b.t.Helper()
	if err := b.admin.QueryRowContext(b.t.Context(), `
		SELECT state FROM robotelos_participations WHERE account_id = $1 AND call_id = $2 AND generation = $3 AND activation_id = $4`,
		key.Account, key.Call, key.Generation, id).Scan(&state); err != nil {
		b.t.Fatal(err)
	}
	return state
}

// closingAndSettled waits until the activation is closing and no create or attach can still arrive.
func (b *base) closingAndSettled(key participationstore.Key, id string) {
	b.t.Helper()
	wait.Eventually(b.t, "a closing activation after its settle time", time.Minute, func() bool {
		var ready bool
		if err := b.admin.QueryRowContext(b.t.Context(), `
			SELECT state = 'closing' AND settle_after <= clock_timestamp() FROM robotelos_participations
			 WHERE account_id = $1 AND call_id = $2 AND generation = $3 AND activation_id = $4`,
			key.Account, key.Call, key.Generation, id).Scan(&ready); err != nil {
			b.t.Fatal(err)
		}
		return ready
	})
}

// renewed waits until the owner of the call has renewed its lease at least once since the first look at it.
func (b *base) renewed(key participationstore.Key) {
	b.t.Helper()
	var first time.Time
	wait.Eventually(b.t, "a renewal of the lease", time.Minute, func() bool {
		var until time.Time
		if err := b.admin.QueryRowContext(b.t.Context(), `
			SELECT lease_until FROM robotelos_participation_calls WHERE account_id = $1 AND call_id = $2 AND generation = $3`,
			key.Account, key.Call, key.Generation).Scan(&until); err != nil {
			b.t.Fatal(err)
		}
		if first.IsZero() {
			first = until
		}
		return until.Sub(first) >= realRenew
	})
}

// writeOff writes the activation off as the operator, and checks the record.
func (b *base) writeOff(o *participationstore.Operator, login string, key participationstore.Key, id string) {
	b.t.Helper()
	rec, err := o.WriteOff(b.t.Context(), participationstore.WriteOff{Key: key, ActivationID: id, Operator: "Jane Operator", Reason: offReason})
	if err != nil || rec.Already || rec.Login != login || rec.Operator != "Jane Operator" || rec.Reason != offReason {
		b.t.Fatalf("write off: %+v, %v", rec, err)
	}
	if state := b.state(key, id); state != participationstore.StateWrittenOff {
		b.t.Fatalf("the activation is %s", state)
	}
}

// The owner stopped and the media server never answers, so the sweep leaves the activation closing for ever. After the write-off the
// sweep does not look at the call any more, an owner that found the leftover lets go of the call, a new assistant stays out, and the
// search removes the resource once the media server answers.
func TestAWrittenOffLeftoverLeavesTheSweepAndTheSearchRemovesItsResource(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	store, key, media := b.open(b.url), newKey(), newProvider()
	var answers atomic.Bool
	silentUntil(media, &answers)
	resource := b.strand(store, key, media)
	otherKey := newKey()
	other := b.strand(store, otherKey, media) // nobody touches this call: what the sweep and the search still have to see
	if _, err := b.admin.ExecContext(t.Context(), `UPDATE robotelos_participation_calls SET lease_until = clock_timestamp() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	operator, login := b.operator()

	owner := started(t, store, key, media)
	b.closingAndSettled(key, "old")
	wait.Eventually(t, "a removal on its way to the media server", time.Minute, func() bool { return len(media.asked("remove")) > 0 })
	if err := owner.Release(t.Context()); !errors.Is(err, participation.ErrBusy) {
		t.Fatalf("release of a call with a closing activation: %v", err)
	}

	b.writeOff(operator, login, key, "old")
	if err := owner.Release(t.Context()); err != nil {
		t.Fatalf("release of a call with a written-off activation: %v", err)
	}
	select {
	case <-owner.stopped: // the removal that was running ended with it
	default:
		t.Error("a goroutine of the owner is left after Release")
	}

	stranded, err := b.finder().Stranded(t.Context(), "media", "rbt-test-", participationstore.MostStranded)
	if err != nil || len(stranded) != 1 || stranded[0] != otherKey {
		t.Fatalf("the sweep finds %v, %v: want only the call that was not written off", stranded, err)
	}

	removals := len(media.asked("remove")) // nobody of the first owner is left to send one
	second := started(t, store, key, media)
	if _, err := second.reserve("new"); !errors.Is(err, participation.ErrBusy) {
		t.Fatalf("a new assistant in a call with a written-off activation: %v", err)
	}
	b.renewed(key) // the second owner has looked at the open activations again
	if n := len(media.asked("remove")); n != removals {
		t.Errorf("the second owner sent %d removals for a written-off activation", n-removals)
	}
	if state := b.state(key, "old"); state != participationstore.StateWrittenOff {
		t.Fatalf("the activation is %s", state)
	}

	answers.Store(true)
	search, err := NewLeftovers(LeftoversConfig{
		Finder: b.finder(), Media: media, Installation: "test", Every: time.Second, Settle: 500 * time.Millisecond, Parallel: 2, Metrics: &metricsRecorder{},
		Log: slog.New(slog.NewTextHandler(&logs{}, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	ran := make(chan error, 1)
	go func() { ran <- search.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-ran; err != nil {
			t.Error(err)
		}
	}()
	wait.Eventually(t, "the removal of the resource of the written-off activation", time.Minute, func() bool { return !media.has(resource) })
	select {
	case <-search.Searched():
	case <-time.After(time.Minute):
		t.Fatal("the search did not finish its two looks")
	}
	if !media.has(other) {
		t.Error("the search removed the resource of an activation that is still open")
	}
	if state := b.state(key, "old"); state != participationstore.StateWrittenOff {
		t.Errorf("the search changed the activation to %s", state)
	}
}

// The process that runs the assistant: its permission ends, the media server does not answer, and the operator writes the activation
// off. The audio stays closed, and the process takes the assistant out as soon as the media server answers, until its call ends. The
// write-off never counts as proof, so Keep says so at the end, and the call stays blocked for a new assistant.
func TestAWrittenOffLiveActivationStaysClosedAndIsStillRemovedWhenTheMediaServerAnswers(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	store, key, media := b.open(b.url), newKey(), newProvider()
	media.join("bridge", "person")
	var answers atomic.Bool
	answers.Store(true)
	silentUntil(media, &answers)
	operator, login := b.operator()

	p := started(t, store, key, media)
	v := newVisit(p)
	a, fresh, err := v.request("one")
	if err != nil || !fresh {
		t.Fatalf("reserve: fresh %t, %v", fresh, err)
	}
	var denied atomic.Bool
	kept := make(chan error, 1)
	keepCtx, stopKeeping := context.WithCancel(t.Context())
	defer stopKeeping()
	go func() {
		kept <- participation.Keep(keepCtx, a, participation.KeepConfig{
			Authority: func(context.Context, participation.Request) error {
				if denied.Load() {
					return participation.ErrDenied
				}
				return nil
			},
			Inventory: media, Renew: time.Second, RemoveLimit: 8 * time.Second,
		})
	}()
	p.ok("announce", a.ConfirmAnnouncement())
	p.ok("create", a.AllocateResource(t.Context(), media, media.create))
	mediaCtx, err := a.AttachMedia(t.Context(), "bridge", media)
	p.ok("attach", err)
	audio := a.GuardAudio(&speaker{})
	if err := audio.Play(nil); err != nil {
		t.Fatalf("the audio of a permitted assistant: %v", err)
	}

	answers.Store(false)
	denied.Store(true)
	wait.Eventually(t, "the end of the audio", time.Minute, func() bool { return audio.Play(nil) != nil && mediaCtx.Err() != nil })
	b.closingAndSettled(key, "one")
	b.writeOff(operator, login, key, "one")
	if audio.Play(nil) == nil {
		t.Error("the audio opened after the write-off")
	}

	removals := len(media.asked("remove"))
	answers.Store(true)
	wait.Eventually(t, "a removal after the media server answers", time.Minute, func() bool {
		return len(media.asked("remove")) > removals && !media.has(a.ResourceID())
	})
	if state := b.state(key, "one"); state != participationstore.StateWrittenOff {
		t.Errorf("the activation is %s", state)
	}
	if audio.Play(nil) == nil {
		t.Error("the audio opened when the media server answered")
	}

	stopKeeping() // the call ends
	select {
	case err := <-kept:
		if !errors.Is(err, participation.ErrCleanupUnconfirmed) {
			t.Errorf("Keep after the end of its call: %v", err)
		}
	case <-time.After(time.Minute):
		t.Fatal("Keep did not return after the end of its call")
	}
	if state := b.state(key, "one"); state != participationstore.StateWrittenOff {
		t.Errorf("the activation is %s", state)
	}
	if err := p.Release(t.Context()); err != nil {
		t.Fatalf("release of a call with a written-off activation: %v", err)
	}
	if state := b.state(key, "one"); state != participationstore.StateWrittenOff {
		t.Errorf("the activation is %s", state)
	}
}
