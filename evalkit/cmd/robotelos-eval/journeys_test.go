// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/clikit"
)

// journeys reads the record of the live lane and writes its report; without a record it is a usage mistake (robotelos/robotelos#974).
func TestJourneysReportsTheRecordOfTheLiveLane(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "live.jsonl")
	if err := os.WriteFile(in, []byte(`{"spec":"s","model":"m","prompts":{"planner":"21"},"criteria":2,"calls":{"planner":1},"seconds":3}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := execEnv(t, nil, "journeys", "--in", in)
	if code != 0 || stderr != "" || !strings.Contains(stdout, "| s | 1 | 1/1 | 1.0 | 3 |") {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, stderr, stdout)
	}
	out := filepath.Join(dir, "live.md")
	if code, _, stderr := execEnv(t, nil, "journeys", "--in", in, "--out", out); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if raw, err := os.ReadFile(out); err != nil || !strings.Contains(string(raw), "Prompts: planner@21") {
		t.Errorf("%v: %s", err, raw)
	}
	code, stdout, _ = execEnv(t, nil, "journeys", "--in", in, "--baselines")
	if code != 0 || !strings.Contains(stdout, "| measure |") {
		t.Errorf("baselines: exit %d:\n%s", code, stdout)
	}
	if code, _, stderr := execEnv(t, nil, "journeys"); code != clikit.ExitUsage || !strings.Contains(stderr, "--in names the record") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}
