// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// Service answers what an account has used of its allowance and lets a platform administrator set the allowance. The meter has
// no tenant isolation, so a read checks the caller's account and the usage.read permission before it asks the meter.
type Service struct {
	app     *pgxpool.Pool // robotelos_app: the permission check
	control *pgxpool.Pool // robotelos_control: allowances and customers
	meter   Meter
	isAdmin func(userID string) bool
	now     func() time.Time

	// An allowance is saved, applied to the meter and recorded in three steps (SetAllowance).
	allowances   *AllowanceStore
	applier      *AllowanceApplier
	meterTimeout time.Duration
}

// ServiceOption configures a Service.
type ServiceOption func(*Service)

// WithMeterTimeout is the bound of one call to the meter (the HTTP client's timeout; default DefaultMeterTimeout). The deadline of
// an apply and the claim of an allowance are derived from it, so it must be the client's real bound.
func WithMeterTimeout(d time.Duration) ServiceOption { return func(s *Service) { s.meterTimeout = d } }

// NewService returns a service. isAdmin says who is a platform administrator.
func NewService(app, control *pgxpool.Pool, meter Meter, isAdmin func(string) bool, opts ...ServiceOption) (*Service, error) {
	if app == nil || control == nil || meter == nil || isAdmin == nil {
		return nil, errors.New("usage service: app and control pools, a meter and an administrator check are required")
	}
	s := &Service{app: app, control: control, meter: meter, isAdmin: isAdmin, now: time.Now, meterTimeout: DefaultMeterTimeout}
	for _, o := range opts {
		o(s)
	}
	var err error
	if s.applier, err = NewAllowanceApplier(meter, s.meterTimeout); err != nil {
		return nil, fmt.Errorf("usage service: %w", err)
	}
	if s.allowances, err = NewAllowanceStore(control); err != nil {
		return nil, fmt.Errorf("usage service: %w", err)
	}
	return s, nil
}

// Report is what the Usage page shows.
type Report struct {
	AccountID string
	// Unlimited is true when no allowance is set for the account: usage is shown and nothing is limited.
	Unlimited bool
	// Allowance is the credits per month that were set, 0 with Unlimited.
	Allowance int64
	// Used, Balance and Overage are the meter's figures for the current period, in credits. They reflect the events the meter has
	// processed, not the calls of the last seconds.
	Used, Balance, Overage float64
	// Suspended is a state of its own and not the same as exhausted.
	Suspended       bool
	SuspendedReason string
	// PeriodEnd is when the allowance renews; zero when the meter did not say.
	PeriodEnd time.Time
	// Breakdown is the credits used this period by traffic class and member, largest first.
	Breakdown []BreakdownRow
	// ByEnvironment and ByFleet are the credits used this period by the environment and by the fleet the calls ran in, largest
	// first. An environment the row did not state is "unknown".
	ByEnvironment, ByFleet []SplitRow
	// VoiceMinutes is the length of the voice calls finished this period. A voice call is not rated into credits.
	VoiceMinutes float64
	// MemberBudgets are the budgets of the members of a workspace for members, with what each has used; empty without budgets.
	MemberBudgets []MemberBudget
	// CanManageBudgets is true when the caller may set and clear budgets: it holds usage.manage and the workspace is for members.
	CanManageBudgets bool
	// Provisioning is true while the account's customer is not yet set up in the meter; the figures are then zero.
	Provisioning bool
}

// SplitRow is the credits one environment or one fleet used in the period.
type SplitRow struct {
	Name    string
	Credits float64
}

// BreakdownRow is the credits one traffic class and one member used in the period.
type BreakdownRow struct {
	TrafficClass, Member string
	Credits              float64
}

// GetUsage returns the report of the actor's account. The permission is checked first; the meter is asked only after it.
func (s *Service) GetUsage(ctx context.Context, actor core.Actor) (Report, error) {
	if err := core.InTx(ctx, s.app, actor, core.PermUsageRead, func(context.Context, pgx.Tx) error { return nil }); err != nil {
		return Report{}, err
	}
	r := Report{AccountID: actor.AccountID, Unlimited: true}
	var state string
	err := s.control.QueryRow(ctx, `SELECT state FROM usage_customers WHERE account_id = $1`, actor.AccountID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && state != "ready") {
		r.Provisioning = true
		return r, nil
	}
	if err != nil {
		return Report{}, fmt.Errorf("read the customer: %w", err)
	}
	var credits int64
	var err2 error
	err = s.control.QueryRow(ctx, `SELECT credits FROM usage_allowances WHERE account_id = $1`, actor.AccountID).Scan(&credits)
	if r.Suspended, r.SuspendedReason, err2 = s.suspension(ctx, actor.AccountID); err2 != nil {
		return Report{}, err2
	}
	switch {
	case err == nil:
		r.Unlimited, r.Allowance = false, credits
	case !errors.Is(err, pgx.ErrNoRows):
		return Report{}, fmt.Errorf("read the allowance: %w", err)
	}
	v, err := s.meter.Value(ctx, CustomerKey(actor.AccountID), FeatureCredits)
	if errors.Is(err, ErrNotFound) {
		// The entitlement is gone, for example after a subscription ended: nothing limits the account and there is no figure. The
		// usage worker makes it again; a read for a person does not write to the meter.
		return r, nil
	}
	if err != nil {
		return Report{}, fmt.Errorf("read the usage from the meter: %w", err)
	}
	if r.Unlimited && v.Granted > 0 {
		// A plan grants the credits: its monthly amount is the allowance.
		r.Unlimited, r.Allowance = false, int64(v.Granted)
	}
	r.Used, r.Balance, r.Overage, r.PeriodEnd = v.Usage, v.Balance, v.Overage, v.PeriodEnd
	if !v.PeriodStart.IsZero() {
		var err error
		if r.Breakdown, err = s.breakdownSince(ctx, actor.AccountID, v.PeriodStart); err != nil {
			return Report{}, err
		}
		if r.ByEnvironment, err = s.split(ctx, actor.AccountID, v.PeriodStart, "environment"); err != nil {
			return Report{}, err
		}
		if r.ByFleet, err = s.split(ctx, actor.AccountID, v.PeriodStart, "fleet"); err != nil {
			return Report{}, err
		}
		if r.VoiceMinutes, err = s.voiceMinutes(ctx, actor.AccountID, v.PeriodStart); err != nil {
			return Report{}, err
		}
	}
	kind, members, err := s.workspace(ctx, actor, core.PermUsageRead)
	if err != nil {
		return Report{}, err
	}
	if kind == KindMembers {
		switch err := core.InTx(ctx, s.app, actor, core.PermUsageManage, func(context.Context, pgx.Tx) error { return nil }); {
		case err == nil:
			r.CanManageBudgets = true
		case !errors.Is(err, core.ErrForbidden):
			return Report{}, err
		}
		if r.MemberBudgets, err = s.budgets(ctx, actor.AccountID, members, r.Breakdown); err != nil {
			return Report{}, err
		}
	}
	return r, nil
}

// Allowance is the allowance of an account as the platform administration sees it.
type Allowance struct {
	AccountID       string
	Credits         int64
	Version         int64
	Suspended       bool
	SuspendedReason string
	UpdatedAt       time.Time
	// MeterState says whether the meter holds these credits; empty when no allowance is set (a suspension alone).
	MeterState AllowanceState
}

func (s *Service) requireAdmin(userID string) error {
	if userID == "" || !s.isAdmin(userID) {
		return core.Errorf(core.ErrForbidden, "only a platform administrator may do this")
	}
	return nil
}

// GetAllowance returns the allowance of an account; ErrNotFound when none is set.
func (s *Service) GetAllowance(ctx context.Context, adminUserID, accountID string) (Allowance, error) {
	if err := s.requireAdmin(adminUserID); err != nil {
		return Allowance{}, err
	}
	if !core.IsUUID(accountID) {
		return Allowance{}, core.Errorf(core.ErrInvalid, "the account id is not valid")
	}
	a := Allowance{AccountID: accountID}
	var state string
	err := s.control.QueryRow(ctx, `SELECT credits, version, updated_at, `+allowanceStateSQL+` FROM usage_allowances WHERE account_id = $1`, accountID).
		Scan(&a.Credits, &a.Version, &a.UpdatedAt, &state)
	a.MeterState = AllowanceState(state)
	hasAllowance := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Allowance{}, fmt.Errorf("read the allowance: %w", err)
	}
	var serr error
	if a.Suspended, a.SuspendedReason, serr = s.suspension(ctx, accountID); serr != nil {
		return Allowance{}, serr
	}
	if !hasAllowance && !a.Suspended {
		return Allowance{}, core.Errorf(core.ErrNotFound, "the account has no allowance")
	}
	return a, nil
}

// suspension reads whether the platform suspended the account, and why. A suspension does not depend on an allowance.
func (s *Service) suspension(ctx context.Context, accountID string) (bool, string, error) {
	var reason string
	err := s.control.QueryRow(ctx, `SELECT reason FROM usage_suspensions WHERE account_id = $1`, accountID).Scan(&reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", fmt.Errorf("read the suspension: %w", err)
	}
	return true, reason, nil
}

// SetAllowance sets the monthly credits of an account. The first call creates it (expectedVersion 0); later calls must name the
// version they read, or fail with a conflict. An increase grants the difference in the meter, as a monthly grant of its own. A
// decrease voids the account's grants and issues one grant of the new amount: the meter keeps what was already used, so the balance
// becomes the new amount less the usage of the period. A zero allowance is an allowance of zero, not the absence of one.
//
// The row and the meter are not one transaction, and no transaction or lock is held while the meter is called
// (robotelos/robotelos#764):
//
//  1. save: a short transaction checks the version, writes the row under a new apply sequence and claims it for this request,
//     unless another caller holds an unended claim;
//  2. apply: with no transaction open, the meter's grants are brought to the new amount (AllowanceApplier), bounded by a deadline
//     that ends before the claim;
//  3. record: a short, fenced statement writes what the meter answered.
//
// The answer carries the state the database holds afterwards: applied, or waiting for the meter when it is down, did not answer
// or another caller held the claim (the usage role applies it then). When a plan manages the account's grants the previous row is
// restored (or removed when there was none) and the call fails with FailedPrecondition, as before.
func (s *Service) SetAllowance(ctx context.Context, adminUserID, accountID string, credits, expectedVersion int64) (Allowance, error) {
	if err := s.requireAdmin(adminUserID); err != nil {
		return Allowance{}, err
	}
	if !core.IsUUID(accountID) {
		return Allowance{}, core.Errorf(core.ErrInvalid, "the account id is not valid")
	}
	if credits < 0 {
		return Allowance{}, core.Errorf(core.ErrInvalid, "the allowance cannot be negative")
	}
	// The suspension only decorates the answer. It is read before the save, so nothing can fail between the commit of the save
	// and the apply: every path after the commit records or restores, and so ends the claim.
	suspended, reason, err := s.suspension(ctx, accountID)
	if err != nil {
		return Allowance{}, err
	}
	// The apply's deadline starts before the transaction whose now() starts the claim, so the apply ends before the claim.
	applyCtx, cancel := context.WithTimeout(ctx, s.applier.Deadline())
	defer cancel()
	out, prev, c, claimed, err := s.saveAllowance(ctx, adminUserID, accountID, credits, expectedVersion)
	if err != nil {
		return Allowance{}, err
	}
	out.Suspended, out.SuspendedReason = suspended, reason
	if !claimed {
		// Another caller is changing the account's grants. Its record cannot confirm this value (the fence names the apply
		// sequence), so the row waits and the usage role applies it.
		out.MeterState = AllowanceWaiting
		return out, nil
	}
	applyErr := s.applier.Apply(applyCtx, c, s.now().UTC())
	// What the meter did is recorded even when the request was cancelled meanwhile.
	recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), AllowanceRecordTimeout)
	defer cancelRecord()
	switch {
	case applyErr == nil:
		out.MeterState, err = s.allowances.RecordApplied(recordCtx, c)
	case errors.Is(applyErr, ErrManagedByPlan):
		refused := core.Errorf(core.ErrFailedPrecondition, "the account's allowance comes from its plan; change the plan instead")
		if rerr := s.allowances.restorePrevious(recordCtx, c, prev); rerr != nil {
			return Allowance{}, errors.Join(refused, rerr)
		}
		return Allowance{}, refused
	default:
		// The meter is down, did not answer in time, or refused for another reason: the save stands and waits.
		out.MeterState, err = s.allowances.RecordFailed(recordCtx, c, applyErr.Error())
	}
	if err != nil {
		return Allowance{}, err
	}
	return out, nil
}

// saveAllowance is step 1 of SetAllowance: one short transaction that writes the row under a new apply sequence and claims it.
// It returns the row as it was before (nil when there was none) for the restore after a refusal by the plan.
func (s *Service) saveAllowance(ctx context.Context, adminUserID, accountID string, credits, expectedVersion int64) (Allowance, *previousAllowance, AllowanceClaim, bool, error) {
	fail := func(err error) (Allowance, *previousAllowance, AllowanceClaim, bool, error) {
		return Allowance{}, nil, AllowanceClaim{}, false, err
	}
	tx, err := s.control.Begin(ctx)
	if err != nil {
		return fail(fmt.Errorf("begin: %w", err))
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var state string
	if err := tx.QueryRow(ctx, `SELECT state FROM usage_customers WHERE account_id = $1 FOR SHARE`, accountID).Scan(&state); errors.Is(err, pgx.ErrNoRows) || (err == nil && state != "ready") {
		return fail(core.Errorf(core.ErrFailedPrecondition, "the account's customer is not yet set up in the meter; try again shortly"))
	} else if err != nil {
		return fail(fmt.Errorf("read the customer: %w", err))
	}
	var prev *previousAllowance
	var p previousAllowance
	err = tx.QueryRow(ctx, `SELECT credits, version, updated_at, updated_by::text FROM usage_allowances WHERE account_id = $1 FOR UPDATE`, accountID).
		Scan(&p.credits, &p.version, &p.updatedAt, &p.updatedBy)
	switch {
	case err == nil:
		prev = &p
	case !errors.Is(err, pgx.ErrNoRows):
		return fail(fmt.Errorf("read the allowance: %w", err))
	}
	if expectedVersion != p.version {
		return fail(core.Errorf(core.ErrConflict, "the allowance is at version %d, not %d; read it again", p.version, expectedVersion))
	}
	var out Allowance
	now := s.now().UTC()
	if prev != nil {
		err = tx.QueryRow(ctx, `UPDATE usage_allowances SET credits = $2, version = version + 1, updated_at = $3, updated_by = $4,
				apply_seq = apply_seq + 1, next_attempt_at = now(), attempts = 0, last_error = ''
			WHERE account_id = $1 RETURNING credits, version, updated_at`, accountID, credits, now, adminUserID).
			Scan(&out.Credits, &out.Version, &out.UpdatedAt)
	} else {
		err = tx.QueryRow(ctx, `INSERT INTO usage_allowances (account_id, credits, updated_by, updated_at, created_at) VALUES ($1, $2, $3, $4, $4)
			RETURNING credits, version, updated_at`, accountID, credits, adminUserID, now).
			Scan(&out.Credits, &out.Version, &out.UpdatedAt)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fail(core.Errorf(core.ErrConflict, "the allowance was set at the same time; read it again"))
	}
	if err != nil {
		return fail(fmt.Errorf("write the allowance: %w", err))
	}
	out.AccountID = accountID
	c, claimed, err := s.allowances.claim(ctx, tx, accountID, s.applier.ClaimDuration())
	if err != nil {
		return fail(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fail(fmt.Errorf("commit the allowance: %w", err))
	}
	return out, prev, c, claimed, nil
}

// Suspend marks the account suspended, with a reason, or lifts the suspension. It is a state of the platform and does not change the
// meter. A suspension stands on its own: an account without an allowance, or on a plan, can be suspended, and clearing the
// allowance does not lift it.
func (s *Service) Suspend(ctx context.Context, adminUserID, accountID string, suspended bool, reason string) (Allowance, error) {
	if err := s.requireAdmin(adminUserID); err != nil {
		return Allowance{}, err
	}
	if !core.IsUUID(accountID) {
		return Allowance{}, core.Errorf(core.ErrInvalid, "the account id is not valid")
	}
	if suspended && reason == "" {
		return Allowance{}, core.Errorf(core.ErrInvalid, "a suspension needs a reason")
	}
	// The state and its history change together.
	tx, err := s.control.Begin(ctx)
	if err != nil {
		return Allowance{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	now := s.now().UTC()
	if !suspended {
		reason = "" // a lift carries no reason
	}
	if suspended {
		_, err = tx.Exec(ctx, `INSERT INTO usage_suspensions (account_id, reason, suspended_at, updated_by) VALUES ($1, $2, $3, $4)
			ON CONFLICT (account_id) DO UPDATE SET reason = EXCLUDED.reason, updated_by = EXCLUDED.updated_by`, accountID, reason, now, adminUserID)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM usage_suspensions WHERE account_id = $1`, accountID)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // the foreign key: no such account
		return Allowance{}, core.Errorf(core.ErrNotFound, "the account is not known")
	}
	if err != nil {
		return Allowance{}, fmt.Errorf("write the suspension: %w", err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO usage_suspension_log (account_id, suspended, reason, actor, at) VALUES ($1, $2, $3, $4, $5)`,
		accountID, suspended, reason, adminUserID, now); err != nil {
		return Allowance{}, fmt.Errorf("log the suspension: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Allowance{}, fmt.Errorf("commit the suspension: %w", err)
	}
	a, err := s.GetAllowance(ctx, adminUserID, accountID)
	if errors.Is(err, core.ErrNotFound) {
		return Allowance{AccountID: accountID}, nil // lifted, and there is no allowance either
	}
	return a, err
}

// ClearAllowance removes the allowance row of an account, for example when a plan takes over the allowance. It is not an
// administrator's call: the caller has checked its own authority. Clearing an account without an allowance is not an error. A
// suspension is not part of the allowance and stays.
func (s *Service) ClearAllowance(ctx context.Context, accountID string) error {
	if !core.IsUUID(accountID) {
		return core.Errorf(core.ErrInvalid, "the account id is not valid")
	}
	if _, err := s.control.Exec(ctx, `DELETE FROM usage_allowances WHERE account_id = $1`, accountID); err != nil {
		return fmt.Errorf("clear the allowance: %w", err)
	}
	return nil
}

// ReapplyAllowance issues the account's allowance in the meter again, for an entitlement that was recreated without its grants. It
// finds the grant if it exists and issues none twice. An account without an allowance is left alone.
//
// It first marks the row as waiting under a new apply sequence, in one short statement: from then on the usage role applies it
// if this call cannot. It then claims the row, applies it with no transaction open and records the result, as SetAllowance does.
// When another caller holds the claim, or the meter is down or does not answer, it returns without an error: the row waits and
// the usage role applies it. When a plan manages the account's grants the row is marked refused and the call fails.
func (s *Service) ReapplyAllowance(ctx context.Context, accountID string) error {
	if !core.IsUUID(accountID) {
		return core.Errorf(core.ErrInvalid, "the account id is not valid")
	}
	// The apply's deadline starts before the statement whose now() starts the claim.
	applyCtx, cancel := context.WithTimeout(ctx, s.applier.Deadline())
	defer cancel()
	exists, err := s.allowances.markPending(ctx, accountID)
	if err != nil || !exists {
		return err
	}
	c, claimed, err := s.allowances.claim(ctx, s.control, accountID, s.applier.ClaimDuration())
	if err != nil || !claimed {
		return err
	}
	applyErr := s.applier.Apply(applyCtx, c, s.now().UTC())
	recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), AllowanceRecordTimeout)
	defer cancelRecord()
	switch {
	case applyErr == nil:
		_, err = s.allowances.RecordApplied(recordCtx, c)
	case errors.Is(applyErr, ErrManagedByPlan):
		if _, err = s.allowances.RecordRefused(recordCtx, c, applyErr.Error()); err == nil {
			err = core.Errorf(core.ErrFailedPrecondition, "the account's allowance comes from its plan; change the plan instead")
		}
	default:
		_, err = s.allowances.RecordFailed(recordCtx, c, applyErr.Error())
	}
	return err
}
