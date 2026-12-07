// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import "testing"

func TestThePromotionPathIsAFixedLadderOverTheEnabledEnvironments(t *testing.T) {
	cases := []struct {
		from, to string
		stg      bool
		want     bool
	}{
		{"dev", "stg", true, true},
		{"dev", "stg", false, false},
		{"dev", "prod", false, true},
		{"dev", "prod", true, false},
		{"stg", "prod", true, true},
		{"stg", "prod", false, false},
		{"prod", "dev", false, false},
		{"prod", "stg", true, false},
		{"stg", "dev", true, false},
		{"dev", "dev", true, false},
		{"prod", "prod", false, false},
		{"x", "prod", false, false},
	}
	for _, c := range cases {
		if got := allowedNext(c.from, c.to, c.stg); got != c.want {
			t.Errorf("%s -> %s (stg enabled %v) = %v, want %v", c.from, c.to, c.stg, got, c.want)
		}
	}
}
