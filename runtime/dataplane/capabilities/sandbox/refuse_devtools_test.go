// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build devtools

package sandbox_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/sandbox"
)

const (
	table      = `{"date":"2026-11-20","party_size":4,"time":"19:00","restaurant_name":"Luigi's"}`
	taxiThere  = `{"date":"2026-11-20","time":"18:30","destination":"Luigi's"}`
	taxiBack   = `{"date":"2026-11-20","time":"22:00","destination":"home"}`
	tableOther = `{"date":"2026-11-21","party_size":2,"time":"20:00"}`
)

// Without a rule the sandbox refuses nothing: the default is the sandbox as it was.
func TestWithoutARuleTheSandboxRefusesNothing(t *testing.T) {
	rules, err := sandbox.ParseRefusals("  ")
	if err != nil || len(rules) != 0 {
		t.Fatalf("an empty setting is no rule: %v %v", rules, err)
	}
	srv := httptest.NewServer(sandbox.NewServerRefusing(rules))
	defer srv.Close()
	for key, b := range map[string]string{"t": table, "a": taxiThere, "b": taxiBack} {
		capability := capabilities.TaxiBook
		if key == "t" {
			capability = capabilities.RestaurantReserve
		}
		if code, body := post(t, srv, capability, key, b); code != http.StatusCreated {
			t.Errorf("%s: %d %s", key, code, body)
		}
	}
	if n := len(effects(t, srv)); n != 3 {
		t.Errorf("%d effects, want 3", n)
	}
}

// A call whose capability and input value match a rule is refused with 422 and leaves no effect; a call that does not match is booked,
// whatever the order of the calls.
func TestAMatchingCallIsRefusedAndOthersAreBooked(t *testing.T) {
	rules, err := sandbox.ParseRefusals("taxi.book:time=18:30; restaurant.reserve:restaurant_name=luigi's")
	if err != nil || len(rules) != 2 {
		t.Fatalf("two rules: %v %v", rules, err)
	}
	srv := httptest.NewServer(sandbox.NewServerRefusing(rules))
	defer srv.Close()
	if code, body := post(t, srv, capabilities.TaxiBook, "back", taxiBack); code != http.StatusCreated {
		t.Fatalf("the taxi back does not match: %d %s", code, body)
	}
	if code, body := post(t, srv, capabilities.TaxiBook, "there", taxiThere); code != http.StatusUnprocessableEntity {
		t.Fatalf("the taxi at 18:30 is refused: %d %s", code, body)
	}
	if code, body := post(t, srv, capabilities.RestaurantReserve, "table", table); code != http.StatusUnprocessableEntity {
		t.Fatalf("the table at Luigi's is refused, the name compared without case: %d %s", code, body)
	}
	if code, body := post(t, srv, capabilities.RestaurantReserve, "other", tableOther); code != http.StatusCreated {
		t.Fatalf("a table without the name does not match: %d %s", code, body)
	}
	got := effects(t, srv)
	if len(got) != 2 {
		t.Fatalf("only the two calls that matched no rule took effect: %v", got)
	}
	for _, e := range got {
		if k := e["idempotency_key"]; k != "back" && k != "other" {
			t.Errorf("a refused call left an effect: %v", e)
		}
	}
}

// A number is matched by its JSON text, and a rule for another capability does not touch a call.
func TestARuleMatchesItsCapabilityAndANumberByItsText(t *testing.T) {
	rules, err := sandbox.ParseRefusals("restaurant.reserve:party_size=4")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(sandbox.NewServerRefusing(rules))
	defer srv.Close()
	if code, _ := post(t, srv, capabilities.RestaurantReserve, "t", table); code != http.StatusUnprocessableEntity {
		t.Errorf("party_size 4 is refused: %d", code)
	}
	if code, _ := post(t, srv, capabilities.RestaurantReserve, "o", tableOther); code != http.StatusCreated {
		t.Errorf("party_size 2 is booked: %d", code)
	}
	if code, body := post(t, srv, capabilities.TaxiBook, "b", taxiBack); code != http.StatusCreated {
		t.Errorf("a rule of the table does not refuse a taxi: %d %s", code, body)
	}
}

// A setting that cannot be read is refused, so that a typo never runs a measurement without its refusal.
func TestAnUnreadableRuleIsRefused(t *testing.T) {
	for _, bad := range []string{"taxi.book", "taxi.book:time", "taxi.book:=18:30", "taxi.book:time=", "reminder.create:at=x", ":time=18:30"} {
		if _, err := sandbox.ParseRefusals(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}
