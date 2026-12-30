// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package metering

import (
	"context"
	"regexp"
	"time"
)

// The states of a plan version. A draft is edited, an active version is what accounts subscribe to and is never
// edited, and an archived one takes no new subscription.
const (
	StatusDraft     = "draft"
	StatusActive    = "active"
	StatusScheduled = "scheduled"
	StatusArchived  = "archived"
)

// Plan is one version of a plan. It has a monthly base fee, a number of credits included each month, and an optional
// price per credit beyond them. Every account of a plan pays in the plan's currency.
type Plan struct {
	Key         string
	Name        string
	Description string
	// Currency is an ISO 4217 code such as EUR. There is no default: the platform administrator chooses it.
	Currency string
	Version  int
	Status   string
	// BaseFee is the price per month as a decimal string; "" or "0" is a plan with no fee.
	BaseFee string
	// IncludedCredits is the allowance each month the plan grants.
	IncludedCredits int64
	// CreditPrice is the price of one credit beyond the included ones as a decimal string; "" means usage beyond the
	// allowance is not charged (the account is stopped or only shown the overage, as the hard-stop slice decides).
	CreditPrice string
	UpdatedAt   time.Time
}

// Catalog is the plan store. Plans are addressed by key and version; version 0 on a read means the latest.
type Catalog interface {
	ListPlans(ctx context.Context) ([]Plan, error)
	GetPlan(ctx context.Context, key string, version int) (Plan, error)
	CreatePlan(ctx context.Context, p Plan) (Plan, error)
	// UpdatePlan changes a draft (p.Key and p.Version identify it).
	UpdatePlan(ctx context.Context, p Plan) (Plan, error)
	PublishPlan(ctx context.Context, key string, version int) (Plan, error)
	ArchivePlan(ctx context.Context, key string, version int) (Plan, error)
	// NewVersion creates a draft that copies the latest version of the plan.
	NewVersion(ctx context.Context, key string) (Plan, error)
}

var (
	keyPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	decimalPattern  = regexp.MustCompile(`^\d{1,12}(\.\d{1,10})?$`)
)

// ValidKey says whether s is a valid plan key: lower case letters, digits, - and _, up to 63 characters, starting with a letter or digit.
func ValidKey(s string) bool { return keyPattern.MatchString(s) }

// Validate says why a plan cannot be stored; the result wraps core.ErrInvalid.
func (p Plan) Validate() error {
	switch {
	case !keyPattern.MatchString(p.Key):
		return Errorf(ErrInvalid, "the plan key must be lower case letters, digits, - and _, up to 63 characters")
	case p.Name == "":
		return Errorf(ErrInvalid, "the plan needs a name")
	case !currencyPattern.MatchString(p.Currency):
		return Errorf(ErrInvalid, "the currency must be an ISO 4217 code in capitals, such as EUR")
	case p.IncludedCredits < 0:
		return Errorf(ErrInvalid, "the included credits cannot be negative")
	case p.BaseFee != "" && !decimalPattern.MatchString(p.BaseFee):
		return Errorf(ErrInvalid, "the base fee must be a decimal number of at least zero, such as 49 or 49.90")
	case p.CreditPrice != "" && !decimalPattern.MatchString(p.CreditPrice):
		return Errorf(ErrInvalid, "the credit price must be a decimal number of at least zero, such as 0.0002")
	}
	return nil
}

// When a change takes effect.
const (
	// TimingNow applies the change at once.
	TimingNow = "now"
	// TimingPeriodEnd applies the change when the current billing period ends.
	TimingPeriodEnd = "period_end"
)

// Subscription statuses the account sees.
const (
	SubscriptionActive    = "active"
	SubscriptionScheduled = "scheduled"
)

// Subscription ties an account to a version of a plan. The plan decides the account's monthly allowance and, from the invoice
// slice on, its bill.
type Subscription struct {
	ID          string
	PlanKey     string
	PlanVersion int
	Status      string
	ActiveFrom  time.Time
	// ActiveTo is when a cancelled or replaced subscription ends; zero while it runs without end.
	ActiveTo time.Time
}

// SubscriptionStore is the metering service's side of subscriptions. The customer of an account has the key CustomerKey(accountID).
type SubscriptionStore interface {
	// List returns the active and scheduled subscriptions of the customer; none is an empty slice.
	List(ctx context.Context, customerKey string) ([]Subscription, error)
	Subscribe(ctx context.Context, customerKey, planKey string, version int) (Subscription, error)
	Change(ctx context.Context, subscriptionID, planKey string, version int, timing string) (Subscription, error)
	Cancel(ctx context.Context, subscriptionID, timing string) error
	// ReleaseStandalone removes the allowance an administrator set outside any plan, because a plan manages the entitlement of
	// an account and the two cannot exist together. It reports whether one existed.
	ReleaseStandalone(ctx context.Context, customerKey string) (bool, error)
	// RestoreStandalone creates the standalone entitlement again after a subscription failed.
	RestoreStandalone(ctx context.Context, customerKey string) error
}

// StatusGathering is the status of the invoice that collects what the current period has accrued: the bill preview. It is not
// final, its figures follow the usage and the plan, and no payment is asked for it.
const StatusGathering = "gathering"

// Invoice is a bill of an account in the plan's currency. Amounts are decimal strings.
type Invoice struct {
	ID string
	// Number is the invoice number; the preview has a provisional one.
	Number string
	// Status is the metering service's: gathering, draft states, issued, paid, overdue, void and others. The page shows it as is.
	Status               string
	Currency             string
	PeriodFrom, PeriodTo time.Time
	// Total is the amount including tax and credits.
	Total string
	// Preview is true for the gathering invoice.
	Preview bool
	Lines   []InvoiceLine
}

// The kinds of an invoice line.
const (
	// LineFee is a charge of a fixed amount: the plan's fee. A line of a kind the adapter does not know is a fee.
	LineFee = "fee"
	// LineUsage is a charge by quantity: the credits beyond the allowance.
	LineUsage = "usage"
)

// InvoiceLine is one charge of an invoice: the plan's fee or the credits beyond the allowance.
type InvoiceLine struct {
	// Kind is LineFee or LineUsage.
	Kind     string
	Name     string
	Quantity string
	// Feature is the feature a usage line charges (FeatureCredits, FeatureVoice); empty on a fee.
	Feature string
	// Total is the amount of the line including tax that is added to it. Tax is the tax in it, a decimal; empty is none. The
	// net amount of the line is Total minus Tax.
	Total, Tax           string
	PeriodFrom, PeriodTo time.Time
}

// InvoiceStore is the metering service's side of invoices. It returns every invoice of the customer in any order.
type InvoiceStore interface {
	ListInvoices(ctx context.Context, customerKey string) ([]Invoice, error)
}
