// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package billingtest is an in-memory plan catalog that follows the lifecycle of the metering service.
package billingtest

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// Catalog implements billing.Catalog.
type Catalog struct {
	mu    sync.Mutex
	plans []billing.Plan
	calls int
	err   error
}

var _ billing.Catalog = (*Catalog)(nil)

// New returns an empty catalog.
func New() *Catalog { return &Catalog{} }

// Calls is how many calls reached the catalog.
func (c *Catalog) Calls() int { c.mu.Lock(); defer c.mu.Unlock(); return c.calls }

// Fail makes every following call return err.
func (c *Catalog) Fail(err error) { c.mu.Lock(); defer c.mu.Unlock(); c.err = err }

func (c *Catalog) enter() error { c.calls++; return c.err }

func (c *Catalog) find(key string, version int) (int, bool) {
	best := -1
	for i, p := range c.plans {
		if p.Key != key {
			continue
		}
		if version != 0 && p.Version == version {
			return i, true
		}
		if version == 0 && (best < 0 || p.Version > c.plans[best].Version) {
			best = i
		}
	}
	return best, best >= 0
}

func (c *Catalog) ListPlans(context.Context) ([]billing.Plan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(); err != nil {
		return nil, err
	}
	out := append([]billing.Plan(nil), c.plans...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Key != out[j].Key {
			return out[i].Key < out[j].Key
		}
		return out[i].Version > out[j].Version
	})
	return out, nil
}

func (c *Catalog) GetPlan(_ context.Context, key string, version int) (billing.Plan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(); err != nil {
		return billing.Plan{}, err
	}
	i, ok := c.find(key, version)
	if !ok {
		return billing.Plan{}, core.Errorf(core.ErrNotFound, "no plan %q", key)
	}
	return c.plans[i], nil
}

func (c *Catalog) CreatePlan(_ context.Context, p billing.Plan) (billing.Plan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(); err != nil {
		return billing.Plan{}, err
	}
	if _, ok := c.find(p.Key, 0); ok {
		return billing.Plan{}, core.Errorf(core.ErrConflict, "a plan %q exists", p.Key)
	}
	p.Version, p.Status, p.UpdatedAt = 1, billing.StatusDraft, time.Now()
	c.plans = append(c.plans, p)
	return p, nil
}

func (c *Catalog) UpdatePlan(_ context.Context, p billing.Plan) (billing.Plan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(); err != nil {
		return billing.Plan{}, err
	}
	i, ok := c.find(p.Key, p.Version)
	if !ok {
		return billing.Plan{}, core.Errorf(core.ErrNotFound, "no plan %q", p.Key)
	}
	if c.plans[i].Status != billing.StatusDraft {
		return billing.Plan{}, core.Errorf(core.ErrFailedPrecondition, "only a draft can be updated")
	}
	p.Status, p.UpdatedAt = billing.StatusDraft, time.Now()
	c.plans[i] = p
	return p, nil
}

func (c *Catalog) transition(key string, version int, from []string, to string) (billing.Plan, error) {
	if err := c.enter(); err != nil {
		return billing.Plan{}, err
	}
	i, ok := c.find(key, version)
	if !ok {
		return billing.Plan{}, core.Errorf(core.ErrNotFound, "no plan %q", key)
	}
	if slices.Contains(from, c.plans[i].Status) {
		c.plans[i].Status, c.plans[i].UpdatedAt = to, time.Now()
		return c.plans[i], nil
	}
	return billing.Plan{}, core.Errorf(core.ErrFailedPrecondition, "a plan that is %s cannot become %s", c.plans[i].Status, to)
}

func (c *Catalog) PublishPlan(_ context.Context, key string, version int) (billing.Plan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, err := c.transition(key, version, []string{billing.StatusDraft}, billing.StatusActive)
	if err != nil {
		return p, err
	}
	// Publishing a version archives the active one before it, as the metering service does.
	for i := range c.plans {
		if c.plans[i].Key == key && c.plans[i].Version < p.Version && c.plans[i].Status == billing.StatusActive {
			c.plans[i].Status = billing.StatusArchived
		}
	}
	return p, nil
}

func (c *Catalog) ArchivePlan(_ context.Context, key string, version int) (billing.Plan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.transition(key, version, []string{billing.StatusActive, billing.StatusScheduled}, billing.StatusArchived)
}

func (c *Catalog) NewVersion(_ context.Context, key string) (billing.Plan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enter(); err != nil {
		return billing.Plan{}, err
	}
	i, ok := c.find(key, 0)
	if !ok {
		return billing.Plan{}, core.Errorf(core.ErrNotFound, "no plan %q", key)
	}
	n := c.plans[i]
	n.Version, n.Status, n.UpdatedAt = n.Version+1, billing.StatusDraft, time.Now()
	c.plans = append(c.plans, n)
	return n, nil
}
