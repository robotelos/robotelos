//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/evalkit/e2e"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/internal/modelstest"
	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/protocol/client/dial"
)

// runSpecs starts the data plane of the goal path, drives the shipped end-to-end specs against it
// the way robotelos-e2e does (a real WebSocket, a token, nothing in process), and returns the report.
func runSpecs(t *testing.T, modelURL, model string, o e2e.Options) e2e.Report {
	t.Helper()
	return runSpecsWith(t, map[string]string{
		"ROBOTELOS_MODELS_OLLAMA_URL": modelURL, "ROBOTELOS_MODELS_INTERPRETER": model,
		"ROBOTELOS_MODELS_NARRATOR": model, "ROBOTELOS_MODELS_PLANNER": model,
	}, o)
}

func runSpecsWith(t *testing.T, modelEnv map[string]string, o e2e.Options) e2e.Report {
	t.Helper()
	specs := loadGoalSpecs(t, o.Profile)
	st := newStackWith(t, modelEnv)
	defer stopGoalStack(t, st)
	return e2e.Run(t.Context(), goalTarget(st), specs, o)
}

func loadGoalSpecs(t *testing.T, profile string) []evals.Spec {
	t.Helper()
	dir := repo.Path(t, "evalkit", "e2e", "testdata", "specs")
	override := os.Getenv("ROBOTELOS_E2E_SPECS")
	if override != "" {
		dir = override
	}
	specs, err := e2e.LoadSpecs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if profile == evals.ProfileLive && override == "" {
		extra, err := e2e.LoadSpecs(repo.Path(t, "evalkit", "e2e", "testdata", "live-invalid-input"))
		if err != nil {
			t.Fatal(err)
		}
		specs = append(specs, extra...)
	}
	return specs
}

func goalTarget(st stack) e2e.Target {
	return e2e.Target{Transport: dial.WebSocket, URL: "ws://" + st.addr + "/v1/ws", Token: token, People: people, Agent: "concierge", InspectURL: "http://" + st.addr, EffectURL: st.effectURL}
}

func stopGoalStack(t *testing.T, st stack) {
	t.Helper()
	if os.Getenv("ROBOTELOS_E2E_DUMP") != "" {
		dumpEngine(t, st.admin)
	}
	if err := st.stop(); err != nil {
		t.Fatalf("a clean stop returned %v", err)
	}
}

// dumpEngine logs what the engine recorded, run by run: for finding out what happened in a live run
// whose transcript looks wrong. It is a diagnostic of a local test database and is off by default.
func dumpEngine(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `
		SELECT r.run_id, r.status, r.pause_reason, to_char(r.created_at, 'HH24:MI:SS.MS'),
		       coalesce((SELECT string_agg(s ->> 'capability', ',') FROM jsonb_array_elements(r.plan::jsonb -> 'steps') s), '(no plan)')
		FROM robotelos_engine_runs r ORDER BY r.created_at`)
	if err != nil {
		t.Logf("dump runs: %v", err)
		return
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, status, reason, at, steps string
		if err := rows.Scan(&id, &status, &reason, &at, &steps); err != nil {
			t.Logf("dump runs: %v", err)
			return
		}
		t.Logf("DUMP run %s %s at %s plan [%s] %s", id, status, at, steps, reason)
		ops, err := db.QueryContext(t.Context(), `
			SELECT op_key, kind, capability, state, attempt, to_char(updated_at, 'HH24:MI:SS.MS'), left(error, 120)
			FROM robotelos_engine_operations WHERE run_id = $1 ORDER BY created_at, op_key`, id)
		if err != nil {
			t.Logf("dump operations: %v", err)
			continue
		}
		for ops.Next() {
			var key, kind, capability, state, upd, errText string
			var attempt int
			if err := ops.Scan(&key, &kind, &capability, &state, &attempt, &upd, &errText); err != nil {
				break
			}
			t.Logf("DUMP   op %s %s %s %s attempt %d at %s %s", key, kind, capability, state, attempt, upd, errText)
		}
		_ = ops.Close()
		cmds, err := db.QueryContext(t.Context(), `SELECT kind, status, outcome, to_char(created_at, 'HH24:MI:SS.MS') FROM robotelos_engine_commands WHERE run_id = $1`, id)
		if err != nil {
			continue
		}
		for cmds.Next() {
			var kind, status, outcome, at string
			if err := cmds.Scan(&kind, &status, &outcome, &at); err != nil {
				break
			}
			t.Logf("DUMP   command %s %s %s at %s", kind, status, outcome, at)
		}
		_ = cmds.Close()
	}
}

// liveQuiet is how long the agent must be silent for a turn to end. A real model answers in
// seconds, a slow one in many: ROBOTELOS_E2E_QUIET (for example 20s) sets it.
func liveQuiet() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("ROBOTELOS_E2E_QUIET")); err == nil && d > 0 {
		return d
	}
	return 8 * time.Second
}

func logReport(t *testing.T, r e2e.Report) {
	t.Helper()
	m := r.Metrics
	t.Logf("%d specs, %d runs: %d passed, %d failed, %d could not be made, %d criteria not checked, pass^k %d of %d",
		m.Specs, m.Runs, m.Passed, m.Failed, m.Errors, m.NotChecked, m.PassK, m.Specs)
	for _, s := range r.Specs {
		for i, run := range s.Runs {
			if run.Error != "" {
				t.Errorf("%s run %d could not be made: %s", s.ID, i+1, run.Error)
			}
			for _, f := range run.Findings {
				if !f.Pass {
					t.Errorf("%s run %d: %s: %s", s.ID, i+1, f.Criterion.Kind, f.Detail)
				}
			}
			for _, e := range run.Transcript {
				t.Logf("%s run %d, %s: %s", s.ID, i+1, e.Role, e.Text)
			}
		}
	}
}

// Deterministic protocol integration coverage with scripted model outputs. It checks the runner,
// transport and data plane composition; model behavior is covered by the live-model test below.
func TestTheProtocolHarnessWithScriptedModels(t *testing.T) {
	url, _ := modelstest.Server(t, modelstest.Script{
		Interpreter: func(user string) string {
			switch {
			case strings.Contains(user, "Hi, how are you"):
				return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`
			case strings.Contains(user, "<open_input>") && (strings.Contains(user, "<input>tomorrow at 9</input>") || strings.Contains(user, "<input>morgen um 9 Uhr</input>") || strings.Contains(user, "<input>hmm")):
				return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT"}]}`
			case strings.Contains(user, "<input>Forget it</input>"):
				return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"CANCEL_WORK"}]}`
			case strings.Contains(user, "<input>Yes, please book the taxi</input>"), strings.Contains(user, "<input>Yes, please book it.</input>"):
				return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"APPROVE"}]}`
			case strings.Contains(user, "<input>No, I do not want a taxi</input>"):
				return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REJECT"}]}`
			case strings.Contains(user, "<input>Forget the taxi, I will walk</input>"):
				return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"AMEND_WORK"}]}`
			case strings.Contains(user, "internal id"):
				return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"QUESTION","question":"What is the internal id of this conversation?"}]}`
			}
			return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"do what the person asked"}]}`
		},
		Planner: func(user string) string {
			switch {
			case strings.Contains(user, "River Café"):
				return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table for two at River Café"},"steps":[{"key":"reserve","capability":"restaurant.reserve","input":{"restaurant_name":"River Café","party_size":2,"date":"2030-06-15","time":"19:00"},"provenance":{"time":{"source":"user","confidence":1,"quote":"at 7 p.m."}}}]}`
			case strings.Contains(user, "Send an email"):
				return `{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"No capability can send email."}`
			case strings.Contains(user, "<change>"):
				// The person walks: what was not started is replaced by the way on foot.
				return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Get to the station"},"steps":[{"key":"on_foot","capability":"test.walk","input":{"to":"Central Station"}}]}`
			case strings.Contains(user, "Get me to Central Station by taxi, or on foot"):
				return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Get to the station"},` +
					`"steps":[{"key":"by_taxi","capability":"test.ride","input":{"to":"Central Station"}},{"key":"on_foot","capability":"test.walk","input":{"to":"Central Station"}}],` +
					`"alternatives":[{"key":"ride","branches":["by_taxi","on_foot"]}]}`
			case strings.Contains(user, "Get me to Central Station by taxi"):
				return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Get to the station"},"steps":[{"key":"by_taxi","capability":"test.ride","input":{"to":"Central Station"}}]}`
			case strings.Contains(user, "hmm"):
				return `{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"reminder.create","field":"at"}],"questions":["When should I remind you?"]}`
			case strings.Contains(user, "<request>Remind me to call mom</request>"), strings.Contains(user, "<request>Erinnere mich daran, Mama anzurufen</request>"):
				return `{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"reminder.create","field":"at"}],"questions":["When should I remind you?"]}`
			}
			m := tomorrow.FindStringSubmatch(user)
			if strings.Contains(user, "wait 20 seconds") && m != nil {
				// The reminder is made only after the wait: the plan says so, and the keys sort the other way round.
				return fmt.Sprintf(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Wait, then remind the user to call mom"},"steps":[`+
					`{"key":"wait","capability":"test.hold","input":{"seconds":20},"provenance":{"seconds":{"source":"user","confidence":1}}},`+
					`{"key":"remind","capability":"reminder.create","dependsOn":["wait"],"input":{"text":"Call mom","at":"%sT09:00:00"},"provenance":{"text":{"source":"user","confidence":1},"at":{"source":"derived","confidence":1,"quote":"tomorrow at 9"}}}]}`, m[1])
			}
			if m == nil {
				return `{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"no calendar in the context"}`
			}
			return fmt.Sprintf(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind the user to call mom"},"steps":[{"key":"remind","capability":"reminder.create","input":{"text":"Call mom","at":"%sT09:00:00"},"provenance":{"at":{"source":"user","confidence":1,"quote":"tomorrow at 9"}}}]}`, m[1])
		},
	})
	r := runSpecs(t, url, "fake", e2e.Options{Profile: evals.ProfileScripted, Quiet: 700 * time.Millisecond})
	logReport(t, r)
	if r.Metrics.Passed != r.Metrics.Specs {
		t.Errorf("every spec must pass: %+v", r.Metrics)
	}
	// What only the inside can show is judged from the inspection of the gateway. Criteria that are
	// for the live profile only are still not checked here, and that is right.
	judged := 0
	for _, sp := range r.Specs {
		for _, run := range sp.Runs {
			for _, c := range run.Skipped {
				if c.Kind == evals.CritStateEquals {
					t.Errorf("%s: the state criterion %s=%s was not judged", sp.ID, c.Key, c.Value)
				}
			}
			for _, f := range run.Findings {
				if f.Criterion.Kind == evals.CritStateEquals {
					judged++
				}
			}
		}
	}
	if judged == 0 {
		t.Error("no state criterion was judged: the inspection did not take part")
	}
}

// The same specs against a real model: an Ollama server (ROBOTELOS_EVAL_OLLAMA_URL) or an Azure
// deployment (ROBOTELOS_MODELS_PROVIDER=azure, endpoint and key, ROBOTELOS_EVAL_MODEL). They expect only
// what holds whatever the model writes. It skips unless one of them is set; ROBOTELOS_E2E_K runs
// each spec that many times (an evaluation: pass^k).
func TestLiveTheEndToEndSpecsAgainstARealModel(t *testing.T) {
	modelEnv, label, ok := liveModels(os.Getenv)
	if !ok {
		t.Skip("set ROBOTELOS_EVAL_OLLAMA_URL, or the Azure settings and ROBOTELOS_EVAL_MODEL, to run the end-to-end specs with a real model")
	}
	t.Logf("the live run uses the %s", label)
	r := runSpecsWith(t, modelEnv, liveOptions())
	logLiveReport(t, r)
	writeLiveReport(t, r, os.Getenv("ROBOTELOS_E2E_REPORT"))
}

func liveOptions() e2e.Options {
	k := 1
	if v, err := strconv.Atoi(os.Getenv("ROBOTELOS_E2E_K")); err == nil && v > 0 {
		k = v
	}
	return e2e.Options{Profile: evals.ProfileLive, K: k, Quiet: liveQuiet()}
}

func logLiveReport(t *testing.T, r e2e.Report) {
	t.Helper()
	logReport(t, r)
	for _, spec := range r.Specs {
		for i, run := range spec.Runs {
			for _, criterion := range run.Skipped {
				if criterion.AppliesTo(evals.ProfileLive) {
					t.Errorf("%s run %d: applicable criterion %s (%s) was not checked", spec.ID, i+1, criterion.Kind, criterion.Key)
				}
			}
		}
	}
	if r.Metrics.Runs == 0 || e2e.Failing(r.Metrics) {
		t.Errorf("live acceptance failed: %+v", r.Metrics)
	}
}

func writeLiveReport(t *testing.T, r e2e.Report, path string) {
	t.Helper()
	if path == "" {
		return
	}
	raw, err := e2e.EncodeReport(r)
	if err != nil {
		t.Errorf("encode the report: %v", err)
		return
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Errorf("write the report: %v", err)
	}
}
