//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// TestSpecs runs every scenario spec in testdata/specs against the real composition
// (protocol server, PostgreSQL, engine) with the scripted fakes of the model. The same
// files are meant to run with a real model later; see
// docs/architecture/conversation-model-plan.md, section 4.
//
// ROBOTELOS_EVAL_MODE selects the model: "scripted" (default) or "live", a real model with the same simulated services
// (live_eval_test.go, robotelos/robotelos#974). "replay" is not built and is skipped.
func TestSpecs(t *testing.T) {
	switch mode := os.Getenv("ROBOTELOS_EVAL_MODE"); mode {
	case "", "scripted", evals.ProfileLive:
	default:
		t.Skipf("ROBOTELOS_EVAL_MODE=%s is not a lane of this suite", mode)
	}
	files, err := filepath.Glob("testdata/specs/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no specs found: %v", err)
	}
	trials := 1
	if v, err := strconv.Atoi(os.Getenv("ROBOTELOS_EVAL_TRIALS")); err == nil && v > 0 {
		trials = v
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		spec, err := evals.Decode(raw)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		t.Run(spec.ID, func(t *testing.T) {
			passed := 0
			for i := 0; i < trials; i++ {
				res, w := runSpec(t, spec)
				if liveEval() {
					grade(t, w, spec, res) // measured and recorded, never failed
					continue
				}
				appendRun(t, w.journeyRun(spec, res)) // recorded only when a record is named
				findings := evals.Evaluate(spec, res)
				if evals.Passed(findings) {
					passed++
					continue
				}
				for _, f := range findings {
					if !f.Pass {
						t.Errorf("trial %d: %s %s %s: %s", i+1, f.Criterion.Kind, f.Criterion.Value, f.Criterion.Key, f.Detail)
					}
				}
				for _, e := range res.Transcript {
					t.Logf("%s: %s", e.Role, e.Text)
				}
			}
			if !liveEval() { // a live run is counted in its record, not here
				t.Logf("%s (%d trials)", evals.Summary(trials, passed, trials), trials)
			}
		})
	}
}

// runSpec plays one spec and returns what happened.
func runSpec(t *testing.T, spec evals.Spec) (evals.Result, *world) {
	t.Helper()
	w := newWorld(t, ReserveProposal)
	if liveEval() {
		w.startLive(t, spec)
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	ctx, cancel := context.WithTimeout(w.ctx, specLimit(spec))
	defer cancel()

	// One reader owns the stream of the device in use, so no message is lost to a timeout. A spec of a personal agent may go on
	// on another device of the person (ADR 0063): the reader of the device put down stops, and the new device starts the
	// conversation with the agent anew, through a gateway of its own.
	agentMsgs := make(chan string, 64)
	var conv *robotelos.Conversation
	stopReading := func() {}
	use := func(c *robotelos.Client) {
		stopReading()
		var err error
		if conv, err = c.Start(ctx, "concierge", spec.UseCase); err != nil {
			t.Fatal(err)
		}
		reading, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		stopReading = func() { stop(); <-done }
		go func(conv *robotelos.Conversation) {
			defer close(done)
			for {
				m, err := conv.Next(reading)
				if err != nil {
					return
				}
				if !m.Mine {
					agentMsgs <- m.Text
				}
			}
		}(conv)
	}
	defer func() { stopReading() }() //nolint:gocritic // stopReading is the one of the device in use at the end, not at this line
	device := ""
	if spec.Personal {
		use(w.connect(w.personalGateway("prod"), alice))
	} else {
		use(w.client)
	}

	started := time.Now()
	user := evals.NewScriptedUser(spec)
	var tr evals.Transcript
	add := func(role, text, intent, branch string) {
		tr = append(tr, evals.Entry{Seq: len(tr) + 1, Role: role, Text: text, At: time.Now(), Intent: intent, Branch: branch})
	}
	drain := func(idle time.Duration) {
		for {
			select {
			case m := <-agentMsgs:
				add("agent", m, "", "")
			case <-time.After(idle):
				return
			case <-ctx.Done():
				return
			}
		}
	}

	for turn := 0; turn < spec.Stop.MaxTurns; turn++ {
		utt, branch, ok := user.Next(tr)
		if !ok {
			break
		}
		if utt.Device != device {
			device = utt.Device
			if spec.Personal {
				use(w.connect(w.personalGateway("prod"), alice))
			} else {
				use(w.client) // another conversation of the same person (ADR 0065)
			}
			add("event", "the person went on on "+device, "", branch)
		}
		w.interp.On(utt.Say, interpretationFor(utt))
		if err := conv.Send(ctx, utt.Say); err != nil {
			t.Fatal(err)
		}
		add("user", utt.Say, utt.Intent, branch)
		w.settle(ctx, utt.Intent)
		drain(300 * time.Millisecond)
	}
	return evals.Result{Spec: spec, Transcript: tr, State: w.state(), Duration: time.Since(started)}, w
}

// interpretationFor is the scripted classifier's answer for an utterance: the intent
// the spec says a correct classifier finds. With a real model this is replaced by the
// model's own answer, and the spec's intent becomes the label it is scored against.
func interpretationFor(u evals.Utterance) string {
	switch u.Intent {
	case evals.IntentWork:
		return InterpretWork
	case evals.IntentChat:
		return InterpretChat()
	case evals.IntentQuestion:
		return InterpretQuestion(u.Say)
	case evals.IntentSilent:
		return InterpretSilent
	case evals.IntentStatus:
		return InterpretStatus
	case evals.IntentAmend:
		return InterpretAmend
	default:
		return InterpretThanksAndWork
	}
}

// settle waits until the consequences of an utterance have happened: for work, until
// every run has finished; otherwise until the turn is done.
func (w *world) settle(ctx context.Context, intent string) {
	w.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		turnsOpen := w.count(`SELECT count(*) FROM robotelos_agent_turns WHERE status <> 'DONE'`)
		runsOpen := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status NOT IN ('COMPLETED', 'PAUSED')`)
		if turnsOpen == 0 && runsOpen == 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	if intent != "" {
		w.t.Logf("settle: timed out after %s", intent)
	}
}

// state is the snapshot of durable effects that criteria can check.
func (w *world) state() map[string]string {
	reservations, _ := w.rest.Counts()
	n := func(table string) string { return strconv.Itoa(w.count(`SELECT count(*) FROM ` + table)) }
	return map[string]string{
		"runs":         n("robotelos_engine_runs"),
		"goals":        n("robotelos_goals"),
		"operations":   n("robotelos_engine_operations"),
		"reservations": strconv.Itoa(reservations),
		// conversations is how many there are: one for a person on several devices with a personal agent.
		"conversations": n("robotelos_conversations"),
	}
}

// The specs are data files; this keeps them honest as a corpus too.
func TestSpecFilesAreValidAndUnique(t *testing.T) {
	files, _ := filepath.Glob("testdata/specs/*.json")
	seen := map[string]bool{}
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		spec, err := evals.Decode(raw)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if seen[spec.ID] {
			t.Errorf("duplicate id %s", spec.ID)
		}
		seen[spec.ID] = true
		if !strings.HasPrefix(filepath.Base(f), spec.ID) {
			t.Errorf("%s: the file name should start with the id %q", f, spec.ID)
		}
	}
}
