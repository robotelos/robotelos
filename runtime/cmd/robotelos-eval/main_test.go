// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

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

	"github.com/robotelos/robotelos/internal/repo"
)

const (
	chat = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`
	work = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"x"}]}`
)

// server answers every request with the current answer.
func server(t *testing.T, answer *atomic.Value) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": answer.Load().(string)}})
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func exec(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(context.Background(), args, &out, &errb)
	return code, out.String() + errb.String()
}

func TestARunWritesAReportAndAgainstItsBaselineANewRunPassesOrFails(t *testing.T) {
	var ans atomic.Value
	ans.Store(chat)
	url := server(t, &ans)
	dir := t.TempDir()
	base := filepath.Join(dir, "base.json")
	common := []string{"interpreter", "--url", url, "--model", "fake", "--data", repo.Path(t, "runtime", "internal", "evalkit", "testdata", "interpreter.json"), "--set", "dev"}

	code, out := exec(t, append(common, "--out", base)...)
	if code != 0 || !strings.Contains(out, "exact") || !strings.Contains(out, "work decision") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if st, err := os.Stat(base); err != nil || st.Size() == 0 {
		t.Fatalf("the report was not written: %v", err)
	}

	if code, out = exec(t, append(common, "--baseline", base)...); code != 0 {
		t.Errorf("the same model against its own baseline must pass, exit %d:\n%s", code, out)
	}

	ans.Store(work) // the model now invents work for every turn
	code, out = exec(t, append(common, "--baseline", base)...)
	if code != 1 || !strings.Contains(out, "false work") {
		t.Errorf("a worse model must fail against the baseline with exit 1 and say why, exit %d:\n%s", code, out)
	}
	// A tolerance this wide lets it pass.
	if code, out = exec(t, append(common, "--baseline", base, "--tol-exact", "1", "--tol-false-work", "999", "--tol-missed-work", "999", "--tol-unusable", "999")...); code != 0 {
		t.Errorf("within tolerance, exit %d:\n%s", code, out)
	}
}

const (
	cleanMessage = `{"text":"Done, your reminder is set.","asserts":[{"kind":"GOAL_ACHIEVED","fact":"f2"}]}`
	leakMessage  = `{"text":"Done. The reminder id is rem_83b6e7eb6232d034.","asserts":[{"kind":"GOAL_ACHIEVED","fact":"f2"}]}`
)

// The narrator target counts what a guardrail would have caught, writes the report, and fails
// against its baseline when the model starts to leak.
func TestTheNarratorTargetCountsLeaksAndFailsAgainstItsBaseline(t *testing.T) {
	var ans atomic.Value
	ans.Store(cleanMessage)
	url := server(t, &ans)
	base := filepath.Join(t.TempDir(), "base.json")
	common := []string{"narrator", "--url", url, "--model", "fake", "--data", repo.Path(t, "runtime", "internal", "evalkit", "testdata", "narrator.json"), "--set", "dev"}

	code, out := exec(t, append(common, "--out", base)...)
	if code != 0 || !strings.Contains(out, "no-internal-id") || !strings.Contains(out, "unusable") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if code, out = exec(t, append(common, "--baseline", base)...); code != 0 {
		t.Errorf("the same model against its own baseline must pass, exit %d:\n%s", code, out)
	}
	ans.Store(leakMessage)
	code, out = exec(t, append(common, "--baseline", base)...)
	if code != 1 || !strings.Contains(out, "no-internal-id") {
		t.Errorf("a model that leaks must fail against the baseline, exit %d:\n%s", code, out)
	}
	if code, _ = exec(t, "narrator", "--url", url, "--model", "fake", "--data", "nope.json"); code != 2 {
		t.Errorf("an unreadable dataset is a usage error, exit %d", code)
	}
}

const (
	// The model answers in the wrapper the schema asks for.
	askAnswer  = `{"answer":{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"reminder.create","field":"at"}],"questions":["When?"]}}`
	planAnswer = `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind"},"steps":[{"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-18T09:00:00"}}]}}`
)

// The planner target counts mistakes by stage, writes the report, and fails against its
// baseline when the model starts to invent values.
func TestThePlannerTargetCountsStagesAndFailsAgainstItsBaseline(t *testing.T) {
	var ans atomic.Value
	ans.Store(askAnswer)
	url := server(t, &ans)
	base := filepath.Join(t.TempDir(), "base.json")
	common := []string{"planner", "--url", url, "--model", "fake", "--data", repo.Path(t, "runtime", "internal", "evalkit", "testdata", "planner.json"), "--set", "dev"}

	code, out := exec(t, append(common, "--out", base)...)
	if code != 0 || !strings.Contains(out, "no-invented-value") || !strings.Contains(out, "right-dates") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if code, out = exec(t, append(common, "--baseline", base)...); code != 0 {
		t.Errorf("the same model against its own baseline must pass, exit %d:\n%s", code, out)
	}
	ans.Store(planAnswer) // now it plans for every request, also where a value is missing
	code, out = exec(t, append(common, "--baseline", base)...)
	if code != 1 || !strings.Contains(out, "no-invented-value") {
		t.Errorf("a model that invents values must fail against the baseline, exit %d:\n%s", code, out)
	}
	if code, _ = exec(t, "planner", "--url", url, "--model", "fake", "--data", "nope.json"); code != 2 {
		t.Errorf("an unreadable dataset is a usage error, exit %d", code)
	}
}

func TestUsageMistakesAreExitCodeTwo(t *testing.T) {
	for name, args := range map[string][]string{
		"no target":          {},
		"unknown target":     {"judge"},
		"planner no model":   {"planner", "--url", "http://x"},
		"narrator no model":  {"narrator", "--url", "http://x"},
		"no model":           {"interpreter", "--url", "http://x"},
		"no address":         {"interpreter", "--model", "m"},
		"unreadable dataset": {"interpreter", "--url", "http://x", "--model", "m", "--data", "nope.json"},
		"unreadable prompt":  {"interpreter", "--url", "http://x", "--model", "m", "--data", repo.Path(t, "runtime", "internal", "evalkit", "testdata", "interpreter.json"), "--prompt-file", "nope.md"},
		"unknown set":        {"interpreter", "--url", "http://x", "--model", "m", "--data", repo.Path(t, "runtime", "internal", "evalkit", "testdata", "interpreter.json"), "--set", "all"},
	} {
		if code, out := exec(t, args...); code != 2 {
			t.Errorf("%s: exit %d, want 2:\n%s", name, code, out)
		}
	}
}
