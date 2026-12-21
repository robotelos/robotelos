//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgtest

import (
	"os"
	"testing"
	"time"
)

// callerNamedTheServer is read before TestMain: Run exports the variable for child processes.
var callerNamedTheServer = os.Getenv("ROBOTELOS_TEST_DATABASE_URL") != ""

// The server a later test gets must be the one an earlier test got, also after the
// earlier test's cleanups have run: one server per test binary.
func TestBaseURLIsOneServerForTheWholeBinary(t *testing.T) {
	started := func(t *testing.T) time.Time {
		db := OpenDB(t, BaseURL(t), 1)
		var at time.Time
		if err := db.QueryRowContext(t.Context(), `SELECT pg_postmaster_start_time()`).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	var first, second time.Time
	t.Run("first", func(t *testing.T) { first = started(t) })
	t.Run("second", func(t *testing.T) { second = started(t) })
	if !first.Equal(second) {
		t.Fatalf("the second test got another server: started %v, the first %v", second, first)
	}
}

// The container this package starts allows the connections of a whole test binary and
// keeps the module's fsync=off.
func TestTheStartedServerIsConfiguredForTests(t *testing.T) {
	if callerNamedTheServer {
		t.Skip("ROBOTELOS_TEST_DATABASE_URL names the server")
	}
	db := OpenDB(t, BaseURL(t), 1)
	for setting, want := range map[string]string{"max_connections": "500", "fsync": "off"} {
		var got string
		if err := db.QueryRowContext(t.Context(), `SELECT current_setting($1)`, setting).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q (%v), want %q", setting, got, err, want)
		}
	}
}
