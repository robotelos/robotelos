// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit/trials"
)

func execResume(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Resume(context.Background(), args, &out, &errb, Config{Name: "robotelos test resume", Codes: TestCodes, VerifyTarget: true})
	return code, out.String() + errb.String()
}

// startJob runs a job into a new directory against a target that states local and sandbox.
func startJob(t *testing.T, more ...string) (dir string, url string, specs string) {
	t.Helper()
	url, _ = startStating(t, "local", "sandbox")
	dir = filepath.Join(t.TempDir(), "job")
	args := verifiedArgs(t, url, append([]string{"--job-dir", dir}, more...)...)
	code, out := execVerified(t, args...)
	if code != 0 || !strings.Contains(out, "job directory") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for i, a := range args {
		if a == "--specs" {
			specs = args[i+1]
		}
	}
	return dir, url, specs
}

// finishedTrialDir is the directory of the only trial of a one-spec job.
func onlyTrial(t *testing.T, dir string) string {
	t.Helper()
	plan, err := trials.ReadPlan(dir)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "trials", plan.Trials[0].ID)
}

func TestAJobDirectoryRunStoresItsTrialsAndItsResultIsABaseline(t *testing.T) {
	dir, url, _ := startJob(t, "--k", "2")
	for _, f := range []string{"job.json", "plan.json", "result.json", "lock"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "job.json"))
	if !strings.Contains(string(raw), `"token_env": "ROBOTELOS_E2E_TOKEN"`) || strings.Contains(string(raw), "secret-token") {
		t.Errorf("job.json names the variable and never holds the token:\n%s", raw)
	}
	again := filepath.Join(t.TempDir(), "job2")
	code, out := execVerified(t, verifiedArgs(t, url, "--k", "2", "--job-dir", again, "--baseline", filepath.Join(dir, "result.json"))...)
	if code != 0 || !strings.Contains(out, "no regression") {
		t.Fatalf("result.json serves as a baseline: exit %d\n%s", code, out)
	}
	// A directory holds one job; it is continued, not started again.
	if code, out = execVerified(t, verifiedArgs(t, url, "--k", "2", "--job-dir", dir)...); code != 2 || !strings.Contains(out, "resume") {
		t.Errorf("exit %d\n%s", code, out)
	}
	// Resume of a finished job runs nothing and agrees with the result.
	if code, out = execResume(t, dir); code != 0 || !strings.Contains(out, "2 runs") && !strings.Contains(out, "of 2 runs passed") {
		t.Errorf("resume: exit %d\n%s", code, out)
	}
}

func TestAnUnknownTrialForcesExitFourEvenWithABaselineAndNoRegression(t *testing.T) {
	dir, _, _ := startJob(t)
	base := filepath.Join(dir, "result.json")
	// What a runner that was killed after its intent leaves: intent.json and nothing else of the attempt.
	attempt := filepath.Join(onlyTrial(t, dir), "attempt-1")
	for _, f := range []string{"attempt.json", "trajectory.json", "scores.json"} {
		if err := os.Remove(filepath.Join(attempt, f)); err != nil {
			t.Fatal(err)
		}
	}
	baseCopy := filepath.Join(t.TempDir(), "base.json")
	b, _ := os.ReadFile(base)
	_ = os.WriteFile(baseCopy, b, 0o600)
	code, out := execResume(t, dir, "--baseline", baseCopy)
	if code != 4 || !strings.Contains(out, "UNKNOWN") || !strings.Contains(out, "no regression") {
		t.Fatalf("exit %d, want 4 with a baseline and no regression:\n%s", code, out)
	}
	if code, out = execResume(t, dir); code != 4 {
		t.Fatalf("exit %d, want 4:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(attempt, "intent.json")); err != nil {
		t.Error("the old attempt is never deleted")
	}
}

func TestASecondRunnerOnTheSameJobDirectoryExitsSixAndTheTargetIsNotAsked(t *testing.T) {
	dir, url, _ := startJob(t)
	l, err := trials.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()
	if code, out := execResume(t, dir); code != 6 || !strings.Contains(out, "in use by another runner") || strings.Contains(out, "target states") {
		t.Errorf("resume: exit %d\n%s", code, out)
	}
	if code, out := execVerified(t, verifiedArgs(t, url, "--job-dir", dir)...); code != 6 {
		t.Errorf("run: exit %d\n%s", code, out)
	}
	_ = l.Release()
	if code, out := execResume(t, dir); code != 0 {
		t.Errorf("after the lock is released: exit %d\n%s", code, out)
	}
}

func TestResumeRefusesAChangedTargetStatementAChangedSpecAndForeignFlags(t *testing.T) {
	dir, _, specs := startJob(t)
	job := filepath.Join(dir, "job.json")
	orig, _ := os.ReadFile(job)
	_ = os.WriteFile(job, []byte(strings.Replace(string(orig), `"effects_mode": "sandbox"`, `"effects_mode": "real"`, 1)), 0o600)
	if code, out := execResume(t, dir); code != 2 || !strings.Contains(out, "states") {
		t.Errorf("statement: exit %d\n%s", code, out)
	}
	_ = os.WriteFile(job, orig, 0o600)
	spec := filepath.Join(specs, "echo.json")
	body, _ := os.ReadFile(spec)
	_ = os.WriteFile(spec, []byte(strings.Replace(string(body), `"say":"hello"`, `"say":"hello you"`, 1)), 0o600)
	if code, out := execResume(t, dir); code != 2 || !strings.Contains(out, "digest of spec echo changed") {
		t.Errorf("spec: exit %d\n%s", code, out)
	}
	_ = os.WriteFile(spec, body, 0o600)
	if code, out := execResume(t, dir, "--k", "5"); code != 2 {
		t.Errorf("a flag that changes the job: exit %d\n%s", code, out)
	}
	if code, _ := execResume(t, filepath.Join(t.TempDir(), "nothing")); code != 2 {
		t.Errorf("no job: exit %d", code)
	}
	if code, _ := execResume(t); code != 2 {
		t.Errorf("no directory: exit %d", code)
	}
	if code, out := execResume(t, dir); code != 0 {
		t.Errorf("restored: exit %d\n%s", code, out)
	}
}

// A job started before the catalog root became the repository root stored the old absolute root (.../runtime/internal),
// under which the catalog's spec paths no longer resolve. Resume must refuse it and name the spec, not run fewer specs.
func TestResumeOfAJobWithTheOldCatalogRootFailsAndNamesTheSpec(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	root := specDir(t, "zzz")
	dir := filepath.Join(t.TempDir(), "job")
	code, out := execVerified(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms",
		"--catalog", catalogFor(t, "echo.json"), "--catalog-root", root, "--tier", "smoke", "--job-dir", dir)
	if code != 0 {
		t.Fatalf("start: exit %d\n%s", code, out)
	}
	job := filepath.Join(dir, "job.json")
	raw, err := os.ReadFile(job)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"catalog_root": `+string(stored)) {
		t.Fatalf("job.json does not store the absolute catalog root %s:\n%s", root, raw)
	}
	oldRoot, err := json.Marshal(filepath.Join(t.TempDir(), "runtime", "internal"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(job, []byte(strings.Replace(string(raw), `"catalog_root": `+string(stored), `"catalog_root": `+string(oldRoot), 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := execResume(t, dir); code != 2 || !strings.Contains(out, "echo.json") {
		t.Fatalf("resume with the old catalog root: exit %d, want 2 naming echo.json:\n%s", code, out)
	}
}

func TestAJobDirectoryIsForRobotelosTestRunOnTextOnly(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	dir := filepath.Join(t.TempDir(), "job")
	if code, out := exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--specs", specDir(t, "zzz"), "--job-dir", dir); code != 2 || !strings.Contains(out, "robotelos test run") {
		t.Errorf("robotelos-e2e: exit %d\n%s", code, out)
	}
	u, _ := startStating(t, "local", "sandbox")
	if code, _ := execVerified(t, verifiedArgs(t, u, "--job-dir", dir, "--sweep")...); code != 2 {
		t.Errorf("sweep: exit %d", code)
	}
}

// A write that fails after the run leaves an UNKNOWN attempt; a baseline with room for errors must not
// turn that into a pass.
func TestAStorageFailureAfterTheRunExitsFourEvenWithABaselineAndRoomForErrors(t *testing.T) {
	dir, _, _ := startJob(t)
	base := filepath.Join(t.TempDir(), "base.json")
	raw, _ := os.ReadFile(filepath.Join(dir, "result.json"))
	_ = os.WriteFile(base, raw, 0o600)
	trial := onlyTrial(t, dir)
	if err := os.RemoveAll(trial); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(trial, "attempt-1", "scores.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, out := execResume(t, dir, "--baseline", base, "--tol-errors", "5")
	if code != 4 || !strings.Contains(out, "UNKNOWN") {
		t.Fatalf("exit %d, want 4:\n%s", code, out)
	}
}

// Only a lock held by another runner is exit 6; a directory that cannot be used is a usage error.
func TestAJobDirectoryThatCannotBeUsedIsAUsageErrorAndNotALockedOne(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	file := filepath.Join(t.TempDir(), "afile")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerified(t, verifiedArgs(t, url, "--job-dir", filepath.Join(file, "job"))...); code != 2 || strings.Contains(out, "in use by another runner") {
		t.Fatalf("exit %d, want 2:\n%s", code, out)
	}
}
