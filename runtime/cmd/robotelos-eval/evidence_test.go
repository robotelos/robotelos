// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// A run against a live model is L3 evidence, and every run says whether it passed.
func TestEveryTargetWritesItsEvidenceLevelAndTheVerdictOfEveryRun(t *testing.T) {
	var ans atomic.Value
	ans.Store(chat)
	url := server(t, &ans)
	dir := t.TempDir()
	for target, data := range map[string]string{
		"interpreter": repo.Path(t, "runtime", "internal", "evalkit", "testdata", "interpreter.json"),
		"narrator":    repo.Path(t, "runtime", "internal", "evalkit", "testdata", "narrator.json"),
		"planner":     repo.Path(t, "runtime", "internal", "evalkit", "testdata", "planner.json"),
	} {
		out := filepath.Join(dir, target+".json")
		exec(t, target, "--url", url, "--model", "fake", "--data", data, "--set", "dev", "--out", out)
		raw, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		if !strings.Contains(string(raw), `"evidence": "L3"`) || !strings.Contains(string(raw), `"verdict":`) {
			t.Errorf("%s: the report must say L3 and carry a verdict per run:\n%.600s", target, raw)
		}
	}
}

func TestTheGraderReportsNameTechnicalErrorsAndUnrunnableRuns(t *testing.T) {
	var ans atomic.Value
	ans.Store("not json at all")
	url := server(t, &ans)
	_, out := exec(t, "narrator", "--url", url, "--model", "fake", "--data", repo.Path(t, "runtime", "internal", "evalkit", "testdata", "narrator.json"), "--set", "dev")
	if !strings.Contains(out, "technical errors") && !strings.Contains(out, "unusable") {
		t.Errorf("%s", out)
	}
}
