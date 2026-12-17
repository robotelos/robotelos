// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package openmeter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/robotelos/robotelos/metering"
)

type call struct {
	method, path, contentType string
	body                      []byte
}

// server answers each path with the next scripted status and body, and records what it was sent.
func server(t *testing.T, answers map[string][]answer) (*Client, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		calls = append(calls, call{r.Method, r.URL.Path, r.Header.Get("Content-Type"), raw})
		queue := answers[r.Method+" "+r.URL.Path]
		if len(queue) == 0 {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
			return
		}
		a := queue[0]
		answers[r.Method+" "+r.URL.Path] = queue[1:]
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(a.body))
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, &calls
}

type answer struct {
	status int
	body   string
}

func TestIngestSendsOneCloudEventsBatchWithTheSourceKeyAsId(t *testing.T) {
	c, calls := server(t, map[string][]answer{"POST /api/v1/events": {{204, ""}}})
	err := c.Ingest(context.Background(), []metering.Event{
		{ID: "t/1/1", Subject: "acct:a", Time: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC), Data: map[string]any{"credits": 2}},
		{ID: "t/1/2", Subject: "acct:a", Time: time.Date(2026, 12, 4, 10, 0, 1, 0, time.UTC), Data: map[string]any{"credits": 3}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := (*calls)[0]
	if got.contentType != "application/cloudevents-batch+json" {
		t.Errorf("content type %q", got.contentType)
	}
	var batch []map[string]any
	if err := json.Unmarshal(got.body, &batch); err != nil || len(batch) != 2 {
		t.Fatalf("body %s: %v", got.body, err)
	}
	e := batch[0]
	if e["id"] != "t/1/1" || e["source"] != "robotelos" || e["type"] != metering.EventType || e["subject"] != "acct:a" || e["specversion"] != "1.0" {
		t.Errorf("event %v", e)
	}
	if err := c.Ingest(context.Background(), nil); err != nil || len(*calls) != 1 {
		t.Error("an empty batch made a call")
	}
}

func TestAMeterOrFeatureOrEntitlementThatExistsIsAdoptedNotAnError(t *testing.T) {
	c, _ := server(t, map[string][]answer{
		"POST /api/v1/meters":                        {{409, `{"title":"conflict"}`}},
		"POST /api/v1/features":                      {{409, ""}},
		"POST /api/v2/customers/acct:a/entitlements": {{409, ""}},
	})
	ctx := context.Background()
	if err := c.EnsureMeter(ctx, metering.MeterDef{Slug: "ai_credits", Name: "AI credits", EventType: metering.EventType, ValueProperty: "$.credits"}); err != nil {
		t.Errorf("meter: %v", err)
	}
	if err := c.EnsureFeature(ctx, metering.FeatureDef{Key: "ai_credits", Name: "AI credits", MeterSlug: "ai_credits"}); err != nil {
		t.Errorf("feature: %v", err)
	}
	if err := c.EnsureEntitlement(ctx, "acct:a", "ai_credits"); err != nil {
		t.Errorf("entitlement: %v", err)
	}
}

func TestACustomerThatExistsIsAdoptedByItsKeyAndNeverDoubled(t *testing.T) {
	c, calls := server(t, map[string][]answer{
		"POST /api/v1/customers":       {{409, ""}},
		"GET /api/v1/customers/acct:a": {{200, `{"id":"01ARZ","key":"acct:a"}`}},
	})
	id, err := c.EnsureCustomer(context.Background(), "acct:a", "Acme", []string{"acct:a"})
	if err != nil || id != "01ARZ" {
		t.Fatalf("EnsureCustomer = %q, %v", id, err)
	}
	var sent map[string]any
	_ = json.Unmarshal((*calls)[0].body, &sent)
	if ua, _ := sent["usageAttribution"].(map[string]any); ua == nil || sent["key"] != "acct:a" {
		t.Errorf("customer body %v", sent)
	}
}

func TestValueMapsTheEntitlementAndAGrantIsSent(t *testing.T) {
	c, calls := server(t, map[string][]answer{
		"GET /api/v2/customers/acct:a/entitlements/ai_credits/value":   {{200, `{"hasAccess":true,"balance":70,"usage":30,"overage":0,"totalAvailableGrantAmount":100}`}},
		"GET /api/v2/customers/acct:a/entitlements/ai_credits":         {{200, `{"currentUsagePeriod":{"from":"2026-12-01T00:00:00Z","to":"2027-01-01T00:00:00Z"}}`}},
		"POST /api/v2/customers/acct:a/entitlements/ai_credits/grants": {{201, `{"id":"g1"}`}, {201, `{"id":"g2"}`}},
	})
	ctx := context.Background()
	v, err := c.Value(ctx, "acct:a", "ai_credits")
	period := metering.Value{PeriodStart: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err != nil || v != (metering.Value{Balance: 70, Usage: 30, Granted: 100, HasAccess: true, PeriodStart: period.PeriodStart, PeriodEnd: period.PeriodEnd}) {
		t.Fatalf("Value = %+v, %v", v, err)
	}
	id, err := c.CreateGrant(ctx, "acct:a", "ai_credits", metering.Grant{Amount: 100, EffectiveAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil || id != "g1" {
		t.Fatalf("CreateGrant = %q, %v", id, err)
	}
	var sent map[string]any
	_ = json.Unmarshal((*calls)[2].body, &sent)
	if sent["amount"] != float64(100) || sent["priority"] != float64(1) || sent["effectiveAt"] != "2026-12-01T00:00:00Z" {
		t.Errorf("grant body %v", sent)
	}
	if _, has := sent["recurrence"]; has {
		t.Errorf("a one-off grant carries a recurrence: %v", sent)
	}
	if _, err := c.CreateGrant(ctx, "acct:a", "ai_credits", metering.Grant{Amount: 5, Monthly: true, EffectiveAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
}

func TestFailuresAreTold(t *testing.T) {
	c, _ := server(t, map[string][]answer{
		"GET /api/v2/customers/x/entitlements/f/value": {{404, ""}, {503, ""}, {400, `{"detail":"bad"}`}},
	})
	ctx := context.Background()
	if _, err := c.Value(ctx, "x", "f"); !errors.Is(err, metering.ErrNotFound) {
		t.Errorf("404 = %v", err)
	}
	if _, err := c.Value(ctx, "x", "f"); !errors.Is(err, metering.ErrUnavailable) {
		t.Errorf("503 = %v", err)
	}
	var se *StatusError
	_, err := c.Value(ctx, "x", "f")
	if !errors.As(err, &se) || se.Status != 400 || !errors.Is(err, metering.ErrRejected) {
		t.Errorf("400 = %v; want a status error that is also a refusal of the request", err)
	}
	if errors.Is(&StatusError{Status: 409}, metering.ErrRejected) {
		t.Error("a conflict is not a refusal of the request")
	}
	down, _ := New("http://127.0.0.1:1", &http.Client{Timeout: 200 * time.Millisecond})
	if _, err := down.Value(ctx, "x", "f"); !errors.Is(err, metering.ErrUnavailable) {
		t.Errorf("a meter that cannot be reached = %v", err)
	}
}

func TestOnlyAnHTTPAddressIsAccepted(t *testing.T) {
	for _, bad := range []string{"", "openmeter:8888", "ftp://x", "http://"} {
		if _, err := New(bad, nil); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestQuerySumsTheWindowsOfEachGroup(t *testing.T) {
	c, calls := server(t, map[string][]answer{
		"GET /api/v1/meters/ai_credits/query": {{200, `{"data":[
			{"groupBy":{"traffic_class":"live","member":"u1"},"value":10},
			{"groupBy":{"traffic_class":"live","member":"u1"},"value":5},
			{"groupBy":{"traffic_class":"evaluation","member":null},"value":2}]}`}},
	})
	got, err := c.Query(context.Background(), "acct:a", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), []string{"traffic_class", "member"})
	if err != nil || len(got) != 2 || got[0].Value != 15 || got[0].Group["member"] != "u1" || got[1].Value != 2 || got[1].Group["member"] != "" {
		t.Fatalf("Query = %+v, %v; want live/u1 summed to 15 and evaluation with no member 2", got, err)
	}
	if len(*calls) != 1 {
		t.Fatalf("%d calls", len(*calls))
	}
}

func TestGrantsAreListedByKeyAndVoidingAVoidedGrantIsNotAnError(t *testing.T) {
	c, calls := server(t, map[string][]answer{
		"GET /api/v2/customers/acct:a/entitlements/ai_credits/grants": {{200, `{"items":[
			{"id":"g1","amount":1000,"metadata":{"robotelos_key":"a:v1"},"voidedAt":"2026-12-04T10:00:00Z"},
			{"id":"g2","amount":400,"metadata":{"robotelos_key":"a:v2"}}],"totalCount":2}`}},
		"DELETE /api/v1/grants/g1": {{400, `{"detail":"validation error: grant already voided"}`}},
		"DELETE /api/v1/grants/g2": {{204, ``}},
		"DELETE /api/v1/grants/g3": {{404, ``}},
		"DELETE /api/v1/grants/g4": {{400, `{"detail":"something else"}`}},
	})
	ctx := context.Background()
	got, err := c.ListGrants(ctx, "acct:a", "ai_credits")
	if err != nil || len(got) != 2 || !got[0].Voided || got[0].Key != "a:v1" || got[1].Voided || got[1].Amount != 400 {
		t.Fatalf("ListGrants = %+v, %v", got, err)
	}
	for _, id := range []string{"g1", "g2", "g3"} {
		if err := c.VoidGrant(ctx, id); err != nil {
			t.Errorf("VoidGrant(%s) = %v", id, err)
		}
	}
	if err := c.VoidGrant(ctx, "g4"); err == nil {
		t.Error("a refusal for another reason was swallowed")
	}
	if len(*calls) != 5 {
		t.Errorf("%d calls", len(*calls))
	}
}

func TestADefinitionIsReadAsTheMeterHoldsIt(t *testing.T) {
	c, _ := server(t, map[string][]answer{
		"GET /api/v1/meters/ai_credits": {{200, `{"slug":"ai_credits","name":"AI credits","eventType":"robotelos.model.call","valueProperty":"$.credits","groupBy":{"member":"$.member"}}`}},
	})
	d, err := c.Definition(context.Background(), "ai_credits")
	if err != nil || d.EventType != "robotelos.model.call" || d.ValueProperty != "$.credits" || d.GroupBy["member"] != "$.member" {
		t.Fatalf("Definition = %+v, %v", d, err)
	}
}

func TestAGrantOnAnEntitlementThatAPlanManagesIsStatedAsSuch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"forbidden error: entitlement is managed by subscription"}`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, nil)
	if _, err := c.CreateGrant(t.Context(), "acct:a1", metering.FeatureCredits, metering.Grant{Amount: 1, EffectiveAt: time.Now()}); !errors.Is(err, metering.ErrManagedByPlan) {
		t.Errorf("CreateGrant = %v, want ErrManagedByPlan", err)
	}
	if err := c.VoidGrant(t.Context(), "g1"); !errors.Is(err, metering.ErrManagedByPlan) {
		t.Errorf("VoidGrant = %v, want ErrManagedByPlan", err)
	}
}

func TestAVoiceEventIsSentWithItsOwnTypeAndAModelCallKeepsTheDefault(t *testing.T) {
	c, calls := server(t, map[string][]answer{"POST /api/v1/events": {{204, ""}}})
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	err := c.Ingest(context.Background(), []metering.Event{
		{ID: "call/1", Type: metering.EventTypeVoice, Subject: "acct:a", Time: at, Data: map[string]any{"minutes": 2.5}},
		{ID: "t/1/1", Subject: "acct:a", Time: at, Data: map[string]any{"credits": 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var batch []map[string]any
	if err := json.Unmarshal((*calls)[0].body, &batch); err != nil || len(batch) != 2 {
		t.Fatalf("body %s: %v", (*calls)[0].body, err)
	}
	if batch[0]["type"] != metering.EventTypeVoice || batch[1]["type"] != metering.EventType {
		t.Errorf("types %v and %v, want the voice type and the model call type", batch[0]["type"], batch[1]["type"])
	}
}

func TestQueryMeterAsksTheMeterOfTheSlug(t *testing.T) {
	c, _ := server(t, map[string][]answer{
		"GET /api/v1/meters/voice_minutes/query": {{200, `{"data":[{"groupBy":{"environment":"prod"},"value":12.5},{"groupBy":{"environment":"prod"},"value":0.5}]}`}},
	})
	got, err := c.QueryMeter(context.Background(), metering.MeterVoice, "acct:a", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), []string{"environment"})
	if err != nil || len(got) != 1 || got[0].Value != 13 || got[0].Group["environment"] != "prod" {
		t.Fatalf("QueryMeter = %+v, %v; want prod summed to 13", got, err)
	}
}
