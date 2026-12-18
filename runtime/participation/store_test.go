// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
)

// fakeStore is the store for virtual time. It keeps the rules of the real one that a Call can see. The integration tests run the same
// record on PostgreSQL.
type fakeStore struct {
	timing participationstore.Timing
	// before runs in front of an operation, and its error means that nothing was stored. after runs behind it, and its error means that
	// the answer was lost. Both run without the lock.
	// setBefore and setAfter change them while the loop runs.
	mu            sync.Mutex
	before, after hook
	storeEpoch    string
	rotatedAt     time.Time
	owner         string
	epoch         int64
	rowStore      string // the store epoch of the call
	leaseUntil    time.Time
	rows          []*row
	look          lookFor
	steps         []string
	claims        []time.Time
	renewals      []time.Time
}

// hook runs beside an operation of the store, which it knows by name.
type hook func(ctx context.Context, op string) error

type row struct {
	participationstore.Activation
	request participationstore.Request
}

type lookFor struct {
	id    string
	epoch int64
	store string
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		timing:     participationstore.Timing{Lease: 6 * time.Second, Margin: time.Second, Command: 5 * time.Second, Settle: 5 * time.Second},
		storeEpoch: "first", rowStore: "first", rotatedAt: time.Now().Add(-time.Hour),
	}
}

func (s *fakeStore) do(ctx context.Context, op string, change func() error) error {
	s.mu.Lock()
	before := s.before
	s.mu.Unlock()
	if before != nil {
		if err := before(ctx, op); err != nil {
			return err
		}
	}
	err := ctx.Err()
	var after hook
	if err == nil {
		s.mu.Lock()
		s.steps = append(s.steps, op)
		err, after = change(), s.after
		s.mu.Unlock()
	}
	if err == nil && after != nil {
		err = after(ctx, op)
	}
	return err
}

func (s *fakeStore) setBefore(h hook) { s.edit(func() { s.before = h }) }
func (s *fakeStore) setAfter(h hook)  { s.edit(func() { s.after = h }) }

// edit changes the database beside the Call.
func (s *fakeStore) edit(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

func (s *fakeStore) count(op string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, step := range s.steps {
		if step == op {
			n++
		}
	}
	return n
}

func (s *fakeStore) rotate() {
	s.edit(func() { s.storeEpoch, s.rotatedAt = s.storeEpoch+"+", time.Now() })
}

// state of an activation, and its wish.
func (s *fakeStore) state(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.find(id); r != nil {
		return r.State + " " + r.Wanted
	}
	return "missing"
}

func (s *fakeStore) find(id string) *row {
	i := slices.IndexFunc(s.rows, func(r *row) bool { return r.ID == id })
	if i < 0 {
		return nil
	}
	return s.rows[i]
}

func (s *fakeStore) running() bool { return s.owner != "" && time.Now().Before(s.leaseUntil) }

func (s *fakeStore) held(own participationstore.Ownership) bool {
	return s.owner == own.Owner && s.epoch == own.Epoch && s.rowStore == own.StoreEpoch
}

func (s *fakeStore) open() []participationstore.Activation {
	var open []participationstore.Activation
	for _, r := range s.rows {
		if r.State != participationstore.StateEnded {
			open = append(open, r.Activation)
		}
	}
	return open
}

func (s *fakeStore) keep(start time.Time, key participationstore.Key) participationstore.Ownership {
	s.leaseUntil = time.Now().Add(s.timing.Lease)
	return participationstore.Ownership{
		Key: key, Owner: s.owner, Epoch: s.epoch, StoreEpoch: s.rowStore, CleanupOnly: s.rowStore != s.storeEpoch,
		ValidUntil: start.Add(s.timing.Lease - s.timing.Margin),
	}
}

func inTime(
	own participationstore.Ownership, open []participationstore.Activation, err error,
) (participationstore.Ownership, []participationstore.Activation, error) {
	if err == nil && own.Expired(time.Now()) {
		err = participationstore.ErrLost
	}
	if err != nil {
		return participationstore.Ownership{}, nil, err
	}
	return own, open, nil
}

func (s *fakeStore) Claim(ctx context.Context, key participationstore.Key, owner string) (
	own participationstore.Ownership, open []participationstore.Activation, err error,
) {
	start := time.Now()
	err = s.do(ctx, "claim", func() error {
		s.claims = append(s.claims, start)
		if s.owner != owner && s.running() {
			return participationstore.ErrOwned
		}
		rowStore := s.rowStore
		if len(s.open()) == 0 {
			rowStore = s.storeEpoch
		}
		if s.owner != owner || !s.running() || rowStore != s.rowStore {
			s.epoch++
			for _, r := range s.rows {
				if r.State == participationstore.StateReserved || r.State == participationstore.StateActive {
					r.close()
				}
			}
		}
		s.owner, s.rowStore = owner, rowStore
		own, open = s.keep(start, key), s.open()
		return nil
	})
	return inTime(own, open, err)
}

func (r *row) close() {
	r.State, r.Wanted, r.Operation = participationstore.StateClosing, participationstore.Absent, ""
}

func (s *fakeStore) Renew(ctx context.Context, old participationstore.Ownership) (
	own participationstore.Ownership, open []participationstore.Activation, err error,
) {
	start := time.Now()
	err = s.do(ctx, "renew", func() error {
		s.renewals = append(s.renewals, start)
		if !s.held(old) || !s.running() {
			return participationstore.ErrLost
		}
		own, open = s.keep(start, old.Key), s.open()
		return nil
	})
	return inTime(own, open, err)
}

func (s *fakeStore) Release(ctx context.Context, own participationstore.Ownership) error {
	return s.do(ctx, "release", func() error {
		released := own
		released.Owner = ""
		if s.held(released) {
			return nil
		}
		if !s.held(own) {
			return participationstore.ErrLost
		}
		for _, a := range s.open() {
			if a.State != participationstore.StateWrittenOff {
				return participationstore.ErrBusy
			}
		}
		s.owner = ""
		return nil
	})
}

func (s *fakeStore) Reserve(ctx context.Context, own participationstore.Ownership, r participationstore.Request) (
	a participationstore.Activation, fresh bool, err error,
) {
	start := time.Now()
	err = s.do(ctx, "reserve", func() error {
		if r.Permission <= s.timing.Margin {
			return participationstore.ErrInvalid
		}
		if known := s.find(r.ID); known != nil {
			same := r
			same.Resource, same.Provider, same.Permission = known.request.Resource, known.request.Provider, known.request.Permission
			if same != known.request {
				return participationstore.ErrConflict
			}
			a = known.Activation
			return nil
		}
		switch {
		case !s.held(own) || !s.running():
			return participationstore.ErrLost
		case s.rowStore != s.storeEpoch:
			return participationstore.ErrOldStore
		case time.Until(s.restored()) > 0:
			return &participationstore.SettlingError{Wait: time.Until(s.restored())}
		case len(s.open()) > 0:
			return participationstore.ErrBusy
		}
		a = participationstore.Activation{
			ID: r.ID, OwnerEpoch: s.epoch, Provider: r.Provider, Resource: r.Resource, PermissionUntil: time.Now().Add(r.Permission),
			State: participationstore.StateReserved, Wanted: participationstore.Present, Observed: participationstore.None,
		}
		s.rows, fresh = append(s.rows, &row{Activation: a, request: r}), true
		a.ValidUntil = start.Add(r.Permission - s.timing.Margin)
		return nil
	})
	if err != nil {
		return participationstore.Activation{}, false, err
	}
	return a, fresh, nil
}

func (s *fakeStore) restored() time.Time {
	return s.rotatedAt.Add(max(s.timing.Lease, s.timing.Command) + s.timing.Settle)
}

func (s *fakeStore) Receipt(ctx context.Context, _ participationstore.Key, id string) (a participationstore.Activation, err error) {
	err = s.do(ctx, "receipt", func() error {
		r := s.find(id)
		if r == nil {
			return participationstore.ErrNotFound
		}
		a = r.Activation
		return nil
	})
	return a, err
}

// owned runs change with one activation for the owner of the call.
func (s *fakeStore) owned(ctx context.Context, op string, own participationstore.Ownership, id string, change func(*row) error) error {
	return s.do(ctx, op, func() error {
		if !s.held(own) {
			return participationstore.ErrLost
		}
		r := s.find(id)
		if r == nil {
			return participationstore.ErrNotFound
		}
		return change(r)
	})
}

func (s *fakeStore) RenewPermission(
	ctx context.Context, own participationstore.Ownership, id string, permission time.Duration,
) (validUntil time.Time, err error) {
	if permission <= s.timing.Margin {
		return time.Time{}, participationstore.ErrInvalid
	}
	start := time.Now()
	err = s.owned(ctx, "renew permission", own, id, func(r *row) error {
		open := r.State == participationstore.StateReserved || r.State == participationstore.StateActive
		switch {
		case s.rowStore != s.storeEpoch:
			return participationstore.ErrOldStore
		case r.OwnerEpoch != s.epoch || !s.running() || !open || r.Wanted != participationstore.Present ||
			!time.Now().Before(r.PermissionUntil):
			return participationstore.ErrRefused
		}
		if until := time.Now().Add(permission); until.After(r.PermissionUntil) {
			r.PermissionUntil = until
		}
		return nil
	})
	if err != nil {
		return time.Time{}, err
	}
	return start.Add(permission - s.timing.Margin), nil
}

func (s *fakeStore) mayComeIn(r *row) error {
	switch {
	case s.rowStore != s.storeEpoch:
		return participationstore.ErrOldStore
	case r.OwnerEpoch != s.epoch || r.State != participationstore.StateReserved || r.Wanted != participationstore.Present ||
		!time.Now().Before(r.PermissionUntil):
		return participationstore.ErrRefused
	case r.Operation != "" || r.Observed == participationstore.Unknown:
		return participationstore.ErrUnclear
	}
	return nil
}

func (s *fakeStore) Begin(ctx context.Context, own participationstore.Ownership, id, op string) (cmd participationstore.Command, err error) {
	err = s.owned(ctx, "begin "+op, own, id, func(r *row) error {
		if own.Expired(time.Now()) || time.Until(s.leaseUntil) < s.timing.Margin {
			return participationstore.ErrLost
		}
		if err := s.mayComeIn(r); err != nil {
			return err
		}
		switch {
		case op == participationstore.Create && r.Observed != participationstore.None,
			op == participationstore.Attach && r.Observed != participationstore.Present:
			return participationstore.ErrRefused
		case op == participationstore.Create && time.Until(r.SettleAfter) > 0:
			return &participationstore.SettlingError{Wait: time.Until(r.SettleAfter)}
		}
		deadline := time.Now().Add(s.timing.Command)
		r.Operation, r.Observed, r.SettleAfter = op, participationstore.Unknown, deadline.Add(s.timing.Settle)
		cmd = participationstore.Command{Operation: op, Provider: r.Provider, Resource: r.Resource, SendBefore: deadline}
		if own.ValidUntil.Before(deadline) {
			cmd.SendBefore = own.ValidUntil
		}
		// Only the real store sets the end of the lease, and without it every command has expired.
		lease := reflect.ValueOf(&cmd).Elem().FieldByName("lease")
		reflect.NewAt(lease.Type(), lease.Addr().UnsafePointer()).Elem().Set(reflect.ValueOf(own.ValidUntil))
		return nil
	})
	return cmd, err
}

func (s *fakeStore) Finish(ctx context.Context, own participationstore.Ownership, id, op, result string) error {
	if result == "" || (op == participationstore.Attach && result == participationstore.NothingCreated) {
		return participationstore.ErrInvalid
	}
	return s.owned(ctx, "finish "+op, own, id, func(r *row) error {
		switch {
		case r.State != participationstore.StateReserved && r.State != participationstore.StateActive:
			return nil
		case r.Operation == op:
			r.Operation, r.Observed = "", result
			return nil
		case r.Operation == "" && r.Observed == result:
			return nil
		}
		return participationstore.ErrConflict
	})
}

func (s *fakeStore) Activate(ctx context.Context, own participationstore.Ownership, id string) error {
	return s.owned(ctx, "activate", own, id, func(r *row) error {
		if !s.running() {
			return participationstore.ErrLost
		}
		if r.State == participationstore.StateActive && r.OwnerEpoch == s.epoch && r.Wanted == participationstore.Present {
			return nil
		}
		if err := s.mayComeIn(r); err != nil {
			return err
		}
		if r.Observed != participationstore.Present {
			return participationstore.ErrRefused
		}
		r.State = participationstore.StateActive
		return nil
	})
}

func (s *fakeStore) Close(ctx context.Context, own participationstore.Ownership, id string) error {
	return s.owned(ctx, "close", own, id, func(r *row) error {
		if r.State != participationstore.StateEnded && r.State != participationstore.StateWrittenOff {
			r.close()
		}
		return nil
	})
}

func (s *fakeStore) EndUnused(ctx context.Context, own participationstore.Ownership, id string) error {
	return s.owned(ctx, "end unused", own, id, func(r *row) error {
		switch {
		case r.State == participationstore.StateEnded:
			return nil
		case r.State == participationstore.StateWrittenOff:
			return participationstore.ErrRefused
		case s.rowStore != s.storeEpoch:
			return participationstore.ErrOldStore
		case !r.SettleAfter.IsZero():
			return &participationstore.SettlingError{Wait: max(0, time.Until(r.SettleAfter))}
		}
		r.State, r.Wanted = participationstore.StateEnded, participationstore.Absent
		return nil
	})
}

func (s *fakeStore) StartLook(ctx context.Context, own participationstore.Ownership, id string) (participationstore.Look, error) {
	return participationstore.Look{}, s.owned(ctx, "look", own, id, func(r *row) error {
		if r.State != participationstore.StateClosing {
			return participationstore.ErrRefused
		}
		settled := r.SettleAfter
		if s.rowStore != s.storeEpoch && s.restored().After(settled) {
			settled = s.restored()
		}
		if wait := time.Until(settled); wait > 0 {
			return &participationstore.SettlingError{Wait: wait}
		}
		s.look = lookFor{id, s.epoch, s.rowStore} // a Look of another package cannot be made here
		return nil
	})
}

func (s *fakeStore) End(ctx context.Context, own participationstore.Ownership, _ participationstore.Look) error {
	return s.do(ctx, "end", func() error {
		if !s.held(own) {
			return participationstore.ErrLost
		}
		if s.look.epoch != own.Epoch || s.look.store != own.StoreEpoch {
			return participationstore.ErrRefused
		}
		r := s.find(s.look.id)
		if r.State != participationstore.StateClosing && r.State != participationstore.StateEnded {
			return fmt.Errorf("the activation is %s: %w", r.State, participationstore.ErrRefused)
		}
		r.State, r.Observed = participationstore.StateEnded, participationstore.Absent
		return nil
	})
}

var errDatabase = errors.New("the database does not answer")

// hangs is a hook: the operation gets no answer until its context ends.
func hangs(ops ...string) hook {
	return func(ctx context.Context, op string) error {
		if !slices.Contains(ops, op) {
			return nil
		}
		<-ctx.Done()
		return errDatabase
	}
}

// fails is a hook.
func fails(ops ...string) hook {
	return func(_ context.Context, op string) error {
		if slices.Contains(ops, op) {
			return errDatabase
		}
		return nil
	}
}
