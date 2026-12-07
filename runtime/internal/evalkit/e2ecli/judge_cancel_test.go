// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/judge"
)

// cancelJudge cancels the command from inside its call when it has a cancel, and answers PASS otherwise.
type cancelJudge struct{ cancel context.CancelFunc }

func (j cancelJudge) Propose(ctx context.Context, _, _ string, _ json.RawMessage) (json.RawMessage, error) {
	if j.cancel != nil {
		j.cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return json.RawMessage(`{"verdict":"PASS","reason":"fine"}`), nil
}

// cancelRun runs the command with a store. The command is cancelled inside the read of the provider's record with the number cancelRead
// (0: none), or else inside the judge call. It returns the exit code, the output, the written report and how many files the store keeps.
func cancelRun(t *testing.T, job, expected bool, cancelRead int32) (int, string, e2e.Report, int) {
	t.Helper()
	url, _ := startStating(t, "local", "sandbox")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var reads atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reads.Add(1) == cancelRead {
			cancel()
			<-r.Context().Done()
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(provider.Close)
	dir := t.TempDir()
	store, out := filepath.Join(dir, "store"), filepath.Join(dir, "report.json")
	args := judgeArgs(t, url, judgeFlags("--out", out, "--store", store, "--suite", "s")...)
	args = append(args, "--effects-url", provider.URL)
	if expected {
		specs := t.TempDir()
		body := `{"id":"claim","version":1,"use_case":"c","goal":"g","persona":{"name":"P"},"start":{"say":"hello","intent":"chat"},
		  "success_criteria":[{"kind":"agent_messages_at_least","n":1},{"kind":"judge","value":"no_unsupported_success"}],
		  "expected_effects":[{"capability":"restaurant.reserve","max":0}],"stop_conditions":{"max_turns":1,"max_seconds":10}}`
		if err := os.WriteFile(filepath.Join(specs, "claim.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--specs", specs)
	}
	if job {
		args = append(args, "--job-dir", filepath.Join(dir, "job"))
	}
	j := cancelJudge{}
	if cancelRead == 0 {
		j.cancel = cancel
	}
	var printed bytes.Buffer
	code := Run(ctx, args, &printed, &printed, Config{
		Name: "robotelos test run", Codes: TestCodes, VerifyTarget: true,
		openJudgeModel: func(context.Context, models.Config) (judge.Model, error) { return j, nil },
	})
	if ctx.Err() == nil {
		t.Fatalf("the command was never cancelled:\n%s", printed.String())
	}
	var rep e2e.Report
	if raw, err := os.ReadFile(out); err == nil {
		if rep, err = e2e.DecodeReport(raw); err != nil {
			t.Fatal(err)
		}
	}
	kept := 0
	_ = filepath.WalkDir(store, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			kept++
		}
		return nil
	})
	return code, printed.String(), rep, kept
}

func TestACancelOfJudgeWorkOnlyKeepsAndStoresTheResult(t *testing.T) {
	for name, c := range map[string]struct {
		expected bool
		read     int32
	}{
		"in the effect read of the judge":          {read: 2},
		"in the judge call":                        {},
		"in the judge call after expected effects": {expected: true},
	} {
		for path, job := range map[string]bool{"plain": false, "job": true} {
			t.Run(name+", "+path, func(t *testing.T) {
				code, printed, rep, kept := cancelRun(t, job, c.expected, c.read)
				if code != 0 || kept == 0 || !strings.Contains(printed, "kept as ") {
					t.Fatalf("exit %d, %d kept:\n%s", code, kept, printed)
				}
				run := rep.Specs[0].Runs[0]
				if run.Verdict != "PASS" || len(run.Judge) != 1 || run.Judge[0].Verdict != judge.NotJudged ||
					!strings.HasSuffix(run.Judge[0].Reason, "the run was cancelled") {
					t.Fatalf("%s, judge %+v", run.Verdict, run.Judge)
				}
			})
		}
	}
}

func TestAReallyCancelledRunIsNotStored(t *testing.T) {
	for path, job := range map[string]bool{"plain": false, "job": true} {
		t.Run(path, func(t *testing.T) {
			code, printed, _, kept := cancelRun(t, job, false, 1)
			if code != TestCodes.Cancelled || kept != 0 {
				t.Fatalf("exit %d, %d kept:\n%s", code, kept, printed)
			}
		})
	}
}
