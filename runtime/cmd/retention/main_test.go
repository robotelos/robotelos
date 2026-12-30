// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/clikit"
)

// run builds its database URL itself, so the test can only show that a bad lock bound is refused
// before the database is touched (nothing listens at the URL; a ping would fail with another error).
func TestRunRefusesABadLockBoundBeforeTheDatabase(t *testing.T) {
	for _, bad := range []string{"0", "500us", "garbage"} {
		env := map[string]string{
			"ROBOTELOS_RETENTION_DATABASE_URL": "postgres://r@127.0.0.1:1/db",
			"ROBOTELOS_DB_LOCK_TIMEOUT":        bad,
		}
		err := run(t.Context(), slog.New(slog.DiscardHandler), func(k string) string { return env[k] })
		if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DB_LOCK_TIMEOUT") {
			t.Errorf("bound %q: %v", bad, err)
		}
	}
}

func TestEraseNeedsAnAccountAndAnOwner(t *testing.T) {
	for _, args := range [][]string{{"erase"}, {"erase", "--account", "a"}, {"erase", "--owner", "o"}, {"erase", "a"}, {"sweep"}} {
		cmd := command(slog.New(slog.DiscardHandler), func(string) string { return "" })
		var out strings.Builder
		if code := clikit.Run(t.Context(), cmd, args, &out, &out); code != clikit.ExitUsage {
			t.Errorf("%v exits %d, want %d: %s", args, code, clikit.ExitUsage, out.String())
		}
	}
}
