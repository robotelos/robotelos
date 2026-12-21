// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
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
	// beforeCall is like before, and knows the call.
	beforeCall func(ctx context.Context, key participationstore.Key, op string) error
	storeEpoch string
	rotatedAt  time.Time
	*fakeCall  // the one of testKey
	calls      map[participationstore.Key]*fakeCall
	steps      []string
	claims     []time.Time
	renewals   []time.Time
	finds      []time.Time
	asked      [][]string // the names of each question which of them are in use
}

// fakeCall is the row of one call and its activations.
type fakeCall struct {
	owner      string
	epoch      int64
	rowStore   string // the store epoch of the call
	leaseUntil time.Time
	rows       []*row
	look       lookFor
}

// hook runs beside an operation of the store, which it knows by name.
type hook func(ctx context.Context, op string) error

type row struct {
	participationstore.Activation
	request   participationstore.Request
	created   time.Time
	nextCheck time.Time
	checks    int
}

type lookFor struct {
	id    string
	epoch int64
	store string
}

func newFakeStore() *fakeStore {
	first := &fakeCall{rowStore: "first"}
	return &fakeStore{
		timing:     participationstore.Timing{Lease: 6 * time.Second, Margin: time.Second, Command: 5 * time.Second, Settle: 5 * time.Second},
		storeEpoch: "first", rotatedAt: time.Now().Add(-time.Hour),
		fakeCall: first, calls: map[participationstore.Key]*fakeCall{testKey: first},
	}
}

// callOf returns the call, which it creates when nobody has asked for it. It requires mu.
func (s *fakeStore) callOf(key participationstore.Key) *fakeCall {
	c := s.calls[key]
	if c == nil {
		c = &fakeCall{rowStore: s.storeEpoch}
		s.calls[key] = c
	}
	return c
}

func (s *fakeStore) do(ctx context.Context, key participationstore.Key, op string, change func(c *fakeCall) error) error {
	s.mu.Lock()
	before, beforeCall := s.before, s.beforeCall
	s.mu.Unlock()
	if beforeCall != nil {
		if err := beforeCall(ctx, key, op); err != nil {
			return err
		}
	}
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
		err, after = change(s.callOf(key)), s.after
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

func (c *fakeCall) find(id string) *row {
	i := slices.IndexFunc(c.rows, func(r *row) bool { return r.ID == id })
	if i < 0 {
		return nil
	}
	return c.rows[i]
}

func (c *fakeCall) running() bool { return c.owner != "" && time.Now().Before(c.leaseUntil) }

func (c *fakeCall) held(own participationstore.Ownership) bool {
	return c.owner == own.Owner && c.epoch == own.Epoch && c.rowStore == own.StoreEpoch
}

func (c *fakeCall) open() []participationstore.Activation {
	var open []participationstore.Activation
	for _, r := range c.rows {
		if r.State != participationstore.StateEnded {
			open = append(open, r.Activation)
		}
	}
	return open
}

func (s *fakeStore) keep(c *fakeCall, start time.Time, key participationstore.Key) participationstore.Ownership {
	c.leaseUntil = time.Now().Add(s.timing.Lease)
	return participationstore.Ownership{
		Key: key, Owner: c.owner, Epoch: c.epoch, StoreEpoch: c.rowStore, CleanupOnly: c.rowStore != s.storeEpoch,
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
	err = s.do(ctx, key, "claim", func(c *fakeCall) error {
		s.claims = append(s.claims, start)
		if c.owner != owner && c.running() {
			return participationstore.ErrOwned
		}
		rowStore := c.rowStore
		if len(c.open()) == 0 {
			rowStore = s.storeEpoch
		}
		if c.owner != owner || !c.running() || rowStore != c.rowStore {
			c.epoch++
			for _, r := range c.rows {
				if r.State == participationstore.StateReserved || r.State == participationstore.StateActive {
					r.close()
				}
			}
		}
		c.owner, c.rowStore = owner, rowStore
		own, open = s.keep(c, start, key), c.open()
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
	err = s.do(ctx, old.Key, "renew", func(c *fakeCall) error {
		s.renewals = append(s.renewals, start)
		if !c.held(old) || !c.running() {
			return participationstore.ErrLost
		}
		own, open = s.keep(c, start, old.Key), c.open()
		return nil
	})
	return inTime(own, open, err)
}

func (s *fakeStore) Release(ctx context.Context, own participationstore.Ownership) error {
	return s.do(ctx, own.Key, "release", func(c *fakeCall) error {
		released := own
		released.Owner = ""
		if c.held(released) {
			return nil
		}
		if !c.held(own) {
			return participationstore.ErrLost
		}
		for _, a := range c.open() {
			if a.State != participationstore.StateWrittenOff {
				return participationstore.ErrBusy
			}
		}
		c.owner = ""
		return nil
	})
}

func (s *fakeStore) Reserve(ctx context.Context, own participationstore.Ownership, r participationstore.Request) (
	a participationstore.Activation, fresh bool, err error,
) {
	start := time.Now()
	err = s.do(ctx, own.Key, "reserve", func(c *fakeCall) error {
		if r.Permission <= s.timing.Margin {
			return participationstore.ErrInvalid
		}
		if known := c.find(r.ID); known != nil {
			same := r
			same.Resource, same.Provider, same.Permission = known.request.Resource, known.request.Provider, known.request.Permission
			if same != known.request {
				return participationstore.ErrConflict
			}
			a = known.Activation
			return nil
		}
		switch {
		case !c.held(own) || !c.running():
			return participationstore.ErrLost
		case c.rowStore != s.storeEpoch:
			return participationstore.ErrOldStore
		case time.Until(s.restored()) > 0:
			return &participationstore.SettlingError{Wait: time.Until(s.restored())}
		case len(c.open()) > 0:
			return participationstore.ErrBusy
		}
		a = participationstore.Activation{
			ID: r.ID, OwnerEpoch: c.epoch, Provider: r.Provider, Resource: r.Resource, PermissionUntil: time.Now().Add(r.Permission),
			State: participationstore.StateReserved, Wanted: participationstore.Present, Observed: participationstore.None,
		}
		c.rows, fresh = append(c.rows, &row{Activation: a, request: r, created: time.Now()}), true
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

func (s *fakeStore) Receipt(ctx context.Context, key participationstore.Key, id string) (a participationstore.Activation, err error) {
	err = s.do(ctx, key, "receipt", func(c *fakeCall) error {
		r := c.find(id)
		if r == nil {
			return participationstore.ErrNotFound
		}
		a = r.Activation
		return nil
	})
	return a, err
}

// owned runs change with one activation for the owner of the call.
func (s *fakeStore) owned(ctx context.Context, op string, own participationstore.Ownership, id string, change func(*fakeCall, *row) error) error {
	return s.do(ctx, own.Key, op, func(c *fakeCall) error {
		if !c.held(own) {
			return participationstore.ErrLost
		}
		r := c.find(id)
		if r == nil {
			return participationstore.ErrNotFound
		}
		return change(c, r)
	})
}

func (s *fakeStore) RenewPermission(
	ctx context.Context, own participationstore.Ownership, id string, permission time.Duration,
) (validUntil time.Time, err error) {
	if permission <= s.timing.Margin {
		return time.Time{}, participationstore.ErrInvalid
	}
	start := time.Now()
	err = s.owned(ctx, "renew permission", own, id, func(c *fakeCall, r *row) error {
		open := r.State == participationstore.StateReserved || r.State == participationstore.StateActive
		switch {
		case c.rowStore != s.storeEpoch:
			return participationstore.ErrOldStore
		case r.OwnerEpoch != c.epoch || !c.running() || !open || r.Wanted != participationstore.Present ||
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

func (s *fakeStore) mayComeIn(c *fakeCall, r *row) error {
	switch {
	case c.rowStore != s.storeEpoch:
		return participationstore.ErrOldStore
	case r.OwnerEpoch != c.epoch || r.State != participationstore.StateReserved || r.Wanted != participationstore.Present ||
		!time.Now().Before(r.PermissionUntil):
		return participationstore.ErrRefused
	case r.Operation != "" || r.Observed == participationstore.Unknown:
		return participationstore.ErrUnclear
	}
	return nil
}

func (s *fakeStore) Begin(ctx context.Context, own participationstore.Ownership, id, op string) (cmd participationstore.Command, err error) {
	err = s.owned(ctx, "begin "+op, own, id, func(c *fakeCall, r *row) error {
		if own.Expired(time.Now()) || time.Until(c.leaseUntil) < s.timing.Margin {
			return participationstore.ErrLost
		}
		if err := s.mayComeIn(c, r); err != nil {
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
	return s.owned(ctx, "finish "+op, own, id, func(_ *fakeCall, r *row) error {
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
	return s.owned(ctx, "activate", own, id, func(c *fakeCall, r *row) error {
		if !c.running() {
			return participationstore.ErrLost
		}
		if r.State == participationstore.StateActive && r.OwnerEpoch == c.epoch && r.Wanted == participationstore.Present {
			return nil
		}
		if err := s.mayComeIn(c, r); err != nil {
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
	return s.owned(ctx, "close", own, id, func(_ *fakeCall, r *row) error {
		if r.State != participationstore.StateEnded && r.State != participationstore.StateWrittenOff {
			r.close()
		}
		return nil
	})
}

func (s *fakeStore) EndUnused(ctx context.Context, own participationstore.Ownership, id string) error {
	return s.owned(ctx, "end unused", own, id, func(c *fakeCall, r *row) error {
		switch {
		case r.State == participationstore.StateEnded:
			return nil
		case r.State == participationstore.StateWrittenOff:
			return participationstore.ErrRefused
		case c.rowStore != s.storeEpoch:
			return participationstore.ErrOldStore
		case !r.SettleAfter.IsZero():
			return &participationstore.SettlingError{Wait: max(0, time.Until(r.SettleAfter))}
		}
		r.State, r.Wanted = participationstore.StateEnded, participationstore.Absent
		return nil
	})
}

func (s *fakeStore) StartLook(ctx context.Context, own participationstore.Ownership, id string) (participationstore.Look, error) {
	return participationstore.Look{}, s.owned(ctx, "look", own, id, func(c *fakeCall, r *row) error {
		if r.State != participationstore.StateClosing {
			return participationstore.ErrRefused
		}
		settled := r.SettleAfter
		if c.rowStore != s.storeEpoch && s.restored().After(settled) {
			settled = s.restored()
		}
		if wait := time.Until(settled); wait > 0 {
			return &participationstore.SettlingError{Wait: wait}
		}
		c.look = lookFor{id, c.epoch, c.rowStore} // a Look of another package cannot be made here
		return nil
	})
}

func (s *fakeStore) End(ctx context.Context, own participationstore.Ownership, _ participationstore.Look) error {
	return s.do(ctx, own.Key, "end", func(c *fakeCall) error {
		if !c.held(own) {
			return participationstore.ErrLost
		}
		if c.look.epoch != own.Epoch || c.look.store != own.StoreEpoch {
			return participationstore.ErrRefused
		}
		r := c.find(c.look.id)
		if r.State != participationstore.StateClosing && r.State != participationstore.StateEnded {
			return fmt.Errorf("the activation is %s: %w", r.State, participationstore.ErrRefused)
		}
		r.State, r.Observed = participationstore.StateEnded, participationstore.Absent
		return nil
	})
}

// setNextCheck writes when the call is looked at again.
func (s *fakeStore) setNextCheck(ctx context.Context, op string, own participationstore.Ownership, first, most time.Duration, tries int) error {
	return s.do(ctx, own.Key, op, func(c *fakeCall) error {
		if !c.held(own) {
			return participationstore.ErrLost
		}
		for _, r := range c.rows {
			if r.State != participationstore.StateEnded && r.State != participationstore.StateWrittenOff {
				r.checks += tries
				r.nextCheck = time.Now().Add(min(most, first<<min(max(r.checks-1, 0), 30)))
			}
		}
		return nil
	})
}

func (s *fakeStore) StartCheck(ctx context.Context, own participationstore.Ownership, first, most time.Duration) error {
	return s.setNextCheck(ctx, "start check", own, first, most, 1)
}

func (s *fakeStore) Postpone(ctx context.Context, own participationstore.Ownership, first, most time.Duration) error {
	return s.setNextCheck(ctx, "postpone", own, first, most, 0)
}

func (s *fakeStore) LongestWait() time.Duration {
	return max(s.timing.Lease, s.timing.Command) + s.timing.Settle
}

// Stranded is the finder on the same rows.
func (s *fakeStore) Stranded(ctx context.Context, provider, prefix string, limit int) (keys []participationstore.Key, err error) {
	asked := time.Now()
	err = s.do(ctx, participationstore.Key{}, "find", func(*fakeCall) error {
		s.finds = append(s.finds, asked)
		found := map[participationstore.Key]*row{}
		for key, c := range s.calls {
			for _, r := range c.rows {
				open := r.State != participationstore.StateEnded && r.State != participationstore.StateWrittenOff
				if open && r.Provider == provider && strings.HasPrefix(r.Resource, prefix) && !c.running() && !r.nextCheck.After(time.Now()) {
					found[key] = r
				}
			}
		}
		keys = slices.SortedFunc(maps.Keys(found), func(a, b participationstore.Key) int {
			return cmp.Or(found[a].nextCheck.Compare(found[b].nextCheck), found[a].created.Compare(found[b].created),
				cmp.Compare(a.Account, b.Account), cmp.Compare(a.Call, b.Call), cmp.Compare(a.Generation, b.Generation))
		})
		keys = keys[:min(len(keys), limit)]
		return nil
	})
	return keys, err
}

// InUse is the question of the search on the same rows, in every account and on every media server.
func (s *fakeStore) InUse(ctx context.Context, names []string) (used map[string]struct{}, err error) {
	err = s.do(ctx, participationstore.Key{}, "in use", func(*fakeCall) error {
		s.asked = append(s.asked, slices.Clone(names))
		used = map[string]struct{}{}
		for _, c := range s.calls {
			for _, r := range c.rows {
				if r.State != participationstore.StateEnded && r.State != participationstore.StateWrittenOff && slices.Contains(names, r.Resource) {
					used[r.Resource] = struct{}{}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return used, nil
}

// plant writes an open activation of another call, as an owner does before it creates the resource.
func (s *fakeStore) plant(key participationstore.Key, resource string) {
	s.edit(func() {
		c := s.callOf(key)
		r := &row{}
		r.ID, r.Provider, r.Resource, r.State, r.Wanted = "planted", "media", resource, participationstore.StateReserved, participationstore.Present
		c.rows = append(c.rows, r)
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
