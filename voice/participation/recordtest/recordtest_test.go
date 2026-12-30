// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package recordtest

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/voice/participation"
)

func fixture(t *testing.T, timing participation.Timing) Fixture {
	t.Helper()
	memory, err := participation.NewMemory(timing)
	if err != nil {
		t.Fatal(err)
	}
	return Fixture{Record: memory, Timing: timing, Wait: func(d time.Duration) { time.Sleep(d); synctest.Wait() }, Scope: participation.Scope{
		Call: "call", Agent: "agent", Audience: "both people",
		Owner: participation.Subject{Tenant: "tenant", Principal: "owner"},
		Other: participation.Subject{Tenant: "guests", Principal: "other"},
	}}
}

func TestMemoryKeepsTheRules(t *testing.T) {
	for _, timing := range []participation.Timing{
		{Command: 5 * time.Second, Settle: 5 * time.Second},
		{Command: 2 * time.Second, Settle: 100 * time.Millisecond},
	} {
		Run(t, func(t *testing.T, check func(*testing.T, Fixture)) {
			t.Helper()
			synctest.Test(t, func(t *testing.T) { check(t, fixture(t, timing)) })
		})
	}
}

// wrong is a record with one broken rule.
type wrong struct {
	participation.Record
	reserve  func(participation.Record, context.Context, participation.Entry) (participation.Stored, error)
	renewal  func(participation.Record, context.Context, string, time.Duration) (time.Time, error)
	begin    func(participation.Record, context.Context, string, participation.Operation) (participation.Permit, error)
	finish   func(participation.Record, context.Context, string, participation.Operation, participation.Outcome) error
	activate func(participation.Record, context.Context, string) error
	close    func(participation.Record, context.Context, string) error
	confirm  func(participation.Record, context.Context, string, func(context.Context) (bool, error)) error
	audio    func(participation.Record, time.Time) bool
}

func (w wrong) Reserve(ctx context.Context, e participation.Entry) (participation.Stored, error) {
	if w.reserve != nil {
		return w.reserve(w.Record, ctx, e)
	}
	return w.Record.Reserve(ctx, e)
}

func (w wrong) RenewPermission(ctx context.Context, id string, permission time.Duration) (time.Time, error) {
	if w.renewal != nil {
		return w.renewal(w.Record, ctx, id, permission)
	}
	return w.Record.RenewPermission(ctx, id, permission)
}

func (w wrong) Begin(ctx context.Context, id string, op participation.Operation) (participation.Permit, error) {
	if w.begin != nil {
		return w.begin(w.Record, ctx, id, op)
	}
	return w.Record.Begin(ctx, id, op)
}

func (w wrong) Finish(ctx context.Context, id string, op participation.Operation, outcome participation.Outcome) error {
	if w.finish != nil {
		return w.finish(w.Record, ctx, id, op, outcome)
	}
	return w.Record.Finish(ctx, id, op, outcome)
}

func (w wrong) Activate(ctx context.Context, id string) error {
	if w.activate != nil {
		return w.activate(w.Record, ctx, id)
	}
	return w.Record.Activate(ctx, id)
}

func (w wrong) Close(ctx context.Context, id string) error {
	if w.close != nil {
		return w.close(w.Record, ctx, id)
	}
	return w.Record.Close(ctx, id)
}

func (w wrong) ConfirmGone(ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
	if w.confirm != nil {
		return w.confirm(w.Record, ctx, id, exists)
	}
	return w.Record.ConfirmGone(ctx, id, exists)
}

func (w wrong) AudioAllowed(now time.Time) bool {
	if w.audio != nil {
		return w.audio(w.Record, now)
	}
	return w.Record.AudioAllowed(now)
}

// slowEnd works for a minute after its context has ended.
func slowEnd(ctx context.Context) {
	if ctx.Err() != nil {
		time.Sleep(time.Minute)
	}
}

// TestAWrongRecordFailsTheStatedCase is the proof that the cases look: each row breaks one rule and fails at least the stated
// case, and every case is failed by some row.
func TestAWrongRecordFailsTheStatedCase(t *testing.T) {
	type record = participation.Record
	// Says yes to every renewal, also to one that the record refuses.
	alwaysRenews := func(r record, ctx context.Context, id string, permission time.Duration) (time.Time, error) {
		end, err := r.RenewPermission(ctx, id, permission)
		if errors.Is(err, participation.ErrRefused) {
			return time.Now().Add(permission), nil
		}
		return end, err
	}
	var looking atomic.Bool                 // only for one row
	var shortened atomic.Pointer[time.Time] // only for one row
	caught := map[string]bool{}
	for _, w := range []struct {
		name  string
		wrong wrong
		fails string
	}{
		{"every request is fresh", wrong{reserve: func(r record, ctx context.Context, e participation.Entry) (participation.Stored, error) {
			stored, err := r.Reserve(ctx, e)
			stored.Fresh = err == nil
			return stored, err
		}}, "a-request-is-stored-once"},
		{"a repeat gets its own name", wrong{reserve: func(r record, ctx context.Context, e participation.Entry) (participation.Stored, error) {
			stored, err := r.Reserve(ctx, e)
			stored.ResourceID = e.ResourceID
			return stored, err
		}}, "a-request-is-stored-once"},
		{"another content is the same request", wrong{reserve: func(r record, ctx context.Context, e participation.Entry) (participation.Stored, error) {
			stored, err := r.Reserve(ctx, e)
			if errors.Is(err, participation.ErrConflict) {
				err = nil
			}
			return stored, err
		}}, "a-request-is-stored-once"},
		{"two are open", wrong{reserve: func(r record, ctx context.Context, e participation.Entry) (participation.Stored, error) {
			stored, err := r.Reserve(ctx, e)
			if errors.Is(err, participation.ErrBusy) {
				return participation.Stored{Fresh: true, ResourceID: e.ResourceID, State: participation.Reserved}, nil
			}
			return stored, err
		}}, "one-open-activation"},
		{"close of an unknown one says yes", wrong{close: func(r record, ctx context.Context, id string) error {
			if err := r.Close(ctx, id); !errors.Is(err, participation.ErrRefused) {
				return err
			}
			return nil
		}}, "an-unknown-activation-is-an-error"},
		{"an unknown one is gone", wrong{confirm: func(r record, ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
			if r.Close(ctx, id) != nil {
				_, err := exists(ctx)
				return err
			}
			return r.ConfirmGone(ctx, id, exists)
		}}, "an-unknown-activation-is-an-error"},
		{"a permit without an end", wrong{begin: func(r record, ctx context.Context, id string, op participation.Operation) (participation.Permit, error) {
			permit, err := r.Begin(ctx, id, op)
			permit.Expired = func(time.Time) bool { return false }
			permit.SendBefore = permit.SendBefore.Add(time.Hour)
			return permit, err
		}}, "a-command-has-a-permit-with-an-end"},
		{"a permit that has expired", wrong{begin: func(r record, ctx context.Context, id string, op participation.Operation) (participation.Permit, error) {
			permit, err := r.Begin(ctx, id, op)
			permit.Expired = func(time.Time) bool { return true }
			return permit, err
		}}, "a-command-has-a-permit-with-an-end"},
		{"a permit that cannot be asked", wrong{begin: func(r record, ctx context.Context, id string, op participation.Operation) (participation.Permit, error) {
			permit, err := r.Begin(ctx, id, op)
			permit.Expired = nil
			return permit, err
		}}, "a-command-has-a-permit-with-an-end"},
		{"a begin that always says yes", wrong{begin: func(r record, ctx context.Context, id string, op participation.Operation) (participation.Permit, error) {
			permit, err := r.Begin(ctx, id, op)
			if errors.Is(err, participation.ErrRefused) {
				err = nil
			}
			return permit, err
		}}, "commands-in-order"},
		{"no audio", wrong{audio: func(record, time.Time) bool { return false }}, "commands-in-order"},
		{"an unclear result is a good one", wrong{finish: func(r record, ctx context.Context, id string, op participation.Operation, _ participation.Outcome) error {
			return r.Finish(ctx, id, op, participation.Present)
		}}, "nothing-follows-an-unclear-command"},
		{"a refused create begins again at once", wrong{begin: func(r record, ctx context.Context, id string, op participation.Operation) (participation.Permit, error) {
			permit, err := r.Begin(ctx, id, op)
			if errors.Is(err, participation.ErrSettling) {
				err = nil
			}
			return permit, err
		}}, "a-refused-create-waits-for-the-settle-time"},
		{"the provider is always asked", wrong{confirm: func(r record, ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
			if _, err := exists(ctx); err != nil {
				return err
			}
			return r.ConfirmGone(ctx, id, exists)
		}}, "unused-ends-without-a-look"},
		{"the settle time is forgotten", wrong{confirm: func(r record, ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
			err := r.ConfirmGone(ctx, id, exists)
			if errors.Is(err, participation.ErrSettling) {
				err = nil
			}
			return err
		}}, "gone-only-after-the-settle-time-and-a-look"},
		{"a resource that is there is gone", wrong{confirm: func(r record, ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
			return r.ConfirmGone(ctx, id, func(ctx context.Context) (bool, error) {
				_, _ = exists(ctx)
				return false, nil
			})
		}}, "gone-only-after-the-settle-time-and-a-look"},
		{"the time left is too long", wrong{confirm: func(r record, ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
			err := r.ConfirmGone(ctx, id, exists)
			if settling, ok := errors.AsType[*participation.SettlingError](err); ok {
				settling.Wait += 5 * time.Second
			}
			return err
		}}, "gone-only-after-the-settle-time-and-a-look"},
		{"the time left is that of the first command", wrong{confirm: func(r record, ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
			err := r.ConfirmGone(ctx, id, exists)
			if settling, ok := errors.AsType[*participation.SettlingError](err); ok {
				settling.Wait -= 2500 * time.Millisecond
			}
			return err
		}}, "the-last-command-counts"},
		{"audio after the close", wrong{audio: func(record, time.Time) bool { return true }}, "closed-is-for-good"},
		{"the gate waits for the provider", wrong{
			confirm: func(r record, ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
				return r.ConfirmGone(ctx, id, func(ctx context.Context) (bool, error) {
					looking.Store(true)
					defer looking.Store(false)
					return exists(ctx)
				})
			},
			audio: func(r record, now time.Time) bool {
				for looking.Load() {
					time.Sleep(time.Second)
				}
				return r.AudioAllowed(now)
			},
		}, "closed-is-for-good"},
		{"a permission without an end", wrong{reserve: func(r record, ctx context.Context, e participation.Entry) (participation.Stored, error) {
			e.Permission = time.Hour
			return r.Reserve(ctx, e)
		}}, "the-permission-ends"},
		{"the end is not told", wrong{reserve: func(r record, ctx context.Context, e participation.Entry) (participation.Stored, error) {
			stored, err := r.Reserve(ctx, e)
			stored.PermissionUntil = time.Time{}
			return stored, err
		}}, "a-request-is-stored-once"},
		{"a repeat tells an end", wrong{reserve: func(r record, ctx context.Context, e participation.Entry) (participation.Stored, error) {
			stored, err := r.Reserve(ctx, e)
			stored.PermissionUntil = time.Now().Add(e.Permission)
			return stored, err
		}}, "a-request-is-stored-once"},
		{"an unknown one is renewed", wrong{renewal: alwaysRenews}, "an-unknown-activation-is-an-error"},
		{"an ended permission is renewed", wrong{renewal: alwaysRenews}, "the-permission-ends"},
		{"a renewal is not stored", wrong{renewal: func(_ record, _ context.Context, _ string, permission time.Duration) (time.Time, error) {
			return time.Now().Add(permission), nil
		}}, "a-renewed-permission-goes-on"},
		{"a renewal tells no end", wrong{renewal: func(r record, ctx context.Context, id string, permission time.Duration) (time.Time, error) {
			_, err := r.RenewPermission(ctx, id, permission)
			return time.Time{}, err
		}}, "a-renewed-permission-goes-on"},
		{"a renewal holds longer than it says", wrong{renewal: func(r record, ctx context.Context, id string, permission time.Duration) (time.Time, error) {
			_, err := r.RenewPermission(ctx, id, time.Hour)
			return time.Now().Add(permission), err
		}}, "a-renewed-permission-goes-on"},
		{"a renewal tells an earlier end", wrong{renewal: func(r record, ctx context.Context, id string, permission time.Duration) (time.Time, error) {
			_, err := r.RenewPermission(ctx, id, permission)
			return time.Now().Add(permission), err
		}}, "a-renewal-never-shortens"},
		{"a renewal shortens", wrong{
			renewal: func(r record, ctx context.Context, id string, permission time.Duration) (time.Time, error) {
				end := time.Now().Add(permission)
				shortened.Store(&end)
				return r.RenewPermission(ctx, id, permission)
			},
			audio: func(r record, now time.Time) bool {
				end := shortened.Load()
				return r.AudioAllowed(now) && (end == nil || now.Before(*end))
			},
		}, "a-renewal-never-shortens"},
		{"a closed one is renewed", wrong{renewal: alwaysRenews}, "a-renewal-brings-nothing-back"},
		{"a refused renewal leaves the audio open", wrong{renewal: func(r record, ctx context.Context, id string, permission time.Duration) (time.Time, error) {
			if permission > 0 {
				return time.Time{}, participation.ErrRefused // and the record does not know it
			}
			return r.RenewPermission(ctx, id, permission)
		}}, "a-refused-renewal-closes-the-audio"},
		{"a wrong length is a final no", wrong{renewal: func(r record, ctx context.Context, id string, permission time.Duration) (time.Time, error) {
			end, err := r.RenewPermission(ctx, id, permission)
			if errors.Is(err, participation.ErrDenied) {
				err = participation.ErrRefused
			}
			return end, err
		}}, "a-refused-renewal-closes-the-audio"},
		{"a renewal ignores its context", wrong{renewal: func(r record, ctx context.Context, id string, permission time.Duration) (time.Time, error) {
			slowEnd(ctx)
			return r.RenewPermission(ctx, id, permission)
		}}, "an-ended-context-returns"},
		{"reserve ignores its context", wrong{reserve: func(r record, ctx context.Context, e participation.Entry) (participation.Stored, error) {
			slowEnd(ctx)
			return r.Reserve(ctx, e)
		}}, "an-ended-context-returns"},
		{"finish ignores its context", wrong{finish: func(r record, ctx context.Context, id string, op participation.Operation, outcome participation.Outcome) error {
			slowEnd(ctx)
			return r.Finish(ctx, id, op, outcome)
		}}, "an-ended-context-returns"},
		{"activate ignores its context", wrong{activate: func(r record, ctx context.Context, id string) error {
			slowEnd(ctx)
			return r.Activate(ctx, id)
		}}, "an-ended-context-returns"},
		{"a look without an answer ends it", wrong{confirm: func(r record, ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
			return r.ConfirmGone(context.WithoutCancel(ctx), id, func(context.Context) (bool, error) {
				present, err := exists(ctx)
				return present && err == nil, nil
			})
		}}, "an-ended-context-returns"},
	} {
		caught[w.fails] = true
		t.Run(w.name, func(t *testing.T) {
			i := slices.IndexFunc(cases, func(c recordCase) bool { return c.name == w.fails })
			synctest.Test(t, func(t *testing.T) {
				f := fixture(t, participation.Timing{Command: 5 * time.Second, Settle: 5 * time.Second})
				w.wrong.Record = f.Record
				f.Record = w.wrong
				err := run(t.Context(), f, cases[i])
				if err == nil {
					t.Errorf("%s passes", w.fails)
				}
				t.Log(err)
				time.Sleep(10 * time.Minute) // what still runs ends
			})
		})
	}
	for _, c := range cases {
		if !caught[c.name] {
			t.Errorf("no row fails %s", c.name)
		}
	}
}
