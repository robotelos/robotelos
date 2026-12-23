//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/compose"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// The live lane of the open-slot path (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, steps C and D): the interpreter, the
// planner and the narrator are a real model, served by Ollama. It skips unless ROBOTELOS_EVAL_OLLAMA_URL is set. The fixture lane
// (openslots_test.go) shows that the code does what a script says; only a real model shows that a person's words reach the step.
//
//	ROBOTELOS_EVAL_OLLAMA_URL=http://127.0.0.1:11434 ROBOTELOS_EVAL_MODEL=gemma4:12b go test -tags=integration ./runtime/internal/suites/scenarios -run TestLive -v

// liveRec holds the recording interpreter of each live test, by name.
var liveRec = map[string]*recordingInterpreter{}

func liveWorld(t *testing.T) (*world, string) {
	t.Helper()
	url := os.Getenv("ROBOTELOS_EVAL_OLLAMA_URL")
	if url == "" {
		t.Skip("set ROBOTELOS_EVAL_OLLAMA_URL to run this scenario against a real model")
	}
	name := os.Getenv("ROBOTELOS_EVAL_MODEL")
	if name == "" {
		name = "qwen3:8b"
	}
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: url, Interpreter: models.Spec{Name: name}, Narrator: models.Spec{Name: name}, Planner: models.Spec{Name: name},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Warm up: the first call loads the model into memory, which takes longer for a large model than the scenario may wait.
	_, _ = interaction.Interpreter{Model: m.Interpreter()}.Interpret(context.Background(), "hello", nil, nil)
	rec := &recordingInterpreter{inner: m.Interpreter()}
	w := newWorldWith(t, alice, &compose.Models{Interpreter: rec, Narrator: m.Narrator(), Planner: m.Planner()})
	liveRec[t.Name()] = rec
	w.catalog = RestaurantRegistry()
	return w, name
}

// achieved waits for the Goal and, when it does not come, says where the work stands: a real model fails in ways a script cannot,
// and "timed out" alone does not say which part did not work.
func (w *world) achieved() {
	w.t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	w.t.Fatalf("the Goal was not achieved after the answer:\n%s", w.liveState())
}

// The two ways a real planner can come to ask: it returns the plan with the value marked as a placeholder, and the step waits for
// it (pathOpenSlot); or it returns its own question and no plan, and the run ends with the question (pathQuestionFirst). Which one
// it takes is the model's choice, and both have to work.
const (
	pathOpenSlot      = "open slot"
	pathQuestionFirst = "question first"
)

// asked waits until the person is asked for the value, by either path, and says which. When nobody asks, it says what the real
// model did instead.
func (w *world) asked() string {
	w.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		switch {
		case w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND task_key <> ''`) == 1:
			return pathOpenSlot
		case w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND task_key = ''`) == 1:
			return pathQuestionFirst
		}
		time.Sleep(100 * time.Millisecond)
	}
	w.t.Fatalf("nobody asked for the value:\n%s", w.liveState())
	return ""
}

// liveState says where the work stands, with what the planner answered.
func (w *world) liveState() string {
	var b strings.Builder
	for _, q := range []struct{ what, sql string }{
		{"planner answer", `SELECT coalesce(result::text, error) FROM robotelos_engine_operations WHERE op_key = 'm1'`},
		{"commands", `SELECT string_agg(kind || ' ' || status || ' ' || outcome || ' ' || payload::text, E'\n') FROM robotelos_engine_commands`},
		{"waits", `SELECT string_agg(kind || ' ' || task_key || ' ' || status || ' v' || version::text, E'\n') FROM robotelos_engine_waits`},
		{"operations", `SELECT string_agg(substr(run_id, 5, 6) || ' ' || op_key || ' ' || state || ' attempt=' || attempt::text || ' ' || coalesce(left(error, 120), ''), E'\n') FROM robotelos_engine_operations`},
		{"runs", `SELECT string_agg(run_id || ' ' || status || ' ' || coalesce(pause_reason, '') || ' goal=' || coalesce(goal_id, ''), E'
') FROM robotelos_engine_runs`},
		{"goals", `SELECT string_agg(goal_id || ' ' || status, E'
') FROM robotelos_goals`},
	} {
		fmt.Fprintf(&b, "%s:\n%s\n", q.what, w.str(q.sql))
	}
	// What the real interpreter made of each turn.
	if rec := liveRec[w.t.Name()]; rec != nil {
		fmt.Fprintf(&b, "the interpreter:\n%s\n", rec.lines())
	}
	return b.String()
}

func TestLiveAnOpenSlotIsAskedAndAnsweredInTheConversation(t *testing.T) {
	w, name := liveWorld(t)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()

	if err := c.conv.Send(w.ctx, "Please book a table for tonight at 19:00."); err != nil {
		t.Fatal(err)
	}
	path := w.asked()
	var goal string
	if path == pathOpenSlot {
		_, _, _, o := w.waiting() // the plan was adopted and the step waits for the number of people
		if len(o.Asks) != 1 || o.Asks[0].Field != "party_size" {
			t.Fatalf("the model asked for %+v, want the number of people", o.Asks)
		}
		if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACTIVE'`); n != 1 {
			t.Fatalf("%d active goals while the step waits, want 1", n)
		}
		goal = w.str(`SELECT goal_id FROM robotelos_engine_runs`)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Fatalf("the provider was called (%d, %d) before the person answered", n, inv)
	}

	if err := c.conv.Send(w.ctx, "four people"); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if path == pathOpenSlot {
		if got := w.str(`SELECT goal_id FROM robotelos_engine_runs`); got != goal || w.count(`SELECT count(*) FROM robotelos_goals`) != 1 {
			t.Errorf("the answer did not go on with the Goal that was adopted")
		}
	}
	input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`)
	if !strings.Contains(input, `"party_size":4`) {
		t.Errorf("the step was sent with %s, want the 4 the person said, as a number", input)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations took effect, want exactly 1", n)
	}
	t.Logf("model %s took the %q path, end to end with the real interpreter, planner and narrator", name, path)
}

// A person who answers in German and with words gets the same result.
func TestLiveAnAnswerInGermanWordsFillsTheStep(t *testing.T) {
	w, name := liveWorld(t)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	if err := c.conv.Send(w.ctx, "Please book a table for tonight at 19:00."); err != nil {
		t.Fatal(err)
	}
	path := w.asked()
	if err := c.conv.Send(w.ctx, "wir sind zu dritt"); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); !strings.Contains(input, `"party_size":3`) {
		t.Errorf("the step was sent with %s, want 3", input)
	}
	t.Logf("model %s took the %q path", name, path)
}

// A real model with a plan of two things, a table and a taxi after it, of which only the number of people is missing. However the model
// comes to ask (a plan with an open value, or its own question), the person is asked and gives the number, and both things are done once:
// the table with the number, the taxi with the time of the request. (A person who answers and, in the same message, changes the taxi is a
// harder case, measured separately: the interpreter reads it as an answer on some models and not on others, and the change is not carried
// out. See the ledger.)
func TestLiveATableAndATaxiWithOneValueMissing(t *testing.T) {
	w, name := liveWorld(t)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	if err := c.conv.Send(w.ctx, "Please book a table for tonight at 19:00 and a taxi at 18:30."); err != nil {
		t.Fatal(err)
	}
	path := w.asked()
	if err := c.conv.Send(w.ctx, "four people"); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve' AND op_key LIKE 'c/%'`); !strings.Contains(input, `"party_size":4`) {
		t.Errorf("the table was sent with %s, want 4 people", input)
	}
	if input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = 'taxi.book' AND op_key LIKE 'c/%'`); !strings.Contains(input, `"time":"18:30"`) {
		t.Errorf("the taxi was sent with %s, want 18:30", input)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d tables, want 1", n)
	}
	if n, _ := w.taxi.Counts(); n != 1 {
		t.Errorf("%d taxis, want 1", n)
	}
	t.Logf("model %s took the %q path", name, path)
}

// An answer and a change in one sentence with a real model: "four people, and make the taxi 18:30". On the path where the plan keeps
// the open value, the change must reach the taxi, which the person had set to 19:00. On the path where the model asks its own question,
// the whole answer is planned again from the words, and what the model makes of the taxi is its own reading: there only the number of
// people is held to.
func TestLiveAnAnswerAndAChangeInOneSentence(t *testing.T) {
	w, name := liveWorld(t)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	if err := c.conv.Send(w.ctx, "Please book a table for tonight at 19:00 and a taxi at 19:00."); err != nil {
		t.Fatal(err)
	}
	path := w.asked()
	if err := c.conv.Send(w.ctx, "four people, and make the taxi 18:30"); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve' AND op_key LIKE 'c/%'`); !strings.Contains(input, `"party_size":4`) {
		t.Errorf("the table was sent with %s, want 4 people", input)
	}
	taxi := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = 'taxi.book' AND op_key LIKE 'c/%'`)
	if path == pathOpenSlot && !strings.Contains(taxi, `"time":"18:30"`) {
		t.Errorf("the taxi was sent with %s: the change must reach it", taxi)
	}
	t.Logf("model %s took the %q path; the taxi was sent with %s", name, path, taxi)
}

// recordingInterpreter passes every request to the real interpreter and keeps the turn and what came back, so that a failed live run
// shows what the model made of each turn.
type recordingInterpreter struct {
	inner interaction.Model
	mu    sync.Mutex
	log   []string
}

func (r *recordingInterpreter) Infer(ctx context.Context, req interaction.Request) (json.RawMessage, error) {
	raw, err := r.inner.Infer(ctx, req)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.log = append(r.log, fmt.Sprintf("%q open=%d known=%d work=%v -> %s (err %v)", req.TurnText, len(req.OpenFields), len(req.KnownFields), req.OpenWork, raw, err))
	return raw, err
}

func (r *recordingInterpreter) lines() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.log, "\n")
}
