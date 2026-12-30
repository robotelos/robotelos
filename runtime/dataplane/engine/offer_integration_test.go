//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func offerCatalog(t *testing.T, ids ...string) taskplanner.Catalog {
	t.Helper()
	var defs []taskplanner.CapabilityDef
	for _, id := range ids {
		defs = append(defs, taskplanner.CapabilityDef{
			ID: id, Version: "1", Description: "Does a thing.", Kind: taskplanner.KindQuery, RetrySafe: true, Outputs: []string{"status"},
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
			Outcome:     &taskplanner.Outcome{Field: "status", Op: "exists"},
		})
	}
	cat, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// The application reads what the engine that started last offers. Before one did it is not known.
func TestTheOfferIsWhatTheEngineThatStartedLastOffers(t *testing.T) {
	r := newManageRig(t)
	if ids, err := Offered(r.ctx, r.app); err != nil || ids != nil {
		t.Fatalf("before an engine started: %v %v, want it unknown", ids, err)
	}
	for _, want := range [][]string{{"a.read", "b.read"}, {"b.read"}} {
		if err := PublishOffer(r.ctx, r.eng, offerCatalog(t, want...)); err != nil {
			t.Fatal(err)
		}
		if ids, err := Offered(r.ctx, r.app); err != nil || ids == nil || !slices.Equal(ids, want) {
			t.Errorf("the offer is %v %v, want %v", ids, err, want)
		}
	}
	if err := PublishOffer(r.ctx, r.app, offerCatalog(t, "c.read")); err == nil {
		t.Error("the application may write the offer")
	}
}
