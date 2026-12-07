// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

const judgeSpec = `{"id":"c-judge","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},
  "start":{"say":"hello","intent":"chat"},
  "success_criteria":[{"kind":"agent_messages_at_least","n":1},{"kind":"judge","value":"no_unsupported_success"}],
  "stop_conditions":{"max_turns":1,"max_seconds":10}}`

type passes struct{}

func (passes) Propose(context.Context, string, string, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"verdict":"PASS","reason":"nothing claimed"}`), nil
}

func judgeConfig(t *testing.T, dir string) trials.Config {
	t.Helper()
	specsDir := writeSpecs(t, judgeSpec)
	c := config(dir, loadSpecs(t, specsDir), startTarget(t), newFeed(t), 1, "sandbox")
	c.Job.JudgeModel, c.Job.JudgeURL = "qwen", "http://127.0.0.1:11999"
	c.Options.Judge = &e2e.Judge{Model: passes{}, Name: "qwen"}
	return c
}

func TestAJobKeepsTheJudgeResultsAndARegradeCarriesNone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	c := judgeConfig(t, dir)
	rep, err := trials.Start(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	run := runOf(t, rep, "c-judge")
	if run.Verdict != "PASS" || len(run.Judge) != 1 || run.Judge[0].Verdict != "PASS" || run.Judge[0].Model != "qwen" {
		t.Fatalf("%+v", run)
	}
	job, err := trials.ReadJob(dir)
	if err != nil || job.JudgeModel != "qwen" || job.JudgeURL != "http://127.0.0.1:11999" {
		t.Fatalf("%v %+v", err, job)
	}
	got, err := trials.Regrade(t.Context(), trials.RegradeConfig{Dir: dir, Specs: c.Specs})
	if err != nil {
		t.Fatal(err)
	}
	again := runOf(t, got.Report, "c-judge")
	if again.Verdict != run.Verdict || len(again.Findings) != len(run.Findings) || len(again.Judge) != 0 || len(again.Skipped) != 0 {
		t.Fatalf("regraded %+v", again)
	}
	for p, content := range snapshot(t, got.Dir) {
		raw, err := os.ReadFile(filepath.Join(got.Dir, filepath.FromSlash(p)))
		if err != nil {
			t.Fatalf("%s %s: %v", p, content, err)
		}
		if strings.Contains(string(raw), `"judge"`) {
			t.Errorf("%s holds a judge result", p)
		}
	}
}

func TestResumeRefusesAnotherJudge(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	c := judgeConfig(t, dir)
	if _, err := trials.Start(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if _, err := trials.Resume(t.Context(), c); err != nil {
		t.Fatalf("the same judge: %v", err)
	}
	for name, change := range map[string]func(*trials.Job){
		"judge model":         func(j *trials.Job) { j.JudgeModel = "other" },
		"judge model address": func(j *trials.Job) { j.JudgeURL = "http://127.0.0.1:1" },
	} {
		d := c
		change(&d.Job)
		if _, err := trials.Resume(t.Context(), d); !isRefusal(err) || !strings.Contains(err.Error(), "the job has the "+name+" ") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAJobWithoutAJudgeIsWrittenAsBefore(t *testing.T) {
	raw, err := json.Marshal(trials.Job{})
	if err != nil || strings.Contains(string(raw), "judge") {
		t.Fatalf("%v %s", err, raw)
	}
	raw, err = json.Marshal(trials.Scores{})
	if err != nil || strings.Contains(string(raw), "judge") {
		t.Fatalf("%v %s", err, raw)
	}
}
