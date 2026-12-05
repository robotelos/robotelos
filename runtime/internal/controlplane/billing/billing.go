// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package billing holds the plan catalog of the platform (ADR 0038, slice S2): the plans an account can subscribe to.
// The catalog lives in the metering service, which versions plans and owns their lifecycle; this package states
// what a plan is for Robotelos, who may change it, and what a valid plan looks like. It knows no OpenMeter type.
package billing

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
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

// ErrUnavailable means the catalog could not be reached. The caller shows an error and does not guess.
var ErrUnavailable = errors.New("billing: the plan catalog is unavailable")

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

var (
	keyPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	decimalPattern  = regexp.MustCompile(`^\d{1,12}(\.\d{1,10})?$`)
)

// Validate says why a plan cannot be stored; the result wraps core.ErrInvalid.
func (p Plan) Validate() error {
	switch {
	case !keyPattern.MatchString(p.Key):
		return core.Errorf(core.ErrInvalid, "the plan key must be lower case letters, digits, - and _, up to 63 characters")
	case p.Name == "":
		return core.Errorf(core.ErrInvalid, "the plan needs a name")
	case !currencyPattern.MatchString(p.Currency):
		return core.Errorf(core.ErrInvalid, "the currency must be an ISO 4217 code in capitals, such as EUR")
	case p.IncludedCredits < 0:
		return core.Errorf(core.ErrInvalid, "the included credits cannot be negative")
	case p.BaseFee != "" && !decimalPattern.MatchString(p.BaseFee):
		return core.Errorf(core.ErrInvalid, "the base fee must be a decimal number of at least zero, such as 49 or 49.90")
	case p.CreditPrice != "" && !decimalPattern.MatchString(p.CreditPrice):
		return core.Errorf(core.ErrInvalid, "the credit price must be a decimal number of at least zero, such as 0.0002")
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
