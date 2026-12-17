// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/ims/compat/catalog"
)

func TestEveryCaseIsInTheCatalogAndOnceInTheLayout(t *testing.T) {
	list, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	if list.Version != catalogVersion {
		t.Errorf("the catalog has the version %d, the result file says %d", list.Version, catalogVersion)
	}
	judged := make(map[string]bool)
	for _, c := range list.Cases {
		judged[c.ID] = c.Profile == "ims-ordinary-calls" && !strings.HasPrefix(c.Asserts, "Recorded, not judged yet")
	}
	seen := make(map[string]bool)
	for _, id := range slices.Concat(busyCalls.cases, ringingCalls.cases) {
		if !judged[id] || seen[id] {
			t.Errorf("%s is not a case that the lab judges, or it is twice in the layout", id)
		}
		seen[id] = true
	}
	if len(seen) == 0 {
		t.Error("the layout has no case")
	}
}
