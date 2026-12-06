// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package billing

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/robotelos/robotelos/metering"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

// SubscriptionsConfig holds what Subscriptions needs.
type SubscriptionsConfig struct {
	Plans Catalog
	Store SubscriptionStore
	// Authorize checks that the actor holds the permission in its account.
	Authorize func(ctx context.Context, actor core.Actor, perm core.Permission) error
	// EnsureCustomer makes sure the customer of the account exists in the metering service.
	EnsureCustomer func(ctx context.Context, accountID string) error
	// ClearAllowance removes the allowance an administrator set for the account once a plan has taken over. Optional.
	ClearAllowance func(ctx context.Context, accountID string) error
	// ReapplyAllowance issues the administrator's allowance in the metering service again after a subscription failed, because
	// releasing the standalone entitlement removed its grants. Optional.
	ReapplyAllowance func(ctx context.Context, accountID string) error
	// Invoices reads the account's invoices. Optional: without it the invoice list is refused as not configured.
	Invoices InvoiceStore
}

// Subscriptions lets an account see its plan and move between plans. Reading needs billing.read; every change needs
// billing.manage. The permission is checked before the metering service is asked.
type Subscriptions struct{ cfg SubscriptionsConfig }

// NewSubscriptions returns the service; every dependency is required.
func NewSubscriptions(cfg SubscriptionsConfig) (*Subscriptions, error) {
	if cfg.Plans == nil || cfg.Store == nil || cfg.Authorize == nil || cfg.EnsureCustomer == nil {
		return nil, errors.New("subscriptions: plans, a store, an authorizer and a customer set-up are required")
	}
	return &Subscriptions{cfg: cfg}, nil
}

// PlanOption is one plan an account could be on, with what moving to it changes.
type PlanOption struct {
	Plan Plan
	// Current marks the plan version the account is on.
	Current bool
	// Selectable is false for the current plan, for a plan in another currency and while a change is already scheduled.
	Selectable bool
	// Reason says why Selectable is false.
	Reason string
	// FeeDelta is this plan's monthly fee minus the current one, a decimal string such as -49.9; "0" when equal.
	FeeDelta string
	// CreditsDelta is this plan's included credits minus the current ones.
	CreditsDelta int64
}

// PlanPage is what the plan page shows.
type PlanPage struct {
	AccountID string
	// Current is the active subscription, nil when the account has none (its allowance is then whatever an administrator set).
	Current     *Subscription
	CurrentPlan *Plan
	// Pending is a change scheduled for the end of the period, nil when none.
	Pending *Subscription
	Options []PlanOption
	// CanManage is true when the caller may change the plan.
	CanManage bool
}

func (s *Subscriptions) check(ctx context.Context, actor core.Actor, perm core.Permission) error {
	if !core.IsUUID(actor.AccountID) {
		return core.Errorf(core.ErrInvalid, "the account id is not valid")
	}
	return s.cfg.Authorize(ctx, actor, perm)
}

func pick(subs []Subscription) (active, scheduled *Subscription) {
	for i := range subs {
		switch subs[i].Status {
		case SubscriptionActive:
			active = &subs[i]
		case SubscriptionScheduled:
			scheduled = &subs[i]
		}
	}
	return active, scheduled
}

// Page returns the plan page of the actor's account.
func (s *Subscriptions) Page(ctx context.Context, actor core.Actor) (PlanPage, error) {
	if err := s.check(ctx, actor, core.PermBillingRead); err != nil {
		return PlanPage{}, err
	}
	page := PlanPage{AccountID: actor.AccountID}
	switch err := s.cfg.Authorize(ctx, actor, core.PermBillingManage); {
	case err == nil:
		page.CanManage = true
	case !errors.Is(err, core.ErrForbidden):
		return PlanPage{}, err
	}
	subs, err := s.cfg.Store.List(ctx, usage.CustomerKey(actor.AccountID))
	if err != nil {
		return PlanPage{}, fmt.Errorf("read the subscription: %w", err)
	}
	page.Current, page.Pending = pick(subs)
	all, err := s.cfg.Plans.ListPlans(ctx)
	if err != nil {
		return PlanPage{}, fmt.Errorf("read the plans: %w", err)
	}
	if page.Current != nil {
		for i := range all {
			if all[i].Key == page.Current.PlanKey && all[i].Version == page.Current.PlanVersion {
				p := all[i]
				page.CurrentPlan = &p
			}
		}
		if page.CurrentPlan == nil {
			p, err := s.cfg.Plans.GetPlan(ctx, page.Current.PlanKey, page.Current.PlanVersion)
			if err != nil {
				return PlanPage{}, fmt.Errorf("read the current plan: %w", err)
			}
			page.CurrentPlan = &p
		}
	}
	for _, p := range all {
		if p.Status != StatusActive {
			continue
		}
		page.Options = append(page.Options, option(p, page.CurrentPlan, page.Current, page.Pending))
	}
	return page, nil
}

func option(p Plan, cur *Plan, sub, pending *Subscription) PlanOption {
	o := PlanOption{Plan: p, Selectable: true}
	var curFee *big.Rat
	var curCredits int64
	if cur != nil {
		curFee, curCredits = rat(cur.BaseFee), cur.IncludedCredits
	} else {
		curFee = new(big.Rat)
	}
	o.FeeDelta = formatRat(new(big.Rat).Sub(rat(p.BaseFee), curFee))
	o.CreditsDelta = p.IncludedCredits - curCredits
	switch {
	case sub != nil && sub.PlanKey == p.Key && sub.PlanVersion == p.Version:
		o.Current, o.Selectable, o.Reason = true, false, "this is the current plan"
	case cur != nil && cur.Currency != p.Currency:
		o.Selectable, o.Reason = false, fmt.Sprintf("the plan is billed in %s and the account in %s", p.Currency, cur.Currency)
	case pending != nil:
		o.Selectable, o.Reason = false, "a change is already scheduled for the end of the period"
	case sub != nil && !sub.ActiveTo.IsZero():
		o.Selectable, o.Reason = false, "the subscription is cancelled and ends "+sub.ActiveTo.UTC().Format("2006-01-02")+"; choose a plan after it ends"
	}
	return o
}

// rat parses a decimal string that Validate accepted; "" is zero.
func rat(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return new(big.Rat)
	}
	return r
}

// formatRat prints r with up to ten decimals and no trailing zeros.
func formatRat(r *big.Rat) string {
	out := r.FloatString(10)
	if strings.Contains(out, ".") {
		out = strings.TrimRight(strings.TrimRight(out, "0"), ".")
	}
	if out == "" || out == "-0" {
		return "0"
	}
	return out
}

func validTiming(t string) error {
	if t != TimingNow && t != TimingPeriodEnd {
		return core.Errorf(core.ErrInvalid, "the timing must be %q or %q", TimingNow, TimingPeriodEnd)
	}
	return nil
}

// active resolves a plan version a subscription may point to.
func (s *Subscriptions) active(ctx context.Context, key string, version int) (Plan, error) {
	if !metering.ValidKey(key) {
		return Plan{}, core.Errorf(core.ErrInvalid, "the plan key is not valid")
	}
	if version < 1 {
		return Plan{}, core.Errorf(core.ErrInvalid, "the plan version must be 1 or more")
	}
	p, err := s.cfg.Plans.GetPlan(ctx, key, version)
	if err != nil {
		return Plan{}, err
	}
	if p.Status != StatusActive {
		return Plan{}, core.Errorf(core.ErrFailedPrecondition, "version %d of %q is %s and cannot be subscribed to", p.Version, key, p.Status)
	}
	return p, nil
}

// Subscribe puts an account without a subscription on a plan. The allowance an administrator set outside a plan is released
// first, because the plan manages the entitlement; it is restored when the subscription fails.
func (s *Subscriptions) Subscribe(ctx context.Context, actor core.Actor, planKey string, version int) (Subscription, error) {
	if err := s.check(ctx, actor, core.PermBillingManage); err != nil {
		return Subscription{}, err
	}
	if _, err := s.active(ctx, planKey, version); err != nil {
		return Subscription{}, err
	}
	key := usage.CustomerKey(actor.AccountID)
	subs, err := s.cfg.Store.List(ctx, key)
	if err != nil {
		return Subscription{}, fmt.Errorf("read the subscription: %w", err)
	}
	if cur, _ := pick(subs); cur != nil {
		if !cur.ActiveTo.IsZero() {
			return Subscription{}, core.Errorf(core.ErrFailedPrecondition, "the plan %q is cancelled and ends %s; subscribe to a plan after it ends", cur.PlanKey, cur.ActiveTo.UTC().Format("2006-01-02"))
		}
		return Subscription{}, core.Errorf(core.ErrFailedPrecondition, "the account is already on %q; change the plan instead", cur.PlanKey)
	}
	if err := s.cfg.EnsureCustomer(ctx, actor.AccountID); err != nil {
		return Subscription{}, fmt.Errorf("set up the customer: %w", err)
	}
	released, err := s.cfg.Store.ReleaseStandalone(ctx, key)
	if err != nil {
		return Subscription{}, fmt.Errorf("release the standalone allowance: %w", err)
	}
	sub, err := s.cfg.Store.Subscribe(ctx, key, planKey, version)
	if err != nil && outcomeUnknown(err) {
		// A timeout or a broken connection: the service may have made the subscription. Look before undoing anything, under a
		// context of its own (the caller's may be what ended), and more than once, because the subscription may appear a moment
		// later. If it exists, it is the answer. If it still does not, the outcome stays unknown: nothing is undone and the caller
		// is told to read the plan again, as a restore against a subscription that is about to appear would leave two entitlements.
		lookup, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookupTimeout)
		defer cancel()
		for attempt := range lookupAttempts {
			if attempt > 0 {
				time.Sleep(lookupPause)
			}
			if subs, lerr := s.cfg.Store.List(lookup, key); lerr == nil {
				if cur, _ := pick(subs); cur != nil && cur.PlanKey == planKey && cur.PlanVersion == version {
					sub, err = *cur, nil
					break
				}
			}
		}
		if err != nil {
			return Subscription{}, fmt.Errorf("subscribe: the metering service did not say whether the plan was set; read the plan before trying again: %w", err)
		}
	}
	if err != nil {
		if released {
			rerr := s.cfg.Store.RestoreStandalone(ctx, key)
			if rerr == nil && s.cfg.ReapplyAllowance != nil {
				rerr = s.cfg.ReapplyAllowance(ctx, actor.AccountID)
			}
			if rerr != nil {
				return Subscription{}, errors.Join(fmt.Errorf("subscribe: %w", err), fmt.Errorf("restore the allowance: %w", rerr))
			}
		}
		return Subscription{}, fmt.Errorf("subscribe: %w", err)
	}
	if s.cfg.ClearAllowance != nil {
		if cerr := s.cfg.ClearAllowance(ctx, actor.AccountID); cerr != nil {
			return sub, fmt.Errorf("the account is subscribed, but the allowance set earlier could not be cleared: %w", cerr)
		}
	}
	return sub, nil
}

// lookupTimeout, lookupAttempts and lookupPause bound the search for a subscription after a call whose outcome is unknown.
var (
	lookupTimeout  = 15 * time.Second
	lookupAttempts = 3
	lookupPause    = 500 * time.Millisecond
)

// outcomeUnknown says that the call may have reached the metering service and done its work: a timeout, a cancelled context, or a
// service that could not be reached. Any other error is an answer, and nothing was created.
func outcomeUnknown(err error) bool {
	return errors.Is(err, metering.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

// ChangeRequest moves a subscribed account to another plan version.
type ChangeRequest struct {
	PlanKey     string
	PlanVersion int
	// Timing is TimingNow or TimingPeriodEnd.
	Timing string
	// BasedOn is the id of the subscription the caller saw; another one is a conflict.
	BasedOn string
}

func (s *Subscriptions) current(ctx context.Context, accountID, basedOn string) (*Subscription, *Subscription, error) {
	if basedOn == "" {
		return nil, nil, core.Errorf(core.ErrInvalid, "the subscription the request is based on is required")
	}
	subs, err := s.cfg.Store.List(ctx, usage.CustomerKey(accountID))
	if err != nil {
		return nil, nil, fmt.Errorf("read the subscription: %w", err)
	}
	cur, pending := pick(subs)
	if cur == nil {
		return nil, nil, core.Errorf(core.ErrFailedPrecondition, "the account has no subscription; subscribe to a plan first")
	}
	if cur.ID != basedOn {
		return nil, nil, core.Errorf(core.ErrConflict, "the subscription changed; read it again")
	}
	return cur, pending, nil
}

// Change moves the account to another plan version in the same currency.
func (s *Subscriptions) Change(ctx context.Context, actor core.Actor, r ChangeRequest) (Subscription, error) {
	if err := s.check(ctx, actor, core.PermBillingManage); err != nil {
		return Subscription{}, err
	}
	if err := validTiming(r.Timing); err != nil {
		return Subscription{}, err
	}
	cur, pending, err := s.current(ctx, actor.AccountID, r.BasedOn)
	if err != nil {
		return Subscription{}, err
	}
	target, err := s.active(ctx, r.PlanKey, r.PlanVersion)
	if err != nil {
		return Subscription{}, err
	}
	if cur.PlanKey == target.Key && cur.PlanVersion == target.Version {
		return Subscription{}, core.Errorf(core.ErrFailedPrecondition, "the account is already on %q version %d", target.Key, target.Version)
	}
	if pending != nil {
		return Subscription{}, core.Errorf(core.ErrFailedPrecondition, "a change is already scheduled; cancel it or wait for the end of the period")
	}
	if !cur.ActiveTo.IsZero() {
		return Subscription{}, core.Errorf(core.ErrFailedPrecondition, "the subscription is cancelled and ends %s; choose a plan after it ends", cur.ActiveTo.UTC().Format("2006-01-02"))
	}
	from, err := s.cfg.Plans.GetPlan(ctx, cur.PlanKey, cur.PlanVersion)
	if err != nil {
		return Subscription{}, fmt.Errorf("read the current plan: %w", err)
	}
	if from.Currency != target.Currency {
		return Subscription{}, core.Errorf(core.ErrFailedPrecondition, "the account is billed in %s and the plan in %s", from.Currency, target.Currency)
	}
	sub, err := s.cfg.Store.Change(ctx, cur.ID, target.Key, target.Version, r.Timing)
	if err != nil {
		return Subscription{}, fmt.Errorf("change the plan: %w", err)
	}
	return sub, nil
}

// Cancel ends the subscription. The account then has no allowance from a plan.
func (s *Subscriptions) Cancel(ctx context.Context, actor core.Actor, timing, basedOn string) error {
	if err := s.check(ctx, actor, core.PermBillingManage); err != nil {
		return err
	}
	if err := validTiming(timing); err != nil {
		return err
	}
	cur, pending, err := s.current(ctx, actor.AccountID, basedOn)
	if err != nil {
		return err
	}
	if pending != nil {
		// The metering service cannot cancel a subscription that is being replaced, and it cannot withdraw the replacement.
		return core.Errorf(core.ErrFailedPrecondition, "a change to %q is already scheduled; the plan cannot be cancelled before it takes effect", pending.PlanKey)
	}
	if err := s.cfg.Store.Cancel(ctx, cur.ID, timing); err != nil {
		return fmt.Errorf("cancel the subscription: %w", err)
	}
	return nil
}
