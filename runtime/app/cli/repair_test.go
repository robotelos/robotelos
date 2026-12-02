// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func migrationsDirWithOneFile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "20261113120000_probe.sql"), []byte("CREATE TABLE probe (id int);"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Without --yes the command explains what it does and changes nothing. No database is needed for that.
func TestRepairRequiresExplicitConfirmation(t *testing.T) {
	dir := migrationsDirWithOneFile(t)
	var out bytes.Buffer
	err := run(context.Background(), []string{"db", "migrate", "repair", "--status", "applied", "--dir", dir, "20261113120000"}, &out, &out, noEnv)
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("repair without --yes must refuse and say how to confirm: %v", err)
	}
}

func TestRepairRejectsBadArguments(t *testing.T) {
	dir := migrationsDirWithOneFile(t)
	var out bytes.Buffer
	cases := map[string][]string{
		"no status":    {"db", "migrate", "repair", "--dir", dir, "--yes", "20261113120000"},
		"bad status":   {"db", "migrate", "repair", "--status", "pending", "--dir", dir, "--yes", "20261113120000"},
		"no version":   {"db", "migrate", "repair", "--status", "applied", "--dir", dir, "--yes"},
		"two versions": {"db", "migrate", "repair", "--status", "applied", "--dir", dir, "--yes", "a", "b"},
	}
	for name, args := range cases {
		if err := run(context.Background(), args, &out, &out, noEnv); err == nil {
			t.Fatalf("%s: must be refused", name)
		}
	}
}

func TestRepairNeedsTheDatabaseURLOnceConfirmed(t *testing.T) {
	dir := migrationsDirWithOneFile(t)
	var out bytes.Buffer
	err := run(context.Background(), []string{"db", "migrate", "repair", "--status", "applied", "--dir", dir, "--yes", "20261113120000"}, &out, &out, noEnv)
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DATABASE_URL is required") {
		t.Fatalf("a confirmed repair without a URL: %v", err)
	}
}
