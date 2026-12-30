// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// The commands to the media server that can bring the assistant in. The store records no remove: a process may always take its own
// assistant out.
const (
	Create = "create"
	Attach = "attach"
)

// The results of a command besides [Present]. Present means that the resource exists, not that the command succeeded.
const (
	// NothingCreated: the create proved that it left nothing. An attach cannot prove that.
	NothingCreated = None
	// Unclear: nobody knows what the command did.
	Unclear = Unknown
)

// Command is the permission to send one command to the media server. The caller asks [Command.Expired] directly before it sends, and
// also bounds the request by SendBefore.
//
// That does not cover a pause between the question and the sending, a machine on which both clocks stand, and a late delivery. Only the
// settle time covers these.
type Command struct {
	Operation string
	// Provider and Resource name the assistant on the media server.
	Provider string
	Resource string
	// SendBefore is on the local clock, counted from before the request of Begin. On the steady clock it is never after the end of the
	// ownership.
	SendBefore time.Time

	// The end of the ownership. After a suspension of the machine it can come first on the wall clock and second on the steady one.
	lease time.Time
}

// Expired reports whether the command must not be sent any more, on the steady clock or on the wall clock.
func (c Command) Expired(now time.Time) bool {
	return expired(c.SendBefore, now) || expired(c.lease, now)
}

// Begin writes down that a create or an attach is on its way, before the caller sends it. Every error means: send nothing. After a lost
// answer to the commit, an ErrLate or an ErrLost, the row can say that the command is on its way.
//
// It needs the owner with a lease that runs for at least the margin, and the activation that this owner epoch reserved, still reserved
// and wanted, with a permission that has not ended. A create begins when nothing was created, and after an earlier one only when its
// settle time has passed ([SettlingError]). An attach begins for a resource that was seen. After an unclear command none begins
// ([ErrUnclear]).
func (s *Store) Begin(ctx context.Context, own Ownership, activationID, op string) (Command, error) {
	if err := checkCommand(op); err != nil {
		return Command{}, err
	}
	var cmd Command
	err := s.owned(ctx, own, activationID, func(tx *sql.Tx, c call, a Activation) error {
		if own.Expired(c.start) || c.leaseUntil.Before(c.now.Add(s.timing.Margin)) {
			return ErrLost
		}
		if err := mayComeIn(own, c, a); err != nil {
			return err
		}
		switch {
		case op == Create && a.Observed != None:
			return fmt.Errorf("%w: a create begins only when nothing was created", ErrRefused)
		case op == Create && a.SettleAfter.After(c.now):
			return &SettlingError{Wait: a.SettleAfter.Sub(c.now)}
		case op == Attach && a.Observed != Present:
			return fmt.Errorf("%w: an attach begins only for a resource that was seen", ErrRefused)
		}
		deadline := c.now.Add(s.timing.Command)
		if _, err := update(ctx, tx, own.Key, activationID, `operation = $5, operation_epoch = $6, operation_deadline = $7,
			observed = 'unknown', settle_after = GREATEST(settle_after, $8), updated_at = clock_timestamp()`,
			op, own.Epoch, deadline, deadline.Add(s.timing.Settle)); err != nil {
			return err
		}
		cmd = Command{
			Operation: op, Provider: a.Provider, Resource: a.Resource, SendBefore: c.start.Add(s.timing.Command), lease: own.ValidUntil,
		}
		if own.ValidUntil.Before(cmd.SendBefore) {
			cmd.SendBefore = own.ValidUntil
		}
		return nil
	})
	if err != nil {
		return Command{}, err
	}
	// The commit can come after the deadline, and then another owner may already have settled the activation.
	now := s.now()
	if own.Expired(now) {
		return Command{}, fmt.Errorf("%w: the answer came after the lease", ErrLost)
	}
	if cmd.Expired(now) {
		return Command{}, ErrLate
	}
	return cmd, nil
}

func checkCommand(op string) error {
	if op != Create && op != Attach {
		return fmt.Errorf("%w: the command is create or attach", ErrInvalid)
	}
	return nil
}

// mayComeIn checks what Begin and Activate both need, except for the lease.
func mayComeIn(own Ownership, c call, a Activation) error {
	switch {
	case c.storeEpoch != c.currentStore:
		return ErrOldStore
	case a.OwnerEpoch != own.Epoch:
		return fmt.Errorf("%w: another owner epoch reserved the activation", ErrRefused)
	case a.State != StateReserved:
		return fmt.Errorf("%w: the activation is %s", ErrRefused, a.State)
	case a.Wanted != Present:
		return fmt.Errorf("%w: the activation is not wanted any more", ErrRefused)
	case !a.PermissionUntil.After(c.now):
		return fmt.Errorf("%w: the permission has ended", ErrRefused)
	case a.Operation != "" || a.Observed == Unknown:
		return ErrUnclear
	}
	return nil
}

// Finish writes the result of the command that Begin recorded: [Present], [NothingCreated] (only for a create) or [Unclear]. The owner
// needs its epoch and no running lease. A repeated result changes nothing.
//
// When the activation is closing, ended or written off, Finish writes nothing and is no error, because only a look decides there.
//
// An ErrConflict means that the row does not know this command. The caller closes the activation and removes the resource. It never
// begins the command again.
func (s *Store) Finish(ctx context.Context, own Ownership, activationID, op, result string) error {
	if err := checkCommand(op); err != nil {
		return err
	}
	if result != Present && result != Unclear && (result != NothingCreated || op != Create) {
		return fmt.Errorf("%w: the result is present, unknown, or after a create none", ErrInvalid)
	}
	return s.owned(ctx, own, activationID, func(tx *sql.Tx, _ call, a Activation) error {
		switch {
		case a.State == StateClosing || a.final():
			return nil
		case a.Operation == op && a.OperationEpoch == own.Epoch:
			_, err := update(ctx, tx, own.Key, activationID,
				`operation = '', operation_deadline = NULL, observed = $5, updated_at = clock_timestamp()`, result)
			return err
		case a.Operation == "" && a.Observed == result:
			// Written before. Or the begin was never stored, and nothing was created.
			return nil
		}
		return fmt.Errorf("the result of a command: %w", ErrConflict)
	})
}

// Activate makes a reserved activation active. It needs the owner with a running lease, and the activation that this owner epoch
// reserved, still wanted, with a permission that has not ended, a resource that was seen and no command on its way. A repeated call
// changes nothing.
//
// The row does not show whether the resource was attached. The owner calls Activate only after the attach.
func (s *Store) Activate(ctx context.Context, own Ownership, activationID string) error {
	return s.owned(ctx, own, activationID, func(tx *sql.Tx, c call, a Activation) error {
		if !c.running {
			return ErrLost
		}
		if c.storeEpoch == c.currentStore && a.State == StateActive && a.OwnerEpoch == own.Epoch && a.Wanted == Present {
			return nil
		}
		if err := mayComeIn(own, c, a); err != nil {
			return err
		}
		if a.Observed != Present {
			return fmt.Errorf("%w: only a resource that was seen becomes active", ErrRefused)
		}
		_, err := update(ctx, tx, own.Key, activationID, `state = 'active', updated_at = clock_timestamp()`)
		return err
	})
}

// Look is the permission to ask the media server whether the resource of a closing activation is gone. [Store.StartLook] gives it.
//
// A look can be kept and used twice, and the type cannot prevent that. When the resource was found, the owner removes it and starts a
// new look.
type Look struct {
	key        Key
	id         string
	epoch      int64 // of the owner that looks, not of the one that reserved the activation
	storeEpoch string
	provider   string
	resource   string
}

// Provider names the media server to ask.
func (l Look) Provider() string { return l.provider }

// Resource is the name of the assistant on the media server.
func (l Look) Resource() string { return l.resource }

// StartLook allows the owner to look for the resource of a closing activation, also of one that an earlier owner reserved. Before the
// settle time has passed, the absence of the resource proves nothing: [SettlingError]. After a restore of the database it also waits
// until no lease and no command of the older life can still run.
//
// The owner asks the media server only after StartLook has returned. It needs its epoch and no running lease.
func (s *Store) StartLook(ctx context.Context, own Ownership, activationID string) (Look, error) {
	var look Look
	err := s.owned(ctx, own, activationID, func(_ *sql.Tx, c call, a Activation) error {
		if a.State != StateClosing {
			return fmt.Errorf("%w: the activation is %s", ErrRefused, a.State)
		}
		settled := a.SettleAfter
		if restored := s.settledAfterRestore(c); c.storeEpoch != c.currentStore && restored.After(settled) {
			settled = restored
		}
		if settled.After(c.now) {
			return &SettlingError{Wait: settled.Sub(c.now)}
		}
		look = Look{key: own.Key, id: a.ID, epoch: own.Epoch, storeEpoch: own.StoreEpoch, provider: a.Provider, resource: a.Resource}
		return nil
	})
	if err != nil {
		return Look{}, err
	}
	return look, nil
}

// End ends a closing activation whose resource the media server did not find in this look. The look has to be of the same call, owner
// epoch and store epoch; otherwise the owner looks again ([ErrRefused]). It needs no running lease. A repeated end changes nothing.
func (s *Store) End(ctx context.Context, own Ownership, look Look) error {
	if look == (Look{}) {
		return fmt.Errorf("%w: no look", ErrInvalid)
	}
	if err := own.Key.check(); err != nil {
		return err
	}
	return s.inCall(ctx, own.Key, ErrLost, func(tx *sql.Tx, c call) error {
		if !c.heldBy(own) {
			return ErrLost
		}
		if look.key != own.Key || look.epoch != own.Epoch || look.storeEpoch != own.StoreEpoch {
			return fmt.Errorf("%w: the look is not of this owner epoch and call, look again", ErrRefused)
		}
		a, err := find(ctx, tx, own.Key, look.id)
		if err != nil {
			return err
		}
		switch a.State {
		case StateEnded:
			return nil
		case StateClosing:
			_, err := update(ctx, tx, own.Key, look.id, `observed = 'absent', `+setEnded)
			return err
		}
		return fmt.Errorf("%w: the activation is %s", ErrRefused, a.State)
	})
}
