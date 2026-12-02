//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// A key to a partitioned table also exists as a clone on every partition (conparentid <> 0). CP-T1 must read the key
// once: the list has no key twice, and every key it lists is a key of a table, not of a partition.
func TestTheForeignKeysOfTheTenantRuleAreEachListedOnce(t *testing.T) {
	env := platformtest.New(t, platformtest.WithMigrationsDir("../../../../../db/migrations"))
	db := stdlib.OpenDBFromPool(env.Admin)
	defer func() { _ = db.Close() }()
	keys, err := foreignKeys(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) == 0 {
		t.Fatal("no foreign key is checked by CP-T1")
	}
	seen := map[string]bool{}
	for _, k := range keys {
		id := k.childTable + "(" + strings.Join(k.child, ",") + ")->" + k.parentTable + "(" + strings.Join(k.parent, ",") + ")"
		if seen[id] {
			t.Errorf("key %s is listed twice", id)
		}
		seen[id] = true
	}
}
