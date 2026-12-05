// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package billing holds the plan catalog of the platform (ADR 0038, slice S2): the plans an account can subscribe to.
// The catalog lives in the metering service, which versions plans and owns their lifecycle; this package states
// what a plan is for Robotelos, who may change it, and what a valid plan looks like. It knows no OpenMeter type.
package billing

import (
	"context"
	"errors"

	"github.com/robotelos/robotelos/metering"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// The words of plans, subscriptions and invoices are defined in the public SDK, package metering. They are repeated here as aliases
// so that the control plane's own code reads as it did; they are the same types, values and errors.
const (
	StatusDraft           = metering.StatusDraft
	StatusActive          = metering.StatusActive
	StatusScheduled       = metering.StatusScheduled
	StatusArchived        = metering.StatusArchived
	TimingNow             = metering.TimingNow
	TimingPeriodEnd       = metering.TimingPeriodEnd
	SubscriptionActive    = metering.SubscriptionActive
	SubscriptionScheduled = metering.SubscriptionScheduled
	StatusGathering       = metering.StatusGathering
)

type (
	Plan              = metering.Plan
	Catalog           = metering.Catalog
	Subscription      = metering.Subscription
	SubscriptionStore = metering.SubscriptionStore
	Invoice           = metering.Invoice
	InvoiceLine       = metering.InvoiceLine
	InvoiceStore      = metering.InvoiceStore
)

// ErrUnavailable means the metering service could not be reached. The caller shows an error and does not guess.
var ErrUnavailable = metering.ErrUnavailable

// Service checks who may manage plans and what a valid plan is before the catalog is called.
type Service struct {
	catalog Catalog
	isAdmin func(string) bool
}

// NewService returns a service. isAdmin says who is a platform administrator.
func NewService(c Catalog, isAdmin func(string) bool) (*Service, error) {
	if c == nil || isAdmin == nil {
		return nil, errors.New("billing service: a catalog and an administrator check are required")
	}
	return &Service{catalog: c, isAdmin: isAdmin}, nil
}

func (s *Service) requireAdmin(userID string) error {
	if userID == "" || !s.isAdmin(userID) {
		return core.Errorf(core.ErrForbidden, "only a platform administrator may do this")
	}
	return nil
}

// ListPlans returns every version of every plan, archived ones included.
func (s *Service) ListPlans(ctx context.Context, adminUserID string) ([]Plan, error) {
	if err := s.requireAdmin(adminUserID); err != nil {
		return nil, err
	}
	return s.catalog.ListPlans(ctx)
}

// GetPlan returns one version, or the latest when version is 0.
func (s *Service) GetPlan(ctx context.Context, adminUserID, key string, version int) (Plan, error) {
	if err := s.requireAdmin(adminUserID); err != nil {
		return Plan{}, err
	}
	return s.catalog.GetPlan(ctx, key, version)
}

// CreatePlan creates version 1 of a new plan as a draft.
func (s *Service) CreatePlan(ctx context.Context, adminUserID string, p Plan) (Plan, error) {
	if err := s.requireAdmin(adminUserID); err != nil {
		return Plan{}, err
	}
	if err := p.Validate(); err != nil {
		return Plan{}, err
	}
	return s.catalog.CreatePlan(ctx, p)
}

// UpdatePlan changes a draft. basedOnVersion is the version the caller read; a different one is a conflict.
func (s *Service) UpdatePlan(ctx context.Context, adminUserID string, p Plan, basedOnVersion int) (Plan, error) {
	if err := s.requireAdmin(adminUserID); err != nil {
		return Plan{}, err
	}
	if err := p.Validate(); err != nil {
		return Plan{}, err
	}
	cur, err := s.catalog.GetPlan(ctx, p.Key, 0)
	if err != nil {
		return Plan{}, err
	}
	if cur.Version != basedOnVersion {
		return Plan{}, core.Errorf(core.ErrConflict, "the plan is at version %d, not %d; read it again", cur.Version, basedOnVersion)
	}
	if cur.Status != StatusDraft {
		return Plan{}, core.Errorf(core.ErrFailedPrecondition, "version %d of %q is %s and cannot be edited; create a new version", cur.Version, p.Key, cur.Status)
	}
	if p.Currency != cur.Currency {
		return Plan{}, core.Errorf(core.ErrInvalid, "the currency of a plan cannot change (%s); create a new plan instead", cur.Currency)
	}
	p.Version = cur.Version
	return s.catalog.UpdatePlan(ctx, p)
}

// PublishPlan makes a draft the version that accounts subscribe to.
func (s *Service) PublishPlan(ctx context.Context, adminUserID, key string, version int) (Plan, error) {
	if err := s.requireAdmin(adminUserID); err != nil {
		return Plan{}, err
	}
	return s.catalog.PublishPlan(ctx, key, version)
}

// ArchivePlan stops new subscriptions to a version. Existing subscriptions are not changed.
func (s *Service) ArchivePlan(ctx context.Context, adminUserID, key string, version int) (Plan, error) {
	if err := s.requireAdmin(adminUserID); err != nil {
		return Plan{}, err
	}
	return s.catalog.ArchivePlan(ctx, key, version)
}

// NewVersion creates the next draft of a plan from its latest version; it is refused while a draft is open.
func (s *Service) NewVersion(ctx context.Context, adminUserID, key string) (Plan, error) {
	if err := s.requireAdmin(adminUserID); err != nil {
		return Plan{}, err
	}
	cur, err := s.catalog.GetPlan(ctx, key, 0)
	if err != nil {
		return Plan{}, err
	}
	if cur.Status == StatusDraft {
		return Plan{}, core.Errorf(core.ErrFailedPrecondition, "version %d of %q is still a draft; edit and publish it first", cur.Version, key)
	}
	return s.catalog.NewVersion(ctx, key)
}
