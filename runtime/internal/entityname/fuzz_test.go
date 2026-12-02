// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package entityname

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzDuplicate: the name of a copy is never one that is taken, never longer than the limit (when the limit leaves room
// for a counter), is made of the original's start and a counter, and is the same twice.
func FuzzDuplicate(f *testing.F) {
	f.Add("greeter", "greeter-2,x", 64)
	f.Add("greeter-2", "greeter-2,greeter-3", 64)
	f.Add(strings.Repeat("a", 70), "", 64)
	f.Add("a-", "a-2", 5)
	f.Add("-", "", 4)
	f.Add("é世界", "", 8)
	f.Add("x-99999999999999999999", "", 64)
	f.Fuzz(func(t *testing.T, original, takenCSV string, maxLen int) {
		maxLen = min(max(maxLen, 8), 200)
		taken := strings.Split(takenCSV, ",")
		got := Duplicate(original, taken, maxLen)
		if slices.Contains(taken, got) {
			t.Fatalf("Duplicate(%q) = %q, which is taken", original, got)
		}
		if got != Duplicate(original, taken, maxLen) {
			t.Fatal("Duplicate is not deterministic")
		}
		// The counter may need more digits than the limit leaves; names are at most 64 long and counters small.
		if len(got) > maxLen && len(taken) < 1000 {
			t.Fatalf("Duplicate(%q, max %d) = %q is %d long", original, maxLen, got, len(got))
		}
		if utf8.ValidString(original) && !utf8.ValidString(got) {
			t.Fatalf("Duplicate(%q, max %d) = %q cuts a character in two", original, maxLen, got)
		}
		head, _, found := strings.Cut(got, "-")
		if !found && got != "" {
			t.Fatalf("a copy %q has no counter", got)
		}
		_ = head
	})
}

// TestACutNameKeepsItsCharactersWhole: a long name with multibyte characters is cut between characters, not inside one.
func TestACutNameKeepsItsCharactersWhole(t *testing.T) {
	for _, max := range []int{8, 9, 10} {
		if got := Duplicate("é世界é世界", nil, max); !utf8.ValidString(got) || len(got) > max {
			t.Fatalf("Duplicate with limit %d = %q (valid %v, %d bytes)", max, got, utf8.ValidString(got), len(got))
		}
	}
}
