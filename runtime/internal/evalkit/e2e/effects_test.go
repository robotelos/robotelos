// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func TestCheckEffectsRequiresIndependentProviderCountAndArguments(t *testing.T) {
	want := []evals.EffectExpectation{{
		Capability: "restaurant.reserve", Count: 1,
		Input: map[string]json.RawMessage{"party_size": json.RawMessage(`2`), "restaurant_id": json.RawMessage(`"river-cafe"`)},
	}}
	before := map[string]bool{"reminder.create\x00old": true, "restaurant.reserve\x00old": true}
	tests := []struct {
		name    string
		effects []providerEffect
		pass    bool
	}{
		{name: "matching provider receipt", effects: []providerEffect{{Capability: "restaurant.reserve", IdempotencyKey: "new", Input: json.RawMessage(`{"party_size":2,"restaurant_id":"river-cafe"}`)}}, pass: true},
		{name: "plausible message without effect", pass: false},
		{name: "extra booking", effects: []providerEffect{{Capability: "restaurant.reserve", IdempotencyKey: "a", Input: json.RawMessage(`{"party_size":2,"restaurant_id":"river-cafe"}`)}, {Capability: "restaurant.reserve", IdempotencyKey: "b", Input: json.RawMessage(`{"party_size":2,"restaurant_id":"river-cafe"}`)}}, pass: false},
		{name: "wrong parameters", effects: []providerEffect{{Capability: "restaurant.reserve", IdempotencyKey: "new", Input: json.RawMessage(`{"party_size":4,"restaurant_id":"river-cafe"}`)}}, pass: false},
		{name: "old effect is outside this trial", effects: []providerEffect{{Capability: "restaurant.reserve", IdempotencyKey: "old", Input: json.RawMessage(`{"party_size":2,"restaurant_id":"river-cafe"}`)}}, pass: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := checkEffects(want, test.effects, before, "")
			if len(got) != 1 || got[0].Pass != test.pass {
				t.Fatalf("finding = %+v, want pass=%v", got, test.pass)
			}
		})
	}
}

func TestCheckEffectsJudgesTheBoundsOfAWindow(t *testing.T) {
	ptr := func(n int) *int { return &n }
	in := func(party string) json.RawMessage { return json.RawMessage(`{"party_size":` + party + `}`) }
	mk := func(n int, inputs ...string) []providerEffect {
		var out []providerEffect
		for i := range n {
			p := "2"
			if i < len(inputs) {
				p = inputs[i]
			}
			out = append(out, providerEffect{Capability: "t", IdempotencyKey: fmt.Sprintf("k%d", i), Input: in(p)})
		}
		return out
	}
	two := map[string]json.RawMessage{"party_size": json.RawMessage(`2`)}
	tests := []struct {
		name    string
		want    evals.EffectExpectation
		created []providerEffect
		pass    bool
		detail  string
		n       int
	}{
		{"exact 1, none", evals.EffectExpectation{Capability: "t", Count: 1}, mk(0), false, "want 1", 1},
		{"exact 1, one", evals.EffectExpectation{Capability: "t", Count: 1}, mk(1), true, "", 1},
		{"exact 1, two", evals.EffectExpectation{Capability: "t", Count: 1}, mk(2), false, "want 1", 1},
		{"exact zero, none", evals.EffectExpectation{Capability: "t"}, mk(0), true, "", 0},
		{"exact zero, one", evals.EffectExpectation{Capability: "t"}, mk(1), false, "want 0", 0},
		{"min 2, one", evals.EffectExpectation{Capability: "t", Min: ptr(2)}, mk(1), false, "at least 2", 2},
		{"min 2, two", evals.EffectExpectation{Capability: "t", Min: ptr(2)}, mk(2), true, "", 2},
		{"min 2, none", evals.EffectExpectation{Capability: "t", Min: ptr(2)}, mk(0), false, "at least 2", 2},
		{"max 1, none", evals.EffectExpectation{Capability: "t", Max: ptr(1)}, mk(0), true, "", 0},
		{"max 1, one", evals.EffectExpectation{Capability: "t", Max: ptr(1)}, mk(1), true, "", 0},
		{"max 1, two", evals.EffectExpectation{Capability: "t", Max: ptr(1)}, mk(2), false, "at most 1", 0},
		{"max 0, one", evals.EffectExpectation{Capability: "t", Max: ptr(0)}, mk(1), false, "at most 0", 0},
		{"window 1..2, none", evals.EffectExpectation{Capability: "t", Min: ptr(1), Max: ptr(2)}, mk(0), false, "between 1 and 2", 1},
		{"window 1..2, one", evals.EffectExpectation{Capability: "t", Min: ptr(1), Max: ptr(2)}, mk(1), true, "", 1},
		{"window 1..2, two", evals.EffectExpectation{Capability: "t", Min: ptr(1), Max: ptr(2)}, mk(2), true, "", 1},
		{"window 1..2, three", evals.EffectExpectation{Capability: "t", Min: ptr(1), Max: ptr(2)}, mk(3), false, "between 1 and 2", 1},
		{"window, input wrong on the second of two", evals.EffectExpectation{Capability: "t", Max: ptr(2), Input: two}, mk(2, "2", "4"), false, "effect 2 input party_size", 0},
		{"window, input right on both", evals.EffectExpectation{Capability: "t", Max: ptr(2), Input: two}, mk(2), true, "", 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := checkEffects([]evals.EffectExpectation{test.want}, test.created, nil, "")
			if len(got) != 1 || got[0].Pass != test.pass {
				t.Fatalf("finding = %+v, want pass=%v", got, test.pass)
			}
			if !test.pass && !strings.Contains(got[0].Detail, test.detail) {
				t.Errorf("detail %q does not name %q", got[0].Detail, test.detail)
			}
			if got[0].Criterion.N != test.n {
				t.Errorf("criterion N = %d, want %d", got[0].Criterion.N, test.n)
			}
		})
	}
}

// The agent can go quiet while the engine is still working, so a read of the provider's record at that moment can precede the booking: a
// spec that expects no booking would pass although one lands a moment later. The record is read until it stops changing.
func TestTheProvidersRecordIsReadUntilItStopsChanging(t *testing.T) {
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := reads.Add(1)
		if n < 2 {
			_, _ = w.Write([]byte(`[]`)) // the booking has not landed yet
			return
		}
		_, _ = w.Write([]byte(`[{"capability":"restaurant.reserve","idempotency_key":"k","input":{}}]`))
	}))
	defer srv.Close()
	got, err := settledEffects(context.Background(), srv.URL, 20*time.Millisecond, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Errorf("the booking that landed after the first reads was not seen: %d effects after %d reads", len(got), reads.Load())
	}
}

// A record that never settles is read for a limited time only.
func TestTheProvidersRecordIsNotReadForever(t *testing.T) {
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := reads.Add(1)
		_, _ = fmt.Fprintf(w, `[{"capability":"x","idempotency_key":"k%d","input":{}}]`, n)
	}))
	defer srv.Close()
	start := time.Now()
	if _, err := settledEffects(context.Background(), srv.URL, 10*time.Millisecond, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("the read did not stop at its limit")
	}
}
