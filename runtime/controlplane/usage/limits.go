// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/protocol/usage"
)

// AccountLimit is what stops one account: the account itself (Reason set) or the members who used up their budget.
type AccountLimit struct {
	AccountID      string
	Reason         string
	BlockedMembers []string
	// MembersUnknown is true when the budgets of this account's members could not be checked (the meter failed for it). The
	// suspension, if any, is known; the blocked members are not, and the publisher keeps the ones it published last.
	MembersUnknown bool
}

// NewLimitsService returns a Service that can compute limits and nothing else: the usage role has no application pool.
func NewLimitsService(control *pgxpool.Pool, meter Meter) (*Service, error) {
	if control == nil || meter == nil {
		return nil, errors.New("usage service: a control pool and a meter are required")
	}
	return &Service{control: control, meter: meter, now: time.Now}, nil
}

// Limits computes, for the whole platform, which accounts are suspended and which members used up their budget. It is the state
// the data plane's gate refuses on (slice S6); the data plane never asks the meter itself.
//
// A suspension needs no meter, so it is always part of the state. When the meter cannot be read for one account, that account is
// marked MembersUnknown and the others are still computed: the publisher keeps the blocked members it published for it, so a
// failing meter neither lifts a suspension nor unblocks a member. Only a failure of the control database returns an error.
// An allowance that is used up does not stop an account here: overage is billed (the default of ADR 0046); a block on exhaustion
// needs a setting that does not exist yet.
func (s *Service) Limits(ctx context.Context) ([]AccountLimit, error) {
	byAccount := map[string]*AccountLimit{}
	get := func(id string) *AccountLimit {
		l, ok := byAccount[id]
		if !ok {
			l = &AccountLimit{AccountID: id}
			byAccount[id] = l
		}
		return l
	}

	rows, err := s.control.Query(ctx, `SELECT account_id::text FROM usage_suspensions`)
	if err != nil {
		return nil, fmt.Errorf("read the suspensions: %w", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, fmt.Errorf("read a suspension: %w", err)
		}
		get(id).Reason = usage.ReasonSuspended
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the suspensions: %w", err)
	}

	type budget struct {
		member  string
		credits int64
	}
	budgets := map[string][]budget{}
	brows, err := s.control.Query(ctx, `SELECT account_id::text, member_id::text, credits FROM robotelos_usage_member_budgets_in_force()`)
	if err != nil {
		return nil, fmt.Errorf("read the budgets: %w", err)
	}
	for brows.Next() {
		var account string
		var b budget
		if err := brows.Scan(&account, &b.member, &b.credits); err != nil {
			brows.Close()
			return nil, fmt.Errorf("read a budget: %w", err)
		}
		budgets[account] = append(budgets[account], b)
	}
	brows.Close()
	if err := brows.Err(); err != nil {
		return nil, fmt.Errorf("read the budgets: %w", err)
	}

	// Once the meter has failed, the rest are not asked: a meter that hangs would cost its timeout for every account, and the state
	// would be too old to trust when it is published, suspensions included.
	meterFailed := false
	for account, list := range budgets {
		var used map[string]float64
		ready, err := s.customerReady(ctx, account)
		if err != nil {
			return nil, err
		}
		if ready {
			if meterFailed {
				get(account).MembersUnknown = true
				continue
			}
			breakdown, err := s.breakdown(ctx, account, true)
			if err != nil {
				// Only a meter that is down stops the asking: an error of one account (a refusal, a bad answer) must not mark the
				// accounts that happen to come after it.
				meterFailed = errors.Is(err, ErrUnavailable) || ctx.Err() != nil
				get(account).MembersUnknown = true
				continue
			}
			used = memberUsed(breakdown)
		}
		for _, b := range list {
			if used[b.member] >= float64(b.credits) {
				l := get(account)
				l.BlockedMembers = append(l.BlockedMembers, b.member)
			}
		}
	}

	out := make([]AccountLimit, 0, len(byAccount))
	for _, l := range byAccount {
		sort.Strings(l.BlockedMembers)
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AccountID < out[j].AccountID })
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}
