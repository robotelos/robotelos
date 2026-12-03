// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol_test

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

func TestValidRunID(t *testing.T) {
	cases := []struct {
		name string
		id   string
		want bool
	}{
		{"one char", "a", true},
		{"max length", strings.Repeat("a", 128), true},
		{"one over max", strings.Repeat("a", 129), false},
		{"empty", "", false},
		{"all allowed classes", "20260101T000000Z-abc1234-fanout_x.y-0f", true},
		{"space", "a b", false},
		{"comma", "a,b", false},
		{"semicolon", "a;b", false},
		{"equals", "a=b", false},
		{"percent", "a%20b", false},
		{"slash", "a/b", false},
		{"quote", `a"b`, false},
		{"newline", "a\nb", false},
		{"nul", "a\x00b", false},
		{"non ascii letter", "café", false},
		{"unicode digit", "٣", false},
		{"trailing newline", "abc\n", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := protocol.ValidRunID(c.id); got != c.want {
				t.Fatalf("ValidRunID(%q) = %v, want %v", c.id, got, c.want)
			}
		})
	}
}

func TestRunIDLimits(t *testing.T) {
	if protocol.RunIDBaggageKey != "robotelos.load.run.id" {
		t.Fatalf("key = %q", protocol.RunIDBaggageKey)
	}
	if protocol.MaxRunIDLen != 128 || protocol.MaxBaggageBytes != 1024 {
		t.Fatalf("limits = %d, %d", protocol.MaxRunIDLen, protocol.MaxBaggageBytes)
	}
}
