// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package reservation

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/robotelos/robotelos/faultkit/providerstub"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/sandbox"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

func TestRemoteReservationDispatchAndLookupUseSameProviderReceipt(t *testing.T) {
	server := providerstub.NewServer()
	if err := providerstub.RegisterRestaurant(server, providerstub.RestaurantConfirm); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	provider, err := New(httpServer.URL, httpServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	call := reservationCall()

	result, err := provider.Invoke(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	if !validResult(result) {
		t.Fatalf("dispatch result = %s", result)
	}
	lookedUp, found, err := provider.Lookup(context.Background(), call)
	if err != nil || !found {
		t.Fatalf("lookup = (%s, %v, %v), want existing reservation", lookedUp, found, err)
	}
	if string(result) != string(lookedUp) {
		t.Fatalf("dispatch and lookup results differ: %s != %s", result, lookedUp)
	}

	var effects []providerstub.Effect
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, httpServer.URL+"/v1/effects", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	if err := json.NewDecoder(response.Body).Decode(&effects); err != nil {
		t.Fatal(err)
	}
	if len(effects) != 1 || effects[0].InputDigest != inputDigest(call.Input) {
		t.Fatalf("independent read-back = %+v", effects)
	}
}

func TestRemoteReservationRefusalIsExplicitAndMissingLookupIsNotFound(t *testing.T) {
	server := providerstub.NewServer()
	if err := providerstub.RegisterRestaurant(server, providerstub.RestaurantRefuse); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	provider, err := New(httpServer.URL, httpServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Invoke(context.Background(), reservationCall()); !errors.Is(err, engine.ErrRefused) {
		t.Fatalf("Invoke error = %v, want explicit refusal", err)
	}
	if _, found, err := provider.Lookup(context.Background(), reservationCall()); err != nil || found {
		t.Fatalf("missing lookup = (found=%v, err=%v), want no effect", found, err)
	}
}

func TestLookupEscapesTheEngineKeyAsOneOpaquePathSegment(t *testing.T) {
	server := providerstub.NewServer()
	if err := providerstub.RegisterRestaurant(server, providerstub.RestaurantConfirm); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	provider, err := New(httpServer.URL, httpServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	call := reservationCall()
	call.IdempotencyKey = "run_1/c/plan/reserve"
	if _, err := provider.Invoke(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	if _, found, err := provider.Lookup(context.Background(), call); err != nil || !found {
		t.Fatalf("lookup for slash-containing engine key = (found=%v, err=%v), want existing receipt", found, err)
	}
}

func TestRemoteReservationRejectsMismatchedReceipt(t *testing.T) {
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"capability":"restaurant.reserve","idempotency_key":"other","input_digest":"sha256:wrong","result":{"status":"confirmed","reservation_id":"res-1"}}`))
	}))
	defer httpServer.Close()
	provider, err := New(httpServer.URL, httpServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Invoke(context.Background(), reservationCall()); err == nil {
		t.Fatal("expected mismatched receipt to be rejected")
	}
}

func reservationCall() engine.Call {
	return engine.Call{
		RunID: "run-1", AccountID: "account-1", OpKey: "c/one/reserve", Capability: engineReservationCapability,
		Input:          json.RawMessage(`{"restaurant_name":"River Café","party_size":2,"date":"2030-06-15","time":"19:00"}`),
		IdempotencyKey: "operation-key-1", Attempt: 1,
	}
}

// The contract of a remote provider (a key, the input, a receipt that binds both) is the same for every capability that books something. A
// provider is made for one capability, and refuses a call for another: what it was asked to serve is what it checks.
func TestOneProviderContractServesTheTableAndTheTaxi(t *testing.T) {
	httpServer := httptest.NewServer(sandbox.NewServer())
	defer httpServer.Close()

	taxi, err := NewFor(capabilities.TaxiBook, httpServer.URL, httpServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	call := engine.Call{
		RunID: "run-1", AccountID: "account-1", OpKey: "c/one/taxi", Capability: capabilities.TaxiBook,
		Input: json.RawMessage(`{"date":"2030-06-15","time":"18:15"}`), IdempotencyKey: "taxi-key-1", Attempt: 1,
	}
	outcome, err := taxi.InvokeOutcome(context.Background(), call)
	if err != nil || outcome.Status != engine.OutcomeApplied || outcome.EvidenceReference == "" {
		t.Fatalf("a taxi: %+v %v", outcome, err)
	}
	if _, found, err := taxi.Lookup(context.Background(), call); err != nil || !found {
		t.Errorf("the taxi is found again under its key: %v %v", found, err)
	}
	// A provider serves what it was made for.
	if _, err := taxi.Invoke(context.Background(), reservationCall()); err == nil {
		t.Error("the taxi provider took a call for a table")
	}
	table, _ := New(httpServer.URL, httpServer.Client())
	if _, err := table.Invoke(context.Background(), call); err == nil {
		t.Error("the table provider took a call for a taxi")
	}
	if _, err := NewFor("", httpServer.URL, nil); err == nil {
		t.Error("a provider for no capability was made")
	}
}

// The provider tells the other side which conversation the call belongs to and which trace it is part of, so that an effect can be traced back.
func TestTheProviderTellsTheConversationAndTheTrace(t *testing.T) {
	var conversation, trace string
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conversation, trace = r.Header.Get("X-Robotelos-Conversation"), r.Header.Get("Traceparent")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"capability":"restaurant.reserve","idempotency_key":"run_1/c/h/reserve","input_digest":"sha256:x","result":{"reservation_id":"res-1","status":"confirmed"}}`))
	}))
	t.Cleanup(httpServer.Close)
	provider, err := New(httpServer.URL, httpServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx, span := sdktrace.NewTracerProvider().Tracer("test").Start(context.Background(), "dispatch")
	defer span.End()
	_, _ = provider.Invoke(ctx, engine.Call{RunID: "run_1", ConversationID: "conv_1", Capability: "restaurant.reserve", IdempotencyKey: "run_1/c/h/reserve", Input: json.RawMessage(`{"party_size":2,"time":"19:00"}`)})
	if conversation != "conv_1" {
		t.Errorf("conversation header = %q", conversation)
	}
	if !strings.HasPrefix(trace, "00-") {
		t.Errorf("traceparent header = %q", trace)
	}
}

// The provider of the cancel is built from the same endpoint as the booking. A cancel of a reservation the provider issued is applied and
// reads back; a cancel of an id it never issued is refused (not applied), so the engine records a refusal and not an unknown outcome.
func TestTheCancelProviderAppliesACancelOfAKnownReservationAndRefusesAnUnknownOne(t *testing.T) {
	server := providerstub.NewServer()
	if err := providerstub.RegisterRestaurant(server, providerstub.RestaurantConfirm); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	reserve, err := New(httpServer.URL, httpServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	cancel, err := NewFor(capabilities.RestaurantCancel, httpServer.URL, httpServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	booked, err := reserve.Invoke(context.Background(), reservationCall())
	if err != nil {
		t.Fatal(err)
	}
	var b struct {
		ReservationID string `json:"reservation_id"`
	}
	if err := json.Unmarshal(booked, &b); err != nil {
		t.Fatal(err)
	}
	call := engine.Call{Capability: capabilities.RestaurantCancel, IdempotencyKey: "conv/c/x/cancel/aaaaaaaaaaaa", Input: json.RawMessage(`{"reservation_id":"` + b.ReservationID + `"}`)}
	outcome, err := cancel.InvokeOutcome(context.Background(), call)
	if err != nil || outcome.Status != engine.OutcomeApplied {
		t.Fatalf("cancel = (%+v, %v), want applied", outcome, err)
	}
	if _, found, err := cancel.Lookup(context.Background(), call); err != nil || !found {
		t.Errorf("the cancel reads back: found=%v err=%v", found, err)
	}
	unknown := engine.Call{Capability: capabilities.RestaurantCancel, IdempotencyKey: "conv/c/x/cancel/bbbbbbbbbbbb", Input: json.RawMessage(`{"reservation_id":"res_never_issued"}`)}
	if outcome, err := cancel.InvokeOutcome(context.Background(), unknown); err != nil || outcome.Status != engine.OutcomeNotApplied {
		t.Errorf("an unknown reservation = (%+v, %v), want not applied", outcome, err)
	}
}

// The source of a booking is where it was made: without the scheme, without a login in the address, and the same for every capability of
// one address.
func TestTheSourceIsTheAddressWithoutItsLogin(t *testing.T) {
	for endpoint, want := range map[string]string{
		"https://Bistro.example/api/":          "bistro.example/api",
		"http://bistro.example/%ff":            "bistro.example/%ff",
		"http://user:secret@bistro.example:81": "bistro.example:81",
	} {
		for _, capability := range []string{capabilities.RestaurantReserve, capabilities.RestaurantCancel} {
			p, err := NewFor(capability, endpoint, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := p.Source(); got != want {
				t.Errorf("%s at %s: %q, want %q", capability, endpoint, got, want)
			}
		}
	}
}
