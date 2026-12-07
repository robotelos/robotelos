//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestPersonaTraitsAndSpeechRoundTripOverTheAPI(t *testing.T) {
	a := newAPI(t)
	base := "/api/v1/accounts/" + a.tn.Account.ID + "/personas"
	owner := a.tn.Owner.UserID
	speech := map[string]any{"style": "hesitant", "fillers": []any{"um"}, "selfCorrections": []any{"no, wait"}, "pauseMs": float64(250), "rate": 0.5}
	spec := map[string]any{"name": "wire caller", "language": "German", "traits": []any{"curt"}, "speech": speech}

	status, created := a.rest(t, "POST", base, owner, map[string]any{"spec": spec})
	if status != http.StatusOK {
		t.Fatalf("create = %d %v", status, created)
	}
	id := created["id"].(string)
	status, got := a.rest(t, "GET", base+"/"+id, owner, nil)
	if status != http.StatusOK || !reflect.DeepEqual(got["traits"], []any{"curt"}) || !reflect.DeepEqual(got["speech"], speech) || got["language"] != "German" || got["tone"] != "" {
		t.Fatalf("get = %d %v", status, got)
	}
	status, got = a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": spec, "expectedVersion": 1})
	if status != http.StatusOK || got["version"] != float64(1) {
		t.Fatalf("unchanged update = %d %v, want version 1", status, got)
	}
	status, got = a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": map[string]any{"name": "wire caller"}, "expectedVersion": 1})
	if status != http.StatusOK || got["version"] != float64(2) || got["speech"] != nil || !reflect.DeepEqual(got["traits"], []any{}) || got["language"] != "German" {
		t.Fatalf("clearing update = %d %v", status, got)
	}

	many := make([]any, 65)
	for i := range many {
		many[i] = "x"
	}
	long := strings.Repeat("x", 201)
	for name, change := range map[string]map[string]any{
		"too many traits":       {"traits": many},
		"a trait too long":      {"traits": []any{long}},
		"a style too long":      {"speech": map[string]any{"style": strings.Repeat("x", 65)}},
		"too many fillers":      {"speech": map[string]any{"fillers": many}},
		"a filler too long":     {"speech": map[string]any{"fillers": []any{long}}},
		"too many corrections":  {"speech": map[string]any{"selfCorrections": many}},
		"a correction too long": {"speech": map[string]any{"selfCorrections": []any{long}}},
		"a negative pause":      {"speech": map[string]any{"pauseMs": -1}},
		"a pause too long":      {"speech": map[string]any{"pauseMs": 10001}},
		"a negative rate":       {"speech": map[string]any{"rate": -0.1}},
		"a rate above one":      {"speech": map[string]any{"rate": 1.1}},
		"an unknown language":   {"language": "French"},
		"an unknown tone":       {"tone": "Sarcastic"},
	} {
		bad := map[string]any{"name": "refused caller"}
		for k, v := range change {
			bad[k] = v
		}
		if status, out := a.rest(t, "POST", base, owner, map[string]any{"spec": bad}); status != http.StatusBadRequest {
			t.Errorf("%s = %d %v, want 400", name, status, out)
		}
	}
}
