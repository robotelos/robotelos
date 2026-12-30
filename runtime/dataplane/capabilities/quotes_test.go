// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func quoteCall(input string) engine.Call {
	return engine.Call{Capability: capabilities.QuotesRecord, Input: json.RawMessage(input), IdempotencyKey: "run_1/answer", AccountID: "acct_1", Principal: "p_1"}
}

// A quote keeps what the person said a service answered, in the person's zone, and a repeat of the call or the lookup after a crash gives the
// same result (ADR 0057 decision 6).
func TestAQuoteKeepsWhatThePersonBroughtBack(t *testing.T) {
	q, err := capabilities.NewQuotes("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := q.Invoke(context.Background(), quoteCall(`{"provider":" Kaltwasser Service ","offered_at":"2027-01-12T10:00:00","price":89.5,"currency":"eur"}`))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	id, _ := got["quote_id"].(string)
	delete(got, "quote_id")
	if want := map[string]any{
		"status": "recorded", "provider": "Kaltwasser Service", "offered_at": "2027-01-12T10:00:00+01:00", "price": 89.5, "currency": "EUR",
		"offered_local": "2027-01-12T10:00:00", "slot": map[string]any{"start": "2027-01-12T10:00:00+01:00", "label": "Kaltwasser Service"},
	}; !reflect.DeepEqual(got, want) || len(id) != 20 {
		t.Errorf("quote %v (id %q)", got, id)
	}
	again, found, err := q.Lookup(context.Background(), quoteCall(`{"provider":" Kaltwasser Service ","offered_at":"2027-01-12T10:00:00","price":89.5,"currency":"eur"}`))
	if err != nil || !found || string(again) != string(raw) {
		t.Errorf("lookup %s, %v, %v", again, found, err)
	}
	// A time without seconds is a time, in summer time when it falls there.
	raw, err = q.Invoke(context.Background(), quoteCall(`{"provider":"Spuelfix","offered_at":"2027-07-01T08:30","price":0,"currency":"CHF"}`))
	if err != nil || string(raw) == "" {
		t.Fatalf("in July: %s, %v", raw, err)
	}
	got = nil
	if err := json.Unmarshal(raw, &got); err != nil || got["offered_at"] != "2027-07-01T08:30:00+02:00" || got["price"] != 0.0 || got["currency"] != "CHF" {
		t.Errorf("in July: %s", raw)
	}
	for name, input := range map[string]string{
		"no provider":           `{"provider":"  ","offered_at":"2027-01-12T10:00:00","price":40,"currency":"EUR"}`,
		"no time":               `{"provider":"Spuelfix","offered_at":"Tuesday","price":40,"currency":"EUR"}`,
		"no price":              `{"provider":"Spuelfix","offered_at":"2027-01-12T10:00:00"}`,
		"a price, no currency":  `{"provider":"Spuelfix","offered_at":"2027-01-12T10:00:00","price":40}`,
		"a currency, no price":  `{"provider":"Spuelfix","offered_at":"2027-01-12T10:00:00","currency":"EUR"}`,
		"a currency of letters": `{"provider":"Spuelfix","offered_at":"2027-01-12T10:00:00","price":40,"currency":"Euro"}`,
		"not an object":         `[]`,
		"a currency sign":       `{"provider":"Spuelfix","offered_at":"2027-01-12T10:00:00","price":40,"currency":"€"}`,
	} {
		if _, err := q.Invoke(context.Background(), quoteCall(input)); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
		// A refused input was never recorded: the lookup finds nothing and does not fail, so the step runs and fails on the refusal.
		if out, found, err := q.Lookup(context.Background(), quoteCall(input)); out != nil || found || err != nil {
			t.Errorf("%s: lookup = %s, %v, %v", name, out, found, err)
		}
	}
	// Two quotes alike, kept by two calls, are two quotes.
	first, _ := q.Invoke(context.Background(), quoteCall(`{"provider":"Spuelfix","offered_at":"2027-01-12T10:00:00","price":40,"currency":"EUR"}`))
	second := quoteCall(`{"provider":"Spuelfix","offered_at":"2027-01-12T10:00:00","price":40,"currency":"EUR"}`)
	second.IdempotencyKey = "run_2/answer"
	again, _ = q.Invoke(context.Background(), second)
	if string(first) == string(again) {
		t.Errorf("two calls kept one quote: %s", again)
	}
	other := quoteCall(`{"provider":"Spuelfix","offered_at":"2027-01-12T10:00:00"}`)
	other.Capability = capabilities.ReminderCreate
	if _, err := q.Invoke(context.Background(), other); !errors.Is(err, engine.ErrRefused) {
		t.Errorf("another capability: %v", err)
	}
	if _, err := capabilities.NewQuotes("Mars/Olympus"); err == nil {
		t.Error("an unknown zone")
	}
}

// Only the person's words fill a quote: every input is what the person comes back with, and they are reminded within the time they have.
func TestAQuoteIsAHandoff(t *testing.T) {
	def, ok := capabilities.Registry().Lookup(capabilities.QuotesRecord)
	if !ok || def.Handoff == nil || def.Handoff.WithinSeconds <= 0 || def.Handoff.MaxReminders < 1 || def.Kind != taskplanner.KindAction || !def.RetrySafe {
		t.Fatalf("quotes.record = %+v", def)
	}
	if def.Makes == nil || def.Makes.Type != capabilities.ThingQuote {
		t.Errorf("a quote is a thing: %+v", def.Makes)
	}
}
