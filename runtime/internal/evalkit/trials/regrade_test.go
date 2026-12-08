// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

// stricter changes what grading reads and nothing that drives the conversation.
func stricter(specs []evals.Spec) []evals.Spec {
	out := append([]evals.Spec(nil), specs...)
	for i := range out {
		out[i].Success = append([]evals.Criterion(nil), out[i].Success...)
		out[i].Success[0].N = 50
	}
	return out
}

// finishedJob is a job of the specs that ran against a real protocol server.
func finishedJob(t *testing.T, k int, specs ...string) (string, []evals.Spec, *feed) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "job")
	list := loadSpecs(t, writeSpecs(t, specs...))
	f := newFeed(t)
	if _, err := trials.Start(t.Context(), config(dir, list, startTarget(t), f, k, "sandbox")); err != nil {
		t.Fatal(err)
	}
	return dir, list, f
}

func regrade(t *testing.T, dir string, specs []evals.Spec) (trials.Regraded, error) {
	t.Helper()
	return trials.Regrade(t.Context(), trials.RegradeConfig{Dir: dir, Specs: specs})
}

// originals is the snapshot of the job without what regrade adds.
func originals(t *testing.T, dir string) map[string]string {
	t.Helper()
	s := snapshot(t, dir)
	for p := range s {
		if strings.HasPrefix(p, "regrades/") {
			delete(s, p)
		}
	}
	return s
}

func dropEvidence(t *testing.T, attempt string) {
	t.Helper()
	if err := os.Remove(filepath.Join(attempt, "evidence.json")); err != nil {
		t.Fatal(err)
	}
	rewriteJSON(t, filepath.Join(attempt, "attempt.json"), func(m map[string]any) { delete(m["files"].(map[string]any), "evidence.json") })
}

// editCommitted changes a file of an attempt and its digest, as if the runner had written it so.
func editCommitted(t *testing.T, attempt, name string, edit func(map[string]any)) {
	t.Helper()
	rewriteJSON(t, filepath.Join(attempt, name), edit)
	raw, err := os.ReadFile(filepath.Join(attempt, name))
	if err != nil {
		t.Fatal(err)
	}
	rewriteJSON(t, filepath.Join(attempt, "attempt.json"), func(m map[string]any) { m["files"].(map[string]any)[name] = sha(raw) })
}

func nothingRegraded(t *testing.T, dir string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(dir, "regrades", "*")); len(left) != 0 {
		t.Errorf("a refused regrade writes nothing: %v", left)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRegradeGivesNewScoresWithoutAConversation(t *testing.T) {
	dir, specs, f := finishedJob(t, 2, okSpec, effSpec)
	before, reqs := originals(t, dir), f.reqs.Load()

	same, err := regrade(t, dir, specs)
	if err != nil {
		t.Fatal(err)
	}
	if same.N != 1 || same.Dir != filepath.Join(dir, "regrades", "1") || len(same.NotRegraded) != 0 {
		t.Fatalf("%+v", same)
	}
	if got, want := read(t, filepath.Join(same.Dir, "result.json")), read(t, filepath.Join(dir, "result.json")); got != want {
		t.Errorf("an unchanged spec gives the live result:\n%s\nwant\n%s", got, want)
	}

	got, err := regrade(t, dir, stricter(specs))
	if err != nil {
		t.Fatal(err)
	}
	if got.N != 2 || got.Report.Metrics.Failed != 4 || got.Report.Metrics.Passed != 0 {
		t.Fatalf("the changed criterion changes the new score: %d %+v", got.N, got.Report.Metrics)
	}
	plan, _ := trials.ReadPlan(dir)
	for _, p := range plan.Trials {
		var now, old trials.Scores
		readJSON(t, filepath.Join(got.Dir, "trials", p.ID, "scores.json"), &now)
		readJSON(t, filepath.Join(dir, "trials", p.ID, "attempt-1", "scores.json"), &old)
		if now.Verdict != evals.VerdictFail || old.Verdict != evals.VerdictPass {
			t.Errorf("%s: new %v, stored %v", p.ID, now.Verdict, old.Verdict)
		}
	}
	var meta trials.RegradeMeta
	readJSON(t, filepath.Join(got.Dir, "meta.json"), &meta)
	if len(meta.Specs) != 2 || meta.Driving["a-ok"] != e2e.DrivingDigest(specs[0]) {
		t.Errorf("meta %+v", meta)
	}
	var job trials.Job
	readJSON(t, filepath.Join(dir, "job.json"), &job)
	if reflect.DeepEqual(meta.Specs, job.Specs) {
		t.Error("meta carries the digests of the specs that graded, not those of the job")
	}
	if f.reqs.Load() != reqs {
		t.Errorf("regrade contacted the target: %d requests", f.reqs.Load()-reqs)
	}
	if !reflect.DeepEqual(before, originals(t, dir)) {
		t.Error("regrade changed a file of the job")
	}
}

func TestRegradeClearsALeftoverTemporaryDirectoryAndNumbersOn(t *testing.T) {
	dir, specs, _ := finishedJob(t, 1, okSpec)
	if _, err := regrade(t, dir, specs); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(dir, "regrades", ".tmp-123")
	if err := os.MkdirAll(filepath.Join(leftover, "trials"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := regrade(t, dir, specs)
	if err != nil || got.N != 2 {
		t.Fatalf("%v %d", err, got.N)
	}
	if exists(leftover) {
		t.Error("the leftover temporary directory stays")
	}
}

func TestRegradeRefusesAndWritesNothing(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string, s []evals.Spec) []evals.Spec{
		"driving part": func(_ *testing.T, _ string, s []evals.Spec) []evals.Spec {
			s[0].Start.Say = "something else"
			return s
		},
		"missing":    func(_ *testing.T, _ string, s []evals.Spec) []evals.Spec { return s[1:] },
		"duplicated": func(_ *testing.T, _ string, s []evals.Spec) []evals.Spec { return append(s, s[0]) },
		"trajectory.json": func(t *testing.T, dir string, s []evals.Spec) []evals.Spec {
			t.Helper()
			rewriteJSON(t, filepath.Join(trialDir(t, dir, "a-ok"), "attempt-1", "trajectory.json"), func(m map[string]any) { m["duration_ms"] = 1 })
			return s
		},
		"evidence.json": func(t *testing.T, dir string, s []evals.Spec) []evals.Spec {
			t.Helper()
			rewriteJSON(t, filepath.Join(trialDir(t, dir, "a-ok"), "attempt-1", "evidence.json"), func(m map[string]any) { m["graded"] = false })
			return s
		},
		"no input": func(t *testing.T, dir string, s []evals.Spec) []evals.Spec {
			t.Helper()
			editCommitted(t, filepath.Join(trialDir(t, dir, "a-ok"), "attempt-1"), "evidence.json", func(m map[string]any) { delete(m, "input") })
			return s
		},
		"plan.json": func(t *testing.T, dir string, s []evals.Spec) []evals.Spec {
			t.Helper()
			rewriteJSON(t, filepath.Join(dir, "plan.json"), func(m map[string]any) { m["trials"] = m["trials"].([]any)[1:] })
			return s
		},
		"without driving digests": func(t *testing.T, dir string, s []evals.Spec) []evals.Spec {
			t.Helper()
			rewriteJSON(t, filepath.Join(dir, "job.json"), func(m map[string]any) { delete(m, "driving_digests") })
			return stricter(s)
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			dir, specs, _ := finishedJob(t, 1, okSpec, effSpec)
			specs = change(t, dir, specs)
			before := originals(t, dir)
			_, err := regrade(t, dir, specs)
			if !isRefusal(err) {
				t.Fatalf("want a refusal, got %v", err)
			}
			if name != "plan.json" && !strings.Contains(err.Error(), "a-ok") {
				t.Errorf("the refusal names the trial's spec: %v", err)
			}
			nothingRegraded(t, dir)
			if !reflect.DeepEqual(before, originals(t, dir)) {
				t.Error("a file of the job changed")
			}
		})
	}
}

func TestAJobWithoutDrivingDigestsIsRegradedWhenTheSpecIsUnchanged(t *testing.T) {
	dir, specs, _ := finishedJob(t, 1, okSpec)
	rewriteJSON(t, filepath.Join(dir, "job.json"), func(m map[string]any) { delete(m, "driving_digests") })
	if got, err := regrade(t, dir, specs); err != nil || got.Report.Metrics.Passed != 1 {
		t.Fatalf("%v %+v", err, got.Report.Metrics)
	}
}

// What was never graded, or carries no evidence, keeps the stored scores byte for byte.
func TestRegradeKeepsTheStoredScoresOfWhatCannotBeGradedAgain(t *testing.T) {
	cases := map[string]func(t *testing.T, attempt string){
		"no evidence.json": dropEvidence,
		"graded:false": func(t *testing.T, a string) {
			t.Helper()
			editCommitted(t, a, "evidence.json", func(m map[string]any) { m["graded"] = false; delete(m, "input") })
		},
		"no graded flag": func(t *testing.T, a string) {
			t.Helper()
			editCommitted(t, a, "evidence.json", func(m map[string]any) { delete(m, "graded") })
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			dir, specs, _ := finishedJob(t, 1, okSpec)
			attempt := okAttempt(t, dir)
			// An S3a-style stored FAIL that the current spec would grade as PASS.
			editCommitted(t, attempt, "scores.json", func(m map[string]any) { m["verdict"], m["pass"] = "FAIL", false })
			change(t, attempt)
			got, err := regrade(t, dir, specs)
			if err != nil {
				t.Fatal(err)
			}
			if got.Report.Metrics.Failed != 1 {
				t.Errorf("the stored FAIL stays: %+v", got.Report.Metrics)
			}
			if len(got.NotRegraded) != 1 || got.NotRegraded[0].Reason == "" || got.NotRegraded[0].Trial != filepath.Base(filepath.Dir(attempt)) {
				t.Fatalf("listed as not regraded: %+v", got.NotRegraded)
			}
			var meta trials.RegradeMeta
			readJSON(t, filepath.Join(got.Dir, "meta.json"), &meta)
			if !reflect.DeepEqual(meta.NotRegraded, got.NotRegraded) {
				t.Errorf("meta %+v", meta.NotRegraded)
			}
			if read(t, filepath.Join(got.Dir, "trials", got.NotRegraded[0].Trial, "scores.json")) != read(t, filepath.Join(attempt, "scores.json")) {
				t.Error("the scores are not verbatim")
			}
		})
	}
}

// Only the last attempt is graded, an UNKNOWN one keeps the trial UNKNOWN, and a trial that never ran
// is left out.
func TestRegradeKeepsATrialUnknownAndLeavesOutWhatNeverRan(t *testing.T) {
	dir, specs, _ := finishedJob(t, 1, okSpec, effSpec)
	unknown := filepath.Join(trialDir(t, dir, "a-ok"), "attempt-1")
	for _, f := range []string{"attempt.json", "trajectory.json", "scores.json", "evidence.json"} {
		if err := os.Remove(filepath.Join(unknown, f)); err != nil {
			t.Fatal(err)
		}
	}
	notRun := trialDir(t, dir, "b-eff")
	if err := os.RemoveAll(notRun); err != nil {
		t.Fatal(err)
	}
	got, err := regrade(t, dir, specs)
	if err != nil {
		t.Fatal(err)
	}
	if got.Report.Metrics.Unknown != 1 || got.Report.Metrics.Runs != 1 {
		t.Errorf("%+v", got.Report.Metrics)
	}
	if exists(filepath.Join(got.Dir, "trials", filepath.Base(notRun))) {
		t.Error("a trial that never ran has no scores")
	}
}

func TestRegradeTakesTheLockBeforeItLooksAtAnything(t *testing.T) {
	dir, specs, _ := finishedJob(t, 1, okSpec)
	if err := os.WriteFile(filepath.Join(okAttempt(t, dir), "evidence.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := trials.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()
	if _, err := regrade(t, dir, specs); !errors.Is(err, trials.ErrLocked) {
		t.Fatalf("want ErrLocked, got %v", err)
	}
	missing := filepath.Join(t.TempDir(), "nothing")
	if _, err := regrade(t, missing, specs); !isRefusal(err) || exists(missing) {
		t.Errorf("a directory that is not there is not made: %v", err)
	}
}

func TestACancelledRegradeWritesNothing(t *testing.T) {
	dir, specs, _ := finishedJob(t, 1, okSpec)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := trials.Regrade(ctx, trials.RegradeConfig{Dir: dir, Specs: specs}); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	nothingRegraded(t, dir)
}
