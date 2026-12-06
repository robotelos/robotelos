// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// growing is an inspection whose key reaches the value only at the n-th read, as a question that is asked a moment after the first reply.
func growing(t *testing.T, key string, value, atRead int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var reads atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/inspect/conversations/{id}", func(w http.ResponseWriter, _ *http.Request) {
		n := int(reads.Add(1))
		counts := map[string]int{key: 0}
		if n >= atRead {
			counts[key] = value
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"counts": counts})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &reads
}

func stateBranchSpec(required bool) evals.Spec {
	s := spec("state-branch", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Branches = []evals.Branch{{
		ID: "answer", Required: required,
		When: evals.Condition{State: &evals.StateCondition{Key: "waits_input_open", AtLeast: 1}},
		Then: evals.Utterance{Say: "four", Intent: evals.IntentAnswer},
	}}
	return s
}

func said(r e2e.RunResult, text string) bool {
	for _, e := range r.Transcript {
		if e.Role == "user" && e.Text == text {
			return true
		}
	}
	return false
}

// The person answers when the question is open, not before: the run polls the inspection between turns until the state holds.
func TestABranchWaitsUntilTheInspectionShowsTheState(t *testing.T) {
	srv, reads := growing(t, "waits_input_open", 1, 3)
	r := runChecked(t, withInspect(target(t), srv.URL), []evals.Spec{stateBranchSpec(true)}, fast)
	run := r.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || !said(run, "four") {
		t.Fatalf("the branch fires once the question is open: %s %q %+v", run.Verdict, run.Error, run.Findings)
	}
	if n := reads.Load(); n < 3 {
		t.Errorf("the inspection was read %d times, the state held from the third read", n)
	}
}

// A branch that waits for a state and never gets it must not let the run pass: nothing was asked, so nothing that follows from the answer was
// tested. The run waits a bounded time and then reports the branch as not executed.
func TestAStateThatIsNeverReachedFailsTheRequiredBranch(t *testing.T) {
	srv, _ := growing(t, "waits_input_open", 1, 1_000_000)
	o := fast
	o.StateWait = 400 * time.Millisecond
	r := runChecked(t, withInspect(target(t), srv.URL), []evals.Spec{stateBranchSpec(true)}, o)
	run := r.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictFail || said(run, "four") {
		t.Fatalf("the person did not answer a question that was never asked, and the run does not pass: %s %+v", run.Verdict, run.Findings)
	}
	if !strings.Contains(findingDetails(run), `"answer"`) {
		t.Errorf("the finding names the branch: %+v", run.Findings)
	}
}

// Without the inspection the state cannot be known: the run says it cannot run, before it contacts anything.
func TestAStateConditionWithoutAnInspectionIsUnrunnable(t *testing.T) {
	unrunnable(t, unreachable, stateBranchSpec(true), e2e.Options{}, "InspectURL")
}
