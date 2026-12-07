// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/judge"
)

// matrixJudgeArgs is a job of one spec with a judge criterion over the personas as-written, Polite one and Rude.
func matrixJudgeArgs(t *testing.T, url, dir string) []string {
	t.Helper()
	files := t.TempDir()
	polite := writeFile(t, filepath.Join(files, "polite.json"), `{"name":"Polite one","tone":"Polite"}`)
	rude := writeFile(t, filepath.Join(files, "rude.json"), `{"name":"Rude","tone":"Aggressive"}`)
	return judgeArgs(t, url, judgeFlags("--job-dir", dir, "--persona", "as-written,"+polite+","+rude)...)
}

func checkJudgedCells(t *testing.T, path string, k int) {
	t.Helper()
	r := reportOf(t, path)
	var cells []string
	for _, s := range r.Specs {
		cells = append(cells, s.ID+"/"+s.Persona)
		if len(s.Runs) != k {
			t.Errorf("%s [%s]: %d runs, want %d", s.ID, s.Persona, len(s.Runs), k)
		}
		for i, run := range s.Runs {
			if len(run.Judge) != 1 || run.Judge[0].Verdict != judge.Fail || run.Judge[0].Model != "qwen3:8b" {
				t.Errorf("%s [%s] run %d: judge %+v", s.ID, s.Persona, i+1, run.Judge)
			}
		}
	}
	if want := []string{"claim/as-written", "claim/Polite one", "claim/Rude"}; !slices.Equal(cells, want) || len(r.Rows) != 3 {
		t.Errorf("cells %v, %d rows", cells, len(r.Rows))
	}
}

func TestAMatrixJobIsJudgedInEveryCellAndResumeKeepsTheJudge(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	f := &fakeJudge{}
	dir := filepath.Join(t.TempDir(), "job")
	code, printed := f.run(append(matrixJudgeArgs(t, url, dir), "--k", "2")...)
	if code != 0 || f.calls != 6 || strings.Count(printed, "judge (advisory)") != 6 {
		t.Fatalf("exit %d, %d calls:\n%s", code, f.calls, printed)
	}
	result := filepath.Join(dir, "result.json")
	checkJudgedCells(t, result, 2)
	if job := jobOf(t, dir); job.JudgeModel != "qwen3:8b" || job.JudgeURL != judgeAddress || len(job.Matrix) != 3 {
		t.Fatalf("job: %q %q, %d personas", job.JudgeModel, job.JudgeURL, len(job.Matrix))
	}
	plan := planOf(t, dir)
	for _, p := range []planRow{plan[1], plan[3], plan[5]} {
		if err := os.RemoveAll(filepath.Join(dir, "trials", p.ID)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(result); err != nil {
		t.Fatal(err)
	}
	// Neither the flags nor the environment name the judge: the job does.
	code, printed = f.resume(dir)
	if code != 0 || f.calls != 9 {
		t.Fatalf("resume: exit %d, %d calls:\n%s", code, f.calls, printed)
	}
	if last := f.opened[len(f.opened)-1]; last.Planner.Name != "qwen3:8b" || last.OllamaURL != judgeAddress {
		t.Errorf("opened %+v", last)
	}
	checkJudgedCells(t, result, 2)
}

// cancelAtJudge cancels the command from inside the judge call with the number at, and answers PASS to the calls before it.
type cancelAtJudge struct {
	calls  atomic.Int32
	at     int32
	cancel context.CancelFunc
}

func (j *cancelAtJudge) Propose(ctx context.Context, _, _ string, _ json.RawMessage) (json.RawMessage, error) {
	if j.calls.Add(1) == j.at {
		j.cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return json.RawMessage(`{"verdict":"PASS","reason":"fine"}`), nil
}

func TestACancelOfJudgeWorkInAMatrixKeepsTheResults(t *testing.T) {
	for name, c := range map[string]struct {
		at   int32
		want int
	}{
		// Every run was made: the cancel cut judge work only.
		"in the last judge call": {at: 3, want: 0},
		// Two cells were not made: the job is cancelled, and the finished run stays.
		"in the first judge call": {at: 1, want: TestCodes.Cancelled},
	} {
		t.Run(name, func(t *testing.T) {
			url, _ := startStating(t, "local", "sandbox")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			j := &cancelAtJudge{at: c.at, cancel: cancel}
			dir := filepath.Join(t.TempDir(), "job")
			out := filepath.Join(t.TempDir(), "report.json")
			var printed bytes.Buffer
			code := Run(ctx, append(matrixJudgeArgs(t, url, dir), "--out", out), &printed, &printed, Config{
				Name: "robotelos test run", Codes: TestCodes, VerifyTarget: true,
				openJudgeModel: func(context.Context, models.Config) (judge.Model, error) { return j, nil },
			})
			if ctx.Err() == nil || code != c.want {
				t.Fatalf("exit %d, want %d:\n%s", code, c.want, printed.String())
			}
			for _, path := range []string{out, filepath.Join(dir, "result.json")} {
				r := reportOf(t, path)
				if len(r.Specs) != 3 || len(r.Rows) != 3 {
					t.Fatalf("%d cells, %d rows", len(r.Specs), len(r.Rows))
				}
				for i, s := range r.Specs {
					if i >= int(c.at) { // not made: no run, or one that stays UNKNOWN
						if len(s.Runs) > 0 && s.Runs[0].Verdict != evals.VerdictUnknown {
							t.Errorf("cell %d: %+v", i, s.Runs)
						}
						continue
					}
					if len(s.Runs) != 1 || s.Runs[0].Verdict != evals.VerdictPass || len(s.Runs[0].Judge) != 1 {
						t.Fatalf("cell %d: %+v", i, s.Runs)
					}
					got := s.Runs[0].Judge[0]
					if cancelled := i == int(c.at)-1; cancelled != (got.Verdict == judge.NotJudged) ||
						cancelled && !strings.HasSuffix(got.Reason, "the run was cancelled") {
						t.Errorf("cell %d: judge %+v", i, got)
					}
				}
				if r.Rows[0].Passed != 1 || r.Rows[0].Graded != 1 {
					t.Errorf("row 0: %+v", r.Rows[0])
				}
			}
		})
	}
}
