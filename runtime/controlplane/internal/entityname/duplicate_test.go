// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package entityname

import (
	"slices"
	"strings"
	"testing"
)

func TestDuplicateAddsTheFirstFreeCounter(t *testing.T) {
	for name, c := range map[string]struct {
		original string
		taken    []string
		want     string
	}{
		"first copy":                 {"greeter", []string{"greeter"}, "greeter-2"},
		"second copy":                {"greeter", []string{"greeter", "greeter-2"}, "greeter-3"},
		"a gap is filled first":      {"greeter", []string{"greeter", "greeter-3"}, "greeter-2"},
		"a copy of a copy":           {"greeter-2", []string{"greeter", "greeter-2"}, "greeter-3"},
		"a copy of a copy with gaps": {"greeter-5", []string{"greeter", "greeter-2", "greeter-5"}, "greeter-3"},
		"a name that ends in a word": {"my-prompt", []string{"my-prompt"}, "my-prompt-2"},
		"no names taken":             {"greeter", nil, "greeter-2"},
	} {
		if got := Duplicate(c.original, c.taken, 64); got != c.want {
			t.Errorf("%s: Duplicate(%q) = %q, want %q", name, c.original, got, c.want)
		}
	}
}

func TestDuplicateKeepsTheNameWithinTheLimit(t *testing.T) {
	long := strings.Repeat("a", 64)
	got := Duplicate(long, []string{long}, 64)
	if len(got) > 64 || !strings.HasSuffix(got, "-2") {
		t.Fatalf("Duplicate of a 64 character name = %q (%d characters)", got, len(got))
	}
	// A cut must not leave a hyphen at the end, which a name may not have.
	cut := strings.Repeat("a", 61) + "-bb"
	got = Duplicate(cut, []string{cut}, 64)
	if len(got) > 64 || strings.Contains(got, "--") || strings.HasSuffix(strings.TrimSuffix(got, "-2"), "-") {
		t.Fatalf("Duplicate of %q = %q", cut, got)
	}
	// And the result is free even when the cut collides.
	taken := []string{long, got}
	if again := Duplicate(long, taken, 64); slices.Contains(taken, again) || len(again) > 64 {
		t.Fatalf("Duplicate returned a taken or over long name: %q", again)
	}
}
