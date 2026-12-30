// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package sandbox_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/sandbox"
)

func post(t *testing.T, srv *httptest.Server, capability, key, body string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/v1/operations/"+capability, bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func effects(t *testing.T, srv *httptest.Server) []map[string]any {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/v1/effects", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The sandbox is the world a local stack books into: a table and a taxi, each recorded as an effect that can be read back, independently of
// the system that asked for it. What it accepts is what the catalog says it takes; anything else is refused and leaves no effect.
func TestTheSandboxBooksATableAndATaxiAndRecordsEachEffect(t *testing.T) {
	srv := httptest.NewServer(sandbox.NewServer())
	defer srv.Close()

	if code, body := post(t, srv, capabilities.RestaurantReserve, "k1", `{"date":"2030-06-15","party_size":4,"time":"19:00"}`); code != http.StatusCreated {
		t.Fatalf("a table: %d %s", code, body)
	}
	if code, body := post(t, srv, capabilities.TaxiBook, "k2", `{"date":"2030-06-15","time":"18:15","destination":"the station"}`); code != http.StatusCreated {
		t.Fatalf("a taxi: %d %s", code, body)
	}
	got := effects(t, srv)
	if len(got) != 2 {
		t.Fatalf("%d effects, want 2: %v", len(got), got)
	}
	byCap := map[string]map[string]any{}
	for _, e := range got {
		byCap[e["capability"].(string)] = e
	}
	in, _ := json.Marshal(byCap[capabilities.TaxiBook]["input"])
	if string(in) != `{"date":"2030-06-15","destination":"the station","time":"18:15"}` && string(in) != `{"date":"2030-06-15","time":"18:15","destination":"the station"}` {
		t.Errorf("the taxi effect keeps its input: %s", in)
	}
}

// The same key is the same booking: asked again it is the effect that exists, not a second one.
func TestAskingAgainWithTheSameKeyBooksNothingMore(t *testing.T) {
	srv := httptest.NewServer(sandbox.NewServer())
	defer srv.Close()
	for range 3 {
		if code, body := post(t, srv, capabilities.RestaurantReserve, "same", `{"date":"2030-06-15","party_size":2,"time":"20:00"}`); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
	}
	if n := len(effects(t, srv)); n != 1 {
		t.Errorf("%d effects, want 1", n)
	}
}

// What the catalog does not allow is refused (422, the provider's way to say no before creating anything) and leaves nothing behind.
func TestTheSandboxRefusesWhatTheCatalogDoesNotAllowAndKeepsNothing(t *testing.T) {
	srv := httptest.NewServer(sandbox.NewServer())
	defer srv.Close()
	n := 0
	for name, tc := range map[string]struct{ capability, body string }{
		"too many people":    {capabilities.RestaurantReserve, `{"date":"2030-06-15","party_size":13,"time":"19:00"}`},
		"no day":             {capabilities.RestaurantReserve, `{"party_size":2,"time":"19:00"}`},
		"no time":            {capabilities.RestaurantReserve, `{"date":"2030-06-15","party_size":2}`},
		"a time that isn't":  {capabilities.RestaurantReserve, `{"date":"2030-06-15","party_size":2,"time":"soon!"}`},
		"a field of its own": {capabilities.TaxiBook, `{"date":"2030-06-15","time":"18:15","colour":"red"}`},
		"no time for a taxi": {capabilities.TaxiBook, `{}`},
	} {
		n++
		if code, _ := post(t, srv, tc.capability, fmt.Sprintf("refused-%d", n), tc.body); code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d, want 422", name, code)
		}
	}
	if got := len(effects(t, srv)); got != 0 {
		t.Errorf("%d effects after refusals, want none", got)
	}
	// A capability the sandbox does not serve is not found.
	if code, _ := post(t, srv, "reminder.create", "k", `{}`); code == http.StatusCreated || code == http.StatusOK {
		t.Errorf("a capability that is not served was accepted: %d", code)
	}
}

// The sandbox also cancels a table it booked, by the reservation id it returned, and refuses an id it never issued.
func TestTheSandboxCancelsATableItBookedAndRefusesAnUnknownOne(t *testing.T) {
	srv := httptest.NewServer(sandbox.NewServer())
	defer srv.Close()
	code, body := post(t, srv, capabilities.RestaurantReserve, "k1", `{"date":"2030-06-15","party_size":4,"time":"19:00"}`)
	if code != http.StatusCreated {
		t.Fatalf("a table: %d %s", code, body)
	}
	var effect struct {
		Result struct {
			ReservationID string `json:"reservation_id"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &effect); err != nil || effect.Result.ReservationID == "" {
		t.Fatalf("no reservation id in %s: %v", body, err)
	}
	if code, body := post(t, srv, capabilities.RestaurantCancel, "c1", `{"reservation_id":"`+effect.Result.ReservationID+`"}`); code != http.StatusCreated {
		t.Errorf("the cancel: %d %s", code, body)
	}
	before := len(effects(t, srv))
	if code, _ := post(t, srv, capabilities.RestaurantCancel, "c2", `{"reservation_id":"res_never_issued"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("an unknown reservation = %d, want 422", code)
	}
	if got := len(effects(t, srv)); got != before {
		t.Errorf("a refused cancel left an effect: %d, want %d", got, before)
	}
}

// A taxi can be cancelled by its id, and only by the service that booked it.
func TestTheSandboxCancelsATaxiItBooked(t *testing.T) {
	srv := httptest.NewServer(sandbox.NewServer())
	defer srv.Close()
	booked := func(capability, key, input string) string {
		code, body := post(t, srv, capability, key, input)
		var effect struct {
			Result struct {
				ReservationID string `json:"reservation_id"`
			} `json:"result"`
		}
		if err := json.Unmarshal(body, &effect); code != http.StatusCreated || err != nil || effect.Result.ReservationID == "" {
			t.Fatalf("%s: %d %s (%v)", capability, code, body, err)
		}
		return effect.Result.ReservationID
	}
	taxi := booked(capabilities.TaxiBook, "t1", `{"date":"2030-06-15","time":"18:15"}`)
	table := booked(capabilities.RestaurantReserve, "r1", `{"date":"2030-06-15","time":"19:00","party_size":2}`)
	if code, body := post(t, srv, capabilities.TaxiCancel, "c1", `{"reservation_id":"`+table+`"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("a table cancelled as a taxi: %d %s, want 422", code, body)
	}
	if code, body := post(t, srv, capabilities.TaxiCancel, "c2", `{"reservation_id":"`+taxi+`"}`); code != http.StatusCreated {
		t.Errorf("the cancel: %d %s", code, body)
	}
}
