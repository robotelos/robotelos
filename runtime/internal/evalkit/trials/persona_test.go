// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

// personaJob is a job of okSpec played with the persona of that tone, read from path.
func personaJob(t *testing.T, dir string, tg e2e.Target, tone, path string) (trials.Config, e2e.PersonaRef) {
	t.Helper()
	p := &controlplanev1.PersonaSpec{Name: "Hurried", Tone: tone}
	ref, err := e2e.PersonaRefOf(p)
	if err != nil {
		t.Fatal(err)
	}
	c := config(dir, loadSpecs(t, writeSpecs(t, okSpec)), tg, nil, 1, "sandbox")
	c.Options.Persona = func(evals.Spec) (*controlplanev1.PersonaSpec, error) { return p, nil }
	c.Job.Personas = map[string]trials.Persona{"a-ok": {Name: ref.Name, Path: path, Digest: ref.Digest}}
	return c, *ref
}

func personaOfReport(t *testing.T, r e2e.Report, want e2e.PersonaRef) {
	t.Helper()
	if got := runOf(t, r, "a-ok").Persona; got == nil || *got != want {
		t.Errorf("persona %+v, want %+v", got, want)
	}
}

func TestATrialKeepsItsPersonaThroughResumeAndRegrade(t *testing.T) {
	c, ref := personaJob(t, filepath.Join(t.TempDir(), "job"), startTarget(t), "Direct", "/a/p.json")
	report, err := trials.Start(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	personaOfReport(t, report, ref)
	if report, err = trials.Resume(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	personaOfReport(t, report, ref)
	got, err := regrade(t, c.Dir, c.Specs)
	if err != nil {
		t.Fatal(err)
	}
	personaOfReport(t, got.Report, ref)

	// An attempt without a result is UNKNOWN, and the job still says with which persona it was made.
	records, err := filepath.Glob(filepath.Join(c.Dir, "trials", "*", "attempt-1", "attempt.json"))
	if err != nil || len(records) != 1 {
		t.Fatalf("%v %v", records, err)
	}
	if err := os.Remove(records[0]); err != nil {
		t.Fatal(err)
	}
	if got, err = regrade(t, c.Dir, c.Specs); err != nil {
		t.Fatal(err)
	}
	if run := runOf(t, got.Report, "a-ok"); run.Verdict != evals.VerdictUnknown {
		t.Fatalf("%+v", run)
	}
	personaOfReport(t, got.Report, ref)
}

func TestResumeRefusesAChangedPersonaAndDiffAnotherOne(t *testing.T) {
	tg := startTarget(t)
	start := func(tone, path string) trials.Config {
		c, _ := personaJob(t, filepath.Join(t.TempDir(), "job"), tg, tone, path)
		if _, err := trials.Start(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	base := start("Direct", "/a/p.json")
	moved := base
	p := base.Job.Personas["a-ok"]
	p.Path = "/b/p.json"
	moved.Job.Personas = map[string]trials.Persona{"a-ok": p}
	if _, err := trials.Resume(t.Context(), moved); err != nil {
		t.Errorf("the path is not compared: %v", err)
	}
	changed, _ := personaJob(t, base.Dir, tg, "Polite", "/a/p.json")
	changed.Specs = base.Specs
	none := base
	none.Job.Personas = nil
	for name, c := range map[string]trials.Config{"changed": changed, "none": none} {
		if _, err := trials.Resume(t.Context(), c); !isRefusal(err) || !strings.Contains(err.Error(), "persona of spec a-ok") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := diff(base.Dir, start("Direct", "/b/p.json").Dir, 0); err != nil {
		t.Errorf("the same persona: %v", err)
	}
	plain := config(filepath.Join(t.TempDir(), "job"), base.Specs, tg, nil, 1, "sandbox")
	if _, err := trials.Start(t.Context(), plain); err != nil {
		t.Fatal(err)
	}
	for name, other := range map[string]string{"another": start("Polite", "/a/p.json").Dir, "none": plain.Dir} {
		if _, err := diff(base.Dir, other, 0); !isRefusal(err) || !strings.Contains(err.Error(), "persona of spec a-ok differs") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAJobWithoutPersonasSaysNothingOfThem(t *testing.T) {
	dir, _, _ := finishedJob(t, 1, okSpec)
	files, err := filepath.Glob(filepath.Join(dir, "trials", "*", "attempt-1", "trajectory.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("%v %v", files, err)
	}
	for _, f := range append(files, filepath.Join(dir, "job.json"), filepath.Join(dir, "result.json")) {
		raw, err := os.ReadFile(f)
		if err != nil || strings.Contains(string(raw), `"persona`) {
			t.Errorf("%s: %v\n%s", f, err, raw)
		}
	}
}
