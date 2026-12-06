// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage

import "testing"

func catalog(t *testing.T) *Catalog {
	t.Helper()
	c, err := NewCatalog([]Multiplier{
		{"*", "*", 1, 1000},
		{"ollama", "*", 1, 2000},
		{"ollama", "big", 3, 1000},
		{"*", "special", 5, 1000},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAnExactModelBeatsAWildcardAndTheDefaultIsLast(t *testing.T) {
	c := catalog(t)
	for _, tc := range []struct {
		provider, model string
		num, den        int64
	}{
		{"ollama", "big", 3, 1000}, {"ollama", "small", 1, 2000}, {"azure", "special", 5, 1000}, {"azure", "other", 1, 1000},
	} {
		m, ok := c.Resolve(tc.provider, tc.model)
		if !ok || m.Num != tc.num || m.Den != tc.den {
			t.Errorf("%s/%s resolved to %+v, %v; want %d/%d", tc.provider, tc.model, m, ok, tc.num, tc.den)
		}
	}
}

// The rule of U0.7: round half up, once per call, on the whole call and not per token kind. Three worked examples.
func TestCreditsRoundHalfUpOncePerCall(t *testing.T) {
	c, _ := NewCatalog([]Multiplier{{"*", "*", 1, 1000}})
	for _, tc := range []struct {
		in, out int64
		want    int64
	}{
		{499, 0, 0},   // 0.499 -> 0
		{500, 0, 1},   // 0.5 -> 1 (half up)
		{300, 300, 1}, // 0.6 -> 1: rounded on the sum, not 0.3 + 0.3 = 0 + 0
		{1499, 0, 1},  // 1.499 -> 1
		{1500, 0, 2},  // 1.5 -> 2
	} {
		got, err := c.Credits("p", "m", "ok", tc.in, tc.out, 0)
		if err != nil || got != tc.want {
			t.Errorf("%d+%d tokens = %d, %v; want %d", tc.in, tc.out, got, err, tc.want)
		}
	}
}

func TestReasoningTokensCountBesideTheOutput(t *testing.T) {
	c, _ := NewCatalog([]Multiplier{{"*", "*", 1, 1000}})
	if got, _ := c.Credits("p", "m", "ok", 0, 600, 600); got != 1 {
		t.Fatalf("600 output + 600 reasoning = %d credits, want 1 (1.2 rounded)", got)
	}
}

func TestAFailedOrUnmeteredCallCostsNothingAndAnUnknownModelIsAnError(t *testing.T) {
	c := catalog(t)
	for _, status := range []string{"failed", "unmetered"} {
		if got, err := c.Credits("ollama", "big", status, 1000, 1000, 0); err != nil || got != 0 {
			t.Errorf("%s call cost %d, %v", status, got, err)
		}
	}
	empty, _ := NewCatalog(nil)
	if _, err := empty.Credits("x", "y", "ok", 1, 1, 0); err == nil {
		t.Error("a model with no multiplier was priced")
	}
	if _, err := c.Credits("ollama", "big", "ok", -1, 0, 0); err == nil {
		t.Error("a negative count was priced")
	}
}

func TestInvalidMultipliersAreRefused(t *testing.T) {
	for _, m := range []Multiplier{{"p", "m", 1, 0}, {"p", "m", -1, 1}, {"", "m", 1, 1}, {"p", "", 1, 1}} {
		if _, err := NewCatalog([]Multiplier{m}); err == nil {
			t.Errorf("%+v accepted", m)
		}
	}
}

func TestCountsNearTheLimitOfInt64DoNotWrapAroundAndAreAnError(t *testing.T) {
	c, _ := NewCatalog([]Multiplier{{"*", "*", 1, 1}})
	const top = int64(^uint64(0) >> 1)
	if got, err := c.Credits("p", "m", "ok", top, top, top); err == nil {
		t.Fatalf("credits = %d, want an overflow error and not a wrapped figure", got)
	}
	if got, err := c.Credits("p", "m", "ok", top, 0, 0); err != nil || got != top {
		t.Fatalf("credits = %d, %v; the largest single count still rates", got, err)
	}
}
