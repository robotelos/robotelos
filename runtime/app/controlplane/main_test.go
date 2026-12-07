// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package controlplaneapp

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/version"
)

func TestExecuteRejectsUnknownRole(t *testing.T) {
	t.Setenv("ROBOTELOS_CONTROLPLANE_ROLES", "unknown-role")
	if got := Execute(); got != 2 {
		t.Fatalf("Execute() = %d, want configuration failure (2)", got)
	}
}

// The first log line of a run carries the version and the commit.
func TestRunLogsTheBuildAtStart(t *testing.T) {
	ov, oc := version.Version, version.Commit
	version.Version, version.Commit = "7.8.9", "0123456789abcdef"
	t.Cleanup(func() { version.Version, version.Commit = ov, oc })
	t.Setenv("ROBOTELOS_CONTROLPLANE_ROLES", "unknown-role")
	var buf bytes.Buffer
	if got := run(t.Context(), slog.New(slog.NewJSONHandler(&buf, nil))); got != 2 {
		t.Fatalf("run() = %d, want configuration failure (2)", got)
	}
	first, _, _ := strings.Cut(buf.String(), "\n")
	var rec map[string]any
	if err := json.Unmarshal([]byte(first), &rec); err != nil {
		t.Fatalf("the first log line %q is not JSON: %v", first, err)
	}
	if rec["version"] != "7.8.9" || rec["commit"] != "0123456789abcdef" {
		t.Fatalf("the first log line %v lacks the version and the commit", rec)
	}
}
