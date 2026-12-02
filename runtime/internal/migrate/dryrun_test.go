// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"context"
	"strings"
	"testing"
)

func TestDryRunRefusesOnlineMigrationsBeforeTouchingTheDatabase(t *testing.T) {
	pending := []Migration{
		{Version: "20261113120000", Name: "20261113120000_plain.sql", SQL: "SELECT 1;"},
		{Version: "20261113120100", Name: "20261113120100_index.sql", SQL: "-- robotelos:online\nCREATE INDEX CONCURRENTLY i ON t (c);", Online: true},
	}
	// A nil database proves the refusal happens before any connection is used.
	err := DryRun(context.Background(), nil, pending)
	if err == nil || !strings.Contains(err.Error(), "20261113120100_index.sql") {
		t.Fatalf("an online migration must be refused by name: %v", err)
	}
}
