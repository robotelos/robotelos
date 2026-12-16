// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"encoding/json"
	"testing"
)

// When one effect has no applied_at, or one the report cannot read, the list claims no order: it keeps the provider's order and that
// effect carries no time.
func TestEffectsWithoutAppliedAtAreNotPutInAnOrder(t *testing.T) {
	owned := []providerEffect{
		{Capability: "restaurant.reserve", Input: json.RawMessage(`{}`), AppliedAt: json.RawMessage(`"2026-12-14T10:00:03Z"`)},
		{Capability: "taxi.book", Input: json.RawMessage(`{}`)},
		{Capability: "taxi.book", Input: json.RawMessage(`{}`), AppliedAt: json.RawMessage(`"2026-12-14T10:00:01Z"`)},
	}
	got := reportedEffects(owned)
	if len(got) != 3 || got[0].Capability != "restaurant.reserve" || got[1].AppliedAt != "" || got[2].AppliedAt != "2026-12-14T10:00:01Z" {
		t.Fatalf("with an absent applied_at the provider order stays: %+v", got)
	}
	owned[1].AppliedAt = json.RawMessage(`"not a time"`)
	got = reportedEffects(owned)
	if got[0].Capability != "restaurant.reserve" || got[1].AppliedAt != "" {
		t.Fatalf("an unreadable applied_at counts as absent: %+v", got)
	}
	if reportedEffects(nil) != nil {
		t.Errorf("no owned effect lists none")
	}
}

// An applied_at the report cannot read does not make the provider's read-back fail: the list is report-only.
func TestAnUnreadableAppliedAtDoesNotFailTheReadBack(t *testing.T) {
	var effects []providerEffect
	if err := json.Unmarshal([]byte(`[{"capability":"x","idempotency_key":"k","input":{},"applied_at":12}]`), &effects); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := reportedEffects(effects); len(got) != 1 || got[0].AppliedAt != "" {
		t.Fatalf("%+v", got)
	}
}
