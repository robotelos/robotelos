// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package openmeter is the only package that knows OpenMeter's HTTP API (ADR 0041). It implements metering.Meter with a small
// net/http client for the calls the first slice uses: batch ingest, meters, features, customers, entitlements, grants and the
// entitlement value. The self-hosted API needs no key and has no tenant isolation: reach it from the control plane only.
//
// The shapes follow OpenMeter's OpenAPI document (api/openapi.yaml of the release line 1.0.0-beta, read 2026-12-04). They are checked
// against a running instance by the tests with the build tag openmeter.
package openmeter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/robotelos/robotelos/metering"
)

// Client talks to one OpenMeter.
type Client struct {
	base string
	http *http.Client
}

var _ metering.Meter = (*Client)(nil)

// New returns a client for the OpenMeter at baseURL (for example http://openmeter:8888). A nil httpClient selects one with a
// 10 second timeout.
func New(baseURL string, httpClient *http.Client) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("openmeter: %q is not an http or https address", baseURL)
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{base: strings.TrimRight(baseURL, "/"), http: httpClient}, nil
}

// do sends one request and decodes a JSON answer into out when out is not nil. // also an error, ErrNotFound for 404 and ErrUnavailable for 5xx and for a network failure.
func (c *Client) do(ctx context.Context, method, path, contentType string, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("openmeter: encode the request: %w", err)
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return fmt.Errorf("openmeter: build the request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s %s: %w", metering.ErrUnavailable, method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: %s %s", metering.ErrNotFound, method, path)
	case resp.StatusCode >= 500:
		return fmt.Errorf("%w: %s %s answered %d", metering.ErrUnavailable, method, path, resp.StatusCode)
	case resp.StatusCode >= 400:
		return &StatusError{Method: method, Path: path, Status: resp.StatusCode, Body: truncate(string(raw), 300)}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("openmeter: decode the answer of %s %s: %w", method, path, err)
		}
	}
	return nil
}

// StatusError is an answer of 400 or above other than 404 and 5xx.
type StatusError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("openmeter: %s %s answered %d: %s", e.Method, e.Path, e.Status, e.Body)
}

// Is reports a refusal of the request itself (400, 413, 422) as metering.ErrRejected.
func (e *StatusError) Is(target error) bool {
	return target == metering.ErrRejected && (e.Status == http.StatusBadRequest || e.Status == http.StatusRequestEntityTooLarge || e.Status == http.StatusUnprocessableEntity)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func isConflict(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Status == http.StatusConflict
}

const jsonType = "application/json"

// Ingest sends the events in one batch. A 204 means accepted, not yet counted: the meter's sink commits in batches.
func (c *Client) Ingest(ctx context.Context, events []metering.Event) error {
	if len(events) == 0 {
		return nil
	}
	batch := make([]map[string]any, len(events))
	for i, e := range events {
		batch[i] = map[string]any{
			"specversion": "1.0", "id": e.ID, "source": metering.EventSource, "type": e.CloudEventType(),
			"subject": e.Subject, "time": e.Time.UTC().Format(time.RFC3339Nano), "data": e.Data,
		}
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/events", "application/cloudevents-batch+json", batch, nil)
	return err
}

// EnsureMeter creates the meter, or leaves the one that exists.
func (c *Client) EnsureMeter(ctx context.Context, def metering.MeterDef) error {
	err := c.do(ctx, http.MethodPost, "/api/v1/meters", jsonType, map[string]any{
		"slug": def.Slug, "name": def.Name, "eventType": def.EventType, "aggregation": "SUM",
		"valueProperty": def.ValueProperty, "groupBy": def.GroupBy,
	}, nil)
	if isConflict(err) {
		return nil
	}
	return err
}

// Definition reads a meter as OpenMeter holds it.
func (c *Client) Definition(ctx context.Context, slug string) (metering.MeterDef, error) {
	var out struct {
		Slug          string            `json:"slug"`
		Name          string            `json:"name"`
		EventType     string            `json:"eventType"`
		ValueProperty string            `json:"valueProperty"`
		GroupBy       map[string]string `json:"groupBy"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/v1/meters/"+url.PathEscape(slug), "", nil, &out); err != nil {
		return metering.MeterDef{}, err
	}
	return metering.MeterDef{Slug: out.Slug, Name: out.Name, EventType: out.EventType, ValueProperty: out.ValueProperty, GroupBy: out.GroupBy}, nil
}

// EnsureFeature creates the feature, or leaves the one that exists.
func (c *Client) EnsureFeature(ctx context.Context, def metering.FeatureDef) error {
	err := c.do(ctx, http.MethodPost, "/api/v1/features", jsonType, map[string]any{
		"key": def.Key, "name": def.Name, "meterSlug": def.MeterSlug,
	}, nil)
	if isConflict(err) {
		return nil
	}
	return err
}

// EnsureCustomer creates the customer, or adopts the one with the key (a key that exists is not doubled), and returns its id.
func (c *Client) EnsureCustomer(ctx context.Context, key, name string, subjectKeys []string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/customers", jsonType, map[string]any{
		"key": key, "name": name, "usageAttribution": map[string]any{"subjectKeys": subjectKeys},
	}, &out)
	if isConflict(err) {
		err = c.do(ctx, http.MethodGet, "/api/v1/customers/"+url.PathEscape(key), "", nil, &out)
	}
	if err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("openmeter: the customer has no id")
	}
	return out.ID, nil
}

// EnsureEntitlement creates the metered entitlement, a soft limit that resets every month, or adopts the one that exists.
func (c *Client) EnsureEntitlement(ctx context.Context, customerKey, featureKey string) error {
	err := c.do(ctx, http.MethodPost, "/api/v2/customers/"+url.PathEscape(customerKey)+"/entitlements", jsonType, map[string]any{
		"type": "metered", "featureKey": featureKey, "isSoftLimit": true, "usagePeriod": map[string]any{"interval": "MONTH"},
	}, nil)
	if isConflict(err) {
		return nil
	}
	return err
}

// CreateGrant issues credits to the entitlement and returns the grant's id.
func (c *Client) CreateGrant(ctx context.Context, customerKey, featureKey string, g metering.Grant) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	priority := g.Priority
	if priority < 1 || priority > 255 {
		priority = 1
	}
	body := map[string]any{"amount": g.Amount, "effectiveAt": g.EffectiveAt.UTC().Format(time.RFC3339), "priority": priority}
	if g.Key != "" {
		body["metadata"] = map[string]string{grantKeyMetadata: g.Key}
	}
	if g.Monthly {
		body["recurrence"] = map[string]any{"interval": "MONTH", "anchor": g.EffectiveAt.UTC().Format(time.RFC3339)}
	}
	err := c.do(ctx, http.MethodPost, "/api/v2/customers/"+url.PathEscape(customerKey)+"/entitlements/"+url.PathEscape(featureKey)+"/grants", jsonType, body, &out)
	return out.ID, managedByPlan(err)
}

// managedByPlan states the meter's refusal to touch the grants of an entitlement that a subscription manages.
func managedByPlan(err error) error {
	var se *StatusError
	if errors.As(err, &se) && se.Status == http.StatusForbidden && strings.Contains(se.Body, "managed by subscription") {
		return fmt.Errorf("%w: %w", metering.ErrManagedByPlan, err)
	}
	return err
}

// grantKeyMetadata is the metadata field that carries a grant's key.
const grantKeyMetadata = "robotelos_key"

// ListGrants returns the grants of the entitlement, voided ones included, oldest first.
func (c *Client) ListGrants(ctx context.Context, customerKey, featureKey string) ([]metering.GrantInfo, error) {
	var all []metering.GrantInfo
	for page := 1; ; page++ {
		var out struct {
			Items []struct {
				ID       string            `json:"id"`
				Amount   float64           `json:"amount"`
				Metadata map[string]string `json:"metadata"`
				VoidedAt *time.Time        `json:"voidedAt"`
			} `json:"items"`
			TotalCount int `json:"totalCount"`
		}
		path := fmt.Sprintf("/api/v2/customers/%s/entitlements/%s/grants?page=%d&pageSize=100&includeDeleted=true", url.PathEscape(customerKey), url.PathEscape(featureKey), page)
		if err := c.do(ctx, http.MethodGet, path, "", nil, &out); err != nil {
			return nil, err
		}
		for _, it := range out.Items {
			all = append(all, metering.GrantInfo{ID: it.ID, Amount: it.Amount, Key: it.Metadata[grantKeyMetadata], Voided: it.VoidedAt != nil})
		}
		if len(out.Items) == 0 || len(all) >= out.TotalCount {
			return all, nil
		}
	}
}

// VoidGrant voids a grant at the current time.
func (c *Client) VoidGrant(ctx context.Context, grantID string) error {
	err := managedByPlan(c.do(ctx, http.MethodDelete, "/api/v1/grants/"+url.PathEscape(grantID), "", nil, nil))
	var se *StatusError
	if errors.Is(err, metering.ErrNotFound) || (errors.As(err, &se) && strings.Contains(se.Body, "already voided")) {
		return nil // voiding a voided grant is not an error
	}
	return err
}

// Value reads the entitlement's balance, usage and overage. A figure reflects the events the meter has processed.
func (c *Client) Value(ctx context.Context, customerKey, featureKey string) (metering.Value, error) {
	var out struct {
		HasAccess                 bool    `json:"hasAccess"`
		Balance                   float64 `json:"balance"`
		Usage                     float64 `json:"usage"`
		Overage                   float64 `json:"overage"`
		TotalAvailableGrantAmount float64 `json:"totalAvailableGrantAmount"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/v2/customers/"+url.PathEscape(customerKey)+"/entitlements/"+url.PathEscape(featureKey)+"/value", "", nil, &out); err != nil {
		return metering.Value{}, err
	}
	v := metering.Value{Balance: out.Balance, Usage: out.Usage, Overage: out.Overage, Granted: out.TotalAvailableGrantAmount, HasAccess: out.HasAccess}
	// The value does not name the period; the entitlement does.
	var ent struct {
		CurrentUsagePeriod struct {
			From time.Time `json:"from"`
			To   time.Time `json:"to"`
		} `json:"currentUsagePeriod"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/v2/customers/"+url.PathEscape(customerKey)+"/entitlements/"+url.PathEscape(featureKey), "", nil, &ent); err != nil {
		return metering.Value{}, err
	}
	v.PeriodStart, v.PeriodEnd = ent.CurrentUsagePeriod.From, ent.CurrentUsagePeriod.To
	return v, nil
}

// Query sums the meter's value of one subject between from and to, grouped by the properties. The meter answers in windows;
// they are summed per group here.
func (c *Client) Query(ctx context.Context, subject string, from, to time.Time, groupBy []string) ([]metering.Slice, error) {
	return c.QueryMeter(ctx, metering.MeterCredit, subject, from, to, groupBy)
}

// QueryMeter is Query on the meter with the given slug.
func (c *Client) QueryMeter(ctx context.Context, slug, subject string, from, to time.Time, groupBy []string) ([]metering.Slice, error) {
	q := url.Values{}
	q.Set("subject", subject)
	q.Set("from", from.UTC().Format(time.RFC3339))
	q.Set("to", to.UTC().Format(time.RFC3339))
	for _, g := range groupBy {
		q.Add("groupBy", g)
	}
	var out struct {
		Data []struct {
			GroupBy map[string]*string `json:"groupBy"`
			Value   float64            `json:"value"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/v1/meters/"+url.PathEscape(slug)+"/query?"+q.Encode(), "", nil, &out); err != nil {
		return nil, err
	}
	index := map[string]int{}
	var slices []metering.Slice
	for _, d := range out.Data {
		group := map[string]string{}
		var kb strings.Builder
		for _, g := range groupBy {
			v := ""
			if p := d.GroupBy[g]; p != nil {
				v = *p
			}
			group[g] = v
			kb.WriteString("\x00" + v)
		}
		key := kb.String()
		if i, ok := index[key]; ok {
			slices[i].Value += d.Value
			continue
		}
		index[key] = len(slices)
		slices = append(slices, metering.Slice{Group: group, Value: d.Value})
	}
	return slices, nil
}
