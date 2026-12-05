// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package usagetest holds a fake meter for tests. It behaves like the parts of OpenMeter that usage relies on: events dedup on
// their id, a subject belongs to one customer, an event for a subject with no customer is accepted and counts for nobody, and a
// value is the sum of the grants less the sum of the credits of the customer's events.
package usagetest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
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
	Ingested        []usage.Event // the events that counted, in order
	defs            map[string]usage.MeterDef
	counted         map[string][]usage.Event // customer key -> the events that counted for it
	nextID          int
}

type fakeGrant struct {
	usage.Grant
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

// New returns an empty fake.
func New() *Meter {
	return &Meter{seen: map[string]bool{}, customers: map[string]*customer{}, subjects: map[string]string{}, Calls: map[string]int{}}
}

func (m *Meter) enter(op string) error {
	m.Calls[op]++
	if m.Down {
		return fmt.Errorf("%w: fake meter is down", usage.ErrUnavailable)
	}
	return nil
}

// EnsureMeter implements usage.Meter.
func (m *Meter) EnsureMeter(_ context.Context, def usage.MeterDef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.defs == nil {
		m.defs = map[string]usage.MeterDef{}
	}
	if _, ok := m.defs[def.Slug]; !ok { // a meter that exists is left as it is, as the real one does
		m.defs[def.Slug] = def
	}
	return m.enter("EnsureMeter")
}

// SetDefinition makes the fake hold a meter with the definition, as an operator's change in the meter would.
func (m *Meter) SetDefinition(def usage.MeterDef) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.defs == nil {
		m.defs = map[string]usage.MeterDef{}
	}
	m.defs[def.Slug] = def
}

// Definition implements usage.Meter.
func (m *Meter) Definition(_ context.Context, slug string) (usage.MeterDef, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("Definition"); err != nil {
		return usage.MeterDef{}, err
	}
	d, ok := m.defs[slug]
	if !ok {
		return usage.MeterDef{}, usage.ErrNotFound
	}
	return d, nil
}

// EnsureFeature implements usage.Meter.
func (m *Meter) EnsureFeature(context.Context, usage.FeatureDef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enter("EnsureFeature")
}

// EnsureCustomer implements usage.Meter.
func (m *Meter) EnsureCustomer(_ context.Context, key, _ string, subjectKeys []string) (string, error) {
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

// EnsureEntitlement implements usage.Meter.
func (m *Meter) EnsureEntitlement(_ context.Context, customerKey, featureKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("EnsureEntitlement"); err != nil {
		return err
	}
	c, ok := m.customers[customerKey]
	if !ok {
		return usage.ErrNotFound
	}
	c.entitlements[featureKey] = true
	return nil
}

// CreateGrant implements usage.Meter.
func (m *Meter) CreateGrant(_ context.Context, customerKey, featureKey string, g usage.Grant) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("CreateGrant"); err != nil {
		return "", err
	}
	c, ok := m.customers[customerKey]
	if !ok || !c.entitlements[featureKey] {
		return "", usage.ErrNotFound
	}
	if c.managed {
		return "", usage.ErrManagedByPlan
	}
	m.nextID++
	id := fmt.Sprintf("grant_%d", m.nextID)
	c.grants[featureKey] = append(c.grants[featureKey], &fakeGrant{Grant: g, id: id})
	if m.LoseGrantAnswer {
		m.LoseGrantAnswer = false
		return "", fmt.Errorf("%w: the answer was lost", usage.ErrUnavailable) // the grant exists; the caller does not know
	}
	return id, nil
}

// ListGrants implements usage.Meter.
func (m *Meter) ListGrants(_ context.Context, customerKey, featureKey string) ([]usage.GrantInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("ListGrants"); err != nil {
		return nil, err
	}
	c, ok := m.customers[customerKey]
	if !ok || !c.entitlements[featureKey] {
		return nil, usage.ErrNotFound
	}
	var out []usage.GrantInfo
	for _, g := range c.grants[featureKey] {
		out = append(out, usage.GrantInfo{ID: g.id, Amount: g.Amount, Key: g.Key, Voided: g.voided})
	}
	return out, nil
}

// VoidGrant implements usage.Meter.
func (m *Meter) VoidGrant(_ context.Context, grantID string) error {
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
						return usage.ErrManagedByPlan
					}
					g.voided = true
				}
			}
		}
	}
	return nil
}

// Value implements usage.Meter.
func (m *Meter) Value(_ context.Context, customerKey, featureKey string) (usage.Value, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("Value"); err != nil {
		return usage.Value{}, err
	}
	c, ok := m.customers[customerKey]
	if !ok || !c.entitlements[featureKey] {
		return usage.Value{}, usage.ErrNotFound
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
	v := usage.Value{Usage: used, Granted: granted, HasAccess: true, PeriodStart: start, PeriodEnd: start.AddDate(0, 1, 0)}
	if granted > used {
		v.Balance = granted - used
	} else {
		v.Overage = used - granted
	}
	return v, nil
}

// Query implements usage.Meter. It sums the events that counted for the subject's customer, whatever their time.
func (m *Meter) Query(_ context.Context, subject string, _, _ time.Time, groupBy []string) ([]usage.Slice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("Query"); err != nil {
		return nil, err
	}
	key, ok := m.subjects[subject]
	if !ok {
		return nil, usage.ErrNotFound
	}
	index := map[string]int{}
	var out []usage.Slice
	for _, e := range m.counted[key] {
		group := map[string]string{}
		var ib strings.Builder
		for _, g := range groupBy {
			v, _ := e.Data[g].(string)
			group[g] = v
			ib.WriteString("\x00" + v)
		}
		id := ib.String()
		credits, _ := e.Data["credits"].(int64)
		if i, ok := index[id]; ok {
			out[i].Value += float64(credits)
			continue
		}
		index[id] = len(out)
		out = append(out, usage.Slice{Group: group, Value: float64(credits)})
	}
	return out, nil
}

// Ingest implements usage.Meter. Events dedup on their id, for ever (the real window is a setting).
func (m *Meter) Ingest(_ context.Context, events []usage.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.enter("Ingest"); err != nil {
		return err
	}
	for _, e := range events {
		if m.Reject[e.ID] {
			return fmt.Errorf("%w: event %s is invalid", usage.ErrRejected, e.ID)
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
		if credits, ok := e.Data["credits"].(int64); ok {
			m.customers[key].used[usage.FeatureCredits] += float64(credits)
			if m.counted == nil {
				m.counted = map[string][]usage.Event{}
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
	c.entitlements[usage.FeatureCredits] = true
	m.nextID++
	g := &fakeGrant{id: fmt.Sprintf("grant_%d", m.nextID)}
	g.Amount, g.Key = credits, "plan"
	c.grants[usage.FeatureCredits] = []*fakeGrant{g}
	c.managed = true
}

// DropEntitlement removes the customer's credit entitlement, as when a subscription ended.
func (m *Meter) DropEntitlement(customerKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.customers[customerKey].entitlements, usage.FeatureCredits)
}
