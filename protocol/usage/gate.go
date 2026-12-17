// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage

import (
	"context"
	"errors"
)

// The reasons a call is refused. They name a state of the account or the member, never a cause inside the meter.
const (
	// ReasonSuspended: the platform suspended the account's allowance.
	ReasonSuspended = "suspended"
	// ReasonAllowance: the account used up an allowance that does not bill overage.
	ReasonAllowance = "allowance"
	// ReasonMemberBudget: the member used up the budget an owner set.
	ReasonMemberBudget = "member_budget"
)

// ErrLimitReached is what a refused call fails with. It is final: the same call fails the same way until the limit is lifted, so a
// caller must not retry it. Test with errors.Is; use LimitError for the reason.
var ErrLimitReached = errors.New("usage: the limit is reached")

// LimitError is a refusal with its reason.
type LimitError struct{ Reason string }

func (e *LimitError) Error() string { return "usage: the limit is reached (" + e.Reason + ")" }

// Is makes every LimitError match ErrLimitReached.
func (e *LimitError) Is(target error) bool { return target == ErrLimitReached }

// Gate decides before a model call whether the origin may spend. It answers nil to admit, a *LimitError to refuse, and any other
// error when it cannot decide; the caller then lets the call run (the gate fails open) and counts the failure. Admit must be fast
// and must not do I/O of its own: it reads a state the platform keeps fresh.
type Gate interface {
	Admit(ctx context.Context, o *Origin) error
}
