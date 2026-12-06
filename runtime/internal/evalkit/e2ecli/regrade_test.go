// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

func execRegrade(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Regrade(context.Background(), args, &out, &errb, Config{Name: "robotelos test regrade", Codes: TestCodes, VerifyTarget: true})
	return code, out.String() + errb.String()
}

func execDiff(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Diff(context.Background(), args, &out, &errb, Config{Name: "robotelos test diff", Codes: TestCodes, VerifyTarget: true})
	return code, out.String() + errb.String()
}

func editFile(t *testing.T, path, old, to string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), old) {
		t.Fatalf("%v: %q not in %s", err, old, raw)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), old, to, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRegradeExitCodes(t *testing.T) {
	dir, _, specs := startJob(t)
	base := filepath.Join(dir, "result.json")
	code, out := execRegrade(t, dir, "--baseline", base)
	if code != 0 || !strings.Contains(out, filepath.Join(dir, "regrades", "1")) || !strings.Contains(out, "no regression") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	spec := filepath.Join(specs, "echo.json")
	editFile(t, spec, `"n":1`, `"n":50`)
	if code, out = execRegrade(t, dir, "--baseline", base); code != 1 || !strings.Contains(out, "REGRESSION") {
		t.Errorf("a regression: exit %d\n%s", code, out)
	}
	if code, out = execRegrade(t, dir, "--baseline="+base, "--tol-failed=1"); code != 0 {
		t.Errorf("inside the tolerance: exit %d\n%s", code, out)
	}
	editFile(t, spec, `"say":"hello"`, `"say":"bye"`)
	if code, out = execRegrade(t, dir); code != 2 || !strings.Contains(out, "echo") {
		t.Errorf("a changed driving part: exit %d\n%s", code, out)
	}
	for _, args := range [][]string{{}, {dir, "--k", "2"}, {dir, "--baseline", filepath.Join(dir, "none.json")}, {filepath.Join(t.TempDir(), "none")}, {dir, "extra"}} {
		if code, out = execRegrade(t, args...); code != 2 {
			t.Errorf("%v: exit %d\n%s", args, code, out)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	editFile(t, spec, `"say":"bye"`, `"say":"hello"`)
	var buf bytes.Buffer
	if code = Regrade(ctx, []string{dir}, &buf, &buf, Config{Name: "x", Codes: TestCodes, VerifyTarget: true}); code != 5 {
		t.Errorf("cancelled: exit %d\n%s", code, buf.String())
	}
}

func TestRegradeReadsTheCatalogOfTheJobAndListsWhatItCannotGrade(t *testing.T) {
	dir, _, _ := startJob(t)
	attempt := filepath.Join(onlyTrial(t, dir), "attempt-1")
	// An attempt of slice S3a: no evidence.
	if err := os.Remove(filepath.Join(attempt, "evidence.json")); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(attempt, "attempt.json"))
	var kept []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if !strings.Contains(line, "evidence.json") {
			kept = append(kept, line)
		}
	}
	_ = os.WriteFile(filepath.Join(attempt, "attempt.json"), []byte(strings.Join(kept, "\n")), 0o600)
	code, out := execRegrade(t, dir)
	if code != 0 || !strings.Contains(out, "not regraded: "+filepath.Base(filepath.Dir(attempt))) {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestRegradeOfAnUnknownTrialExitsFourWithABaseline(t *testing.T) {
	dir, _, _ := startJob(t)
	base := filepath.Join(t.TempDir(), "base.json")
	raw, _ := os.ReadFile(filepath.Join(dir, "result.json"))
	_ = os.WriteFile(base, raw, 0o600)
	attempt := filepath.Join(onlyTrial(t, dir), "attempt-1")
	for _, f := range []string{"attempt.json", "trajectory.json", "scores.json", "evidence.json"} {
		if err := os.Remove(filepath.Join(attempt, f)); err != nil {
			t.Fatal(err)
		}
	}
	if code, out := execRegrade(t, dir, "--baseline", base); code != 4 || !strings.Contains(out, "UNKNOWN") {
		t.Fatalf("exit %d, want 4:\n%s", code, out)
	}
}

func TestRegradeOfALockedDirectoryExitsSixEvenWhenATrialIsTampered(t *testing.T) {
	dir, _, _ := startJob(t)
	_ = os.WriteFile(filepath.Join(onlyTrial(t, dir), "attempt-1", "trajectory.json"), []byte(`{}`), 0o600)
	l, err := trials.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()
	if code, out := execRegrade(t, dir); code != 6 {
		t.Fatalf("exit %d, want 6:\n%s", code, out)
	}
	_ = l.Release()
	if code, out := execRegrade(t, dir); code != 2 || !strings.Contains(out, "digest") {
		t.Errorf("tampered: exit %d\n%s", code, out)
	}
}

func TestDiffExitCodes(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	args := verifiedArgs(t, url)
	var specs string
	for i, a := range args {
		if a == "--specs" {
			specs = args[i+1]
		}
	}
	job := func() string {
		dir := filepath.Join(t.TempDir(), "job")
		if code, out := execVerified(t, append(slices.Clip(args), "--job-dir", dir)...); code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		return dir
	}
	base, cur := job(), job()
	if code, out := execDiff(t, base, cur); code != 0 || !strings.Contains(out, "no regression") {
		t.Fatalf("identical jobs: exit %d\n%s", code, out)
	}
	// Both are graded again by a criterion that fails; then only the baseline by the old one.
	spec := filepath.Join(specs, "echo.json")
	editFile(t, spec, `"n":1`, `"n":50`)
	if code, out := execRegrade(t, cur); code != 1 {
		t.Fatalf("regrade without a baseline fails: exit %d\n%s", code, out)
	}
	if code, out := execDiff(t, base, cur); code != 2 || !strings.Contains(out, "echo") {
		t.Errorf("different spec digests: exit %d\n%s", code, out)
	}
	if code, out := execDiff(t, cur, cur, "--regrade", "1"); code != 0 {
		t.Errorf("the same regrade: exit %d\n%s", code, out)
	}
	// The same digests and a worse report: exit 1.
	other := filepath.Join(t.TempDir(), "other")
	editFile(t, spec, `"n":50`, `"n":1`)
	if code, out := execVerified(t, append(slices.Clip(args), "--job-dir", other)...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	editFile(t, filepath.Join(other, "result.json"), `"verdict": "PASS"`, `"verdict": "FAIL"`)
	if code, out := execDiff(t, base, other); code != 1 || !strings.Contains(out, "REGRESSION") {
		t.Errorf("a regression: exit %d\n%s", code, out)
	}
	if code, out := execDiff(t, base, other, "--tol-failed", "1"); code != 0 {
		t.Errorf("inside the tolerance: exit %d\n%s", code, out)
	}
	for _, a := range [][]string{{}, {base}, {base, other, "third"}, {base, other, "--regrade", "0"}, {base, other, "--regrade", "x"}, {base, other, "--k", "2"}, {base, t.TempDir()}} {
		if code, out := execDiff(t, a...); code != 2 {
			t.Errorf("%v: exit %d\n%s", a, code, out)
		}
	}
}

func TestRobotelosE2eDoesNotRegradeOrDiff(t *testing.T) {
	for _, args := range [][]string{{"regrade", t.TempDir()}, {"diff", t.TempDir(), t.TempDir()}} {
		if code, out := exec(t, args...); code != 2 {
			t.Errorf("%v: exit %d\n%s", args, code, out)
		}
		var buf bytes.Buffer
		legacy := Config{Name: "robotelos-e2e", Codes: LegacyCodes}
		if Regrade(context.Background(), args[1:], &buf, &buf, legacy) != 2 || Diff(context.Background(), args[1:], &buf, &buf, legacy) != 2 {
			t.Errorf("only robotelos test offers them: %s", buf.String())
		}
	}
}

// A diff is never a pass when a side is incomplete: an UNKNOWN trial is 4, also with a regression, and
// a missing run is 2.
func TestDiffOfAnIncompleteSideIsNeverAPass(t *testing.T) {
	dir, _, _ := startJob(t)
	other := filepath.Join(t.TempDir(), "other")
	if err := os.CopyFS(other, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	result := filepath.Join(other, "result.json")
	whole, _ := os.ReadFile(result)

	editFile(t, result, `"verdict": "PASS"`, `"verdict": "UNKNOWN"`)
	trial := filepath.Base(onlyTrial(t, other))
	for _, pair := range [][2]string{{dir, other}, {other, dir}} {
		if code, out := execDiff(t, pair[0], pair[1]); code != 4 || !strings.Contains(out, "UNKNOWN") || !strings.Contains(out, trial) {
			t.Errorf("unknown: exit %d\n%s", code, out)
		}
	}
	// A failing run in the baseline's place and an UNKNOWN one: a regression and UNKNOWN, 4 wins.
	_ = os.WriteFile(result, whole, 0o600)
	editFile(t, result, `"verdict": "PASS"`, `"verdict": "FAIL"`)
	unknown := filepath.Join(t.TempDir(), "unknown")
	if err := os.CopyFS(unknown, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	editFile(t, filepath.Join(unknown, "result.json"), `"verdict": "PASS"`, `"verdict": "UNKNOWN"`)
	if code, out := execDiff(t, unknown, other); code != 4 || !strings.Contains(out, "REGRESSION") || !strings.Contains(out, trial) {
		t.Errorf("unknown and a regression: exit %d\n%s", code, out)
	}
	// A cancelled job: the spec has fewer runs than the job's k.
	editFile(t, filepath.Join(other, "job.json"), `"k": 1`, `"k": 2`)
	if code, out := execDiff(t, other, other); code != 2 || !strings.Contains(out, "echo") {
		t.Errorf("fewer runs than k: exit %d\n%s", code, out)
	}
}
