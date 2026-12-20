// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRobotelosTestRunWithAJobDirectoryCanBeResumed(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	specs := t.TempDir()
	writeSpec(t, specs, "a.json", specJSON("a", passCrit, ""))
	job := filepath.Join(t.TempDir(), "job")
	code, out := testRun(t, "test", "run", specs, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--env", "local", "--job-dir", job)
	if code != 0 || !strings.Contains(out, "job directory") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if code, out = testRun(t, "test", "resume", job); code != 0 || !strings.Contains(out, "1 of 1") {
		t.Fatalf("resume: exit %d\n%s", code, out)
	}
	if code, _ = testRun(t, "test", "resume"); code != 2 {
		t.Errorf("no directory: exit %d", code)
	}
	if code, out = testRun(t, "test"); code != 0 || !strings.Contains(out, "resume") {
		t.Errorf("the usage names resume: exit %d\n%s", code, out)
	}
}

func TestRobotelosTestRegradesAndDiffsAJobDirectory(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	specs := t.TempDir()
	writeSpec(t, specs, "a.json", specJSON("a", passCrit, ""))
	job := filepath.Join(t.TempDir(), "job")
	if code, out := testRun(t, "test", "run", specs, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--env", "local", "--job-dir", job); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if code, out := testRun(t, "test", "regrade", job); code != 0 || !strings.Contains(out, "regrade written to") {
		t.Fatalf("regrade: exit %d\n%s", code, out)
	}
	if code, out := testRun(t, "test", "diff", job, job); code != 0 || !strings.Contains(out, "no regression") {
		t.Fatalf("diff: exit %d\n%s", code, out)
	}
	for _, cmd := range []string{"regrade", "diff"} {
		if code, _ := testRun(t, "test", cmd); code != 2 {
			t.Errorf("%s without arguments: exit %d", cmd, code)
		}
	}
	if code, out := testRun(t, "test", "--help"); code != 0 || !strings.Contains(out, "regrade") || !strings.Contains(out, "diff") {
		t.Errorf("the usage names regrade and diff: exit %d\n%s", code, out)
	}
	if code, _ := testRun(t, "test", "nonsense"); code == 0 {
		t.Error("an unknown test subcommand must fail")
	}
}
