//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// askThen asks for one call of tool with input, then answers with text whatever the result was.
func askThen(tool, input, text string) *sequenceStepModel {
	return &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{
		func(engine.StepRequest) engine.StepResult {
			return engine.StepResult{Requests: []engine.ToolRequest{{CallID: "c1", Name: tool, Input: []byte(input)}}}
		},
		func(engine.StepRequest) engine.StepResult { return engine.StepResult{Text: text} },
	}}
}

// toldRefused says whether the second model step was told one refused error result.
func toldRefused(sm *sequenceStepModel) bool {
	reqs := sm.Requests()
	return len(reqs) == 2 && len(reqs[1].ToolResults) == 1 && reqs[1].ToolResults[0].IsError && reqs[1].ToolResults[0].Refused
}

// opRecord is the record of a call: the account and conversation of its run, the agent, release and tool of
// its input, and its outcome.
func (w *world) opRecord(runID, key string) string {
	return w.str(`SELECT o.account_id || '|' || (r.request::jsonb->>'conversation_id') || '|' || (o.input::jsonb->>'agent_id') || '|' ||
		(o.input::jsonb->>'release_digest') || '|' || (o.input::jsonb->'tool'->>'name') || '|' || o.state || '|' || coalesce(o.error, '')
		FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE o.run_id = $1 AND o.op_key = $2`, runID, key)
}

func callRecord(convID, tool, outcome string) string {
	return alice.Account + "|" + convID + "|concierge|sha256:rel|" + tool + "|" + outcome
}

// A tool that needs an approval or forwards the user's token is never sent: the call is settled with a fixed
// text, the model is told it was refused, and the run goes on to its answer. The record names who and what.
func TestAToolTheSendFlagsRefuseIsNotSentAndTheRunGoesOn(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*react.Tool)
		reason string
	}{
		"needs approval": {func(tool *react.Tool) { tool.NeedsApproval = nil }, steps.ReasonNeedsApproval},
		"user token":     {func(tool *react.Tool) { tool.ForwardsUserToken = true }, steps.ReasonUserToken},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			mock := w.mcpMock()
			tool := echoTool
			c.change(&tool)
			w.agents = &fakeAgents{agent: reactAgent(tool)}
			sm := askThen("echo", `{"message":"pong-42"}`, "I could not use the tool.")
			w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

			runID, convID := w.submitReact("Echo pong-42.")
			w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
			if n := mock.calls("echo"); n != 0 {
				t.Errorf("echo reached the server %d times, want 0", n)
			}
			if got, want := w.opRecord(runID, toolOpKey), callRecord(convID, "echo", "FAILED|"+c.reason); got != want {
				t.Errorf("record %s, want %s", got, want)
			}
			if !toldRefused(sm) {
				t.Errorf("the model was not told of the refusal: %+v", sm.Requests())
			}
			if n := w.messagesWith(convID, "I could not use the tool."); n != 1 {
				t.Errorf("the answer was posted %d times, want once", n)
			}
			checkEngine(t, w.admin)
		})
	}
}

// A release that is no longer active when the call would be sent sends nothing, also for a call decided before a
// restart; without a release checker no call is sent at all.
func TestAnInactiveReleaseSendsNothingAfterARestart(t *testing.T) {
	for name, configure := range map[string]func(*engine.Config){
		"revoked":    func(c *engine.Config) { c.Releases = &releaseSwitch{inactive: true} },
		"no checker": func(c *engine.Config) { c.Releases = nil },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			mock := w.mcpMock()
			w.agents = &fakeAgents{agent: reactAgent(echoTool)}
			sm := askThen("echo", `{"message":"pong-42"}`, "The release is gone.")
			a := w.start(w.reactEngine("engine-A", crashOnceAt(toolOpKey, false), sm, mock.withTools))

			runID, convID := w.submitReact("Echo pong-42.")
			w.crashed(a)
			if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "AUTHORIZED" {
				t.Fatalf("the tool call is %s after the crash, want AUTHORIZED", got)
			}
			w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools, configure))

			w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
			if n := mock.calls("echo"); n != 0 {
				t.Errorf("echo reached the server %d times, want 0", n)
			}
			if got, want := w.opRecord(runID, toolOpKey), callRecord(convID, "echo", "FAILED|"+steps.ReasonReleaseInactive); got != want {
				t.Errorf("record %s, want %s", got, want)
			}
			if got := w.str(`SELECT attempt::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "0" {
				t.Errorf("attempt %s, want 0: the call was never marked dispatching", got)
			}
			if !toldRefused(sm) {
				t.Errorf("the model was not told of the refusal: %+v", sm.Requests())
			}
			checkEngine(t, w.admin)
		})
	}
}

// A release checker that fails is no answer: nothing is sent and nothing is written, and the call is decided again.
// Once the checker answers, the call is sent once.
func TestAReleaseCheckerErrorSendsAndWritesNothing(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoTool)}
	checker := &releaseSwitch{failWith: errors.New("the release store is down")}
	const answer = "The tool said: pong-42."
	w.start(w.reactEngine("engine-1", engine.Hooks{}, echoThenAnswer(answer), mock.withTools,
		func(c *engine.Config) { c.Releases = checker }))

	runID, convID := w.submitReact("Echo pong-42.")
	w.eventually("the checker to be asked twice", func() bool {
		checker.mu.Lock()
		defer checker.mu.Unlock()
		return len(checker.asked) >= 2
	})
	if got := w.str(`SELECT state || '/' || attempt FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey); got != "AUTHORIZED/0" {
		t.Fatalf("the tool call is %s while the checker fails, want AUTHORIZED/0", got)
	}
	if n := mock.calls("echo"); n != 0 {
		t.Fatalf("echo reached the server %d times, want 0", n)
	}
	checker.mu.Lock()
	if got, want := checker.asked[0], alice.Account+"|concierge|test|sha256:rel"; got != want {
		t.Errorf("asked %s, want %s", got, want)
	}
	checker.mu.Unlock()
	checker.set(false, nil)

	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := mock.calls("echo"); n != 1 {
		t.Errorf("echo reached the server %d times, want once", n)
	}
	if n := w.messagesWith(convID, answer); n != 1 {
		t.Errorf("the answer was posted %d times, want once", n)
	}
	checkEngine(t, w.admin)
}

// A call decided before a restart is checked by its stored input when it would be sent. Stored input the flags
// refuse, or that cannot be decoded, sends no request at all and is settled at attempt 0. The input is rewritten
// in the ledger while no engine runs; nothing compares it with requested_digest, which stays as decided.
func TestStoredInputTheEngineRefusesIsNotSentAfterARestart(t *testing.T) {
	for name, c := range map[string]struct {
		rewrite, reason string
		completes       bool
	}{
		"without needs_approval":  {`input::jsonb - 'needs_approval'`, steps.ReasonNeedsApproval, true},
		"forwards the user token": {`input::jsonb || '{"needs_approval": false, "forwards_user_token": true}'`, steps.ReasonUserToken, true},
		// The next model step cannot read this input either: the run does not complete (it pauses, model_step_failed).
		"cannot be decoded": {`input::jsonb || '{"unknown_field": 1}'`, steps.ReasonNotSent, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			var requests atomic.Int64
			handler, count := mcpmock.CountingHandler()
			mock := w.mcpMockServing(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				handler.ServeHTTP(rw, r)
			}), count)
			w.agents = &fakeAgents{agent: reactAgent(echoTool)}
			sm := askThen("echo", `{"message":"pong-42"}`, "I could not use the tool.")
			a := w.start(w.reactEngine("engine-A", crashOnceAt(toolOpKey, false), sm, mock.withTools))

			runID, _ := w.submitReact("Echo pong-42.")
			w.crashed(a)
			state := func() string {
				return w.str(`SELECT state || '/' || attempt || '|' || coalesce(error, '') FROM robotelos_engine_operations
					WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey)
			}
			if got := state(); got != "AUTHORIZED/0|" {
				t.Fatalf("the tool call is %s after the crash, want AUTHORIZED/0", got)
			}
			w.exec(`UPDATE robotelos_engine_operations SET input = (`+c.rewrite+`)::json WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey)
			w.start(w.reactEngine("engine-B", engine.Hooks{}, sm, mock.withTools))

			w.eventually("the call to be settled", func() bool {
				s := state()
				return strings.HasPrefix(s, "FAILED/") || strings.HasPrefix(s, "SUCCEEDED/")
			})
			if c.completes {
				w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
			}
			if n := requests.Load(); n != 0 {
				t.Errorf("the mock got %d requests, want 0", n)
			}
			if got, want := state(), "FAILED/0|"+c.reason; got != want {
				t.Errorf("the tool call is %s, want %s", got, want)
			}
			checkEngine(t, w.admin)
		})
	}
}

// A result over the cap is SUCCEEDED, and its stored result is the fixed marker: no part of it is kept. The model
// is told the marker. The record of a call that ran names who and what like that of a refused one.
func TestAnOversizeResultIsStoredAsAMarker(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	big := react.Tool{ServerID: mcpServerID, ServerVersionID: "v1", Server: "mock", Name: "big", ToolVersionID: "t3", TimeoutMS: 5000, ReadOnly: true, NeedsApproval: &noApproval}
	w.agents = &fakeAgents{agent: reactAgent(big)}
	sm := askThen("big", `{"bytes":70000}`, "The result was too large.")
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))

	runID, convID := w.submitReact("Send me a lot.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if n := mock.calls("big"); n != 1 {
		t.Errorf("big reached the server %d times, want once", n)
	}
	if got, want := w.opRecord(runID, toolOpKey), callRecord(convID, "big", "SUCCEEDED|"); got != want {
		t.Errorf("record %s, want %s", got, want)
	}
	result := w.str(`SELECT result FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2`, runID, toolOpKey)
	if !strings.Contains(result, `"capped":true`) || strings.Contains(result, "xxxx") || len(result) > 1024 {
		t.Errorf("stored result %.200s, want the marker only", result)
	}
	reqs := sm.Requests()
	if len(reqs) != 2 || len(reqs[1].ToolResults) != 1 || reqs[1].ToolResults[0].Refused || strings.Contains(reqs[1].ToolResults[0].Text, "xxxx") {
		t.Errorf("the model was told %+v", reqs)
	}
	checkEngine(t, w.admin)
}

// The record of a call that ran and succeeded names its account, conversation, agent, release and tool.
func TestTheRecordOfACallThatRan(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgent(echoTool)}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, echoThenAnswer("pong-42 came back."), mock.withTools))

	runID, convID := w.submitReact("Echo pong-42.")
	w.eventually("the run to complete", func() bool { return w.runStatus(runID) == "COMPLETED" })
	if got, want := w.opRecord(runID, toolOpKey), callRecord(convID, "echo", "SUCCEEDED|"); got != want {
		t.Errorf("record %s, want %s", got, want)
	}
	checkEngine(t, w.admin)
}
