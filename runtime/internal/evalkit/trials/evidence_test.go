// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

func rewriteJSON(t *testing.T, path string, edit func(map[string]any)) {
	t.Helper()
	var m map[string]any
	readJSON(t, path, &m)
	edit(m)
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Each new attempt keeps what its grading read, covered by the digest of attempt.json, and grading it
// again from the files gives the verdict that was stored.
func TestANewAttemptStoresTheEvidenceItsGradingReadAndRegradingItGivesTheStoredVerdict(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, okSpec, effSpec))
	tg := startTarget(t)
	f := newFeed(t)
	rep, err := trials.Start(t.Context(), config(dir, specs, tg, f, 1, "sandbox"))
	if err != nil || rep.Metrics.Passed != 2 {
		t.Fatalf("%v %+v", err, rep.Metrics)
	}
	for _, s := range specs {
		attempt := filepath.Join(trialDir(t, dir, s.ID), "attempt-1")
		var rec trials.AttemptRecord
		readJSON(t, filepath.Join(attempt, "attempt.json"), &rec)
		if rec.Files["evidence.json"] == "" || !exists(filepath.Join(attempt, "evidence.json")) {
			t.Fatalf("%s: evidence.json is not covered by attempt.json: %v", s.ID, rec.Files)
		}
		ev, ok, err := trials.ReadEvidence(attempt)
		if err != nil || !ok || !ev.Graded || ev.Input == nil || !ev.Input.Facts.Read {
			t.Fatalf("%s: %v %v %+v", s.ID, err, ok, ev)
		}
		if s.ID == "b-eff" && (!ev.Input.Effects.Read || ev.Input.Effects.Owned == nil) {
			t.Errorf("the provider's record was read and held no effect of the run: %+v", ev.Input.Effects)
		}
		var tr trials.Trajectory
		readJSON(t, filepath.Join(attempt, "trajectory.json"), &tr)
		in := *ev.Input
		in.Transcript = tr.Transcript
		if g := e2e.Grade(s, in); g.Verdict != rec.Verdict || g.Verdict != evals.VerdictPass {
			t.Errorf("%s: graded again %v, stored %v", s.ID, g.Verdict, rec.Verdict)
		}
		raw, _ := os.ReadFile(filepath.Join(attempt, "evidence.json"))
		if strings.Contains(string(raw), token) {
			t.Errorf("%s: the token is in evidence.json", s.ID)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "result.json"))
	if err != nil || strings.Contains(string(raw), "evidence") || strings.Contains(string(raw), `"graded"`) {
		t.Errorf("the evidence is not part of result.json: %v", err)
	}
	var job trials.Job
	readJSON(t, filepath.Join(dir, "job.json"), &job)
	for _, s := range specs {
		if job.Driving[s.ID] != e2e.DrivingDigest(s) || !strings.HasPrefix(job.Driving[s.ID], "d1:") {
			t.Errorf("driving digest of %s: %q", s.ID, job.Driving[s.ID])
		}
	}
	// It is not part of the spec digest the plan and resume compare.
	plan, _ := trials.ReadPlan(dir)
	for _, p := range plan.Trials {
		if strings.HasPrefix(p.SpecDigest, "d1:") {
			t.Errorf("the plan carries the driving digest: %+v", p)
		}
	}
}

// An attempt of slice S3a has no evidence.json: it still loads, resume leaves it alone and reads no
// evidence from it.
func TestAnAttemptWithoutEvidenceAndAJobWithoutDrivingDigestsStillLoadAndResume(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, okSpec, effSpec))
	tg := startTarget(t)
	f := newFeed(t)
	first, err := trials.Start(t.Context(), config(dir, specs, tg, f, 1, "sandbox"))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range attemptDirs(t, dir) {
		if err := os.Remove(filepath.Join(a, "evidence.json")); err != nil {
			t.Fatal(err)
		}
		rewriteJSON(t, filepath.Join(a, "attempt.json"), func(m map[string]any) { delete(m["files"].(map[string]any), "evidence.json") })
	}
	rewriteJSON(t, filepath.Join(dir, "job.json"), func(m map[string]any) { delete(m, "driving_digests") })
	before, reqs := snapshot(t, dir), f.reqs.Load()
	again, err := trials.Resume(t.Context(), config(dir, specs, tg, f, 1, "sandbox"))
	if err != nil || f.reqs.Load() != reqs || !reflect.DeepEqual(again.Metrics, first.Metrics) {
		t.Fatalf("%v requests %d -> %d", err, reqs, f.reqs.Load())
	}
	if !reflect.DeepEqual(before, snapshot(t, dir)) {
		t.Error("a resume of a finished S3a job changes nothing")
	}
	if _, ok, err := trials.ReadEvidence(okAttempt(t, dir)); err != nil || ok {
		t.Errorf("an attempt without evidence has none: %v %v", ok, err)
	}
}

// A tampered evidence.json is caught like any other file of the attempt.
func TestATamperedEvidenceFileIsDetected(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, okSpec))
	tg := startTarget(t)
	if _, err := trials.Start(t.Context(), config(dir, specs, tg, nil, 1, "sandbox")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(okAttempt(t, dir), "evidence.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := trials.Resume(t.Context(), config(dir, specs, tg, nil, 1, "sandbox")); !isRefusal(err) {
		t.Errorf("a changed evidence.json: %v", err)
	}
}
