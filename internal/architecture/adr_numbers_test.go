// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

var adrFile = regexp.MustCompile(`^(\d{4})-[a-z0-9-]+\.md$`)

// adrNumbersUsedTwice lists the ADR numbers that were given to two decisions
// before this check existed. Renumbering them would break every link to them,
// so they stay; no number may join this list.
var adrNumbersUsedTwice = map[string]bool{"0019": true, "0020": true, "0033": true, "0034": true}

// TestEveryADRNumberIsUsedOnce keeps the ADR numbers in docs/adr unique, so that
// "ADR 0041" names one decision. A new ADR takes the next free number.
func TestEveryADRNumberIsUsedOnce(t *testing.T) {
	dir := repo.Path(t, "docs", "adr")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	files := map[string][]string{}
	for _, e := range entries {
		if m := adrFile.FindStringSubmatch(e.Name()); m != nil {
			files[m[1]] = append(files[m[1]], e.Name())
		}
	}
	if len(files) == 0 {
		t.Fatalf("no ADR files found in %s", dir)
	}
	var numbers []string
	for n := range files {
		numbers = append(numbers, n)
	}
	sort.Strings(numbers)
	for _, n := range numbers {
		switch {
		case len(files[n]) > 2 || (len(files[n]) == 2 && !adrNumbersUsedTwice[n]):
			t.Errorf("ADR number %s is used by %s; give the newer ADR the next free number", n, strings.Join(files[n], ", "))
		case len(files[n]) == 1 && adrNumbersUsedTwice[n]:
			t.Errorf("ADR number %s is now used once; remove it from adrNumbersUsedTwice", n)
		}
	}
}
