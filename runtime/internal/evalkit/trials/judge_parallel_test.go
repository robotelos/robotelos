// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials_test

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

const notAttributable = "runs were under way in parallel and a new effect cannot be attributed to one conversation: the effect or the run names no conversation id"

// A job counts the trials it actually runs: two in parallel cannot attribute an effect that names no conversation, the one unfinished
// trial of a resume can.
func TestAJobCountsTheTrialsItRunsInParallelForTheJudge(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	f := newFeed(t)
	var empty atomic.Int32
	empty.Store(2) // the reads before the conversations
	f.setOnRequest(func(n int32) {
		if n > empty.Load() {
			f.setBody(`[{"capability":"c","idempotency_key":"k","input":{}}]`)
		} else {
			f.setBody(`[]`)
		}
	})
	c := config(dir, loadSpecs(t, writeSpecs(t, judgeSpec)), startTarget(t), f, 2, "sandbox")
	c.Job.JudgeModel, c.Job.JudgeURL = "qwen", "http://127.0.0.1:11999"
	c.Options.Judge = &e2e.Judge{Model: passes{}, Name: "qwen"}
	c.Options.Parallel = 2
	rep, err := trials.Start(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Specs[0].Runs) != 2 {
		t.Fatalf("%+v", rep.Specs[0].Runs)
	}
	for _, run := range rep.Specs[0].Runs {
		if run.Verdict != "PASS" || len(run.Judge) != 1 || run.Judge[0].Verdict != "NOT_JUDGED" || run.Judge[0].Reason != notAttributable {
			t.Errorf("two trials at once: %s %+v", run.Verdict, run.Judge)
		}
	}

	dirs := attemptDirs(t, dir)
	if len(dirs) != 2 {
		t.Fatalf("attempts %v", dirs)
	}
	again := dirs[1]
	if !filepath.IsAbs(again) {
		again = filepath.Join(dir, filepath.FromSlash(again))
	}
	if !exists(again) {
		t.Fatalf("no attempt directory %s", again)
	}
	if err := os.RemoveAll(again); err != nil {
		t.Fatal(err)
	}
	empty.Store(f.reqs.Load() + 1) // the read before the one conversation
	rep, err = trials.Resume(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	judgedRuns := 0
	for _, run := range rep.Specs[0].Runs {
		if len(run.Judge) == 1 && run.Judge[0].Verdict == "PASS" {
			judgedRuns++
		}
	}
	if len(rep.Specs[0].Runs) != 2 || judgedRuns != 1 {
		t.Errorf("one unfinished trial: %+v", rep.Specs[0].Runs)
	}
}
