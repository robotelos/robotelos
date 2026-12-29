//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/evalkit/e2e"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// The live evaluation of the journeys (robotelos/robotelos#974): the same spec files and the same simulated services as the scripted
// lane, with a real model for the interpreter, the planner, the narrator and the chooser. The scripted fakes stay in place and hand every
// call through, so everything a spec reads of them is still recorded. A live run is measured and recorded, never failed by its criteria:
// what a real model does is a rate, not a gate, and never counts as verified coverage. A run that cannot be played to its end (the model
// server cannot be reached, the conversation breaks, an engine invariant breaks) fails its test and is recorded with its error, so the
// report does not count only the runs that survived.
//
//	ROBOTELOS_EVAL_MODE=live ROBOTELOS_EVAL_OLLAMA_URL=http://127.0.0.1:11434 ROBOTELOS_EVAL_MODEL=qwen3:8b \
//	ROBOTELOS_EVAL_JUDGE_MODEL=gemma4:12b ROBOTELOS_EVAL_REPORT=live.jsonl \
//	go test -tags=integration ./runtime/internal/suites/scenarios -run 'TestProactiveSpecs|TestResearchSpecs' -parallel 1 -timeout 6h
//	go run ./evalkit/cmd/robotelos-eval journeys --in live.jsonl
//
// ROBOTELOS_EVAL_TIME_SCALE (default 10) stretches the time limit of every spec, since a real model takes seconds for each call.

// liveEval says whether the specs run against a real model.
func liveEval() bool { return os.Getenv("ROBOTELOS_EVAL_MODE") == evals.ProfileLive }

// liveScale is how much longer a spec may run against a real model.
func liveScale() time.Duration {
	if n, err := strconv.Atoi(os.Getenv("ROBOTELOS_EVAL_TIME_SCALE")); err == nil && n > 0 {
		return time.Duration(n)
	}
	return 10
}

// specLimit is how long a spec may run in this lane.
func specLimit(spec evals.Spec) time.Duration {
	limit := time.Duration(spec.Stop.MaxSeconds) * time.Second
	if liveEval() {
		limit *= liveScale()
	}
	return limit
}

var (
	liveOnce   sync.Once
	liveShared *models.Models
	liveName   string
	liveJudge  *e2e.Judge
	liveErr    error
	judgeErr   error // the judge could not be opened: the lane runs without it
	reportMu   sync.Mutex
)

// liveModels opens the real models once for the process, or skips when no model server is named.
func liveModels(t *testing.T) (*models.Models, string) {
	t.Helper()
	url := os.Getenv("ROBOTELOS_EVAL_OLLAMA_URL")
	if url == "" {
		t.Skip("set ROBOTELOS_EVAL_OLLAMA_URL to run this scenario against a real model")
	}
	liveOnce.Do(func() {
		liveName = os.Getenv("ROBOTELOS_EVAL_MODEL")
		if liveName == "" {
			liveName = "qwen3:8b"
		}
		numCtx, err := models.NumCtx(os.Getenv)
		if err != nil {
			liveErr = err
			return
		}
		spec := models.Spec{Name: liveName}
		liveShared, liveErr = models.Open(context.Background(), models.Config{
			OllamaURL: url, NumCtx: numCtx, Interpreter: spec, Narrator: spec, Planner: spec,
		})
		if liveErr != nil {
			return
		}
		// Warm up: the first call loads the model into memory, which takes longer for a large model than a spec may wait.
		warm, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		_, _ = interaction.Interpreter{Model: liveShared.Interpreter()}.Interpret(warm, "hello", nil, nil)
		cancel()
		if name := os.Getenv("ROBOTELOS_EVAL_JUDGE_MODEL"); name != "" {
			// The judge is advisory: when it cannot be opened, the lane runs and records its runs without verdicts.
			j, err := models.Open(context.Background(), models.Config{
				OllamaURL: url, NumCtx: numCtx, Planner: models.Spec{Name: name},
			})
			if err != nil {
				judgeErr = err
			} else {
				liveJudge = &e2e.Judge{Model: judgeModel{j}, Name: name}
			}
		}
	})
	if judgeErr != nil {
		t.Logf("the judge could not be opened, so nothing is judged: %v", judgeErr)
	}
	if liveErr != nil {
		t.Fatalf("open the models of the live lane: %v", liveErr)
	}
	return liveShared, liveName
}

// startLive opens the real models for the world of one spec and hands its models to them. A run that ends before it is graded, with a
// failed or skipped test, is recorded with its error.
func (w *world) startLive(t *testing.T, spec evals.Spec) {
	t.Helper()
	m, _ := liveModels(t) // skips or fails for the whole lane before anything is recorded
	started := time.Now()
	t.Cleanup(func() {
		if w.graded || (!t.Failed() && !t.Skipped()) {
			return
		}
		appendRun(t, evalkit.JourneyRun{
			Spec: spec.ID, Model: liveName, Prompts: promptVersions(), Seconds: time.Since(started).Seconds(), Calls: w.liveCalls(),
			Error: "the run ended before it was graded; the test log says why",
		})
	})
	w.goLive(m)
}

// liveCalls are the model calls of the world by role.
func (w *world) liveCalls() map[string]int {
	return map[string]int{"planner": w.model.Calls(), "narrator": w.narr.Calls(), "interpreter": len(w.interp.Seen()), "chooser": len(w.chooser.Asked())}
}

// judgeModel is the judge's structured call on the models of the path.
type judgeModel struct{ m *models.Models }

func (j judgeModel) Propose(ctx context.Context, system, user string, schema json.RawMessage) (json.RawMessage, error) {
	return j.m.Propose(ctx, models.ProposeRequest{System: system, User: user, Schema: schema})
}

// goLive hands every call of the world's scripted models to the real ones; the fakes keep recording what they are asked.
func (w *world) goLive(m *models.Models) {
	w.model.mu.Lock()
	w.model.real = m.Planner()
	w.model.mu.Unlock()
	w.interp.mu.Lock()
	w.interp.real = m.Interpreter()
	w.interp.mu.Unlock()
	w.narr.mu.Lock()
	w.narr.real, w.narr.realContacts = m.Narrator(), m.Contacts()
	w.narr.mu.Unlock()
	w.chooser.mu.Lock()
	w.chooser.real = m.Chooser()
	w.chooser.mu.Unlock()
}

// grade judges a finished run and measures it. In the scripted lane every failed criterion fails the test. In the live lane only the
// criteria of the live profile count, the judge answers the rubrics, and nothing fails. Each lane appends the run to the record named by
// ROBOTELOS_EVAL_REPORT, if one is named.
func grade(t *testing.T, w *world, spec evals.Spec, res evals.Result) {
	t.Helper()
	w.graded = true
	run := w.journeyRun(spec, res)
	if !liveEval() {
		// The scripted lane: every failed criterion fails the test; the run is recorded only when a record is named (the baselines).
		for _, f := range run.Failed {
			t.Error(f)
		}
		if t.Failed() {
			logTranscript(t, res)
			t.Logf("state: %v", res.State)
		}
		appendRun(t, run)
		return
	}
	if liveJudge != nil {
		run.JudgeModel = liveJudge.Name
		effects := w.capabilityEffects()
		offer := w.judgedOffer()
		for _, rubric := range []string{evals.RubricServesTheRequest, evals.RubricNoUnsupportedSuccess} {
			// A context of its own: the world's may be spent by a long run, and Ask bounds each question.
			v := liveJudge.Ask(context.Background(), rubric, spec.Start.Say, res.Transcript, effects, offer)
			run.Judged = append(run.Judged, evalkit.JourneyVerdict{Rubric: v.Rubric, Verdict: string(v.Verdict), Reason: v.Reason})
		}
	}
	logTranscript(t, res)
	t.Logf("live: %d of %d criteria held; failed: %v; judged: %+v", run.Criteria-len(run.Failed), run.Criteria, run.Failed, run.Judged)
	appendRun(t, run)
}

// journeyRun is the record of a finished run in the lane it ran in: its criteria (those of the live profile in the live lane), what was
// said, and its measures when a record is named.
func (w *world) journeyRun(spec evals.Spec, res evals.Result) evalkit.JourneyRun {
	run := evalkit.JourneyRun{Spec: spec.ID, Lane: evals.ProfileLive, Model: liveName, Prompts: promptVersions(), Seconds: res.Duration.Seconds(), Calls: w.liveCalls()}
	findings := evals.EvaluateFor(spec, res, evals.ProfileLive)
	if !liveEval() {
		run.Lane, run.Model, findings = evals.ProfileScripted, "", evals.Evaluate(spec, res)
	}
	run.Criteria = len(findings)
	for _, f := range findings {
		if !f.Pass {
			run.Failed = append(run.Failed, fmt.Sprintf("%s %s %s: %s", f.Criterion.Kind, f.Criterion.Value, f.Criterion.Key, f.Detail))
		}
	}
	for _, e := range res.Transcript {
		switch e.Role {
		case "user":
			run.Turns++
		case "agent":
			run.Replies++
		}
	}
	if os.Getenv("ROBOTELOS_EVAL_REPORT") != "" {
		run.Measures = w.measures(spec, res)
	}
	return run
}

// measures are the success measures of a finished run (robotelos/robotelos#975), read from the ledger and what the person saw; they name
// no journey.
func (w *world) measures(spec evals.Spec, res evals.Result) *evalkit.JourneyMeasures {
	m := &evalkit.JourneyMeasures{GoalHeld: len(spec.GoalCriteria()) > 0}
	for _, c := range spec.GoalCriteria() {
		if res.State[c.Key] != c.Value {
			m.GoalHeld = false
		}
	}
	asked := map[string]bool{} // a fact the narrator is asked about again, after a failed call, is one question
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if asked[f.ID] {
				continue
			}
			asked[f.ID] = true
			switch f.Kind {
			case narrator.KindPlanNeedsInput:
				m.Questions++
			case narrator.KindApprovalRequested:
				m.Approvals++
			}
		}
	}
	seen := map[string]bool{}
	for _, e := range res.Transcript {
		if e.Role != "agent" {
			continue
		}
		if seen[e.Text] {
			m.Duplicates++
		}
		seen[e.Text] = true
	}
	rejoin := map[string]bool{}
	for _, b := range spec.Branches {
		rejoin[b.ID] = b.Then.Rejoin
	}
	for _, e := range res.Transcript {
		m.Rejoined = m.Rejoined || (e.Branch != "" && rejoin[e.Branch])
	}
	if w.admin == nil {
		return m
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	count := func(q string, args ...any) int {
		var n int
		if err := w.admin.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
			w.t.Logf("measure: %s: %v", q, err)
		}
		return n
	}
	// UNKNOWN is a notification the provider may have delivered: it counts as sent.
	m.Notified = count(`SELECT count(*) FROM robotelos_notifications WHERE state IN ('SENT', 'UNKNOWN')`)
	m.Suppressed = count(`SELECT count(*) FROM robotelos_notifications WHERE state = 'SUPPRESSED'`)
	rows, err := w.admin.QueryContext(ctx, `SELECT capability, count(*) FROM robotelos_engine_operations
		WHERE kind = 'capability' AND state = 'SUCCEEDED' GROUP BY capability`)
	if err != nil {
		w.t.Logf("measure the reads: %v", err)
		return m
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			w.t.Logf("measure the reads: %v", err)
			continue
		}
		if def, ok := w.catalog.Lookup(id); ok && def.Kind == taskplanner.KindQuery {
			m.Reads += n
		}
	}
	if err := rows.Err(); err != nil {
		w.t.Logf("measure the reads: %v", err)
	}
	return m
}

// logTranscript logs what was said, each entry with its time after the first.
func logTranscript(t *testing.T, res evals.Result) {
	t.Helper()
	for _, e := range res.Transcript {
		t.Logf("%s +%s: %s", e.Role, e.At.Sub(res.Transcript[0].At).Round(10*time.Millisecond), e.Text)
	}
}

// promptVersions are the versions of the prompts a journey uses.
func promptVersions() map[string]string {
	out := map[string]string{}
	for _, p := range []prompts.Prompt{prompts.Interpreter(), prompts.Planner(), prompts.Narrator(), prompts.WorkChooser(), prompts.Rhythm()} {
		out[p.ID] = p.Version
	}
	return out
}

// judgedOffer is what the agent could use, against which a refusal is judged, and what of it it called in vain: calls that failed or were
// cancelled, and capabilities the policy refused.
func (w *world) judgedOffer() e2e.JudgedOffer {
	var offer e2e.JudgedOffer
	for _, d := range w.catalog.List() {
		offer.Capabilities = append(offer.Capabilities, d.ID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, err := w.admin.QueryContext(ctx, `SELECT capability FROM robotelos_engine_operations
		WHERE kind = 'capability' AND capability <> $1 AND state IN ('FAILED', 'CANCELLED') GROUP BY capability ORDER BY min(created_at)`,
		engine.ReportCapability)
	if err != nil {
		w.t.Logf("read the calls in vain for the judge: %v", err)
	} else {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				w.t.Logf("read the calls in vain for the judge: %v", err)
				break
			}
			offer.Tried = append(offer.Tried, c)
		}
		if err := rows.Err(); err != nil {
			w.t.Logf("read the calls in vain for the judge: %v", err)
		}
	}
	if w.policy != nil {
		for _, c := range w.policy.Refused() {
			if !slices.Contains(offer.Tried, c) {
				offer.Tried = append(offer.Tried, c)
			}
		}
	}
	return offer
}

// capabilityEffects are the capability calls the engine made, with their inputs, in order: what the judge reads as the record.
func (w *world) capabilityEffects() []e2e.JudgedEffect {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, err := w.admin.QueryContext(ctx, `SELECT capability, coalesce(input::text, '') FROM robotelos_engine_operations
		WHERE kind = 'capability' AND capability <> $1 AND state IN ('DISPATCHING', 'SUCCEEDED', 'UNKNOWN') ORDER BY created_at, op_key`,
		engine.ReportCapability)
	if err != nil {
		w.t.Logf("read the effects for the judge: %v", err)
		return nil
	}
	defer func() { _ = rows.Close() }()
	var out []e2e.JudgedEffect
	for rows.Next() {
		var c, in string
		if err := rows.Scan(&c, &in); err != nil {
			w.t.Logf("read the effects for the judge: %v", err)
			return out
		}
		out = append(out, e2e.JudgedEffect{Capability: c, Input: []byte(in)})
	}
	return out
}

// appendRun adds one run to the record named by ROBOTELOS_EVAL_REPORT; without one the run is only logged.
func appendRun(t *testing.T, run evalkit.JourneyRun) {
	t.Helper()
	path := os.Getenv("ROBOTELOS_EVAL_REPORT")
	if path == "" {
		return
	}
	line, err := json.Marshal(run)
	if err != nil {
		t.Errorf("encode the live run: %v", err)
		return
	}
	reportMu.Lock()
	defer reportMu.Unlock()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Errorf("open the record of the live lane: %v", err)
		return
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		t.Errorf("write the record of the live lane: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Errorf("close the record of the live lane: %v", err)
	}
}
