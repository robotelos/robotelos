// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import "testing"

func TestVersionArgAcceptsAPositiveNumberThatFitsAnInt32(t *testing.T) {
	for in, want := range map[string]int32{"1": 1, "42": 42, "2147483647": 2147483647} {
		got, err := versionArg(in)
		if err != nil || got != want {
			t.Errorf("versionArg(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

func TestVersionArgRefusesWhatIsNotAPositiveInt32(t *testing.T) {
	// 4294967297 is 2^32 + 1: converted to int32 without a check it would be version 1.
	for _, in := range []string{"", "0", "-1", "x", "1.5", "2147483648", "4294967297", "99999999999999999999"} {
		if got, err := versionArg(in); err == nil {
			t.Errorf("versionArg(%q) = %d, want an error", in, got)
		}
	}
}
