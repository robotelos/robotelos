//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/providerstub"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/reservation"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

func TestReservationProviderEffectSurvivesEngineRestartAndReconcilesByStableKey(t *testing.T) {
	providerStore := providerstub.NewServer()
	if err := providerstub.RegisterRestaurant(providerStore, providerstub.RestaurantConfirm); err != nil {
		t.Fatal(err)
	}
	var posts, lookups atomic.Int32
	var postKeysMu sync.Mutex
	var postKeys []string
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/operations/restaurant.reserve":
			posts.Add(1)
			postKeysMu.Lock()
			postKeys = append(postKeys, r.Header.Get("Idempotency-Key"))
			postKeysMu.Unlock()
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/operations/restaurant.reserve/"):
			lookups.Add(1)
		}
		providerStore.ServeHTTP(w, r)
	}))
	defer remote.Close()
	provider, err := reservation.New(remote.URL, remote.Client())
	if err != nil {
		t.Fatal(err)
	}

	w := newWorld(t, ReserveProposal)
	w.providers = map[string]engine.Provider{"restaurant.reserve": provider, "taxi.book": w.taxi}
	var crashed sync.Once
	first := w.start(w.engine("engine-reservation-a", engine.Hooks{AfterDispatch: func(key string) error {
		if strings.HasPrefix(key, "c/") {
			var crash error
			crashed.Do(func() { crash = engine.ErrCrash })
			return crash
		}
		return nil
	}}))

	conversation, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := conversation.Send(w.ctx, "Book a table for two at 19:00"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-first:
		if err != engine.ErrCrash {
			t.Fatalf("first engine stopped with %v, want simulated crash", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("first engine did not stop after the provider committed")
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); got != "DISPATCHING" {
		t.Fatalf("operation state after crash = %s, want DISPATCHING", got)
	}
	w.start(w.engine("engine-reservation-b", engine.Hooks{}))
	w.eventually("the reconciled run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); got != "SUCCEEDED" {
		t.Errorf("operation state = %s, want SUCCEEDED from lookup proof", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("goal state = %s, want ACHIEVED", got)
	}
	if got := w.str(`SELECT value::text FROM robotelos_facts WHERE key = 'reservation.status'`); got != `"confirmed"` {
		t.Errorf("reservation fact = %s, want confirmed", got)
	}

	var effects []providerstub.Effect
	response, err := remote.Client().Get(remote.URL + "/v1/effects")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if err := json.NewDecoder(response.Body).Decode(&effects); err != nil {
		t.Fatal(err)
	}
	if len(effects) != 1 {
		t.Fatalf("provider read-back contains %d effects, want one: %+v", len(effects), effects)
	}
	key := w.str(`SELECT idempotency_key FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`)
	if effects[0].IdempotencyKey != key {
		t.Errorf("provider effect key %q does not match operation key %q", effects[0].IdempotencyKey, key)
	}
	var providerResult, operationResult struct {
		ReservationID string `json:"reservation_id"`
	}
	if err := json.Unmarshal(effects[0].Result, &providerResult); err != nil {
		t.Fatalf("decode provider result %s: %v", effects[0].Result, err)
	}
	if err := json.Unmarshal([]byte(w.str(`SELECT result::text FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`)), &operationResult); err != nil {
		t.Fatalf("decode operation receipt: %v", err)
	}
	if operationResult.ReservationID == "" || operationResult.ReservationID != providerResult.ReservationID {
		t.Errorf("operation reservation ID %q does not match provider effect ID %q", operationResult.ReservationID, providerResult.ReservationID)
	}
	if posts.Load() != 1 || lookups.Load() != 1 {
		postKeysMu.Lock()
		t.Errorf("provider calls: POST=%d lookup=%d keys=%v attempt=%s, want one dispatch and one reconciliation", posts.Load(), lookups.Load(), postKeys, w.str(`SELECT attempt::text FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`))
		postKeysMu.Unlock()
	}
}
