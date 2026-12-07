// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// KindMembers and KindCustomers are the two kinds of workspace (ADR 0041, slice S5). The kind is set when the account is
// created and cannot change.
const (
	KindMembers   = "members"
	KindCustomers = "customers"
)

// MemberBudget is the credits one member of a members workspace may use per period, with what the member has used.
type MemberBudget struct {
	AccountID, Member string
	Credits, Version  int64
	// Used is the credits the member used this period, in every traffic class. It reflects what the meter has processed.
	Used float64
	// Exhausted is true when Used has reached Credits. A budget of zero is exhausted at once.
	Exhausted bool
	UpdatedAt time.Time
}

// memberUsed adds up the credits per member over a breakdown. Every traffic class counts: test runs and evaluations cost money
// like live calls (owner decision Q15).
func memberUsed(rows []BreakdownRow) map[string]float64 {
	out := map[string]float64{}
	for _, r := range rows {
		if r.Member != "" {
			out[r.Member] += r.Credits
		}
	}
	return out
}

// workspace reads the kind of the account and the ids of its members, under the actor's own login and the given permission.
func (s *Service) workspace(ctx context.Context, actor core.Actor, perm core.Permission) (kind string, members map[string]bool, err error) {
	members = map[string]bool{}
	err = core.InTx(ctx, s.app, actor, perm, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT kind FROM accounts WHERE id = $1`, actor.AccountID).Scan(&kind); err != nil {
			return fmt.Errorf("read the kind: %w", err)
		}
		rows, err := tx.Query(ctx, `SELECT user_id::text FROM accounts_memberships WHERE account_id = $1`, actor.AccountID)
		if err != nil {
			return fmt.Errorf("read the members: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return fmt.Errorf("read a member: %w", err)
			}
			members[id] = true
		}
		return rows.Err()
	})
	return kind, members, err
}

// budgets lists the account's budgets of current members, with what each has used according to the breakdown.
func (s *Service) budgets(ctx context.Context, accountID string, members map[string]bool, breakdown []BreakdownRow) ([]MemberBudget, error) {
	rows, err := s.control.Query(ctx, `SELECT member_id::text, credits, version, updated_at FROM usage_member_budgets WHERE account_id = $1 ORDER BY member_id`, accountID)
	if err != nil {
		return nil, fmt.Errorf("read the budgets: %w", err)
	}
	defer rows.Close()
	used := memberUsed(breakdown)
	var out []MemberBudget
	for rows.Next() {
		b := MemberBudget{AccountID: accountID}
		if err := rows.Scan(&b.Member, &b.Credits, &b.Version, &b.UpdatedAt); err != nil {
			return nil, fmt.Errorf("read a budget: %w", err)
		}
		if !members[b.Member] {
			continue // someone who left the account keeps no visible budget
		}
		b.Used = used[b.Member]
		b.Exhausted = b.Used >= float64(b.Credits)
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the budgets: %w", err)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Used > out[j].Used })
	return out, nil
}

// ListMemberBudgets returns the budgets of the actor's account with the members' usage. A workspace for customers has none, and
// that is not an error.
func (s *Service) ListMemberBudgets(ctx context.Context, actor core.Actor) ([]MemberBudget, error) {
	kind, members, err := s.workspace(ctx, actor, core.PermUsageRead)
	if err != nil {
		return nil, err
	}
	if kind != KindMembers {
		return nil, nil
	}
	var breakdown []BreakdownRow
	if ready, err := s.customerReady(ctx, actor.AccountID); err != nil {
		return nil, err
	} else if ready {
		if breakdown, err = s.breakdown(ctx, actor.AccountID, false); err != nil {
			return nil, err
		}
	}
	return s.budgets(ctx, actor.AccountID, members, breakdown)
}

// SetMemberBudget sets what a member may use per period. The first call names version 0; later calls name the version they read
// or fail with a conflict. Only a workspace for members has budgets, and the member must belong to the account.
func (s *Service) SetMemberBudget(ctx context.Context, actor core.Actor, member string, credits, expectedVersion int64) (MemberBudget, error) {
	kind, members, err := s.workspace(ctx, actor, core.PermUsageManage)
	if err != nil {
		return MemberBudget{}, err
	}
	if kind != KindMembers {
		return MemberBudget{}, core.Errorf(core.ErrFailedPrecondition, "a workspace for customers has no member budgets")
	}
	if !core.IsUUID(member) || !members[member] {
		return MemberBudget{}, core.Errorf(core.ErrInvalid, "the member is not a member of this account")
	}
	if credits < 0 {
		return MemberBudget{}, core.Errorf(core.ErrInvalid, "a budget cannot be negative")
	}
	if expectedVersion < 0 {
		return MemberBudget{}, core.Errorf(core.ErrInvalid, "the version cannot be negative")
	}
	now := s.now().UTC()
	b := MemberBudget{AccountID: actor.AccountID, Member: member}
	if expectedVersion == 0 {
		err = s.control.QueryRow(ctx, `INSERT INTO usage_member_budgets (account_id, member_id, credits, updated_by, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $5)
			ON CONFLICT DO NOTHING RETURNING credits, version, updated_at`, actor.AccountID, member, credits, actor.UserID, now).Scan(&b.Credits, &b.Version, &b.UpdatedAt)
	} else {
		err = s.control.QueryRow(ctx, `UPDATE usage_member_budgets SET credits = $3, version = version + 1, updated_by = $4, updated_at = $5
			WHERE account_id = $1 AND member_id = $2 AND version = $6 RETURNING credits, version, updated_at`,
			actor.AccountID, member, credits, actor.UserID, now, expectedVersion).Scan(&b.Credits, &b.Version, &b.UpdatedAt)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return MemberBudget{}, core.Errorf(core.ErrConflict, "the budget moved or already exists; read it again")
	}
	if err != nil {
		return MemberBudget{}, fmt.Errorf("write the budget: %w", err)
	}
	return b, nil
}

// ClearMemberBudget removes a member's budget. Clearing a budget that is not there is not an error.
func (s *Service) ClearMemberBudget(ctx context.Context, actor core.Actor, member string) error {
	if _, _, err := s.workspace(ctx, actor, core.PermUsageManage); err != nil {
		return err
	}
	if !core.IsUUID(member) {
		return core.Errorf(core.ErrInvalid, "the member id is not valid")
	}
	if _, err := s.control.Exec(ctx, `DELETE FROM usage_member_budgets WHERE account_id = $1 AND member_id = $2`, actor.AccountID, member); err != nil {
		return fmt.Errorf("clear the budget: %w", err)
	}
	return nil
}

// customerReady says whether the account's customer is set up in the meter.
func (s *Service) customerReady(ctx context.Context, accountID string) (bool, error) {
	var state string
	err := s.control.QueryRow(ctx, `SELECT state FROM usage_customers WHERE account_id = $1`, accountID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the customer: %w", err)
	}
	return state == "ready", nil
}

// healedValue reads the entitlement of the account. An entitlement that is missing (a subscription ended and took it with it) is made
// again once, so that the account is metered and its members' budgets keep working. Only the usage worker heals: a read for a
// person must not write to the meter, where it could meet a subscription that is being made. When the entitlement cannot be made,
// the error says so and is not "not found", so the caller does not read it as "no usage". A new entitlement starts its period when it
// is made (the meter's default), so the figures of the month are not recovered by it.
func (s *Service) healedValue(ctx context.Context, accountID string) (Value, error) {
	v, err := s.meter.Value(ctx, CustomerKey(accountID), FeatureCredits)
	if !errors.Is(err, ErrNotFound) {
		return v, err
	}
	if herr := s.meter.EnsureEntitlement(ctx, CustomerKey(accountID), FeatureCredits); herr != nil {
		if errors.Is(herr, ErrManagedByPlan) {
			return Value{}, err // a plan manages it: there is nothing for us to make
		}
		return Value{}, fmt.Errorf("make the entitlement again: %w", herr)
	}
	return s.meter.Value(ctx, CustomerKey(accountID), FeatureCredits)
}

// breakdown reads the credits of the current period by traffic class and member, largest first. A missing entitlement is no usage.
func (s *Service) breakdown(ctx context.Context, accountID string, heal bool) ([]BreakdownRow, error) {
	read := s.meter.Value
	if heal {
		read = func(ctx context.Context, _, _ string) (Value, error) {
			return s.healedValue(ctx, accountID)
		}
	}
	v, err := read(ctx, CustomerKey(accountID), FeatureCredits)
	if heal && (errors.Is(err, ErrNotFound) || (err == nil && v.PeriodStart.IsZero())) {
		// The account has no entitlement and none can be made (a plan manages it and it is gone). A budget needs no entitlement:
		// it counts the calendar month in UTC, so that a member who used up the budget is still stopped.
		now := time.Now().UTC()
		return s.breakdownSince(ctx, accountID, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC))
	}
	if errors.Is(err, ErrNotFound) || (err == nil && v.PeriodStart.IsZero()) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the usage from the meter: %w", err)
	}
	return s.breakdownSince(ctx, accountID, v.PeriodStart)
}

// split reads the credits of the period by one property of the events, largest first. A group without the property is unknown.
func (s *Service) split(ctx context.Context, accountID string, since time.Time, property string) ([]SplitRow, error) {
	slices, err := s.meter.Query(ctx, SubjectKey(accountID), since, s.now().Add(time.Minute), []string{property})
	if err != nil {
		return nil, fmt.Errorf("read the usage by %s from the meter: %w", property, err)
	}
	totals := map[string]float64{}
	for _, sl := range slices {
		if sl.Value <= 0 {
			continue
		}
		name := sl.Group[property]
		if name == "" {
			name = "unknown"
		}
		totals[name] += sl.Value
	}
	out := make([]SplitRow, 0, len(totals))
	for name, credits := range totals {
		out = append(out, SplitRow{Name: name, Credits: credits})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Credits != out[j].Credits {
			return out[i].Credits > out[j].Credits
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (s *Service) breakdownSince(ctx context.Context, accountID string, since time.Time) ([]BreakdownRow, error) {
	// The meter answers in minute windows and drops the one a "to" in its middle would cut: ask until the next minute.
	slices, err := s.meter.Query(ctx, SubjectKey(accountID), since, s.now().Add(time.Minute), []string{"traffic_class", "member"})
	if err != nil {
		return nil, fmt.Errorf("read the breakdown from the meter: %w", err)
	}
	var out []BreakdownRow
	for _, sl := range slices {
		if sl.Value > 0 {
			out = append(out, BreakdownRow{TrafficClass: sl.Group["traffic_class"], Member: sl.Group["member"], Credits: sl.Value})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Credits > out[j].Credits })
	return out, nil
}

// voiceMinutes sums the minutes of the voice calls of the period. A meter that does not know the voice meter yet counts none.
func (s *Service) voiceMinutes(ctx context.Context, accountID string, since time.Time) (float64, error) {
	slices, err := s.meter.QueryMeter(ctx, MeterVoice, SubjectKey(accountID), since, s.now().Add(time.Minute), nil)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read the voice minutes from the meter: %w", err)
	}
	var total float64
	for _, sl := range slices {
		total += sl.Value
	}
	return total, nil
}
