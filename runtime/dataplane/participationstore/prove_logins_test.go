// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// RequiredSchemaVersion must be the newest migration of the participation tables, or the process would start on a schema that lacks
// something that the package uses.
func TestRequiredSchemaVersionIsTheNewestParticipationMigration(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "db", "migrations", "*participation*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("the migrations of the participation: %v, %v", files, err)
	}
	re := regexp.MustCompile(`^(\d{14})_`)
	var versions []string
	for _, f := range files {
		m := re.FindStringSubmatch(filepath.Base(f))
		if m == nil {
			t.Fatalf("%s has no version in its name", f)
		}
		versions = append(versions, m[1])
	}
	sort.Strings(versions)
	if got := versions[len(versions)-1]; got != RequiredSchemaVersion {
		t.Fatalf("RequiredSchemaVersion is %s but the newest participation migration is %s: update it", RequiredSchemaVersion, got)
	}
}

// Each rule of the catalog has a refusal of its own, and the first rule that is broken is the one named.
func TestEachRuleOfTheCatalogHasItsOwnRefusal(t *testing.T) {
	ok := facts{works: true, bound: true, alone: true, versions: true}
	for _, c := range []struct {
		name string
		f    facts
		want string
	}{
		{"all rules kept", ok, ""},
		{"a read copy", facts{recovery: true, works: true, bound: true, alone: true}, "read copy"},
		{"no role", facts{bound: true, alone: true}, "its own role"},
		{"superuser or bypass", facts{works: true, alone: true}, "superuser"},
		{"another role", facts{works: true, bound: true}, "member of a role other"},
		{"owner", facts{works: true, bound: true, alone: true, owns: true}, "owns the participation tables"},
		{"read copy before all", facts{recovery: true, owns: true}, "read copy"},
	} {
		if got := c.f.refusal(); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: refusal %q, want one with %q", c.name, got, c.want)
		}
	}
}

// Without a store or a finder nothing is asked.
func TestProveLoginsNeedsAStoreAndAFinder(t *testing.T) {
	if err := ProveLogins(context.Background(), nil, &Finder{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("no store: %v", err)
	}
	if err := ProveLogins(context.Background(), &Store{}, nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("no finder: %v", err)
	}
}
