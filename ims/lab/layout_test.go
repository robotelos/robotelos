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
	var inCatalog, open, inLayout []string
	for _, c := range list.Cases {
		if c.Profile == "ims-ordinary-calls" {
			inCatalog = append(inCatalog, c.ID)
			if strings.HasPrefix(c.Asserts, "Recorded, not judged yet") {
				open = append(open, c.ID)
			}
		}
	}
	for _, g := range allGroups {
		inLayout = append(inLayout, g.cases...)
	}
	wantSame(t, "cases", inLayout, inCatalog)
	wantSame(t, "open cases", openCases, open)
}

// wantSame compares two lists without regard to their order. A name that occurs twice counts twice.
func wantSame(t *testing.T, what string, found, want []string) {
	t.Helper()
	if found, want = slices.Sorted(slices.Values(found)), slices.Sorted(slices.Values(want)); !slices.Equal(found, want) {
		t.Errorf("%s of the layout = %q\nof the catalog = %q", what, found, want)
	}
}
