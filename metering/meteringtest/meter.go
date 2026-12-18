// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package meteringtest holds in-memory fakes of the ports of package metering: the meter, the plan catalog, subscriptions and
// invoices. They follow the rules the real service enforces (events dedup on their id, a subject belongs to one customer, an event
// for a subject with no customer counts for nobody, one subscription at a time, a plan manages its entitlement, a change at the
// period end is scheduled), so code that uses the ports can be tested without a metering service.
package meteringtest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/robotelos/robotelos/metering"
)

// Meter is the fake.
type Meter struct {
	mu              sync.Mutex
	seen            map[string]bool
	customers       map[string]*customer
	subjects        map[string]string // subject key -> customer key
	LoseGrantAnswer bool              // the next CreateGrant creates the grant and then fails with ErrUnavailable
	Down            bool              // every call fails with ErrUnavailable
	Reject          map[string]bool   // an Ingest that holds an event with one of these ids fails with ErrRejected, counting none of it
	Calls           map[string]int
	Ingested        []metering.Event // the events that counted, in order
	defs            map[string]metering.MeterDef
	counted         map[string][]metering.Event // customer key -> the events that counted for it
	countedVoice    map[string][]metering.Event // customer key -> the voice events that counted for it
	nextID          int

	hookMu sync.Mutex // guards hook only: the hook runs outside mu
	hook   Before
}

type fakeGrant struct {
	metering.Grant
	id     string
	voided bool
}

type customer struct {
	id           string
	entitlements map[string]bool
	grants       map[string][]*fakeGrant
	used         map[string]float64
	managed      bool // a plan manages the entitlement: grants cannot be created or voided by hand
}

// NewMeter returns an empty fake of metering.Meter.
func NewMeter() *Meter {
	return &Meter{seen: map[string]bool{}, customers: map[string]*customer{}, subjects: map[string]string{}, Calls: map[string]int{}}
}

// Before runs at the start of every call that reaches a customer, an entitlement, a grant, a value or the events, outside the
// fake's lock: a hook that blocks holds up its own call and no other, and the test can inspect the fake meanwhile. op is the name
// that Calls counts. An error from the hook is the call's answer; the call then changes nothing and is not counted. Set it with
// SetBefore.
type Before func(ctx context.Context, op string) error

// SetBefore sets the hook that runs before each call; nil removes it.
func (m *Meter) SetBefore(f Before) {
	m.hookMu.Lock()
	defer m.hookMu.Unlock()
	m.hook = f
}

func (m *Meter) before(ctx context.Context, op string) error {
	m.hookMu.Lock()
	f := m.hook
	m.hookMu.Unlock()
	if f == nil {
		return nil
	}
	return f(ctx, op)
}

func (m *Meter) enter(op string) error {
	m.Calls[op]++
	if m.Down {
		return fmt.Errorf("%w: fake meter is down", metering.ErrUnavailable)
	}
	return nil
}

// EnsureMeter implements metering.Meter.
func (m *Meter) EnsureMeter(_ context.Context, def metering.MeterDef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.defs == nil {
		m.defs = map[string]metering.MeterDef{}
	}
	if _, ok := m.defs[def.Slug]; !ok { // a meter that exists is left as it is, as the real one does
		m.defs[def.Slug] = def
	}
	return m.enter("EnsureMeter")
}

// SetDefinition makes the fake hold a meter with the definition, as an operator's change in the meter would.
func (m *Meter) SetDefinition(def metering.MeterDef) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.defs == nil {
		m.defs = map[string]metering.MeterDef{}
	}
	m.defs[def.Slug] = def
}

// Definition implements metering.Meter.
func (m *Meter) Definition(ctx context.Context, slug string) (metering.MeterDef, error) {
	if err := m.before(ctx, "Definition"); err != nil {
		return metering.MeterDef{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("Definition"); err != nil {
		return metering.MeterDef{}, err
	}
	d, ok := m.defs[slug]
	if !ok {
		return metering.MeterDef{}, metering.ErrNotFound
	}
	return d, nil
}

// EnsureFeature implements metering.Meter.
func (m *Meter) EnsureFeature(context.Context, metering.FeatureDef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enter("EnsureFeature")
}

// EnsureCustomer implements metering.Meter.
func (m *Meter) EnsureCustomer(ctx context.Context, key, _ string, subjectKeys []string) (string, error) {
	if err := m.before(ctx, "EnsureCustomer"); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("EnsureCustomer"); err != nil {
		return "", err
	}
	if c, ok := m.customers[key]; ok {
		return c.id, nil
	}
	for _, s := range subjectKeys {
		if owner, ok := m.subjects[s]; ok {
			return "", fmt.Errorf("fake meter: subject %s already belongs to customer %s", s, owner)
		}
	}
	m.nextID++
	c := &customer{id: fmt.Sprintf("cus_%d", m.nextID), entitlements: map[string]bool{}, grants: map[string][]*fakeGrant{}, used: map[string]float64{}}
	m.customers[key] = c
	for _, s := range subjectKeys {
		m.subjects[s] = key
	}
	return c.id, nil
}

// EnsureEntitlement implements metering.Meter.
func (m *Meter) EnsureEntitlement(ctx context.Context, customerKey, featureKey string) error {
	if err := m.before(ctx, "EnsureEntitlement"); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("EnsureEntitlement"); err != nil {
		return err
	}
	c, ok := m.customers[customerKey]
	if !ok {
		return metering.ErrNotFound
	}
	c.entitlements[featureKey] = true
	return nil
}

// CreateGrant implements metering.Meter.
func (m *Meter) CreateGrant(ctx context.Context, customerKey, featureKey string, g metering.Grant) (string, error) {
	if err := m.before(ctx, "CreateGrant"); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("CreateGrant"); err != nil {
		return "", err
	}
	c, ok := m.customers[customerKey]
	if !ok || !c.entitlements[featureKey] {
		return "", metering.ErrNotFound
	}
	if c.managed {
		return "", metering.ErrManagedByPlan
	}
	m.nextID++
	id := fmt.Sprintf("grant_%d", m.nextID)
	c.grants[featureKey] = append(c.grants[featureKey], &fakeGrant{Grant: g, id: id})
	if m.LoseGrantAnswer {
		m.LoseGrantAnswer = false
		return "", fmt.Errorf("%w: the answer was lost", metering.ErrUnavailable) // the grant exists; the caller does not know
	}
	return id, nil
}

// ListGrants implements metering.Meter.
func (m *Meter) ListGrants(ctx context.Context, customerKey, featureKey string) ([]metering.GrantInfo, error) {
	if err := m.before(ctx, "ListGrants"); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("ListGrants"); err != nil {
		return nil, err
	}
	c, ok := m.customers[customerKey]
	if !ok || !c.entitlements[featureKey] {
		return nil, metering.ErrNotFound
	}
	var out []metering.GrantInfo
	for _, g := range c.grants[featureKey] {
		out = append(out, metering.GrantInfo{ID: g.id, Amount: g.Amount, Key: g.Key, Voided: g.voided})
	}
	return out, nil
}

// VoidGrant implements metering.Meter.
func (m *Meter) VoidGrant(ctx context.Context, grantID string) error {
	if err := m.before(ctx, "VoidGrant"); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("VoidGrant"); err != nil {
		return err
	}
	for _, c := range m.customers {
		for _, gs := range c.grants {
			for _, g := range gs {
				if g.id == grantID {
					if c.managed {
						return metering.ErrManagedByPlan
					}
					g.voided = true
				}
			}
		}
	}
	return nil
}

// Value implements metering.Meter.
func (m *Meter) Value(ctx context.Context, customerKey, featureKey string) (metering.Value, error) {
	if err := m.before(ctx, "Value"); err != nil {
		return metering.Value{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("Value"); err != nil {
		return metering.Value{}, err
	}
	c, ok := m.customers[customerKey]
	if !ok || !c.entitlements[featureKey] {
		return metering.Value{}, metering.ErrNotFound
	}
	var granted float64
	for _, g := range c.grants[featureKey] {
		if g.voided {
			continue
		}
		granted += g.Amount
	}
	used := c.used[featureKey]
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	v := metering.Value{Usage: used, Granted: granted, HasAccess: true, PeriodStart: start, PeriodEnd: start.AddDate(0, 1, 0)}
	if granted > used {
		v.Balance = granted - used
	} else {
		v.Overage = used - granted
	}
	return v, nil
}

// Query implements metering.Meter. It sums the events that counted for the subject's customer, whatever their time.
func (m *Meter) Query(ctx context.Context, subject string, from, to time.Time, groupBy []string) ([]metering.Slice, error) {
	return m.QueryMeter(ctx, metering.MeterCredit, subject, from, to, groupBy)
}

// QueryMeter implements metering.Meter. The voice meter sums the minutes of the voice events that counted; the credit meter the credits.
func (m *Meter) QueryMeter(ctx context.Context, slug, subject string, _, _ time.Time, groupBy []string) ([]metering.Slice, error) {
	if err := m.before(ctx, "Query"); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("Query"); err != nil {
		return nil, err
	}
	key, ok := m.subjects[subject]
	if !ok {
		return nil, metering.ErrNotFound
	}
	events, field := m.counted[key], "credits"
	if slug == metering.MeterVoice {
		events, field = m.countedVoice[key], "minutes"
	}
	index := map[string]int{}
	var out []metering.Slice
	for _, e := range events {
		group := map[string]string{}
		var ib strings.Builder
		for _, g := range groupBy {
			v, _ := e.Data[g].(string)
			group[g] = v
			ib.WriteString("\x00" + v)
		}
		id := ib.String()
		var value float64
		switch v := e.Data[field].(type) {
		case int64:
			value = float64(v)
		case float64:
			value = v
		}
		if i, ok := index[id]; ok {
			out[i].Value += value
			continue
		}
		index[id] = len(out)
		out = append(out, metering.Slice{Group: group, Value: value})
	}
	return out, nil
}

// Ingest implements metering.Meter. Events dedup on their id, for ever (the real window is a setting).
func (m *Meter) Ingest(ctx context.Context, events []metering.Event) error {
	if err := m.before(ctx, "Ingest"); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("Ingest"); err != nil {
		return err
	}
	for _, e := range events {
		if m.Reject[e.ID] {
			return fmt.Errorf("%w: event %s is invalid", metering.ErrRejected, e.ID)
		}
	}
	for _, e := range events {
		if m.seen[e.ID] {
			continue
		}
		m.seen[e.ID] = true
		m.Ingested = append(m.Ingested, e)
		key, ok := m.subjects[e.Subject]
		if !ok {
			continue // accepted, attributed to nobody
		}
		if e.Type == metering.EventTypeVoice {
			if m.countedVoice == nil {
				m.countedVoice = map[string][]metering.Event{}
			}
			m.countedVoice[key] = append(m.countedVoice[key], e)
			continue
		}
		if credits, ok := e.Data["credits"].(int64); ok {
			m.customers[key].used[metering.FeatureCredits] += float64(credits)
			if m.counted == nil {
				m.counted = map[string][]metering.Event{}
			}
			m.counted[key] = append(m.counted[key], e)
		}
	}
	return nil
}

// ManageByPlan makes a plan manage the customer's credit entitlement with the given credits: the grant is the plan's, and
// grants cannot be created or voided by hand any more, as in the metering service.
func (m *Meter) ManageByPlan(customerKey string, credits float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.customers[customerKey]
	c.entitlements[metering.FeatureCredits] = true
	m.nextID++
	g := &fakeGrant{id: fmt.Sprintf("grant_%d", m.nextID)}
	g.Amount, g.Key = credits, "plan"
	c.grants[metering.FeatureCredits] = []*fakeGrant{g}
	c.managed = true
}

// DropEntitlement removes the customer's credit entitlement, as when a subscription ended.
func (m *Meter) DropEntitlement(customerKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.customers[customerKey]
	delete(c.entitlements, metering.FeatureCredits)
	delete(c.grants, metering.FeatureCredits) // a new entitlement starts without the grants of the old one
	c.managed = false
}
