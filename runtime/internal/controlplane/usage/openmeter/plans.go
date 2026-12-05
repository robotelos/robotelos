// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package openmeter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

var _ billing.Catalog = (*Client)(nil)

const (
	planCadence   = "P1M"
	planPhase     = "default"
	baseFeeKey    = "base"
	creditsRateID = "ai_credits"
)

type omPlan struct {
	ID          string    `json:"id,omitempty"`
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Currency    string    `json:"currency,omitempty"`
	Cadence     string    `json:"billingCadence"`
	Version     int       `json:"version,omitempty"`
	Status      string    `json:"status,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt,omitzero"`
	Phases      []omPhase `json:"phases"`
}

type omPhase struct {
	Key       string       `json:"key"`
	Name      string       `json:"name"`
	Duration  *string      `json:"duration"`
	RateCards []omRateCard `json:"rateCards"`
}

type omRateCard struct {
	Type       string         `json:"type"`
	Key        string         `json:"key"`
	Name       string         `json:"name"`
	FeatureKey string         `json:"featureKey,omitempty"`
	Cadence    string         `json:"billingCadence"`
	Price      *omPrice       `json:"price"`
	Template   *omEntitlement `json:"entitlementTemplate,omitempty"`
	Payment    string         `json:"paymentTerm,omitempty"`
}

type omPrice struct {
	Type    string `json:"type"`
	Amount  string `json:"amount"`
	Payment string `json:"paymentTerm,omitempty"`
}

type omEntitlement struct {
	Type            string  `json:"type"`
	IssueAfterReset float64 `json:"issueAfterReset"`
	IsSoftLimit     bool    `json:"isSoftLimit"`
	UsagePeriod     string  `json:"usagePeriod"`
}

func toOM(p billing.Plan) omPlan {
	var cards []omRateCard
	if p.BaseFee != "" && strings.Trim(p.BaseFee, "0.") != "" {
		cards = append(cards, omRateCard{
			Type: "flat_fee", Key: baseFeeKey, Name: "Base fee", Cadence: planCadence,
			Price: &omPrice{Type: "flat", Amount: p.BaseFee, Payment: "in_advance"},
		})
	}
	credits := omRateCard{
		Type: "usage_based", Key: creditsRateID, Name: "AI credits", FeatureKey: creditsRateID, Cadence: planCadence,
		Template: &omEntitlement{Type: "metered", IssueAfterReset: float64(p.IncludedCredits), IsSoftLimit: true, UsagePeriod: planCadence},
	}
	if p.CreditPrice != "" {
		credits.Price = &omPrice{Type: "unit", Amount: p.CreditPrice}
	}
	cards = append(cards, credits)
	return omPlan{
		Key: p.Key, Name: p.Name, Description: p.Description, Currency: p.Currency, Cadence: planCadence,
		Phases: []omPhase{{Key: planPhase, Name: "Default", RateCards: cards}},
	}
}

func fromOM(o omPlan) billing.Plan {
	p := billing.Plan{Key: o.Key, Name: o.Name, Description: o.Description, Currency: o.Currency, Version: o.Version, Status: o.Status, UpdatedAt: o.UpdatedAt}
	for _, ph := range o.Phases {
		for _, rc := range ph.RateCards {
			switch {
			case rc.Key == baseFeeKey && rc.Price != nil:
				p.BaseFee = rc.Price.Amount
			case rc.Key == creditsRateID:
				if rc.Template != nil {
					p.IncludedCredits = int64(rc.Template.IssueAfterReset)
				}
				if rc.Price != nil && rc.Price.Type == "unit" {
					p.CreditPrice = rc.Price.Amount
				}
			}
		}
	}
	return p
}

// planErr states a catalog failure in the words of Robotelos.
func planErr(err error) error {
	var se *StatusError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, usage.ErrNotFound):
		return core.Errorf(core.ErrNotFound, "no such plan")
	case errors.Is(err, usage.ErrUnavailable):
		return fmt.Errorf("%w: %w", billing.ErrUnavailable, err)
	case errors.As(err, &se) && se.Status == http.StatusConflict:
		return core.Errorf(core.ErrConflict, "the plan changed meanwhile")
	case errors.As(err, &se) && se.Status == http.StatusBadRequest:
		var d struct {
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal([]byte(se.Body), &d)
		if d.Detail == "" {
			d.Detail = "the catalog refused the plan"
		}
		return core.Errorf(core.ErrFailedPrecondition, "%s", d.Detail)
	}
	return err
}

func (c *Client) plans(ctx context.Context) ([]omPlan, error) {
	var all []omPlan
	for page := 1; ; page++ {
		var out struct {
			Items      []omPlan `json:"items"`
			TotalCount int      `json:"totalCount"`
		}
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/plans?page=%d&pageSize=100", page), "", nil, &out); err != nil {
			return nil, planErr(err)
		}
		all = append(all, out.Items...)
		if len(out.Items) == 0 || len(all) >= out.TotalCount {
			return all, nil
		}
	}
}

func (c *Client) planByVersion(ctx context.Context, key string, version int) (omPlan, error) {
	all, err := c.plans(ctx)
	if err != nil {
		return omPlan{}, err
	}
	best := -1
	for i, p := range all {
		if p.Key != key {
			continue
		}
		if version != 0 && p.Version == version {
			return p, nil
		}
		if version == 0 && (best < 0 || p.Version > all[best].Version) {
			best = i
		}
	}
	if best < 0 {
		return omPlan{}, core.Errorf(core.ErrNotFound, "no plan %q", key)
	}
	return all[best], nil
}

// ListPlans returns every version of every plan.
func (c *Client) ListPlans(ctx context.Context) ([]billing.Plan, error) {
	all, err := c.plans(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]billing.Plan, 0, len(all))
	for _, p := range all {
		out = append(out, fromOM(p))
	}
	return out, nil
}

// GetPlan returns one version, or the latest when version is 0.
func (c *Client) GetPlan(ctx context.Context, key string, version int) (billing.Plan, error) {
	p, err := c.planByVersion(ctx, key, version)
	return fromOM(p), err
}

// CreatePlan creates version 1 as a draft. The feature of the credits meter must exist (EnsureDefinitions creates it).
func (c *Client) CreatePlan(ctx context.Context, p billing.Plan) (billing.Plan, error) {
	var out omPlan
	if err := c.do(ctx, http.MethodPost, "/api/v1/plans", "application/json", toOM(p), &out); err != nil {
		return billing.Plan{}, planErr(err)
	}
	return fromOM(out), nil
}

// UpdatePlan changes a draft.
func (c *Client) UpdatePlan(ctx context.Context, p billing.Plan) (billing.Plan, error) {
	cur, err := c.planByVersion(ctx, p.Key, p.Version)
	if err != nil {
		return billing.Plan{}, err
	}
	var out omPlan
	if err := c.do(ctx, http.MethodPut, "/api/v1/plans/"+url.PathEscape(cur.ID), "application/json", toOM(p), &out); err != nil {
		return billing.Plan{}, planErr(err)
	}
	return fromOM(out), nil
}

func (c *Client) lifecycle(ctx context.Context, key string, version int, action string, body any) (billing.Plan, error) {
	cur, err := c.planByVersion(ctx, key, version)
	if err != nil {
		return billing.Plan{}, err
	}
	var out omPlan
	if err := c.do(ctx, http.MethodPost, "/api/v1/plans/"+url.PathEscape(cur.ID)+"/"+action, "application/json", body, &out); err != nil {
		return billing.Plan{}, planErr(err)
	}
	return fromOM(out), nil
}

// PublishPlan makes a draft active from now on.
func (c *Client) PublishPlan(ctx context.Context, key string, version int) (billing.Plan, error) {
	return c.lifecycle(ctx, key, version, "publish", struct{}{})
}

// ArchivePlan archives an active version from now on.
func (c *Client) ArchivePlan(ctx context.Context, key string, version int) (billing.Plan, error) {
	return c.lifecycle(ctx, key, version, "archive", struct{}{})
}

// NewVersion creates the next draft from the latest version.
func (c *Client) NewVersion(ctx context.Context, key string) (billing.Plan, error) {
	return c.lifecycle(ctx, key, 0, "next", nil)
}
