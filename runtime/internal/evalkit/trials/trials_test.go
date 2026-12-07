// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

func killedAt(t *testing.T, dir, specsDir string, tg e2e.Target, f *feed, hangOn int32) {
	t.Helper()
	killedWith(t, "sandbox", dir, specsDir, tg, f, hangOn)
}

func killedWith(t *testing.T, effects, dir, specsDir string, tg e2e.Target, f *feed, hangOn int32) {
	t.Helper()
	f.hangOn.Store(hangOn)
	cmd := startChild(t, "run", "TRIALS_CHILD_EFFECTS="+effects, "TRIALS_CHILD_DIR="+dir, "TRIALS_CHILD_SPECS="+specsDir, "TRIALS_CHILD_URL="+tg.URL, "TRIALS_CHILD_FEED="+f.srv.URL)
	f.waitArrived(t)
	kill(t, cmd)
	f.hangOn.Store(0)
}

func TestARunnerKilledDuringAnAttemptLeavesItUnknownAndResumeDoesNotRepeatIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specsDir := writeSpecs(t, okSpec, effSpec)
	specs := loadSpecs(t, specsDir)
	tg := startTarget(t)
	f := newFeed(t)
	var atFirstContact []string
	f.setOnRequest(func(n int32) {
		if n == 1 {
			atFirstContact = unfinished(t, dir)
		}
	})
	killedAt(t, dir, specsDir, tg, f, 1)

	// Intent first: when the first request reached the provider, the attempt's intent was on disk.
	if len(atFirstContact) != 1 || !strings.Contains(atFirstContact[0], "attempt-1") {
		t.Fatalf("the intent of the attempt must exist before the first contact: %v", atFirstContact)
	}
	if exists(filepath.Join(atFirstContact[0], "conversation.json")) {
		t.Error("the runner was killed before it started a conversation")
	}
	finished := snapshot(t, trialDir(t, dir, "a-ok"))
	f.setOnRequest(nil)
	reqs := f.reqs.Load()

	// A sandbox target, but the old deadline has not passed: still UNKNOWN, no new attempt.
	rep, err := trials.Resume(t.Context(), config(dir, specs, tg, f, 1, "sandbox"))
	if err != nil {
		t.Fatal(err)
	}
	if runOf(t, rep, "b-eff").Verdict != evals.VerdictUnknown || f.reqs.Load() != reqs || len(attemptDirs(t, dir)) != 2 {
		t.Fatalf("before the deadline there is no new attempt: %v", attemptDirs(t, dir))
	}

	// A sandbox target and the deadline passed: a new attempt of its own directory. The trial stays UNKNOWN.
	later := func() time.Time { return time.Now().Add(2 * time.Hour) }
	c := config(dir, specs, tg, f, 1, "sandbox")
	c.Now = later
	rep, err = trials.Resume(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	got := runOf(t, rep, "b-eff")
	if got.Verdict != evals.VerdictUnknown || rep.Metrics.Unknown != 1 || f.reqs.Load() == reqs {
		t.Fatalf("the trial stays UNKNOWN after a successful retry, and the retry did run: %+v %+v", got, rep.Metrics)
	}
	attempt2 := filepath.Join(trialDir(t, dir, "b-eff"), "attempt-2")
	if !exists(filepath.Join(attempt2, "attempt.json")) || !exists(filepath.Join(attempt2, "scores.json")) {
		t.Fatalf("the retry is stored in attempt-2: %v", attemptDirs(t, dir))
	}
	var scores struct{ Verdict evals.Verdict }
	readJSON(t, filepath.Join(attempt2, "scores.json"), &scores)
	if scores.Verdict != evals.VerdictPass {
		t.Errorf("the retry itself passed: %+v", scores)
	}
	if !exists(filepath.Join(atFirstContact[0], "intent.json")) || exists(filepath.Join(atFirstContact[0], "attempt.json")) {
		t.Error("the old attempt is never deleted and never completed")
	}
	// Finished attempts are untouched, byte by byte.
	for name, sum := range finished {
		if now := snapshot(t, trialDir(t, dir, "a-ok"))[name]; now != sum {
			t.Errorf("%s of the finished trial changed", name)
		}
	}
	// A second resume does not start an attempt-3: the last attempt is finished, the trial stays UNKNOWN.
	reqs = f.reqs.Load()
	c = config(dir, specs, tg, f, 1, "sandbox")
	c.Now = later
	rep, err = trials.Resume(t.Context(), c)
	if err != nil || runOf(t, rep, "b-eff").Verdict != evals.VerdictUnknown || f.reqs.Load() != reqs || len(attemptDirs(t, dir)) != 3 {
		t.Fatalf("err %v, dirs %v", err, attemptDirs(t, dir))
	}
	// The wall clock is now earlier than the start of the retry: resume refuses.
	if _, err = trials.Resume(t.Context(), config(dir, specs, tg, f, 1, "sandbox")); !isRefusal(err) || !strings.Contains(err.Error(), "clock") {
		t.Fatalf("a clock that went back must be refused: %v", err)
	}
}

// trialDir is the directory of the first repeat of the trial of a spec.
func trialDir(t *testing.T, dir, specID string) string {
	t.Helper()
	plan, err := trials.ReadPlan(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plan.Trials {
		if p.SpecID == specID && p.Repeat == 1 {
			return filepath.Join(dir, "trials", p.ID)
		}
	}
	t.Fatalf("no trial of %s", specID)
	return ""
}

// okAttempt is the first attempt of the first trial of the first spec of a plan.
func okAttempt(t *testing.T, dir string) string {
	t.Helper()
	plan, err := trials.ReadPlan(dir)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "trials", plan.Trials[0].ID, "attempt-1")
}

func isRefusal(err error) bool {
	var r *trials.Refusal
	return errors.As(err, &r)
}

func readJSON(t *testing.T, path string, into any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}

func TestARetryOfAStartedConversationNeedsItToBeClosedOrEveryEffectToNameItsConversation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specsDir := writeSpecs(t, effSpec)
	specs := loadSpecs(t, specsDir)
	tg := startTarget(t)
	f := newFeed(t)
	killedAt(t, dir, specsDir, tg, f, 2) // after the start, at the read of the provider after the run

	var conv struct {
		ConversationID string `json:"conversation_id"`
	}
	old := unfinished(t, dir)
	if len(old) != 1 {
		t.Fatalf("unfinished %v", old)
	}
	readJSON(t, filepath.Join(old[0], "conversation.json"), &conv)
	if conv.ConversationID == "" {
		t.Fatal("the hook writes conversation.json right after the start")
	}
	later := func() time.Time { return time.Now().Add(2 * time.Hour) }
	var closed []string
	c := config(dir, specs, tg, f, 1, "sandbox")
	c.Now = later
	c.CloseConversation = func(_ context.Context, _ e2e.Target, id string) error {
		closed = append(closed, id)
		return errors.New("no way to close")
	}
	// Not closable and an effect that names no conversation: refused.
	f.setBody(`[{"capability":"restaurant.reserve","idempotency_key":"k1","input":{}}]`)
	rep, err := trials.Resume(t.Context(), c)
	got := runOf(t, rep, "b-eff")
	if err != nil || got.Verdict != evals.VerdictUnknown || len(attemptDirs(t, dir)) != 1 || !strings.Contains(got.Error, "no way to close") || !strings.Contains(got.Error, "attribut") {
		t.Fatalf("%v %+v", err, got)
	}
	if !reflect.DeepEqual(closed, []string{conv.ConversationID}) {
		t.Errorf("the conversation named in conversation.json is the one that is closed: %v", closed)
	}
	// Every effect names its conversation: the retry goes ahead; the trial stays UNKNOWN.
	f.setBody(`[{"capability":"restaurant.reserve","idempotency_key":"k1","input":{},"conversation_id":"conv_other"}]`)
	rep, err = trials.Resume(t.Context(), c)
	if err != nil || len(attemptDirs(t, dir)) != 2 || runOf(t, rep, "b-eff").Verdict != evals.VerdictUnknown {
		t.Fatalf("%v %v", err, attemptDirs(t, dir))
	}
}

func TestCloseConversationRemovesTheAgentsOfAGroupConversationAndSaysSoForADirectOne(t *testing.T) {
	tg := startTarget(t)
	cl, err := robotelos.Connect(t.Context(), robotelos.Options{Transport: tg.Transport, URL: tg.URL, Token: tg.Token, ClientName: "t", Reconnect: robotelos.Reconnect{Disabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cl.Close() }()
	group, err := cl.StartGroup(t.Context(), "g", "mock")
	if err != nil {
		t.Fatal(err)
	}
	agents := func(id string) (n int) {
		for _, p := range openConversation(t, tg, id).Participants() {
			if p.Kind == "agent" && p.Membership == "join" {
				n++
			}
		}
		return n
	}
	if agents(group.ID()) == 0 {
		t.Fatal("the group has its agent")
	}
	if err := trials.CloseConversation(t.Context(), tg, group.ID()); err != nil || agents(group.ID()) != 0 {
		t.Fatalf("closing a group: %v, agents %d", err, agents(group.ID()))
	}
	direct, err := cl.Start(t.Context(), "mock", "d")
	if err != nil {
		t.Fatal(err)
	}
	if err := trials.CloseConversation(t.Context(), tg, direct.ID()); err == nil {
		t.Error("a direct conversation cannot be closed by the protocol, and the closer must not claim it did")
	}
}

func TestARetryIsRefusedWhenTheProviderDoesNotSayWhichConversationAnEffectBelongsTo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specsDir := writeSpecs(t, effSpec)
	specs := loadSpecs(t, specsDir)
	tg := startTarget(t)
	f := newFeed(t)
	killedAt(t, dir, specsDir, tg, f, 1) // no conversation is known
	f.setBody(`[{"capability":"restaurant.reserve","idempotency_key":"k1","input":{}}]`)
	c := config(dir, specs, tg, f, 1, "sandbox")
	c.Now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	rep, err := trials.Resume(t.Context(), c)
	got := runOf(t, rep, "b-eff")
	if err != nil || got.Verdict != evals.VerdictUnknown || len(attemptDirs(t, dir)) != 1 || !strings.Contains(got.Error, "attribut") {
		t.Fatalf("no retry without attribution: %v %+v %v", err, got, attemptDirs(t, dir))
	}
	// With the conversation named on every effect, the retry goes ahead.
	f.setBody(`[{"capability":"restaurant.reserve","idempotency_key":"k1","input":{},"conversation_id":"conv_other"}]`)
	if _, err = trials.Resume(t.Context(), c); err != nil || len(attemptDirs(t, dir)) != 2 {
		t.Fatalf("%v %v", err, attemptDirs(t, dir))
	}
}

func TestTheIntentIsOnDiskBeforeTheFirstRequestReachesTheTarget(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, effSpec))
	tg := startTarget(t)
	f := newFeed(t)
	var seen []string
	f.setOnRequest(func(n int32) {
		if n == 1 {
			seen = unfinished(t, dir)
		}
	})
	rep, err := trials.Start(t.Context(), config(dir, specs, tg, f, 1, "sandbox"))
	if err != nil || rep.Metrics.Passed != 1 {
		t.Fatalf("%v %+v", err, rep.Metrics)
	}
	if len(seen) != 1 {
		t.Fatalf("intent.json existed at the first contact, attempt.json did not: %v", seen)
	}
	var intent struct {
		AttemptID string    `json:"attempt_id"`
		StartedAt time.Time `json:"started_at"`
		Deadline  time.Time `json:"deadline"`
	}
	readJSON(t, filepath.Join(seen[0], "intent.json"), &intent)
	if intent.AttemptID == "" || !intent.Deadline.After(intent.StartedAt.Add(10*time.Second)) {
		t.Errorf("the intent names the attempt and a wall-clock deadline beyond the spec's own: %+v", intent)
	}
	var at struct{ Files map[string]string }
	readJSON(t, filepath.Join(seen[0], "attempt.json"), &at)
	for _, name := range []string{"intent.json", "conversation.json", "trajectory.json", "scores.json"} {
		if at.Files[name] == "" {
			t.Errorf("attempt.json carries the digest of %s: %v", name, at.Files)
		}
	}
}

func TestAJobIsStoredOnDiskWithoutTheTokenAndItsResultIsAReportThatBaselinesWork(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, okSpec, effSpec))
	tg := startTarget(t)
	f := newFeed(t)
	c := config(dir, specs, tg, f, 3, "sandbox")
	c.Options.Parallel = 3
	rep, err := trials.Start(t.Context(), c)
	if err != nil || rep.K != 3 || rep.Metrics.Runs != 6 || rep.Metrics.Passed != 6 {
		t.Fatalf("%v %+v", err, rep.Metrics)
	}
	if n := len(attemptDirs(t, dir)); n != 6 {
		t.Errorf("one directory for every trial: %d", n)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "result.json"))
	if err != nil {
		t.Fatal(err)
	}
	back, err := e2e.DecodeReport(raw)
	if err != nil || back.K != 3 || len(back.Specs) != 2 || len(back.Specs[0].Runs) != 3 || !reflect.DeepEqual(back.Metrics, rep.Metrics) {
		t.Fatalf("result.json is an e2e report: %v %+v", err, back)
	}
	if regs := e2e.Compare(back, rep, e2e.Tolerance{}); len(regs) != 0 {
		t.Errorf("it serves as a baseline: %v", regs)
	}
	var job trials.Job
	readJSON(t, filepath.Join(dir, "job.json"), &job)
	if job.Target.TokenEnv != "TRIALS_TEST_TOKEN" || job.Statement.Effects != "sandbox" || len(job.Specs) != 2 || job.Specs[0].Digest == "" || job.ToolVersion == "" {
		t.Errorf("job.json: %+v", job)
	}
	plan, err := trials.ReadPlan(dir)
	if err != nil || len(plan.Trials) != 6 || plan.Trials[0].Cell == "" || plan.Trials[0].SpecID != "a-ok" || plan.Trials[0].Repeat != 1 {
		t.Fatalf("plan.json: %v %+v", err, plan)
	}
	for p := range snapshot(t, dir) {
		b, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if strings.Contains(string(b), token) {
			t.Errorf("the token is in %s", p)
		}
	}
	// A job is started once: a directory that holds one is resumed, not started again.
	if _, err = trials.Start(t.Context(), c); !isRefusal(err) {
		t.Errorf("a second start in the same directory: %v", err)
	}
}

func TestResumeSkipsFinishedTrialsAndDoesNotContactTheTarget(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, okSpec, effSpec))
	tg := startTarget(t)
	f := newFeed(t)
	first, err := trials.Start(t.Context(), config(dir, specs, tg, f, 2, "sandbox"))
	if err != nil {
		t.Fatal(err)
	}
	before, reqs := snapshot(t, dir), f.reqs.Load()
	// Junk that a crash leaves behind is skipped.
	junk := filepath.Join(okAttempt(t, dir), "scores.json.tmp")
	if err := os.WriteFile(junk, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := trials.Resume(t.Context(), config(dir, specs, tg, f, 2, "sandbox"))
	if err != nil || f.reqs.Load() != reqs || !reflect.DeepEqual(again.Metrics, first.Metrics) {
		t.Fatalf("%v requests %d -> %d", err, reqs, f.reqs.Load())
	}
	_ = os.Remove(junk)
	if !reflect.DeepEqual(before, snapshot(t, dir)) {
		t.Error("a resume of a finished job changes nothing")
	}
}

func TestAnAttemptDirectoryWithoutAnIntentWasNeverStartedAndItsTrialRuns(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, okSpec))
	tg := startTarget(t)
	if _, err := trials.Start(t.Context(), config(dir, specs, tg, nil, 1, "real")); err != nil {
		t.Fatal(err)
	}
	attempt := attemptDirs(t, dir)[0]
	trial := filepath.Dir(attempt)
	if err := os.RemoveAll(trial); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(trial, "attempt-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(trial, "attempt-1", "intent.json.tmp"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := trials.Resume(t.Context(), config(dir, specs, tg, nil, 1, "real"))
	if err != nil || rep.Metrics.Unknown != 0 || rep.Metrics.Passed != 1 || !exists(filepath.Join(trial, "attempt-1", "attempt.json")) {
		t.Fatalf("a directory with no intent is not UNKNOWN, even on a target with real effects: %v %+v", err, rep.Metrics)
	}
}

func TestATamperedAttemptIsDetectedAndResumeRefuses(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, okSpec))
	tg := startTarget(t)
	if _, err := trials.Start(t.Context(), config(dir, specs, tg, nil, 1, "sandbox")); err != nil {
		t.Fatal(err)
	}
	attempt := okAttempt(t, dir)
	changes := map[string]func(old []byte) []byte{
		"trajectory.json": func(b []byte) []byte { return append(b, ' ') },
		"scores.json":     func(b []byte) []byte { return []byte(strings.Replace(string(b), "PASS", "FAIL", 1)) },
		"intent.json":     func(b []byte) []byte { return append(b, ' ') },
		"attempt.json": func(b []byte) []byte {
			var a map[string]any
			_ = json.Unmarshal(b, &a)
			files := a["files"].(map[string]any)
			files["trajectory.json"] = strings.Repeat("0", 64)
			out, _ := json.Marshal(a)
			return out
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(attempt, name)
			orig, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, change(orig), 0o600); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = os.WriteFile(p, orig, 0o600) }()
			if _, err := trials.Resume(t.Context(), config(dir, specs, tg, nil, 1, "sandbox")); !isRefusal(err) || !strings.Contains(err.Error(), "digest") {
				t.Fatalf("a tampered %s must be refused with the digest named: %v", name, err)
			}
		})
	}
	if _, err := trials.Resume(t.Context(), config(dir, specs, tg, nil, 1, "sandbox")); err != nil {
		t.Errorf("restored: %v", err)
	}
}

func TestResumeRefusesAChangedTargetStatementSpecOrRunCount(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specsDir := writeSpecs(t, okSpec)
	specs := loadSpecs(t, specsDir)
	tg := startTarget(t)
	if _, err := trials.Start(t.Context(), config(dir, specs, tg, nil, 1, "sandbox")); err != nil {
		t.Fatal(err)
	}
	changed := loadSpecs(t, writeSpecs(t, strings.Replace(okSpec, `"say":"hello"`, `"say":"hello there"`, 1)))
	cases := map[string]trials.Config{
		"effects mode": config(dir, specs, tg, nil, 1, "real"),
		"environment": func() trials.Config {
			c := config(dir, specs, tg, nil, 1, "sandbox")
			c.Fresh.Environment = "dev"
			return c
		}(),
		"spec digest":  config(dir, changed, tg, nil, 1, "sandbox"),
		"spec removed": config(dir, nil, tg, nil, 1, "sandbox"),
		"run count":    config(dir, specs, tg, nil, 2, "sandbox"),
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := trials.Resume(t.Context(), c); !isRefusal(err) {
				t.Fatalf("must be refused: %v", err)
			}
		})
	}
	if _, err := trials.Resume(t.Context(), config(dir, specs, tg, nil, 1, "sandbox")); err != nil {
		t.Errorf("unchanged: %v", err)
	}
}

func TestACancelledRunLeavesTheAttemptUnknownBecauseItsEffectsAreNotKnown(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, effSpec))
	tg := startTarget(t)
	f := newFeed(t)
	f.hangOn.Store(2)
	ctx, cancel := context.WithCancel(t.Context())
	go func() { f.waitArrived(t); cancel() }()
	rep, err := trials.Start(ctx, config(dir, specs, tg, f, 1, "sandbox"))
	if err != nil {
		t.Fatal(err)
	}
	if len(unfinished(t, dir)) != 1 || runOf(t, rep, "b-eff").Verdict != evals.VerdictUnknown {
		t.Fatalf("an interrupted attempt is not a result: %v %+v", unfinished(t, dir), rep.Metrics)
	}
}

func TestWriteFileAtomicReplacesTheFileAndLeavesNoTemporaryFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.json")
	for _, body := range []string{"one", "two, longer"} {
		if err := trials.WriteFileAtomic(p, []byte(body)); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(p); string(got) != body {
			t.Fatalf("got %q", got)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Errorf("only the file itself is left: %v", entries)
	}
	if err := trials.WriteFileAtomic(filepath.Join(t.TempDir(), "missing", "x"), []byte("x")); err == nil {
		t.Error("a directory that does not exist is an error")
	}
}

func TestASecondRunnerOnTheSameDirectoryIsRefusedAndALockOfADeadRunnerDoesNotBlock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	child := startChild(t, "lock", "TRIALS_CHILD_DIR="+dir)
	if _, err := trials.Lock(dir); !errors.Is(err, trials.ErrLocked) {
		t.Fatalf("a second runner must be refused: %v", err)
	}
	kill(t, child) // a real kill: no defer of the child runs
	if !exists(filepath.Join(dir, "lock")) {
		t.Fatal("the lock file stays behind after the kill")
	}
	l, err := trials.Lock(dir)
	if err != nil {
		t.Fatalf("a stale lock file must not block: %v", err)
	}
	if _, err := trials.Lock(dir); !errors.Is(err, trials.ErrLocked) {
		t.Errorf("held again in this process: %v", err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	l2, err := trials.Lock(dir)
	if err != nil {
		t.Fatalf("after Release: %v", err)
	}
	_ = l2.Release()
}

func TestARunnerKilledOnATargetWithRealEffectsNeverRunsItsUnknownAttemptAgain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specsDir := writeSpecs(t, okSpec, effSpec)
	specs := loadSpecs(t, specsDir)
	tg := startTarget(t)
	f := newFeed(t)
	killedWith(t, "real", dir, specsDir, tg, f, 1)
	reqs := f.reqs.Load()
	later := func() time.Time { return time.Now().Add(2 * time.Hour) } // even with the deadline long past
	c := config(dir, specs, tg, f, 1, "real")
	c.Now = later
	rep, err := trials.Resume(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if got := runOf(t, rep, "b-eff"); got.Verdict != evals.VerdictUnknown || rep.Metrics.Unknown != 1 || rep.Metrics.Errors != 1 {
		t.Fatalf("a killed attempt is UNKNOWN: %+v / %+v", got, rep.Metrics)
	}
	if runOf(t, rep, "a-ok").Verdict != evals.VerdictPass {
		t.Error("the finished trial keeps its verdict")
	}
	if f.reqs.Load() != reqs || len(attemptDirs(t, dir)) != 2 {
		t.Fatalf("real effects: the target must not be contacted again, requests %d -> %d, dirs %v", reqs, f.reqs.Load(), attemptDirs(t, dir))
	}
}

// A spec with no effect read and no state: nothing but the last wait for the agent's messages is left
// to be cut short. The cancelled run could still be graded PASS or FAIL; no verdict may be stored.
func TestARunCancelledDuringTheLastWaitOfASpecWithoutEffectsStoresNoVerdict(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, okSpec))
	tg := startTarget(t)
	c := config(dir, specs, tg, nil, 1, "sandbox")
	c.Options.Quiet = 5 * time.Second // the wait after the agent's reply is long
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		for len(globConversation(dir)) == 0 {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(800 * time.Millisecond) // the agent has answered; the run is in its last wait
		cancel()
	}()
	rep, err := trials.Start(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(unfinished(t, dir)) != 1 || runOf(t, rep, "a-ok").Verdict != evals.VerdictUnknown || rep.Metrics.Unknown != 1 {
		t.Fatalf("a cancelled run is not a result: %v %+v", unfinished(t, dir), rep.Metrics)
	}
	for _, d := range attemptDirs(t, dir) {
		if exists(filepath.Join(d, "attempt.json")) || exists(filepath.Join(d, "scores.json")) {
			t.Errorf("nothing of a cancelled attempt is committed: %s", d)
		}
	}
}

func globConversation(dir string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, "trials", "*", "attempt-*", "conversation.json"))
	return m
}

// A write that fails after the run leaves the attempt UNKNOWN on disk, and the report must say so.
func TestAStorageFailureAfterTheRunIsUnknownNotATechnicalError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, okSpec))
	tg := startTarget(t)
	if _, err := trials.Start(t.Context(), config(dir, specs, tg, nil, 1, "sandbox")); err != nil {
		t.Fatal(err)
	}
	trial := filepath.Dir(okAttempt(t, dir))
	if err := os.RemoveAll(trial); err != nil {
		t.Fatal(err)
	}
	// A directory where scores.json must go: the rename onto it fails.
	if err := os.MkdirAll(filepath.Join(trial, "attempt-1", "scores.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	rep, err := trials.Resume(t.Context(), config(dir, specs, tg, nil, 1, "sandbox"))
	if err != nil {
		t.Fatal(err)
	}
	got := runOf(t, rep, "a-ok")
	if got.Verdict != evals.VerdictUnknown || rep.Metrics.Unknown != 1 || len(unfinished(t, dir)) != 1 || !strings.Contains(got.Error, "scores.json") {
		t.Fatalf("%+v %+v", got, rep.Metrics)
	}
}
