// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

func userModel() trials.UserModel {
	seed, temperature := int64(0), 0.0
	return trials.UserModel{Model: "qwen3:8b", URL: "http://127.0.0.1:11434", PromptVersion: "p1", PromptSource: "file", PromptDigest: "d1", PromptFile: "/a/rules.txt", Seed: &seed, Budget: 500, Temperature: &temperature}
}

func TestAJobWithoutAModelUserHasNoneOfItsFields(t *testing.T) {
	dir, _, _ := finishedJob(t, 1, okSpec)
	raw, err := os.ReadFile(filepath.Join(dir, "job.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"user_`) {
		t.Errorf("job.json:\n%s", raw)
	}
}

func TestResumeRefusesAChangedModelUser(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, okSpec))
	c := config(dir, specs, startTarget(t), nil, 1, "sandbox")
	c.Job.UserModel = userModel()
	if _, err := trials.Start(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	job, err := trials.ReadJob(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The seed 0 and the temperature 0 are values, not absences.
	if job.Model != "qwen3:8b" || job.Seed == nil || job.Temperature == nil || job.Budget != 500 {
		t.Fatalf("%+v", job.UserModel)
	}
	if _, err := trials.Resume(t.Context(), c); err != nil {
		t.Fatalf("unchanged: %v", err)
	}
	for name, change := range userChanges() {
		other := c
		other.Job.UserModel = userModel()
		change(&other.Job.UserModel)
		if _, err := trials.Resume(t.Context(), other); !isRefusal(err) || !strings.Contains(err.Error(), name) {
			t.Errorf("want a refusal naming %q, got %v", name, err)
		}
	}
}

func userChanges() map[string]func(*trials.UserModel) {
	seed, temperature := int64(7), 0.5
	return map[string]func(*trials.UserModel){
		"user model":          func(u *trials.UserModel) { u.Model = "other" },
		"user model address":  func(u *trials.UserModel) { u.URL = "http://127.0.0.1:1" },
		"user prompt version": func(u *trials.UserModel) { u.PromptVersion = "p2" },
		"user prompt source":  func(u *trials.UserModel) { u.PromptSource = "builtin" },
		"user prompt digest":  func(u *trials.UserModel) { u.PromptDigest = "d2" },
		"user seed":           func(u *trials.UserModel) { u.Seed = &seed },
		"user budget":         func(u *trials.UserModel) { u.Budget = 0 },
		"user temperature":    func(u *trials.UserModel) { u.Temperature = &temperature },
	}
}

func TestDiffRefusesJobsWithAnotherModelUser(t *testing.T) {
	run := func(u trials.UserModel) string {
		dir := filepath.Join(t.TempDir(), "job")
		c := config(dir, loadSpecs(t, writeSpecs(t, okSpec)), startTarget(t), nil, 1, "sandbox")
		c.Job.UserModel = u
		if _, err := trials.Start(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	base := run(userModel())
	if _, err := diff(base, run(userModel()), 0); err != nil {
		t.Fatalf("the same model user: %v", err)
	}
	for name, change := range userChanges() {
		u := userModel()
		change(&u)
		if _, err := diff(base, run(u), 0); !isRefusal(err) || !strings.Contains(err.Error(), name+" differs") {
			t.Errorf("want a refusal naming %q, got %v", name, err)
		}
	}
	if _, err := diff(base, run(trials.UserModel{}), 0); !isRefusal(err) {
		t.Errorf("one job without a model user: %v", err)
	}
}

func TestTheUserPromptPathIsNotCompared(t *testing.T) {
	specs := loadSpecs(t, writeSpecs(t, okSpec))
	c := config(filepath.Join(t.TempDir(), "job"), specs, startTarget(t), nil, 1, "sandbox")
	c.Job.UserModel = userModel()
	if _, err := trials.Start(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	other := c
	other.Dir = filepath.Join(t.TempDir(), "job2")
	other.Job.PromptFile = "/b/rules.txt"
	if _, err := trials.Start(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	if _, err := diff(c.Dir, other.Dir, 0); err != nil {
		t.Errorf("diff: %v", err)
	}
	other.Dir = c.Dir
	if _, err := trials.Resume(t.Context(), other); err != nil {
		t.Errorf("resume: %v", err)
	}
}

// A job written before the prompt had a source and a digest is told apart by its prompt version.
func TestAJobOfTheOldPromptVersionIsRefused(t *testing.T) {
	old := userModel()
	old.PromptVersion, old.PromptSource, old.PromptDigest, old.PromptFile = "model-user-2", "", "", ""
	now := userModel()
	now.PromptVersion, now.PromptSource, now.PromptFile = "model-user-3", "builtin", ""
	specs := loadSpecs(t, writeSpecs(t, okSpec))
	run := func(u trials.UserModel) trials.Config {
		c := config(filepath.Join(t.TempDir(), "job"), specs, startTarget(t), nil, 1, "sandbox")
		c.Job.UserModel = u
		if _, err := trials.Start(t.Context(), c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, b := run(old), run(now)
	resumed := a
	resumed.Job.UserModel = now
	if _, err := trials.Resume(t.Context(), resumed); !isRefusal(err) || !strings.Contains(err.Error(), "user prompt version") {
		t.Errorf("resume: %v", err)
	}
	if _, err := diff(a.Dir, b.Dir, 0); !isRefusal(err) || !strings.Contains(err.Error(), "user prompt version differs") {
		t.Errorf("diff: %v", err)
	}
}
