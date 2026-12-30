//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// reserved is a world in which the owner a has reserved the activation one.
func reserved(t *testing.T) (*world, Ownership) {
	t.Helper()
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	return w, own
}

func (w *world) begins(own Ownership, op string) Command {
	w.t.Helper()
	cmd, err := w.store.Begin(w.ctx, own, "one", op)
	if err != nil || cmd.Operation != op {
		w.t.Fatalf("begin %s: %+v, %v", op, cmd, err)
	}
	return cmd
}

func (w *world) finishes(own Ownership, op, result string) {
	w.t.Helper()
	if err := w.store.Finish(w.ctx, own, "one", op, result); err != nil {
		w.t.Fatalf("finish %s with %s: %v", op, result, err)
	}
}

func (w *world) creates(own Ownership, result string) {
	w.t.Helper()
	w.begins(own, Create)
	w.finishes(own, Create, result)
}

func (w *world) dismisses() {
	w.t.Helper()
	if _, err := w.store.Dismiss(w.ctx, testKey, "one"); err != nil {
		w.t.Fatalf("dismiss: %v", err)
	}
}

func (w *world) closes(own Ownership) {
	w.t.Helper()
	if err := w.store.Close(w.ctx, own, "one"); err != nil {
		w.t.Fatalf("close: %v", err)
	}
}

func (w *world) looks(own Ownership) Look {
	w.t.Helper()
	look, err := w.store.StartLook(w.ctx, own, "one")
	if err != nil {
		w.t.Fatalf("start a look: %v", err)
	}
	return look
}

func (w *world) ends(own Ownership, look Look) {
	w.t.Helper()
	if err := w.store.End(w.ctx, own, look); err != nil {
		w.t.Fatalf("end: %v", err)
	}
	if a := w.receipt(look.id); a.State != StateEnded {
		w.t.Fatalf("after the end: %+v", a)
	}
}

// settle lets the settle time pass. The tables allow it only when no command is on its way.
func (w *world) settle() {
	w.t.Helper()
	w.setBack(`UPDATE robotelos_participations SET settle_after = clock_timestamp() - interval '1 second' WHERE settle_after IS NOT NULL`)
}

// refused checks that the store itself refused, for the reason that text names, and that nothing was written. The tables refuse most
// of the same things, so the kind of the error alone shows little.
func (w *world) refused(what string, err, kind error, text, before string) {
	w.t.Helper()
	w.want(what, err, kind)
	if _, ok := errors.AsType[*pgconn.PgError](err); ok {
		w.t.Fatalf("%s: only the tables refused it: %v", what, err)
	}
	if !strings.Contains(err.Error(), text) {
		w.t.Fatalf("%s: %v, want a text with %q", what, err, text)
	}
	if w.rows() != before {
		w.t.Fatalf("%s: a refused operation wrote something", what)
	}
}

func (w *world) waits(what string, err error, over, most time.Duration) {
	w.t.Helper()
	settling, ok := errors.AsType[*SettlingError](err)
	if !ok || settling.Wait <= over || settling.Wait > most {
		w.t.Fatalf("%s: %v, want a wait of more than %v and at most %v", what, err, over, most)
	}
}

// deadlineIsOneCommandFromNow compares the deadline with the clock of the database.
func (w *world) deadlineIsOneCommandFromNow() {
	w.t.Helper()
	var bounded bool
	if err := w.admin.QueryRowContext(w.ctx, `
		SELECT operation_deadline BETWEEN updated_at + interval '4 minutes' AND updated_at + interval '5 minutes'
		  FROM robotelos_participations`).Scan(&bounded); err != nil || !bounded {
		w.t.Fatalf("the deadline is not one command from now: %v", err)
	}
}

func TestTheWholeLifeOfAnAssistant(t *testing.T) {
	w, own := reserved(t)
	for _, op := range []string{Create, Attach} {
		cmd := w.begins(own, op)
		if cmd.Operation != op || cmd.Provider != "asterisk" || cmd.Resource != "rbt-test-one" || cmd.Expired(time.Now()) {
			t.Fatalf("command: %+v", cmd)
		}
		a := w.receipt("one")
		if a.Operation != op || a.OperationEpoch != own.Epoch || a.Observed != Unknown || a.State != StateReserved ||
			a.SettleAfter.Sub(a.OperationDeadline) != testTiming.Settle {
			t.Fatalf("%s on its way: %+v", op, a)
		}
		w.deadlineIsOneCommandFromNow()
		w.finishes(own, op, Present)
		if a = w.receipt("one"); a.Operation != "" || !a.OperationDeadline.IsZero() || a.Observed != Present {
			t.Fatalf("after the %s: %+v", op, a)
		}
	}
	for range 2 {
		if err := w.store.Activate(w.ctx, own, "one"); err != nil {
			t.Fatal(err)
		}
		if a := w.receipt("one"); a.State != StateActive || a.Wanted != Present {
			t.Fatalf("active: %+v", a)
		}
	}
	w.closes(own)
	_, err := w.store.StartLook(w.ctx, own, "one")
	w.want("a look before the settle time", err, ErrSettling)
	w.waits("a look before the settle time", err, 2*time.Minute, testTiming.Command+testTiming.Settle)
	w.settle()
	look := w.looks(own)
	if look.Provider() != "asterisk" || look.Resource() != "rbt-test-one" {
		t.Fatalf("look: %+v", look)
	}
	w.ends(own, look)
	a := w.receipt("one")
	if a.State != StateEnded || a.Wanted != Absent || a.Observed != Absent || a.Operation != "" || !a.OperationDeadline.IsZero() {
		t.Fatalf("ended: %+v", a)
	}
	rows := w.rows()
	w.ends(own, look)
	if w.rows() != rows {
		t.Fatal("a repeated end wrote something")
	}
	w.reserve(own, "two")
}

func TestBeginIsRefused(t *testing.T) {
	nothing := func(*world, *Ownership) {}
	for name, c := range map[string]struct {
		prepare func(*world, *Ownership)
		op      string
		kind    error
		text    string
	}{
		"an ended lease": {func(w *world, _ *Ownership) { w.endLease(testKey) }, Create, ErrLost, ""},
		"a lease that ends within the margin": {func(w *world, _ *Ownership) {
			w.exec(`UPDATE robotelos_participation_calls SET lease_until = clock_timestamp() + interval '55 seconds'`)
		}, Create, ErrLost, ""},
		"an ownership that has expired": {func(_ *world, own *Ownership) { own.ValidUntil = time.Now() }, Create, ErrLost, ""},
		"an older store epoch":          {func(w *world, _ *Ownership) { w.rotate() }, Create, ErrOldStore, ""},
		"an activation of another epoch": {func(w *world, _ *Ownership) {
			w.setBack(`UPDATE robotelos_participations SET owner_epoch = 0`)
		}, Create, ErrRefused, "another owner epoch"},
		"a closing activation":   {func(w *world, own *Ownership) { w.closes(*own) }, Create, ErrRefused, "is closing"},
		"an active activation":   {func(w *world, _ *Ownership) { w.activate() }, Attach, ErrRefused, "is active"},
		"a dismissed activation": {func(w *world, _ *Ownership) { w.dismisses() }, Create, ErrRefused, "not wanted"},
		"a permission that has ended": {func(w *world, _ *Ownership) {
			w.change("one", `permission_until = clock_timestamp() - interval '1 second'`)
		}, Create, ErrRefused, "permission"},
		"a create on its way":         {func(w *world, own *Ownership) { w.begins(*own, Create) }, Create, ErrUnclear, "never repeat"},
		"an attach beside the create": {func(w *world, own *Ownership) { w.begins(*own, Create) }, Attach, ErrUnclear, "never repeat"},
		"an unclear create": {func(w *world, own *Ownership) {
			w.creates(*own, Unclear)
			w.settle()
		}, Create, ErrUnclear, "never repeat"},
		"a remove on its way": {func(w *world, own *Ownership) {
			w.creates(*own, Present)
			w.change("one", `operation = 'remove', operation_deadline = clock_timestamp() + interval '1 minute'`)
		}, Attach, ErrUnclear, "never repeat"},
		"a second create": {func(w *world, own *Ownership) {
			w.creates(*own, Present)
			w.settle()
		}, Create, ErrRefused, "nothing was created"},
		"an attach of nothing": {nothing, Attach, ErrRefused, "was seen"},
		"a create before the settle time": {func(w *world, own *Ownership) {
			w.creates(*own, NothingCreated)
		}, Create, ErrSettling, "left"},
		"a command that the store does not write": {nothing, "remove", ErrInvalid, "create or attach"},
		"a missing call": {func(_ *world, own *Ownership) { own.Key.Generation = 9 }, Create, ErrLost, ""},
	} {
		t.Run(name, func(t *testing.T) {
			w, own := reserved(t)
			c.prepare(w, &own)
			rows := w.rows()
			cmd, err := w.store.Begin(w.ctx, own, "one", c.op)
			w.refused("begin", err, c.kind, c.text, rows)
			if cmd != (Command{}) {
				t.Fatalf("a refused begin returns a command: %+v", cmd)
			}
		})
	}
	t.Run("a missing activation", func(t *testing.T) {
		w, own := reserved(t)
		_, err := w.store.Begin(w.ctx, own, "two", Create)
		w.want("begin", err, ErrNotFound)
	})
}

// The create proved that nothing was made. A late one could still show itself, so the next one waits.
func TestACreateThatMadeNothingBeginsAgainAfterTheSettleTime(t *testing.T) {
	w, own := reserved(t)
	w.creates(own, NothingCreated)
	_, err := w.store.Begin(w.ctx, own, "one", Create)
	w.waits("begin before the settle time", err, 2*time.Minute, testTiming.Command+testTiming.Settle)
	w.settle()
	w.creates(own, Present)
}

// The settle time of an earlier command stays when the next one would end sooner.
func TestTheSettleTimeNeverFalls(t *testing.T) {
	w, own := reserved(t)
	w.creates(own, Present)
	w.change("one", `settle_after = clock_timestamp() + interval '50 minutes'`)
	want := w.receipt("one").SettleAfter
	w.begins(own, Attach)
	if a := w.receipt("one"); a.Operation != Attach || !a.SettleAfter.Equal(want) {
		t.Fatalf("%+v, want an attach and settle_after %v", a, want)
	}
}

func TestACommandCountsFromBeforeTheRequest(t *testing.T) {
	w, own := reserved(t)
	var shown *[]time.Time
	w.store.now, shown = ticking(time.Second)
	cmd := w.begins(own, Create)
	if want := (*shown)[0].Add(testTiming.Command); cmd.SendBefore != want {
		t.Fatalf("send before %v, want %v", cmd.SendBefore, want)
	}
	if cmd.lease != own.ValidUntil {
		t.Fatalf("the command knows %v as the end of the lease, want %v", cmd.lease, own.ValidUntil)
	}
	w.store.now = time.Now
	w.finishes(own, Create, Present)
	own.ValidUntil = time.Now().Add(testTiming.Command / 2)
	if cmd = w.begins(own, Attach); cmd.SendBefore != own.ValidUntil {
		t.Fatalf("send before %v, want %v: the end of the lease", cmd.SendBefore, own.ValidUntil)
	}
}

// With a deadline from a local clock that is behind, the settle time would end too early.
func TestTheDeadlineIsOnTheClockOfTheDatabase(t *testing.T) {
	w, own := reserved(t)
	w.store.now = func() time.Time { return time.Now().Add(-3 * time.Minute) }
	w.begins(own, Create)
	w.deadlineIsOneCommandFromNow()
}

// The database has stored the command, but its answer comes too late for one of the two clocks.
func TestALateAnswerOfBeginSendsNothing(t *testing.T) {
	steady := func(by time.Duration) func(*testing.T, time.Time) time.Time {
		return func(t *testing.T, at time.Time) time.Time { t.Helper(); return shiftSteady(t, at, by) }
	}
	wall := func(by time.Duration) func(*testing.T, time.Time) time.Time {
		return func(t *testing.T, at time.Time) time.Time { t.Helper(); return shiftSteady(t, at.Add(by), -by) }
	}
	command := testTiming.Command
	for name, c := range map[string]struct {
		lease  time.Duration
		answer func(*testing.T, time.Time) time.Time
		kind   error
	}{
		"in time":                              {time.Hour, steady(command - 1), nil},
		"only the steady clock":                {time.Hour, steady(command), ErrLate},
		"only the wall clock":                  {time.Hour, wall(command), ErrLate},
		"after the lease, on the steady clock": {time.Minute, steady(time.Minute), ErrLost},
		"after the lease, on the wall clock":   {time.Minute, wall(time.Minute), ErrLost},
	} {
		t.Run(name, func(t *testing.T) {
			w, own := reserved(t)
			at := time.Now()
			own.ValidUntil = at.Add(c.lease)
			answers := []time.Time{at, c.answer(t, at)}
			w.store.now = func() time.Time {
				now := answers[0]
				answers = answers[1:]
				return now
			}
			cmd, err := w.store.Begin(w.ctx, own, "one", Create)
			w.store.now = time.Now
			w.want("begin", err, c.kind)
			if (cmd == Command{}) != (c.kind != nil) {
				t.Fatalf("command: %+v", cmd)
			}
			if a := w.receipt("one"); a.Operation != Create || a.Observed != Unknown {
				t.Fatalf("the row does not say that a create may be on its way: %+v", a)
			}
			w.finishes(own, Create, NothingCreated) // nothing was sent
		})
	}
}

func TestFinishWritesTheResult(t *testing.T) {
	for name, c := range map[string]struct {
		op, result, other string
	}{
		"a create that made the resource": {Create, Present, Unclear},
		"a create that made nothing":      {Create, NothingCreated, Present},
		"an unclear create":               {Create, Unclear, NothingCreated},
		"an attach":                       {Attach, Present, Unclear},
		"an unclear attach":               {Attach, Unclear, Present},
	} {
		t.Run(name, func(t *testing.T) {
			w, own := reserved(t)
			if c.op == Attach {
				w.creates(own, Present)
			}
			w.begins(own, c.op)
			want := w.receipt("one")
			want.Operation, want.OperationDeadline, want.Observed = "", time.Time{}, c.result
			w.endLease(testKey) // it needs no running lease
			w.finishes(own, c.op, c.result)
			if a := w.receipt("one"); a != want {
				t.Fatalf("got  %+v\nwant %+v", a, want)
			}
			rows := w.rows()
			w.finishes(own, c.op, c.result)
			if w.rows() != rows {
				t.Fatal("a repeated result was written again")
			}
			w.refused("another result", w.store.Finish(w.ctx, own, "one", c.op, c.other), ErrConflict, "", rows)
		})
	}
}

func TestFinishWritesOnlyItsOwnCommand(t *testing.T) {
	w, own := reserved(t)
	rows := w.rows()
	finish := func(op, result string) error { return w.store.Finish(w.ctx, own, "one", op, result) }
	w.want("finish nothing", w.store.Finish(w.ctx, own, "two", Create, Present), ErrNotFound)
	w.refused("an attach that created nothing", finish(Attach, NothingCreated), ErrInvalid, "", rows)
	w.refused("an unknown result", finish(Create, Absent), ErrInvalid, "", rows)
	w.refused("an unknown command", finish("remove", Present), ErrInvalid, "", rows)
	// The begin was perhaps never stored.
	w.finishes(own, Create, NothingCreated)
	if w.rows() != rows {
		t.Fatal("a result without a command was written")
	}
	w.refused("a result without a command", finish(Create, Present), ErrConflict, "", rows)

	w.begins(own, Create)
	rows = w.rows()
	w.refused("the result of another command", finish(Attach, Present), ErrConflict, "", rows)
	w.setBack(`UPDATE robotelos_participations SET operation_epoch = 9`)
	rows = w.rows()
	w.refused("the command of another epoch", finish(Create, Present), ErrConflict, "", rows)
}

// Only a look decides about an activation that is closing.
func TestFinishLeavesWhatIsClosingOrFinal(t *testing.T) {
	w, own := reserved(t)
	w.begins(own, Create)
	unchanged := func(what string) {
		t.Helper()
		rows := w.rows()
		for _, result := range []string{Present, NothingCreated, Unclear} {
			w.finishes(own, Create, result)
		}
		if w.rows() != rows {
			t.Fatalf("%s: a late result was written", what)
		}
	}
	// The tables allow a closing activation that keeps its command. The store does not write one.
	w.change("one", `state = 'closing', wanted = 'absent'`)
	unchanged("closing with its command")
	w.closes(own)
	unchanged("closing")
	w.settle()
	w.ends(own, w.looks(own))
	unchanged("ended")
	w.setBack(`UPDATE robotelos_participations SET state = 'written_off', ended_at = NULL`)
	unchanged("written off")
}

func TestActivateIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		created bool
		prepare func(*world, Ownership)
		kind    error
		text    string
	}{
		"an ended lease":       {true, func(w *world, _ Ownership) { w.endLease(testKey) }, ErrLost, ""},
		"an older store epoch": {true, func(w *world, _ Ownership) { w.rotate() }, ErrOldStore, ""},
		"an active activation of an older store epoch": {false, func(w *world, _ Ownership) {
			w.activate()
			w.rotate()
		}, ErrOldStore, ""},
		"an activation of another epoch": {true, func(w *world, _ Ownership) {
			w.setBack(`UPDATE robotelos_participations SET owner_epoch = 0`)
		}, ErrRefused, "another owner epoch"},
		"an active activation of another epoch": {false, func(w *world, _ Ownership) {
			w.activate()
			w.setBack(`UPDATE robotelos_participations SET owner_epoch = 0`)
		}, ErrRefused, "another owner epoch"},
		"a closing activation":   {true, func(w *world, own Ownership) { w.closes(own) }, ErrRefused, "is closing"},
		"a dismissed activation": {true, func(w *world, _ Ownership) { w.dismisses() }, ErrRefused, "not wanted"},
		"an active and dismissed activation": {false, func(w *world, _ Ownership) {
			w.activate()
			w.dismisses()
		}, ErrRefused, ""},
		"a permission that has ended": {true, func(w *world, _ Ownership) {
			w.change("one", `permission_until = clock_timestamp() - interval '1 second'`)
		}, ErrRefused, "permission"},
		"nothing created":      {false, func(*world, Ownership) {}, ErrRefused, "was seen"},
		"a create on its way":  {false, func(w *world, own Ownership) { w.begins(own, Create) }, ErrUnclear, "never repeat"},
		"an attach on its way": {true, func(w *world, own Ownership) { w.begins(own, Attach) }, ErrUnclear, "never repeat"},
		"an unclear attach": {true, func(w *world, own Ownership) {
			w.begins(own, Attach)
			w.finishes(own, Attach, Unclear)
		}, ErrUnclear, "never repeat"},
	} {
		t.Run(name, func(t *testing.T) {
			w, own := reserved(t)
			if c.created {
				w.creates(own, Present)
			}
			c.prepare(w, own)
			rows := w.rows()
			w.refused("activate", w.store.Activate(w.ctx, own, "one"), c.kind, c.text, rows)
		})
	}
	w, own := reserved(t)
	w.want("activate nothing", w.store.Activate(w.ctx, own, "two"), ErrNotFound)
}

func TestALookNeedsAClosingActivation(t *testing.T) {
	w, own := reserved(t)
	refuse := func(state string) {
		t.Helper()
		rows := w.rows()
		look, err := w.store.StartLook(w.ctx, own, "one")
		w.refused("look at "+state, err, ErrRefused, state, rows)
		if look != (Look{}) {
			t.Fatalf("a refused look is returned: %+v", look)
		}
	}
	_, err := w.store.StartLook(w.ctx, own, "two")
	w.want("look at nothing", err, ErrNotFound)
	refuse(StateReserved)
	w.activate()
	refuse(StateActive)
	w.closes(own)
	w.settle()
	w.endLease(testKey) // it needs no running lease
	w.ends(own, w.looks(own))
	refuse(StateEnded)
	w.setBack(`UPDATE robotelos_participations SET state = 'written_off', ended_at = NULL`)
	refuse(StateWrittenOff)
}

// Nothing was ever begun, so there is no settle time. A look ends it too. The wait after a restore is only for a call of
// an older store epoch.
func TestALookWithoutASettleTime(t *testing.T) {
	w, own := reserved(t)
	w.exec(`UPDATE robotelos_participation_store SET rotated_at = clock_timestamp()`)
	w.closes(own)
	w.ends(own, w.looks(own))
	if a := w.receipt("one"); a.State != StateEnded || a.Observed != Absent {
		t.Fatalf("ended: %+v", a)
	}
}

func TestEndNeedsALookOfTheSameOwnerEpoch(t *testing.T) {
	w, own := reserved(t)
	w.closes(own)
	look := w.looks(own)
	rows := w.rows()
	w.refused("no look", w.store.End(w.ctx, own, Look{}), ErrInvalid, "", rows)
	otherCall, otherStore := look, look
	otherCall.key.Generation = 2
	otherStore.storeEpoch = "00000000-0000-0000-0000-000000000000"
	w.refused("a look at another call", w.store.End(w.ctx, own, otherCall), ErrRefused, "look again", rows)
	w.refused("a look of another store epoch", w.store.End(w.ctx, own, otherStore), ErrRefused, "look again", rows)

	w.endLease(testKey)
	next, _ := w.claim(testKey, "b")
	rows = w.rows()
	w.refused("the old owner", w.store.End(w.ctx, own, look), ErrLost, "", rows)
	w.refused("the look of the old owner", w.store.End(w.ctx, next, look), ErrRefused, "look again", rows)
	// The activation is of the old epoch, and the look is of the new one.
	w.ends(next, w.looks(next))
	w.reserve(next, "two")
}

func TestEndLeavesWhatIsNotClosing(t *testing.T) {
	w, own := reserved(t)
	w.closes(own)
	look := w.looks(own)
	for _, state := range []string{StateReserved, StateActive, StateWrittenOff} {
		w.setBack(`UPDATE robotelos_participations SET observed = 'present', settle_after = now() - interval '1 second', state = '` + state + `'`)
		rows := w.rows()
		w.refused("end what is "+state, w.store.End(w.ctx, own, look), ErrRefused, state, rows)
	}
	look.id = "two"
	w.want("end nothing", w.store.End(w.ctx, own, look), ErrNotFound)
}

func TestATakeoverBetweenBeginAndFinish(t *testing.T) {
	w, own := reserved(t)
	w.begins(own, Create)
	w.endLease(testKey)
	next, _ := w.claim(testKey, "b")
	rows := w.rows()
	w.refused("finish of the old owner", w.store.Finish(w.ctx, own, "one", Create, Present), ErrLost, "", rows)
	busy := func(when string) {
		t.Helper()
		_, _, err := w.store.Reserve(w.ctx, next, testRequest("two"))
		w.want("reserve "+when, err, ErrBusy)
	}
	busy("before the settle time")
	_, err := w.store.StartLook(w.ctx, next, "one")
	w.want("a look before the settle time", err, ErrSettling)
	w.want("an end without a look", w.store.EndUnused(w.ctx, next, "one"), ErrSettling)
	w.settle()
	busy("before the look")
	look := w.looks(next)
	busy("before the end")
	w.ends(next, look)
	w.reserve(next, "two")
}

// The rows went back and the store epoch is new. A command of the lost life can still show itself, also when the row knows none.
func TestAfterARestoreALookWaitsForTheLostLife(t *testing.T) {
	w, own := reserved(t)
	w.creates(own, Present)
	w.setBack(`UPDATE robotelos_participations SET observed = 'none', operation_epoch = 0, settle_after = NULL`)
	w.rotate()
	w.closes(own)
	_, err := w.store.StartLook(w.ctx, own, "one")
	w.want("a look right after the restore", err, ErrSettling)
	w.waits("a look right after the restore", err, 7*time.Minute, testTiming.Lease+testTiming.Settle)
	// The longer wait counts.
	w.change("one", `settle_after = clock_timestamp() + interval '30 minutes'`)
	_, err = w.store.StartLook(w.ctx, own, "one")
	w.waits("a look before both times", err, 27*time.Minute, 30*time.Minute)
	w.storeRotatedLongAgo()
	_, err = w.store.StartLook(w.ctx, own, "one")
	w.waits("a look before the settle time", err, 27*time.Minute, 30*time.Minute)
	w.settle()
	w.ends(own, w.looks(own))
	clean, _ := w.claim(testKey, "a")
	if clean.CleanupOnly || clean.Epoch != 2 {
		t.Fatalf("claim after the cleanup: %+v", clean)
	}
	w.reserve(clean, "two")
}
