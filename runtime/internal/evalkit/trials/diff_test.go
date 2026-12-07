// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

func sha(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func diff(base, dir string, n int) (trials.DiffResult, error) {
	return trials.Diff(trials.DiffConfig{Base: base, Dir: dir, Regrade: n})
}

func TestIdenticalJobsHaveNoRegressionAndAWorseJobHasOne(t *testing.T) {
	base, specs, _ := finishedJob(t, 1, effSpec)
	same, _, _ := finishedJob(t, 1, effSpec)
	got, err := diff(base, same, 0)
	if err != nil || len(got.Regressions) != 0 || got.BaseSource != "result.json" || got.Source != "result.json" {
		t.Fatalf("%v %+v", err, got)
	}

	// The provider books twice during the second job, although one booking is allowed.
	worse := filepath.Join(t.TempDir(), "job")
	f := newFeed(t)
	f.setOnRequest(func(n int32) {
		if n > 1 {
			f.setBody(`[{"capability":"restaurant.reserve","idempotency_key":"k1"},{"capability":"restaurant.reserve","idempotency_key":"k2"}]`)
		}
	})
	if _, err := trials.Start(t.Context(), config(worse, specs, startTarget(t), f, 1, "sandbox")); err != nil {
		t.Fatal(err)
	}
	before, reqs := snapshot(t, worse), f.reqs.Load()
	got, err = diff(base, worse, 0)
	if err != nil || len(got.Regressions) == 0 || !strings.Contains(got.Regressions[0], "b-eff") {
		t.Fatalf("%v %+v", err, got)
	}
	if after := snapshot(t, worse); len(after) != len(before) || f.reqs.Load() != reqs {
		t.Error("diff is read-only and contacts nothing")
	}
}

func TestDiffRefusesJobsThatDoNotMeasureTheSame(t *testing.T) {
	cases := map[string]struct {
		want string
		edit func(map[string]any)
	}{
		"environment":  {"environment", func(m map[string]any) { m["statement"].(map[string]any)["environment"] = "stg" }},
		"effects_mode": {"effects", func(m map[string]any) { m["statement"].(map[string]any)["effects_mode"] = "real" }},
		"profile":      {"profile", func(m map[string]any) { m["profile"] = "live" }},
		"channel":      {"channel", func(m map[string]any) { m["channel"] = "voice" }},
		"evidence":     {"evidence", func(m map[string]any) { m["evidence"] = "L1" }},
		"k":            {"runs per spec", func(m map[string]any) { m["k"] = 7 }},
		"spec digest":  {"a-ok", func(m map[string]any) { m["specs"].([]any)[0].(map[string]any)["digest"] = "x" }},
		"driving":      {"a-ok", func(m map[string]any) { m["driving_digests"].(map[string]any)["a-ok"] = "d1:x" }},
		"spec set":     {"a-ok", func(m map[string]any) { m["specs"].([]any)[0].(map[string]any)["id"] = "other" }},
	}
	base, _, _ := finishedJob(t, 1, okSpec)
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			other, _, _ := finishedJob(t, 1, okSpec)
			rewriteJSON(t, filepath.Join(other, "job.json"), tc.edit)
			if _, err := diff(base, other, 0); !isRefusal(err) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want a refusal naming %q, got %v", tc.want, err)
			}
		})
	}
	if _, err := diff(base, t.TempDir(), 0); !isRefusal(err) {
		t.Errorf("not a job: %v", err)
	}
}

// Without --regrade the latest regrade of each side is compared, else result.json. The spec digests are
// those that graded the side that was chosen.
func TestDiffChoosesTheRegradeOfEachSide(t *testing.T) {
	base, specs, _ := finishedJob(t, 1, okSpec)
	other, _, _ := finishedJob(t, 1, okSpec)
	if _, err := regrade(t, other, stricter(specs)); err != nil {
		t.Fatal(err)
	}
	if _, err := diff(base, other, 0); !isRefusal(err) || !strings.Contains(err.Error(), "a-ok") {
		t.Fatalf("graded by different specs: %v", err)
	}
	if _, err := regrade(t, other, specs); err != nil {
		t.Fatal(err)
	}
	got, err := diff(base, other, 0)
	if err != nil || got.BaseSource != "result.json" || got.Source != "regrades/2" || len(got.Regressions) != 0 {
		t.Fatalf("the latest regrade: %v %+v", err, got)
	}
	if _, err := regrade(t, base, stricter(specs)); err != nil {
		t.Fatal(err)
	}
	// regrades/1: the base has one graded by the stricter spec, and so has the other.
	got, err = diff(base, other, 1)
	if err != nil || got.BaseSource != "regrades/1" || got.Source != "regrades/1" {
		t.Fatalf("%v %+v", err, got)
	}
	// Only the other has a regrade 2; the base takes its default, regrades/1, graded by another spec.
	if _, err := diff(base, other, 2); !isRefusal(err) {
		t.Errorf("%v", err)
	}
	if _, err := diff(base, other, 9); !isRefusal(err) || !strings.Contains(err.Error(), "regrades/9") {
		t.Errorf("a regrade neither side has: %v", err)
	}
}

// loseTrial makes a trial of the job one that never ran, and loseResult one that is UNKNOWN.
func loseTrial(t *testing.T, dir, spec string) {
	t.Helper()
	if err := os.RemoveAll(trialDir(t, dir, spec)); err != nil {
		t.Fatal(err)
	}
}

func loseResult(t *testing.T, dir, spec string) string {
	t.Helper()
	trial := trialDir(t, dir, spec)
	for _, f := range []string{"attempt.json", "trajectory.json", "scores.json", "evidence.json"} {
		if err := os.Remove(filepath.Join(trial, "attempt-1", f)); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Base(trial)
}

func TestDiffRefusesAJobThatIsNotComplete(t *testing.T) {
	whole, specs, _ := finishedJob(t, 1, okSpec, effSpec)
	partial, _, _ := finishedJob(t, 1, okSpec, effSpec)
	loseTrial(t, partial, "b-eff")
	if _, err := regrade(t, partial, specs); err != nil {
		t.Fatal(err)
	}
	// On either side, and also when both lack the same: nothing says what the missing run would be.
	for _, pair := range [][2]string{{whole, partial}, {partial, whole}, {partial, partial}} {
		if _, err := diff(pair[0], pair[1], 0); !isRefusal(err) || !strings.Contains(err.Error(), "b-eff") || strings.Contains(err.Error(), "a-ok") {
			t.Errorf("want a refusal naming b-eff only, got %v", err)
		}
	}
	// A report that lacks the spec altogether.
	lacking, _, _ := finishedJob(t, 1, okSpec, effSpec)
	rewriteJSON(t, filepath.Join(lacking, "result.json"), func(m map[string]any) { m["specs"] = m["specs"].([]any)[:1] })
	if _, err := diff(whole, lacking, 0); !isRefusal(err) || !strings.Contains(err.Error(), "b-eff") {
		t.Errorf("a spec missing: %v", err)
	}
}

func TestDiffNamesTheUnknownTrialsAndTheirSide(t *testing.T) {
	whole, specs, _ := finishedJob(t, 1, okSpec, effSpec)
	other, _, _ := finishedJob(t, 1, okSpec, effSpec)
	trial := loseResult(t, other, "b-eff")
	if _, err := regrade(t, other, specs); err != nil {
		t.Fatal(err)
	}
	got, err := diff(whole, other, 0)
	if err != nil || len(got.Unknown) != 1 || !strings.Contains(got.Unknown[0], "compared") || !strings.Contains(got.Unknown[0], trial) || !strings.Contains(got.Unknown[0], "b-eff") {
		t.Fatalf("%v %+v", err, got)
	}
	got, err = diff(other, whole, 0)
	if err != nil || len(got.Unknown) != 1 || !strings.Contains(got.Unknown[0], "base") {
		t.Fatalf("%v %+v", err, got)
	}
	if got, err = diff(other, other, 0); err != nil || len(got.Unknown) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
}
