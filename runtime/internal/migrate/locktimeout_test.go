// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate_test

import (
	"context"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
)

func TestTheDefaultMigrationLockBoundIsSixtySeconds(t *testing.T) {
	if migrate.DefaultLockTimeout != 60*time.Second {
		t.Fatalf("DefaultLockTimeout = %v", migrate.DefaultLockTimeout)
	}
}

func TestAnInvalidBoundFailsBeforeAnyDatabaseWork(t *testing.T) {
	for _, bound := range []time.Duration{0, -time.Second, time.Microsecond} {
		// A nil database would panic if the call touched it.
		if err := migrate.Apply(context.Background(), nil, nil, migrate.WithLockTimeout(bound)); err == nil {
			t.Fatalf("Apply accepted %v", bound)
		}
		if err := migrate.DryRun(context.Background(), nil, nil, migrate.WithLockTimeout(bound)); err == nil {
			t.Fatalf("DryRun accepted %v", bound)
		}
		if err := migrate.Repair(context.Background(), nil, nil, "20261113120000", migrate.RepairApplied, migrate.WithLockTimeout(bound)); err == nil {
			t.Fatalf("Repair accepted %v", bound)
		}
	}
}
