// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package principalid

import "testing"

const user = "6f1c2a34-9d3e-4b7a-8c55-0123456789ab"

func TestAUserAndTheirPrincipalGiveEachOther(t *testing.T) {
	id := OfSubject(user)
	if id != "par_"+user {
		t.Fatalf("OfSubject(%q) = %q", user, id)
	}
	if got, ok := User(id); !ok || got != user {
		t.Fatalf("User(%q) = %q, %v; want the user", id, got, ok)
	}
	if again := OfSubject(id); again != id {
		t.Fatalf("OfSubject(%q) = %q; want no second prefix", id, again)
	}
}

func TestOnlyAPrincipalOfAUserNamesOne(t *testing.T) {
	for name, id := range map[string]string{
		"no prefix":          user,
		"nothing after it":   "par_",
		"a gateway's user":   "par_xabcdefghijklmnopqrstuvwxyz",
		"a development name": "par_alice",
		"empty":              "",
	} {
		t.Run(name, func(t *testing.T) {
			if got, ok := User(id); ok {
				t.Fatalf("User(%q) = %q; want none", id, got)
			}
		})
	}
}

func TestValidNeedsMoreThanThePrefix(t *testing.T) {
	for id, want := range map[string]bool{"par_alice": true, "par_": false, "": false, "alice": false, "Par_alice": false} {
		if Valid(id) != want {
			t.Errorf("Valid(%q) = %v, want %v", id, !want, want)
		}
	}
}
