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
// It is all or nothing. When the meter cannot be read for one account it returns an error and no state: a partial state would lift
// the limits of the accounts it left out, and the data plane keeps the last complete state until its bound runs out instead.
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

	rows, err := s.control.Query(ctx, `SELECT account_id::text FROM usage_allowances WHERE suspended`)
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

	for account, list := range budgets {
		var used map[string]float64
		if ready, err := s.customerReady(ctx, account); err != nil {
			return nil, err
		} else if ready {
			breakdown, err := s.breakdown(ctx, account)
			if err != nil {
				return nil, fmt.Errorf("account %s: %w", account, err)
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
