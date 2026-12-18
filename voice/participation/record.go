// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrRefused: the record does not allow this step, or does not know the activation.
	ErrRefused = errors.New("participation: the record refuses this step")
	// ErrSettling is an early question. The error is a [SettlingError].
	ErrSettling = errors.New("participation: a command can still take effect")
	// ErrPresent: the assistant is still at the provider.
	ErrPresent = errors.New("participation: assistant resource is still present")
)

// SettlingError says how long to wait until the question has an answer.
type SettlingError struct{ Wait time.Duration }

func (e *SettlingError) Error() string { return fmt.Sprintf("%v: wait %v", ErrSettling, e.Wait) }

// Unwrap makes errors.Is(err, ErrSettling) true.
func (e *SettlingError) Unwrap() error { return ErrSettling }

// Operation is a command to the provider that can bring the assistant in.
type Operation string

const (
	Create Operation = "create"
	Attach Operation = "attach"
)

// Outcome is what a command left behind.
type Outcome string

const (
	// Present: the resource exists. After an attach it does not say that the attach succeeded.
	Present Outcome = "present"
	// NothingCreated: the create proved that it left nothing. An attach cannot prove that.
	NothingCreated Outcome = "nothing"
	// Unclear: nobody knows what the command did.
	Unclear Outcome = "unclear"
)

// Record keeps what the assistant of one call did, so that another process can clean up. It belongs to one owner of the
// call and is safe for concurrent use.
//
// Every method except AudioAllowed can take time. The session calls none of them while it holds its lock, and gives each
// one a context with a limit. A Record returns soon after that context has ended. An error holds no principal and no
// grant, because it is logged. The rules of a Record are in the package recordtest, which every Record has to pass.
type Record interface {
	// Reserve stores the request, or returns what is stored for the same ID. The request is the same when ID, Scope, Grant
	// and ConsentRevision are; ResourceID and Permission may differ, and the stored ones stay. Another activation that has
	// not ended is ErrBusy, another request with the same ID ErrConflict.
	Reserve(ctx context.Context, e Entry) (Stored, error)
	// RenewPermission gives the activation a permission of this length from now on, and returns the end that counts then, on
	// the local clock. A longer permission stays. Only one that still runs is renewed, of an activation that has to come in or
	// takes part: one that has ended, or whose audio was refused once, never comes back. ErrRefused is final for the
	// activation, and its audio is closed already. After every other error the old end counts, and the caller may ask again
	// until then; ErrDenied says that the length itself is wrong, for example too short for the record. The [Session] does not
	// call it yet (issue #534, slice P4b), so its assistant leaves after the fixed time given to [New].
	RenewPermission(ctx context.Context, id string, permission time.Duration) (end time.Time, err error)
	// Begin stores that a command is on its way. Every error means: send nothing. After an unclear command none begins.
	Begin(ctx context.Context, id string, op Operation) (Permit, error)
	// Finish stores the outcome of the command that Begin stored.
	Finish(ctx context.Context, id string, op Operation, outcome Outcome) error
	// Activate stores that the assistant takes part.
	Activate(ctx context.Context, id string) error
	// Close stores that the assistant has to go, for good. It can be repeated.
	Close(ctx context.Context, id string) error
	// ConfirmGone ends a closed activation when exists says no at a moment at which no says something: after the settle time
	// of the last command. Before that it is a [SettlingError] and does not ask. ErrPresent: the resource is still there. An
	// activation for which no command was begun ends without the question. It can be repeated.
	ConfirmGone(ctx context.Context, id string, exists func(context.Context) (bool, error)) error
	// AudioAllowed is asked for each audio frame of an active activation, under the lock of the session. It never blocks: it
	// does not wait for a lock that is held during a request to a database or a provider. Once it was false for an
	// activation, it stays false for that one.
	AudioAllowed(now time.Time) bool
}

// Entry is a request as the record stores it.
type Entry struct {
	ID string
	// ResourceID is the name of the assistant at the provider.
	ResourceID      string
	Scope           Scope
	Grant           string
	ConsentRevision uint64
	// Permission is how long the permission lasts from now on.
	Permission time.Duration
}

// Stored is the answer of the record to a request.
type Stored struct {
	// Fresh is true only for the one call that stored the request.
	Fresh      bool
	ResourceID string
	State      State
	// PermissionUntil is on the local clock: no audio is allowed from then on. Only a fresh request has it.
	PermissionUntil time.Time
}

// Permit allows one command to be sent once. The sender asks Expired directly before it sends.
type Permit struct {
	// SendBefore also bounds the request itself.
	SendBefore time.Time
	// Expired only compares times. It never waits.
	Expired func(now time.Time) bool
}
