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
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

var _ billing.SubscriptionStore = (*Client)(nil)

type omSubscription struct {
	ID   string `json:"id"`
	Plan struct {
		Key     string `json:"key"`
		Version int    `json:"version"`
	} `json:"plan"`
	Status     string     `json:"status"`
	ActiveFrom time.Time  `json:"activeFrom"`
	ActiveTo   *time.Time `json:"activeTo"`
}

func (o omSubscription) subscription() billing.Subscription {
	s := billing.Subscription{ID: o.ID, PlanKey: o.Plan.Key, PlanVersion: o.Plan.Version, Status: o.Status, ActiveFrom: o.ActiveFrom}
	if o.ActiveTo != nil {
		s.ActiveTo = *o.ActiveTo
	}
	return s
}

// subErr states a subscription failure in the words of Robotelos. The meter answers 400 and 403 with a reason in "detail" when the
// request is not allowed in the state of the subscription.
func subErr(err error) error {
	var se *StatusError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, usage.ErrNotFound):
		return core.Errorf(core.ErrNotFound, "no such subscription or plan")
	case errors.Is(err, usage.ErrUnavailable):
		return fmt.Errorf("%w: %w", billing.ErrUnavailable, err)
	case errors.As(err, &se) && (se.Status == http.StatusConflict || se.Status == http.StatusBadRequest || se.Status == http.StatusForbidden):
		var d struct {
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal([]byte(se.Body), &d)
		if d.Detail == "" {
			d.Detail = "the metering service refused the request"
		}
		kind := core.ErrFailedPrecondition
		if se.Status == http.StatusConflict {
			kind = core.ErrConflict
		}
		return core.Errorf(kind, "%s", d.Detail)
	}
	return err
}

// timing is the meter's word for when a change takes effect.
func timing(t string) string {
	if t == billing.TimingPeriodEnd {
		return "next_billing_cycle"
	}
	return "immediate"
}

// List returns the active and scheduled subscriptions of a customer. A customer the meter does not know has none.
func (c *Client) List(ctx context.Context, customerKey string) ([]billing.Subscription, error) {
	var out struct {
		Items []omSubscription `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/customers/"+url.PathEscape(customerKey)+"/subscriptions", "", nil, &out)
	if errors.Is(err, usage.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, subErr(err)
	}
	var subs []billing.Subscription
	for _, it := range out.Items {
		sub := it.subscription()
		// A subscription cancelled or replaced at the end of the period is "canceled" and still runs until then.
		if it.Status == "canceled" && it.ActiveTo != nil && it.ActiveTo.After(time.Now()) {
			sub.Status = billing.SubscriptionActive
		}
		if sub.Status == billing.SubscriptionActive || sub.Status == billing.SubscriptionScheduled {
			subs = append(subs, sub)
		}
	}
	return subs, nil
}

// Subscribe starts a subscription to a plan version.
func (c *Client) Subscribe(ctx context.Context, customerKey, planKey string, version int) (billing.Subscription, error) {
	var out omSubscription
	err := c.do(ctx, http.MethodPost, "/api/v1/subscriptions", jsonType, map[string]any{
		"customerKey": customerKey, "plan": map[string]any{"key": planKey, "version": version},
	}, &out)
	if err != nil {
		return billing.Subscription{}, subErr(err)
	}
	return out.subscription(), nil
}

// Change moves a subscription to another plan version and returns the subscription that follows.
func (c *Client) Change(ctx context.Context, subscriptionID, planKey string, version int, when string) (billing.Subscription, error) {
	var out struct {
		Next omSubscription `json:"next"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/subscriptions/"+url.PathEscape(subscriptionID)+"/change", jsonType, map[string]any{
		"timing": timing(when), "plan": map[string]any{"key": planKey, "version": version},
	}, &out)
	if err != nil {
		return billing.Subscription{}, subErr(err)
	}
	return out.Next.subscription(), nil
}

// Cancel ends a subscription now or at the end of the period.
func (c *Client) Cancel(ctx context.Context, subscriptionID, when string) error {
	return subErr(c.do(ctx, http.MethodPost, "/api/v1/subscriptions/"+url.PathEscape(subscriptionID)+"/cancel", jsonType, map[string]any{"timing": timing(when)}, nil))
}

// ReleaseStandalone deletes the entitlement an administrator created outside a plan.
func (c *Client) ReleaseStandalone(ctx context.Context, customerKey string) (bool, error) {
	err := c.do(ctx, http.MethodDelete, "/api/v2/customers/"+url.PathEscape(customerKey)+"/entitlements/"+url.PathEscape(usage.FeatureCredits), "", nil, nil)
	if errors.Is(err, usage.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, subErr(err)
	}
	return true, nil
}

// RestoreStandalone creates the standalone entitlement again.
func (c *Client) RestoreStandalone(ctx context.Context, customerKey string) error {
	return subErr(c.EnsureEntitlement(ctx, customerKey, usage.FeatureCredits))
}
