// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usagegate

import (
	"context"
	"time"

	"github.com/robotelos/robotelos/usagestore"
)

// stateReader is what the store source needs of usagestore.LimitsReader.
type stateReader interface {
	Snapshot(ctx context.Context) (usagestore.LimitState, bool, error)
}

// FromStore returns a Source over the limit state in the data database.
func FromStore(r stateReader) Source { return storeSource{r} }

type storeSource struct{ r stateReader }

func (s storeSource) Snapshot(ctx context.Context) (Limits, time.Time, bool, error) {
	state, found, err := s.r.Snapshot(ctx)
	if err != nil || !found {
		return Limits{}, time.Time{}, false, err //nolint:wrapcheck // usagestore wraps its own errors
	}
	out := Limits{Accounts: make(map[string]AccountLimit, len(state.Limits))}
	for _, l := range state.Limits {
		out.Accounts[l.AccountID] = AccountLimit{Reason: l.Reason, BlockedMembers: l.BlockedMembers}
	}
	return out, state.ComputedAt, true, nil
}
