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

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// inspection is a fake of GET /v1/inspect/conversations/{id}: it answers with the counts it is given
// and remembers who asked about which conversation.
type inspection struct {
	srv    *httptest.Server
	counts map[string]int
	calls  atomic.Int32
	tokens chan string
	ids    chan string
}

func newInspection(t *testing.T, counts map[string]int) *inspection {
	t.Helper()
	in := &inspection{counts: counts, tokens: make(chan string, 64), ids: make(chan string, 64)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/inspect/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		in.calls.Add(1)
		in.tokens <- r.Header.Get("Authorization")
		in.ids <- r.PathValue("id")
		_ = json.NewEncoder(w).Encode(map[string]any{"conversation": r.PathValue("id"), "counts": in.counts})
	})
	in.srv = httptest.NewServer(mux)
	t.Cleanup(in.srv.Close)
	return in
}

func withInspect(tg e2e.Target, url string) e2e.Target {
	tg.InspectURL = url
	return tg
}

// With the inspection, what only the inside can show is judged: a goal that is not there fails
// the run, one that is there passes it, and nothing is "not checked" any more.
func TestStateCriteriaAreJudgedWhenTheTargetCanBeInspected(t *testing.T) {
	tg := target(t)
	in := newInspection(t, map[string]int{"goals": 1, "reminders": 1, "runs": 1})
	good := spec("state-ok", "hello",
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"},
		evals.Criterion{Kind: evals.CritStateEquals, Key: "goals", Value: "1"},
		evals.Criterion{Kind: evals.CritStateEquals, Key: "reminders", Value: "1"})
	bad := spec("state-bad", "hello",
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"},
		evals.Criterion{Kind: evals.CritStateEquals, Key: "reminders", Value: "2"})
	unknown := spec("state-unknown", "hello", evals.Criterion{Kind: evals.CritStateEquals, Key: "nonsense", Value: "1"})

	r := runChecked(t, withInspect(tg, in.srv.URL), []evals.Spec{good, bad, unknown}, fast)
	if v := r.Specs[0].Runs[0].Verdict; v != evals.VerdictPass {
		t.Errorf("the state is as the spec says: %s %+v", v, r.Specs[0].Runs[0].Findings)
	}
	badRun := r.Specs[1].Runs[0]
	if badRun.Verdict != evals.VerdictFail || !strings.Contains(findingDetails(badRun), "reminders") {
		t.Errorf("a state that differs fails the run and says which: %s %+v", badRun.Verdict, badRun.Findings)
	}
	if v := r.Specs[2].Runs[0].Verdict; v != evals.VerdictFail {
		t.Errorf("a key that the target does not report is not guessed: %s", v)
	}
	if r.Metrics.NotChecked != 0 || r.Metrics.Incomplete != 0 { // S1a: with the inspection no required criterion is left unjudged
		t.Errorf("nothing is left unchecked: %+v", r.Metrics)
	}
}

func findingDetails(r e2e.RunResult) string {
	var b strings.Builder
	for _, f := range r.Findings {
		b.WriteString(f.Detail)
	}
	return b.String()
}

// The runner asks with its own token, about the conversation it started, after the turns are over.
func TestTheRunnerAsksAboutItsOwnConversationWithItsOwnToken(t *testing.T) {
	tg := target(t)
	in := newInspection(t, map[string]int{"goals": 0})
	s := spec("ask", "hello", evals.Criterion{Kind: evals.CritStateEquals, Key: "goals", Value: "0"})
	if r := runChecked(t, withInspect(tg, in.srv.URL), []evals.Spec{s}, fast); r.Metrics.Passed != 1 {
		t.Fatalf("%+v", r.Metrics)
	}
	if got := <-in.tokens; got != "Bearer "+tg.Token {
		t.Errorf("the token of the target is used, and it is a bearer token: %q", got)
	}
	if got := <-in.ids; got == "" {
		t.Error("the conversation is named")
	}
	// The counts did not change between two reads, so the second read ended the wait: no more than a few.
	if n := in.calls.Load(); n < 2 || n > 8 {
		t.Errorf("the state is read until it holds still: %d reads", n)
	}
}

// An inspection that was asked for and does not answer is an error of the run: it is neither a pass
// nor a fail of the system, and the criteria are not silently skipped.
func TestAnInspectionThatDoesNotAnswerIsATechnicalError(t *testing.T) {
	tg := target(t)
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	s := spec("dead", "hello", evals.Criterion{Kind: evals.CritStateEquals, Key: "goals", Value: "0"})
	r := runChecked(t, withInspect(tg, dead.URL), []evals.Spec{s}, fast)
	run := r.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "inspect") {
		t.Errorf("%s %q", run.Verdict, run.Error)
	}
}

func TestARefusedInspectionIsATechnicalErrorToo(t *testing.T) {
	tg := target(t)
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusUnauthorized) }))
	t.Cleanup(refuse.Close)
	s := spec("refused", "hello", evals.Criterion{Kind: evals.CritStateEquals, Key: "goals", Value: "0"})
	run := runChecked(t, withInspect(tg, refuse.URL), []evals.Spec{s}, fast).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "401") {
		t.Errorf("%s %q", run.Verdict, run.Error)
	}
}
