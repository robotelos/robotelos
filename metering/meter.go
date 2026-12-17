// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package metering

import (
	"context"
	"time"
)

// The names of the meter, the feature and the event, fixed in code (definitions as code, plan correction C13).
const (
	EventType   = "robotelos.model.call"
	EventSource = "robotelos"
	MeterCredit = "ai_credits"
	// EventTypeVoice, MeterVoice and FeatureVoice carry the minutes of finished voice calls (ADR 0041, slice S8). A voice call is
	// not rated into credits: its minutes are a quantity of their own, and a plan prices them.
	EventTypeVoice = "robotelos.voice.call"
	MeterVoice     = "voice_minutes"
	FeatureVoice   = "voice_minutes"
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
	ID string
	// Type is the CloudEvent type. Empty means a model call (EventType).
	Type    string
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
	// QueryMeter is Query on the meter with the given slug, for example the voice meter.
	QueryMeter(ctx context.Context, slug, subject string, from, to time.Time, groupBy []string) ([]Slice, error)
	Ingest(ctx context.Context, events []Event) error
}

// CreditMeter and CreditFeature are the definitions the platform keeps in the meter, fixed in code. The meter sums the credits of
// the events, grouped by what the Usage page and the cost views split by.
var (
	CreditMeter = MeterDef{Slug: MeterCredit, Name: "AI credits", EventType: EventType, ValueProperty: "$.credits", GroupBy: map[string]string{
		"provider": "$.provider", "model": "$.model", "traffic_class": "$.traffic_class", "status": "$.status", "member": "$.member", "agent": "$.agent",
		"environment": "$.environment", "fleet": "$.fleet",
	}}
	CreditFeature = FeatureDef{Key: FeatureCredits, Name: "AI credits", MeterSlug: MeterCredit}
)

// VoiceMeter and VoiceFeature are the definitions of the voice minutes, fixed in code. The meter sums the minutes of the events.
var (
	VoiceMeter = MeterDef{Slug: MeterVoice, Name: "Voice minutes", EventType: EventTypeVoice, ValueProperty: "$.minutes", GroupBy: map[string]string{
		"environment": "$.environment", "fleet": "$.fleet", "agent": "$.agent",
	}}
	VoiceFeature = FeatureDef{Key: FeatureVoice, Name: "Voice minutes", MeterSlug: MeterVoice}
)

// CloudEventType returns the CloudEvent type of the event: a model call unless it says otherwise.
func (e Event) CloudEventType() string {
	if e.Type == "" {
		return EventType
	}
	return e.Type
}
