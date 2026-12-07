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

	"github.com/robotelos/robotelos/metering"
)

var _ metering.SubscriptionStore = (*Client)(nil)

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

func (o omSubscription) subscription() metering.Subscription {
	s := metering.Subscription{ID: o.ID, PlanKey: o.Plan.Key, PlanVersion: o.Plan.Version, Status: o.Status, ActiveFrom: o.ActiveFrom}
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
	case errors.Is(err, metering.ErrNotFound):
		return metering.Errorf(metering.ErrNotFound, "no such subscription or plan")
	case errors.Is(err, metering.ErrUnavailable):
		return fmt.Errorf("%w: %w", metering.ErrUnavailable, err)
	case errors.As(err, &se) && (se.Status == http.StatusConflict || se.Status == http.StatusBadRequest || se.Status == http.StatusForbidden):
		var d struct {
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal([]byte(se.Body), &d)
		if d.Detail == "" {
			d.Detail = "the metering service refused the request"
		}
		kind := metering.ErrFailedPrecondition
		if se.Status == http.StatusConflict {
			kind = metering.ErrConflict
		}
		return metering.Errorf(kind, "%s", d.Detail)
	}
	return err
}

// timing is the meter's word for when a change takes effect.
func timing(t string) string {
	if t == metering.TimingPeriodEnd {
		return "next_billing_cycle"
	}
	return "immediate"
}

// List returns the active and scheduled subscriptions of a customer. A customer the meter does not know has none.
func (c *Client) List(ctx context.Context, customerKey string) ([]metering.Subscription, error) {
	var out struct {
		Items []omSubscription `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/customers/"+url.PathEscape(customerKey)+"/subscriptions", "", nil, &out)
	if errors.Is(err, metering.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, subErr(err)
	}
	var subs []metering.Subscription
	for _, it := range out.Items {
		sub := it.subscription()
		// A subscription cancelled or replaced at the end of the period is "canceled" and still runs until then.
		if it.Status == "canceled" && it.ActiveTo != nil && it.ActiveTo.After(time.Now()) {
			sub.Status = metering.SubscriptionActive
		}
		if sub.Status == metering.SubscriptionActive || sub.Status == metering.SubscriptionScheduled {
			subs = append(subs, sub)
		}
	}
	return subs, nil
}

// Subscribe starts a subscription to a plan version.
func (c *Client) Subscribe(ctx context.Context, customerKey, planKey string, version int) (metering.Subscription, error) {
	var out omSubscription
	err := c.do(ctx, http.MethodPost, "/api/v1/subscriptions", jsonType, map[string]any{
		"customerKey": customerKey, "plan": map[string]any{"key": planKey, "version": version},
	}, &out)
	if err != nil {
		return metering.Subscription{}, subErr(err)
	}
	return out.subscription(), nil
}

// Change moves a subscription to another plan version and returns the subscription that follows.
func (c *Client) Change(ctx context.Context, subscriptionID, planKey string, version int, when string) (metering.Subscription, error) {
	var out struct {
		Next omSubscription `json:"next"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/subscriptions/"+url.PathEscape(subscriptionID)+"/change", jsonType, map[string]any{
		"timing": timing(when), "plan": map[string]any{"key": planKey, "version": version},
	}, &out)
	if err != nil {
		return metering.Subscription{}, subErr(err)
	}
	return out.Next.subscription(), nil
}

// Cancel ends a subscription now or at the end of the period.
func (c *Client) Cancel(ctx context.Context, subscriptionID, when string) error {
	return subErr(c.do(ctx, http.MethodPost, "/api/v1/subscriptions/"+url.PathEscape(subscriptionID)+"/cancel", jsonType, map[string]any{"timing": timing(when)}, nil))
}

// ReleaseStandalone deletes the entitlement an administrator created outside a plan.
func (c *Client) ReleaseStandalone(ctx context.Context, customerKey string) (bool, error) {
	err := c.do(ctx, http.MethodDelete, "/api/v2/customers/"+url.PathEscape(customerKey)+"/entitlements/"+url.PathEscape(metering.FeatureCredits), "", nil, nil)
	if errors.Is(err, metering.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, subErr(err)
	}
	return true, nil
}

// RestoreStandalone creates the standalone entitlement again.
func (c *Client) RestoreStandalone(ctx context.Context, customerKey string) error {
	return subErr(c.EnsureEntitlement(ctx, customerKey, metering.FeatureCredits))
}

var _ metering.InvoiceStore = (*Client)(nil)

type omInvoice struct {
	ID       string `json:"id"`
	Number   string `json:"number"`
	Status   string `json:"status"`
	Currency string `json:"currency"`
	Period   struct {
		From time.Time `json:"from"`
		To   time.Time `json:"to"`
	} `json:"period"`
	Totals struct {
		Total string `json:"total"`
	} `json:"totals"`
	Lines []struct {
		Type       string `json:"type"`
		Name       string `json:"name"`
		FeatureKey string `json:"featureKey"`
		Quantity   string `json:"quantity"`
		Totals     struct {
			Total      string `json:"total"`
			TaxesTotal string `json:"taxesTotal"`
		} `json:"totals"`
		Period struct {
			From time.Time `json:"from"`
			To   time.Time `json:"to"`
		} `json:"period"`
	} `json:"lines"`
}

// lineKind maps the meter's line type: a line charged by quantity (usage_based) is usage, anything else is a fee.
func lineKind(t string) string {
	if t == "usage_based" {
		return metering.LineUsage
	}
	return metering.LineFee
}

// ListInvoices returns the invoices of a customer with their lines, the bill preview included. The invoices of a customer the meter
// does not know are none. A billing app (the sandbox one, or a payment provider) must be configured in the meter.
func (c *Client) ListInvoices(ctx context.Context, customerKey string) ([]metering.Invoice, error) {
	var cust struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/v1/customers/"+url.PathEscape(customerKey), "", nil, &cust); err != nil {
		if errors.Is(err, metering.ErrNotFound) {
			return nil, nil
		}
		return nil, subErr(err)
	}
	var out []metering.Invoice
	for page := 1; ; page++ {
		var res struct {
			Items      []omInvoice `json:"items"`
			TotalCount int         `json:"totalCount"`
		}
		path := fmt.Sprintf("/api/v1/billing/invoices?customers=%s&expand=lines&page=%d&pageSize=100", url.QueryEscape(cust.ID), page)
		if err := c.do(ctx, http.MethodGet, path, "", nil, &res); err != nil {
			return nil, subErr(err)
		}
		for _, it := range res.Items {
			inv := metering.Invoice{ID: it.ID, Number: it.Number, Status: it.Status, Currency: it.Currency, PeriodFrom: it.Period.From, PeriodTo: it.Period.To, Total: it.Totals.Total}
			for _, l := range it.Lines {
				inv.Lines = append(inv.Lines, metering.InvoiceLine{Kind: lineKind(l.Type), Name: l.Name, Quantity: l.Quantity, Feature: l.FeatureKey, Total: l.Totals.Total, Tax: l.Totals.TaxesTotal, PeriodFrom: l.Period.From, PeriodTo: l.Period.To})
			}
			out = append(out, inv)
		}
		if len(res.Items) == 0 || len(out) >= res.TotalCount {
			return out, nil
		}
	}
}
