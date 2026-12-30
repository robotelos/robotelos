// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// DefaultMeterTimeout is the bound of one call to the meter when the caller names none (the control plane's HTTP client timeout).
const DefaultMeterTimeout = 15 * time.Second

// allowanceClaimMargin is the part of an allowance's claim that no meter call may use: the result is recorded in it. It is longer
// than AllowanceRecordTimeout, so a record that starts when the apply ends still finds the claim held.
const allowanceClaimMargin = 15 * time.Second

// AllowanceRecordTimeout bounds the statements that record the result of an apply. They run also when the caller's context was
// cancelled, so that what the meter did is not done again for nothing.
const AllowanceRecordTimeout = 10 * time.Second

// AllowanceApplier makes the account's own grants in the meter add up to its allowance. It calls the meter only; it reads and
// writes no database row, and its caller holds no transaction or lock while it runs.
type AllowanceApplier struct {
	meter        Meter
	meterTimeout time.Duration
}

// NewAllowanceApplier returns an applier over the meter. meterTimeout is the bound of one call to the meter (the HTTP client's).
func NewAllowanceApplier(m Meter, meterTimeout time.Duration) (*AllowanceApplier, error) {
	if m == nil || meterTimeout <= 0 {
		return nil, errors.New("allowance applier: a meter and a positive meter timeout are required")
	}
	return &AllowanceApplier{meter: m, meterTimeout: meterTimeout}, nil
}

// Deadline is how long one apply may take: four calls to the meter (read the grants, make a missing entitlement and read again,
// issue the grant). A decrease voids each own grant on top of that; one that the deadline cuts is completed by the next attempt,
// because the apply converges on the grants the meter holds. With the default of 15 s it is 60 s.
func (a *AllowanceApplier) Deadline() time.Duration { return 4 * a.meterTimeout }

// ClaimDuration is how long a caller owns an allowance while it applies it: the apply's deadline and the margin in which the
// result is recorded. With the default of 15 s it is 60 s + 15 s = 75 s. The caller starts the deadline before the statement
// whose now() starts the claim, so the apply always ends before the claim.
func (a *AllowanceApplier) ClaimDuration() time.Duration { return a.Deadline() + allowanceClaimMargin }

// Apply makes the account's live grants in the meter add up to the claimed credits. The key of the grant it issues names the
// account, the version and the amount, so a repeated call whose first attempt had an unknown outcome finds that grant instead of
// issuing another. The difference is taken against the grants the meter really holds, not against the row: a grant that an
// earlier, unrecorded attempt left behind is counted, and an attempt with another amount neither doubles it nor leaves it standing.
// ErrManagedByPlan means a plan manages the account's grants.
func (a *AllowanceApplier) Apply(ctx context.Context, c AllowanceClaim, now time.Time) error {
	accountID, credits := c.AccountID, c.Credits
	// The key names the amount too: a retry with another amount after a lost answer must not find the grant of the first.
	key := fmt.Sprintf("%s:v%d:c%d", accountID, c.Version, credits)
	customer := CustomerKey(accountID)
	grants, err := a.meter.ListGrants(ctx, customer, FeatureCredits)
	if errors.Is(err, ErrNotFound) {
		// The entitlement is missing (a subscription ended): make it again, then there are no grants yet.
		if herr := a.meter.EnsureEntitlement(ctx, customer, FeatureCredits); herr != nil {
			return fmt.Errorf("make the entitlement in the meter: %w", herr)
		}
		grants, err = a.meter.ListGrants(ctx, customer, FeatureCredits)
	}
	if err != nil {
		return fmt.Errorf("read the grants in the meter: %w", err)
	}
	// Only the grants this service issued count: they carry a key that starts with the account. A grant of the plan, or one an
	// operator added, is not ours to add up, to void or to replace; the meter refuses us where a plan manages the entitlement.
	var own []GrantInfo
	var live float64
	topUp := false
	for _, g := range grants {
		if g.Voided || !strings.HasPrefix(g.Key, accountID+":") {
			continue
		}
		own = append(own, g)
		live += g.Amount
		if g.Key == key {
			topUp = true // the grant of this call exists but does not make up the amount: a partly failed decrease left it
		}
	}
	if live == float64(credits) {
		return nil
	}
	amount := float64(credits) - live
	if live > float64(credits) {
		// A decrease: end every grant of ours, then issue the new total.
		for _, g := range own {
			if err := a.meter.VoidGrant(ctx, g.ID); err != nil {
				return fmt.Errorf("void a grant in the meter: %w", err)
			}
		}
		amount, topUp = float64(credits), false
	}
	if amount <= 0 {
		return nil
	}
	if topUp {
		key += ":top"
	}
	if _, err := a.meter.CreateGrant(ctx, customer, FeatureCredits, Grant{Amount: amount, EffectiveAt: now, Priority: 1, Monthly: true, Key: key}); err != nil {
		return fmt.Errorf("grant the credits in the meter: %w", err)
	}
	return nil
}
