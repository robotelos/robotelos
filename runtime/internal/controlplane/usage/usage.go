// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package usage is the control plane's side of tenant usage (ADR 0038). It forwards the usage rows that the fleets reported to a
// meter that follows OpenMeter's data model, keeps one customer and one entitlement per account, and answers what an account has
// used of its allowance. Only the control plane talks to the meter: the data plane never does, and the meter has no tenant
// isolation of its own, so every read here checks the caller's account first.
//
// The types here are Robotelos's own. The meter's wire types live in the openmeter package and nowhere else.
package usage

import (
	"context"
	"errors"
	"time"
)

// The names of the meter, the feature and the event, fixed in code (definitions as code, plan correction C13).
const (
	EventType   = "robotelos.model.call"
	EventSource = "robotelos"
	MeterCredit = "ai_credits"
	// FeatureCredits is the one feature of the first slice: the credits spent on model calls. The key follows the meter's pattern.
	FeatureCredits = "ai_credits"
)

// SubjectKey is the key of the subject, and CustomerKey the key of the customer, of an account. They are the same, so the one
// customer owns the one subject (a subject belongs to exactly one customer).
func SubjectKey(accountID string) string { return "acct:" + accountID }

// CustomerKey is the customer of an account in the meter.
func CustomerKey(accountID string) string { return SubjectKey(accountID) }

// Event is one metered fact in the meter's terms (a CloudEvent). Its ID is the source key of the usage row, so sending it again
// counts once.
type Event struct {
	ID      string
	Subject string
	Time    time.Time
	// Data holds the properties the meter sums or groups by: credits, the counts, provider, model, traffic class, status, member.
	Data map[string]any
}

// MeterDef defines a meter: what it sums and what it groups by.
type MeterDef struct {
	Slug          string
	Name          string
	EventType     string
	ValueProperty string
	GroupBy       map[string]string
}

// FeatureDef defines a feature on a meter.
type FeatureDef struct {
	Key       string
	Name      string
	MeterSlug string
}

// Value is the state of one entitlement.
type Value struct {
	// Balance is what is left of the grants; it is never negative.
	Balance float64
	// Usage is what was used in the current period.
	Usage float64
	// Overage is the usage no grant covered.
	Overage float64
	// Granted is the sum of the active grants plus what the expired ones had used.
	Granted   float64
	HasAccess bool
	// PeriodStart and PeriodEnd bound the current usage period; PeriodEnd is when the allowance renews. Zero when unknown.
	PeriodStart, PeriodEnd time.Time
}

// Slice is the usage of one group of events in a period, for example one traffic class and one member.
type Slice struct {
	// Group holds the value of each property the query grouped by.
	Group map[string]string
	Value float64
}

// Grant is an amount of credits that an account may use.
type Grant struct {
	Amount      float64
	EffectiveAt time.Time
	// Priority is 1 to 255; the lowest number burns first.
	Priority int
	// Monthly makes the grant renew every month from EffectiveAt, as an allowance does.
	Monthly bool
	// Key marks the grant so that a retry can find it: a grant whose creation had an unknown outcome is not issued twice.
	Key string
}

// GrantInfo is a grant as the meter holds it.
type GrantInfo struct {
	ID     string
	Amount float64
	Key    string
	Voided bool
}

// Meter is the port to the metering service. The openmeter package implements it; usagetest fakes it.
type Meter interface {
	EnsureMeter(ctx context.Context, def MeterDef) error
	EnsureFeature(ctx context.Context, def FeatureDef) error
	// Definition reads the meter as it exists, so that a difference from the definition in code can be reported.
	Definition(ctx context.Context, slug string) (MeterDef, error)
	// EnsureCustomer creates the customer with its subject, or adopts the one that exists with the key, and returns its id.
	EnsureCustomer(ctx context.Context, key, name string, subjectKeys []string) (string, error)
	// EnsureEntitlement creates the metered entitlement of the feature, soft limit, resetting every month, or adopts the one that exists.
	EnsureEntitlement(ctx context.Context, customerKey, featureKey string) error
	CreateGrant(ctx context.Context, customerKey, featureKey string, g Grant) (string, error)
	// ListGrants returns every grant of the entitlement, voided ones included.
	ListGrants(ctx context.Context, customerKey, featureKey string) ([]GrantInfo, error)
	// VoidGrant ends a grant: usage already attributed to it stays, later usage cannot burn it down. Voiding a voided grant is not an error.
	VoidGrant(ctx context.Context, grantID string) error
	Value(ctx context.Context, customerKey, featureKey string) (Value, error)
	// Query sums the credits of a subject between from and to, grouped by the named event properties.
	Query(ctx context.Context, subject string, from, to time.Time, groupBy []string) ([]Slice, error)
	Ingest(ctx context.Context, events []Event) error
}

// ErrNotFound means the meter has no such customer or entitlement.
var ErrNotFound = errors.New("usage: not found in the meter")

// ErrManagedByPlan means a subscription's plan manages the entitlement, so its grants cannot be created or voided by hand.
var ErrManagedByPlan = errors.New("usage: the entitlement is managed by a plan")

// ErrRejected means the meter refused the request as invalid. Sending it again unchanged will not help.
var ErrRejected = errors.New("usage: the meter refused the request")

// ErrUnavailable means the meter could not be reached or answered with a server error. The caller shows an error and does not
// guess a figure.
var ErrUnavailable = errors.New("usage: the meter is unavailable")

// CreditMeter and CreditFeature are the definitions the platform keeps in the meter, fixed in code. The meter sums the credits of
// the events, grouped by what the Usage page and the cost views split by.
var (
	CreditMeter = MeterDef{Slug: MeterCredit, Name: "AI credits", EventType: EventType, ValueProperty: "$.credits", GroupBy: map[string]string{
		"provider": "$.provider", "model": "$.model", "traffic_class": "$.traffic_class", "status": "$.status", "member": "$.member", "agent": "$.agent",
	}}
	CreditFeature = FeatureDef{Key: FeatureCredits, Name: "AI credits", MeterSlug: MeterCredit}
)
