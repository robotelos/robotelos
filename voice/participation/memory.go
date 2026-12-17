// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Timing holds the times of a record. There are no defaults, because they are properties of the media server.
type Timing struct {
	// Command is the time to send one command. Settle is the time after which a late one has shown itself.
	Command, Settle time.Duration
}

// Memory is a [Record] of one call for tests and labs. It is gone with its process, so nothing can clean up after that.
type Memory struct {
	timing Timing

	mu      sync.Mutex
	entries map[string]*memoryEntry
	open    *memoryEntry // the one that has not ended
}

type memoryEntry struct {
	Entry
	state           State
	permissionUntil time.Time
	operation       Operation // on its way, or empty
	observed        Outcome   // Unclear while a command is on its way
	settleAfter     time.Time // zero when no command was ever begun
	silenced        bool
}

// NewMemory returns an empty record.
func NewMemory(timing Timing) (*Memory, error) {
	if timing.Command <= 0 || timing.Settle <= 0 {
		return nil, fmt.Errorf("%w: command and settle time are more than zero", ErrDenied)
	}
	return &Memory{timing: timing, entries: make(map[string]*memoryEntry)}, nil
}

// Reserve implements [Record].
func (m *Memory) Reserve(ctx context.Context, e Entry) (Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return Stored{}, ended(ctx)
	}
	if known := m.entries[e.ID]; known != nil {
		same := e
		same.ResourceID, same.Permission = known.ResourceID, known.Permission
		if same != known.Entry {
			return Stored{}, ErrConflict
		}
		return Stored{ResourceID: known.ResourceID, State: known.state}, nil
	}
	if m.open != nil {
		return Stored{}, ErrBusy
	}
	m.open = &memoryEntry{Entry: e, state: Reserved, permissionUntil: time.Now().Add(e.Permission), observed: NothingCreated}
	m.entries[e.ID] = m.open
	return Stored{Fresh: true, ResourceID: e.ResourceID, State: Reserved, PermissionUntil: m.open.permissionUntil}, nil
}

// with runs change with one stored activation.
func (m *Memory) with(ctx context.Context, id string, change func(*memoryEntry) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return ended(ctx)
	}
	e := m.entries[id]
	if e == nil {
		return fmt.Errorf("%w: unknown activation", ErrRefused)
	}
	return change(e)
}

func ended(ctx context.Context) error {
	return fmt.Errorf("participation: the record was not asked in time: %w", ctx.Err())
}

// RenewPermission implements [Record].
func (m *Memory) RenewPermission(ctx context.Context, id string, permission time.Duration) (end time.Time, err error) {
	if permission <= 0 {
		return time.Time{}, fmt.Errorf("%w: a permission lasts more than zero", ErrDenied)
	}
	err = m.with(ctx, id, func(e *memoryEntry) error {
		now := time.Now()
		if !e.allowed(now) {
			return fmt.Errorf("%w: the permission has ended, or the activation is %s", ErrRefused, e.state)
		}
		if longer := now.Add(permission); longer.After(e.permissionUntil) {
			e.permissionUntil = longer
		}
		end = e.permissionUntil
		return nil
	})
	return end, err
}

// allowed answers whether the permission holds. The first no is for good.
func (e *memoryEntry) allowed(now time.Time) bool {
	e.silenced = e.silenced || e.state == Closing || e.state == Ended || expired(e.permissionUntil, now)
	return !e.silenced
}

// mayComeIn checks what Begin and Activate both need.
func (e *memoryEntry) mayComeIn() error {
	switch {
	case e.state != Reserved:
		return fmt.Errorf("%w: the activation is %s", ErrRefused, e.state)
	case expired(e.permissionUntil, time.Now()):
		return fmt.Errorf("%w: the permission has ended", ErrRefused)
	}
	return nil
}

// Begin implements [Record].
func (m *Memory) Begin(ctx context.Context, id string, op Operation) (Permit, error) {
	var sendBefore time.Time
	err := m.with(ctx, id, func(e *memoryEntry) error {
		if err := e.mayComeIn(); err != nil {
			return err
		}
		needs := NothingCreated
		if op == Attach {
			needs = Present
		}
		if e.observed != needs {
			return fmt.Errorf("%w: the resource is %s before the %s", ErrRefused, e.observed, op)
		}
		if wait := time.Until(e.settleAfter); op == Create && wait > 0 {
			return &SettlingError{Wait: wait}
		}
		sendBefore = time.Now().Add(m.timing.Command)
		e.operation, e.observed, e.settleAfter = op, Unclear, sendBefore.Add(m.timing.Settle)
		return nil
	})
	if err != nil {
		return Permit{}, err
	}
	return Permit{SendBefore: sendBefore, Expired: func(now time.Time) bool { return expired(sendBefore, now) }}, nil
}

// expired reports whether end has passed on the steady clock or on the wall clock. A suspended machine can stop the first.
func expired(end, now time.Time) bool {
	return !now.Before(end) || !now.Round(0).Before(end.Round(0))
}

// Finish implements [Record].
func (m *Memory) Finish(ctx context.Context, id string, op Operation, outcome Outcome) error {
	return m.with(ctx, id, func(e *memoryEntry) error {
		switch {
		case op == Attach && outcome == NothingCreated:
			return fmt.Errorf("%w: an attach does not prove that nothing exists", ErrRefused)
		case e.state == Closing || e.state == Ended:
			return nil // only a look decides now
		case e.operation == op:
			e.operation, e.observed = "", outcome
			return nil
		case e.operation == "" && e.observed == outcome:
			return nil
		}
		return fmt.Errorf("%w: no such command is on its way", ErrRefused)
	})
}

// Activate implements [Record].
func (m *Memory) Activate(ctx context.Context, id string) error {
	return m.with(ctx, id, func(e *memoryEntry) error {
		if e.state == Active {
			return nil
		}
		if err := e.mayComeIn(); err != nil {
			return err
		}
		if e.observed != Present {
			return fmt.Errorf("%w: no resource was seen", ErrRefused)
		}
		e.state = Active
		return nil
	})
}

// Close implements [Record].
func (m *Memory) Close(ctx context.Context, id string) error {
	return m.with(ctx, id, func(e *memoryEntry) error {
		if e.state != Ended {
			e.state, e.operation = Closing, ""
		}
		return nil
	})
}

// ConfirmGone implements [Record].
func (m *Memory) ConfirmGone(ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
	look := false
	err := m.with(ctx, id, func(e *memoryEntry) error {
		switch wait := time.Until(e.settleAfter); {
		case e.state == Ended:
			return nil
		case e.state != Closing:
			return fmt.Errorf("%w: the activation is %s", ErrRefused, e.state)
		case e.settleAfter.IsZero():
			m.end(e)
			return nil
		case wait > 0:
			return &SettlingError{Wait: wait}
		}
		look = true
		return nil
	})
	if err != nil || !look {
		return err
	}
	// Without the lock, because the provider can take its time and AudioAllowed must not wait for it.
	present, err := exists(ctx)
	if err != nil {
		return fmt.Errorf("participation: look for the resource: %w", err)
	}
	if present {
		return ErrPresent
	}
	return m.with(ctx, id, func(e *memoryEntry) error {
		m.end(e)
		return nil
	})
}

// end requires the lock.
func (m *Memory) end(e *memoryEntry) {
	e.state = Ended
	if m.open == e {
		m.open = nil
	}
}

// AudioAllowed implements [Record]. Nobody holds the lock during a request.
func (m *Memory) AudioAllowed(now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.open != nil && m.open.allowed(now)
}
