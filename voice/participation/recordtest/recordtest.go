// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package recordtest holds the rules that every [participation.Record] has to keep, as cases. Only tests import it.
//
// What the cases do not find: what is left after the end of the process, a second owner of the call, a lease, and an
// AudioAllowed that is slow without waiting for another method.
package recordtest

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/participation"
)

// Fixture is a new record of a call without any activation.
type Fixture struct {
	Record participation.Record
	// Scope is the one of the call.
	Scope participation.Scope
	// Timing is the one of the record. A command takes at least some 100 ms when the clock is a real one.
	Timing participation.Timing
	// Wait lets this much time pass on the clock of the record.
	Wait func(time.Duration)
}

// Run runs every case as a subtest. each makes the fixture of one case and calls check with it, in virtual time if it
// likes.
func Run(t *testing.T, each func(t *testing.T, check func(t *testing.T, f Fixture))) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			each(t, func(t *testing.T, f Fixture) {
				t.Helper()
				if err := run(t.Context(), f, c); err != nil {
					t.Error(err)
				}
			})
		})
	}
}

type recordCase struct {
	name string
	run  func(*visit)
}

var cases = []recordCase{
	{"a-request-is-stored-once", storedOnce},
	{"one-open-activation", oneOpen},
	{"an-unknown-activation-is-an-error", unknown},
	{"a-command-has-a-permit-with-an-end", permitEnds},
	{"commands-in-order", inOrder},
	{"nothing-follows-an-unclear-command", afterUnclear},
	{"a-refused-create-waits-for-the-settle-time", afterRefusal},
	{"unused-ends-without-a-look", unused},
	{"gone-only-after-the-settle-time-and-a-look", goneAfterLook},
	{"the-last-command-counts", lastCommand},
	{"closed-is-for-good", closedForGood},
	{"the-permission-ends", permissionEnds},
	{"a-renewed-permission-goes-on", renewed},
	{"a-renewal-never-shortens", neverShorter},
	{"a-renewal-brings-nothing-back", nothingBack},
	{"a-refused-renewal-closes-the-audio", refusedRenewal},
	{"an-ended-context-returns", endedContext},
}

func run(ctx context.Context, f Fixture, c recordCase) error {
	v := &visit{Fixture: f, ctx: ctx, entry: participation.Entry{
		ID: rand.Text(), ResourceID: "rbt-test-" + rand.Text(), Scope: f.Scope, Grant: "grant", ConsentRevision: 2, Permission: time.Minute,
	}}
	c.run(v)
	return errors.Join(v.failures...)
}

// visit is one case on one record. A failure does not stop it.
type visit struct {
	Fixture
	ctx      context.Context
	entry    participation.Entry
	failures []error
}

func (v *visit) failf(format string, args ...any) {
	v.failures = append(v.failures, fmt.Errorf(format, args...))
}

func (v *visit) ok(what string, err error) {
	if err != nil {
		v.failf("%s: %w", what, err)
	}
}

// refused wants an error, and this one if it is named.
func (v *visit) refused(what string, err, want error) {
	switch {
	case err == nil:
		v.failf("%s: no error", what)
	case want != nil && !errors.Is(err, want):
		v.failf("%s: got error %w, want %w", what, err, want)
	}
}

func (v *visit) reserve() participation.Stored {
	stored, err := v.Record.Reserve(v.ctx, v.entry)
	v.ok("reserve", err)
	return stored
}

func (v *visit) begin(op participation.Operation) error {
	_, err := v.Record.Begin(v.ctx, v.entry.ID, op)
	return err
}

func (v *visit) finish(op participation.Operation, outcome participation.Outcome) error {
	return v.Record.Finish(v.ctx, v.entry.ID, op, outcome)
}

// command begins and finishes one.
func (v *visit) command(op participation.Operation, outcome participation.Outcome) {
	v.ok("begin "+string(op), v.begin(op))
	v.ok("finish "+string(op), v.finish(op, outcome))
}

// renew asks for this permission from now on.
func (v *visit) renew(permission time.Duration) (end time.Time, err error) {
	return v.Record.RenewPermission(v.ctx, v.entry.ID, permission)
}

func (v *visit) activate() error     { return v.Record.Activate(v.ctx, v.entry.ID) }
func (v *visit) closeActivation()    { v.ok("close", v.Record.Close(v.ctx, v.entry.ID)) }
func (v *visit) audioAllowed() bool  { return v.Record.AudioAllowed(time.Now()) }
func (v *visit) next() (bool, error) { return v.reserveOther(v.entry) }

// reserveOther asks with a new ID.
func (v *visit) reserveOther(e participation.Entry) (bool, error) {
	e.ID, e.ResourceID = rand.Text(), "rbt-test-"+rand.Text()
	stored, err := v.Record.Reserve(v.ctx, e)
	return stored.Fresh, err
}

// confirm asks whether the resource is gone, with this answer of the provider, and returns how often the provider was asked.
func (v *visit) confirm(present bool, answer error) (asked int, err error) {
	err = v.Record.ConfirmGone(v.ctx, v.entry.ID, func(context.Context) (bool, error) {
		asked++
		return present, answer
	})
	return asked, err
}

// settling wants an early question to be refused, and returns the time that is left.
func (v *visit) settling() time.Duration {
	asked, err := v.confirm(false, nil)
	settling, ok := errors.AsType[*participation.SettlingError](err)
	if !ok || asked != 0 {
		v.failf("an early question: got error %v and asked the provider %d times, want a SettlingError and no question", err, asked)
		return 0
	}
	return settling.Wait
}

// inTime wants the time that is left to be at most that of a whole command and more than least.
func (v *visit) inTime(left, least time.Duration) {
	if most := v.Timing.Command + v.Timing.Settle; left > most || left <= least {
		v.failf("%v left to settle, want more than %v and at most %v", left, least, most)
	}
}

// ends confirms the end after the wait.
func (v *visit) ends(left time.Duration) {
	v.Wait(left)
	asked, err := v.confirm(false, nil)
	v.ok("confirm the absence", err)
	if asked != 1 {
		v.failf("the provider was asked %d times, want once", asked)
	}
	if stored := v.reserve(); stored.Fresh || stored.State != participation.Ended {
		v.failf("after the end: %+v", stored)
	}
	if fresh, err := v.next(); err != nil || !fresh {
		v.failf("the next activation: fresh=%t, error %v", fresh, err)
	}
}

func storedOnce(v *visit) {
	asked := time.Now()
	if stored := v.reserve(); !stored.Fresh || stored.ResourceID != v.entry.ResourceID || stored.State != participation.Reserved {
		v.failf("a new request: %+v", stored)
	} else if left := stored.PermissionUntil.Sub(asked); left <= 0 || left > v.entry.Permission+time.Since(asked) {
		v.failf("a permission of %v ends in %v", v.entry.Permission, left)
	}
	again := v.entry
	again.ResourceID, again.Permission = "rbt-test-"+rand.Text(), v.entry.Permission/2
	stored, err := v.Record.Reserve(v.ctx, again)
	if err != nil || stored.Fresh || stored.ResourceID != v.entry.ResourceID || stored.State != participation.Reserved ||
		!stored.PermissionUntil.IsZero() {
		v.failf("the same request again: %+v, error %v", stored, err)
	}
	for name, change := range map[string]func(*participation.Entry){
		"grant":            func(e *participation.Entry) { e.Grant = "another" },
		"consent revision": func(e *participation.Entry) { e.ConsentRevision++ },
		"agent":            func(e *participation.Entry) { e.Scope.Agent += "x" },
		"audience":         func(e *participation.Entry) { e.Scope.Audience += "x" },
		"principal":        func(e *participation.Entry) { e.Scope.Owner.Principal += "x" },
		"other person":     func(e *participation.Entry) { e.Scope.Other.Principal += "x" },
	} {
		other := v.entry
		change(&other)
		_, err := v.Record.Reserve(v.ctx, other)
		v.refused("the same ID with another "+name, err, participation.ErrConflict)
	}
	v.command(participation.Create, participation.Present)
	v.command(participation.Attach, participation.Present)
	v.ok("activate", v.activate())
	if stored := v.reserve(); stored.Fresh || stored.State != participation.Active {
		v.failf("the request of an active one: %+v", stored)
	}
}

func oneOpen(v *visit) {
	var fresh, busy atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			switch first, err := v.reserveOther(v.entry); {
			case err == nil && first:
				fresh.Add(1)
			case errors.Is(err, participation.ErrBusy):
				busy.Add(1)
			}
		})
	}
	wg.Wait()
	if fresh.Load() != 1 || busy.Load() != 7 {
		v.failf("8 requests at once: %d fresh and %d busy, want 1 and 7", fresh.Load(), busy.Load())
	}
}

func unknown(v *visit) {
	v.refused("begin", v.begin(participation.Create), nil)
	v.refused("finish", v.finish(participation.Create, participation.Present), nil)
	v.refused("activate", v.activate(), nil)
	v.refused("close", v.Record.Close(v.ctx, v.entry.ID), nil)
	_, err := v.renew(time.Minute)
	v.refused("renew the permission", err, participation.ErrRefused)
	asked, err := v.confirm(false, nil)
	v.refused("confirm", err, nil)
	if asked != 0 {
		v.failf("the provider was asked about an unknown activation")
	}
}

func permitEnds(v *visit) {
	v.reserve()
	permit, err := v.Record.Begin(v.ctx, v.entry.ID, participation.Create)
	v.ok("begin", err)
	now := time.Now()
	if permit.Expired == nil {
		v.failf("the permit does not tell when it has expired")
		return
	}
	if left := permit.SendBefore.Sub(now); left <= 0 || left > v.Timing.Command {
		v.failf("%v left to send, want more than 0 and at most %v", left, v.Timing.Command)
	}
	if permit.Expired(now) {
		v.failf("a new permit has expired")
	}
	v.Wait(v.Timing.Command)
	if !permit.Expired(time.Now()) {
		v.failf("the permit has not expired after %v", v.Timing.Command)
	}
}

func inOrder(v *visit) {
	v.reserve()
	v.refused("attach before create", v.begin(participation.Attach), nil)
	v.refused("activate before create", v.activate(), nil)
	v.refused("a result without a command", v.finish(participation.Create, participation.Present), nil)
	v.ok("begin create", v.begin(participation.Create))
	v.refused("a second create beside the first", v.begin(participation.Create), nil)
	v.refused("an attach beside the create", v.begin(participation.Attach), nil)
	v.refused("the result of another command", v.finish(participation.Attach, participation.Present), nil)
	v.ok("finish create", v.finish(participation.Create, participation.Present))
	v.ok("the same result again", v.finish(participation.Create, participation.Present))
	v.refused("another result", v.finish(participation.Create, participation.Unclear), nil)
	v.refused("a second create", v.begin(participation.Create), nil)
	v.ok("begin attach", v.begin(participation.Attach))
	v.refused("activate during the attach", v.activate(), nil)
	v.refused("an attach that proves that nothing exists", v.finish(participation.Attach, participation.NothingCreated), nil)
	v.ok("finish attach", v.finish(participation.Attach, participation.Present))
	v.ok("activate", v.activate())
	v.ok("activate again", v.activate())
	v.refused("an attach of an active one", v.begin(participation.Attach), nil)
	if !v.audioAllowed() {
		v.failf("an active assistant has no audio")
	}
}

func afterUnclear(v *visit) {
	v.reserve()
	v.command(participation.Create, participation.Unclear)
	for _, when := range []string{"at once", "after the settle time"} {
		v.refused("create "+when, v.begin(participation.Create), nil)
		v.refused("attach "+when, v.begin(participation.Attach), nil)
		v.refused("activate "+when, v.activate(), nil)
		v.Wait(v.Timing.Command + v.Timing.Settle)
	}
}

func afterRefusal(v *visit) {
	v.reserve()
	v.command(participation.Create, participation.NothingCreated)
	v.refused("attach", v.begin(participation.Attach), nil)
	err := v.begin(participation.Create)
	settling, ok := errors.AsType[*participation.SettlingError](err)
	if !ok {
		v.failf("an early second create: got error %v, want a SettlingError", err)
		return
	}
	v.inTime(settling.Wait, v.Timing.Settle)
	v.Wait(settling.Wait)
	v.ok("a create after the settle time", v.begin(participation.Create))
}

func unused(v *visit) {
	v.reserve()
	_, err := v.confirm(false, nil)
	v.refused("confirm without a close", err, nil)
	v.closeActivation()
	for _, what := range []string{"confirm", "confirm again"} {
		asked, err := v.confirm(true, nil)
		v.ok(what, err)
		if asked != 0 {
			v.failf("%s asked the provider", what)
		}
	}
	v.closeActivation()
	if stored := v.reserve(); stored.Fresh || stored.State != participation.Ended {
		v.failf("the request of an ended one: %+v", stored)
	}
	if fresh, err := v.next(); err != nil || !fresh {
		v.failf("the next activation: fresh=%t, error %v", fresh, err)
	}
}

// goneAfterLook closes the activation while the create is on its way, and its result comes late.
func goneAfterLook(v *visit) {
	v.reserve()
	v.ok("begin create", v.begin(participation.Create))
	v.closeActivation()
	v.ok("a late result", v.finish(participation.Create, participation.NothingCreated))
	v.inTime(v.settling(), v.Timing.Settle)
	v.Wait(v.Timing.Command)
	left := v.settling()
	if left > v.Timing.Settle {
		v.failf("%v left to settle after the time of the command, want at most %v", left, v.Timing.Settle)
	}
	v.Wait(left)
	_, err := v.confirm(true, nil)
	v.refused("a resource that is there", err, participation.ErrPresent)
	lost := errors.New("no answer")
	_, err = v.confirm(false, lost)
	v.refused("no answer of the provider", err, lost)
	_, err = v.next()
	v.refused("another activation beside an open one", err, participation.ErrBusy)
	v.ends(0)
}

func lastCommand(v *visit) {
	v.reserve()
	v.command(participation.Create, participation.Present)
	v.Wait(v.Timing.Command / 2)
	v.command(participation.Attach, participation.Unclear)
	v.closeActivation()
	left := v.settling()
	v.inTime(left, v.Timing.Settle+v.Timing.Command*3/4)
	v.ends(left)
}

func closedForGood(v *visit) {
	v.reserve()
	v.command(participation.Create, participation.Present)
	v.command(participation.Attach, participation.Present)
	v.ok("activate", v.activate())
	v.closeActivation()
	v.closeActivation()
	if v.audioAllowed() {
		v.failf("audio after the close")
	}
	if stored := v.reserve(); stored.Fresh || stored.State != participation.Closing {
		v.failf("the request of a closed one: %+v", stored)
	}
	v.refused("activate after the close", v.activate(), nil)
	v.refused("attach after the close", v.begin(participation.Attach), nil)
	v.Wait(v.settling())
	// The gate asks for each frame, also while the provider answers slowly.
	err := v.Record.ConfirmGone(v.ctx, v.entry.ID, func(context.Context) (bool, error) {
		answered := make(chan bool, 1)
		go func() { answered <- v.audioAllowed() }()
		v.Wait(v.Timing.Command)
		select {
		case allowed := <-answered:
			if allowed {
				v.failf("audio while the provider is asked")
			}
		default:
			v.failf("AudioAllowed waits for the provider")
		}
		return false, nil
	})
	v.ok("confirm the absence", err)
	if v.audioAllowed() {
		v.failf("audio after the end")
	}
}

func permissionEnds(v *visit) {
	v.entry.Permission = v.Timing.Command
	v.reserve()
	v.command(participation.Create, participation.Present)
	started := time.Now()
	v.Wait(v.Timing.Command)
	_, err := v.renew(time.Minute) // before a frame could show the end
	v.refused("renew a permission that has ended", err, participation.ErrRefused)
	v.refused("attach without a permission", v.begin(participation.Attach), nil)
	v.refused("activate without a permission", v.activate(), nil)
	if v.audioAllowed() {
		v.failf("audio without a permission")
	}
	if v.Record.AudioAllowed(started) {
		v.failf("audio again after it was refused")
	}
}

// renewed renews the permission of a reserved activation and brings the assistant in after the first end.
func renewed(v *visit) {
	v.entry.Permission = 2 * v.Timing.Command
	v.reserve()
	v.command(participation.Create, participation.Present)
	asked := time.Now()
	end, err := v.renew(2 * v.entry.Permission)
	v.ok("renew the permission", err)
	if left := end.Sub(asked); left <= v.entry.Permission || left > 2*v.entry.Permission+time.Since(asked) {
		v.failf("a permission of %v ends in %v", 2*v.entry.Permission, left)
	}
	v.Wait(v.entry.Permission)
	v.command(participation.Attach, participation.Present)
	v.ok("activate", v.activate())
	if !v.audioAllowed() {
		v.failf("no audio after the renewal")
	}
	v.Wait(time.Until(end))
	if v.audioAllowed() {
		v.failf("audio after the end that the record named")
	}
}

func neverShorter(v *visit) {
	first := v.reserve().PermissionUntil
	end, err := v.renew(2 * v.Timing.Command)
	v.ok("renew with a shorter permission", err)
	if end.Before(first) {
		v.failf("a renewal moved the end by %v", end.Sub(first))
	}
	v.Wait(2 * v.Timing.Command)
	if !v.audioAllowed() {
		v.failf("a renewal took permission away")
	}
}

// nothingBack goes through every way in which the audio ends for good before the permission does.
func nothingBack(v *visit) {
	gone := func() {
		v.closeActivation()
		_, err := v.confirm(false, nil)
		v.ok("confirm", err)
	}
	for _, way := range []struct {
		name string
		end  func()
	}{
		{"after the gate has refused a frame", func() {
			if v.Record.AudioAllowed(time.Now().Add(time.Hour)) {
				v.failf("audio one hour after the request")
			}
		}},
		{"after the close", v.closeActivation},
		{"after the end", gone},
	} {
		v.entry.ID, v.entry.ResourceID = rand.Text(), "rbt-test-"+rand.Text()
		v.reserve()
		way.end()
		_, err := v.renew(2 * v.entry.Permission)
		v.refused("renew the permission "+way.name, err, participation.ErrRefused)
		if v.audioAllowed() {
			v.failf("audio %s", way.name)
		}
		gone()
	}
}

// refusedRenewal asks for an earlier frame after the refusal, so the refusal itself has to close the audio and not the frame.
func refusedRenewal(v *visit) {
	v.entry.Permission = 2 * v.Timing.Command
	v.reserve()
	_, err := v.renew(0)
	v.refused("renew for no time", err, participation.ErrDenied)
	if errors.Is(err, participation.ErrRefused) {
		v.failf("a wrong length looks like a final no: %w", err)
	}
	if !v.audioAllowed() {
		v.failf("a wrong length closed the audio")
	}
	earlier := time.Now()
	v.Wait(v.entry.Permission)
	_, err = v.renew(time.Minute)
	v.refused("renew a permission that has ended", err, participation.ErrRefused)
	if v.Record.AudioAllowed(earlier) {
		v.failf("audio after a refused renewal")
	}
}

// endedContext calls each method with a context that ends while it runs or before. The answer does not matter.
func endedContext(v *visit) {
	v.reserve()
	v.command(participation.Create, participation.Present)
	ended, cancel := context.WithCancel(v.ctx)
	cancel()
	other := v.entry
	other.ID = rand.Text()
	closed := func(ctx context.Context) error {
		return v.Record.ConfirmGone(ctx, v.entry.ID, func(ctx context.Context) (bool, error) {
			<-ctx.Done()
			return true, ctx.Err()
		})
	}
	returns := func(what string, call func(context.Context) error) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = call(ended)
		}()
		v.Wait(v.Timing.Command)
		select {
		case <-done:
		default:
			v.failf("%s goes on %v after the end of its context", what, v.Timing.Command)
		}
	}
	returns("reserve", func(ctx context.Context) error { _, err := v.Record.Reserve(ctx, other); return err })
	returns("begin", func(ctx context.Context) error {
		_, err := v.Record.Begin(ctx, v.entry.ID, participation.Attach)
		return err
	})
	returns("finish", func(ctx context.Context) error {
		return v.Record.Finish(ctx, v.entry.ID, participation.Attach, participation.Present)
	})
	returns("renew the permission", func(ctx context.Context) error {
		_, err := v.Record.RenewPermission(ctx, v.entry.ID, time.Minute)
		return err
	})
	returns("activate", func(ctx context.Context) error { return v.Record.Activate(ctx, v.entry.ID) })
	returns("close", func(ctx context.Context) error { return v.Record.Close(ctx, v.entry.ID) })
	v.closeActivation()
	v.Wait(v.Timing.Command + v.Timing.Settle)
	returns("confirm", closed)
	if fresh, _ := v.next(); fresh {
		v.failf("a look without an answer ended the activation")
	}
}
