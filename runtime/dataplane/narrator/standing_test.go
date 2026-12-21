// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"slices"
	"strings"
	"testing"
)

// A schedule that was set up is told: a model may say so with its own assertion, and the fixed words, when no model can, give the end
// and say nothing was done yet.
func TestAStandingScheduleThatWasSetUpIsTold(t *testing.T) {
	f := Fact{ID: "f2", Kind: KindStandingCreated, Data: map[string]any{"task": "Brief me", "at": "07:00", "days": []any{"monday"}, "zone": "Europe/Berlin", "until": "2027-03-31 23:59"}}
	if got := AllowedAsserts([]Fact{f}); !slices.Equal(got, []string{AssertStandingCreated}) {
		t.Errorf("allowed %v, want only %s", got, AssertStandingCreated)
	}
	text, ok := Fallback(f)
	if !ok || !strings.Contains(text, "2027-03-31 23:59") {
		t.Errorf("fallback %q %v, want the end", text, ok)
	}
	if _, ok := Fallback(Fact{Kind: KindStandingCreated}); ok {
		t.Error("a fact without an end has fixed words")
	}
}
