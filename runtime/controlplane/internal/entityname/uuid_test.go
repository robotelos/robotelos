// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package entityname

import (
	"fmt"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// A duplicated name never looks like an id (issue #230): the last group of a copy's name is the decimal counter from 2
// up, and an id's last group has 12 hex digits, which a counter reaches only after 10^11 copies of one name. The
// originals below are the closest a valid name gets: four groups of an id with the fifth left for the counter.
func TestADuplicatedNameNeverLooksLikeAnId(t *testing.T) {
	for _, original := range []string{
		"3f2a9c1e-7b4d-4e8a-9f10", "3f2a9c1e-7b4d-4e8a-9f10-2", "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9",
		"3f2a9c1e-7b4d-4e8a-9f10-12345678901", "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	} {
		var taken []string
		for range 1000 {
			copyName := Duplicate(original, taken, 64)
			if core.IsUUID(copyName) {
				t.Fatalf("a copy of %q is named %q, which looks like an id", original, copyName)
			}
			taken = append(taken, copyName)
		}
	}
	// Even a counter of eleven digits, the largest one below the twelve of an id, keeps the name clear of the shape.
	if name := fmt.Sprintf("3f2a9c1e-7b4d-4e8a-9f10-%d", 99999999999); core.IsUUID(name) {
		t.Fatalf("%q looks like an id", name)
	}
}
