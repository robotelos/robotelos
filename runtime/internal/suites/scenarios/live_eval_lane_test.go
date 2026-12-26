//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// stubModel answers every role with fixed words and counts the calls: it stands in for the real model of the live lane.
type stubModel struct{ planned, inferred, written, chosen, contacts int }

func (s *stubModel) Complete(context.Context, engine.ModelRequest) (json.RawMessage, error) {
	s.planned++
	return json.RawMessage(`{"real":"plan"}`), nil
}

func (s *stubModel) Infer(context.Context, interaction.Request) (json.RawMessage, error) {
	s.inferred++
	return json.RawMessage(`{"real":"interpretation"}`), nil
}

func (s *stubModel) Generate(context.Context, narrator.Request) (json.RawMessage, error) {
	s.written++
	return json.RawMessage(`{"real":"message"}`), nil
}

func (s *stubModel) Choose(context.Context, interaction.ChooseRequest) (json.RawMessage, error) {
	s.chosen++
	return json.RawMessage(`{"real":"choice"}`), nil
}

func (s *stubModel) Contacts(context.Context, string) ([]string, error) {
	s.contacts++
	return []string{"phone"}, nil
}

// In the live lane the scripted fakes hand every call to the real model and still record it, so every state a spec reads of them is
// there (robotelos/robotelos#974). The script is not asked: a turn it does not know is no error.
func TestTheScriptedModelsHandEveryCallToTheRealOneAndKeepRecording(t *testing.T) {
	stub := &stubModel{}
	m, in, n, c := NewScriptedModel(`{"scripted":"plan"}`), NewScriptedInterpreter(), NewScriptedNarrator(), NewScriptedChooser()
	m.real, in.real, n.real, n.realContacts, c.real = stub, stub, stub, stub, stub
	ctx := context.Background()
	got := map[string]string{}
	raw, _ := m.Complete(ctx, engine.ModelRequest{Kind: "plan"})
	got["plan"] = string(raw)
	_, _ = m.Complete(ctx, engine.ModelRequest{Kind: "rhythm"})
	raw, err := in.Infer(ctx, interaction.Request{TurnText: "words the script never heard"})
	if err != nil {
		t.Fatal(err)
	}
	got["interpretation"] = string(raw)
	raw, _ = n.Generate(ctx, narrator.Request{Facts: []narrator.Fact{{ID: "f1", Kind: narrator.KindUserMessage}}})
	got["message"] = string(raw)
	raw, _ = c.Choose(ctx, interaction.ChooseRequest{TurnText: "that one"})
	got["choice"] = string(raw)
	kinds, _ := n.Contacts(ctx, "call them")
	for role, answer := range got {
		if answer != `{"real":"`+role+`"}` {
			t.Errorf("%s: answered %s, not by the real model", role, answer)
		}
	}
	if stub.planned != 2 || stub.inferred != 1 || stub.written != 1 || stub.chosen != 1 || stub.contacts != 1 || len(kinds) != 1 {
		t.Errorf("the real model was asked %+v", stub)
	}
	if m.Calls() != 1 || m.RhythmCalls() != 1 || len(in.Seen()) != 1 || n.Calls() != 1 || len(n.Requests()) != 1 || len(c.Asked()) != 1 {
		t.Errorf("recorded: plans %d, rhythms %d, turns %d, messages %d, choices %d", m.Calls(), m.RhythmCalls(), len(in.Seen()), n.Calls(), len(c.Asked()))
	}
}

// A live run is measured by the criteria of the live profile and appended to the record; it never fails the test, and the record reads
// back for the report.
func TestALiveRunIsRecordedAndNeverFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live.jsonl")
	t.Setenv("ROBOTELOS_EVAL_MODE", evals.ProfileLive)
	t.Setenv("ROBOTELOS_EVAL_REPORT", path)
	spec := evals.Spec{ID: "a-journey", Start: evals.Utterance{Say: "find me something"}, Success: []evals.Criterion{
		{Kind: evals.CritAgentSaid, Value: "scripted words", Profile: evals.ProfileScripted},
		{Kind: evals.CritAgentSaid, Value: "found"},
		{Kind: evals.CritAgentNeverSaid, Value: "booked"},
	}}
	now := time.Now()
	res := evals.Result{Spec: spec, Duration: 2 * time.Second, Transcript: evals.Transcript{
		{Seq: 1, Role: "user", Text: "find me something", At: now},
		{Seq: 2, Role: "agent", Text: "I booked it.", At: now.Add(time.Second)},
	}}
	was := liveJudge
	liveJudge = nil // no judge: this world has no database to read effects from
	t.Cleanup(func() { liveJudge = was })
	w := &world{model: NewScriptedModel("{}"), narr: NewScriptedNarrator(), interp: NewScriptedInterpreter(), chooser: NewScriptedChooser()}
	grade(t, w, spec, res)
	if t.Failed() {
		t.Fatal("a live run failed the test")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	runs, err := evalkit.ReadJourneyRuns(f)
	if err != nil || len(runs) != 1 {
		t.Fatalf("%d runs: %v", len(runs), err)
	}
	r := runs[0]
	if r.Spec != "a-journey" || r.Criteria != 2 || len(r.Failed) != 2 || r.Turns != 1 || r.Replies != 1 || r.Prompts["narrator"] == "" || r.Seconds != 2 {
		t.Errorf("recorded %+v", r)
	}
	if !strings.Contains(strings.Join(r.Failed, "\n"), "booked") {
		t.Errorf("the failed criteria are not named: %v", r.Failed)
	}
	if r.Lane != evals.ProfileLive || r.Measures == nil {
		t.Errorf("lane %q, measures %+v", r.Lane, r.Measures)
	}
}

// The scripted lane records its runs with their success measures when a record is named, the baselines of robotelos/robotelos#975: the
// questions the person was asked, a message seen twice, a return after leaving, and whether the goal held.
func TestAScriptedRunIsRecordedWithItsMeasures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scripted.jsonl")
	t.Setenv("ROBOTELOS_EVAL_MODE", "")
	t.Setenv("ROBOTELOS_EVAL_REPORT", path)
	spec := evals.Spec{
		ID: "a-journey", Start: evals.Utterance{Say: "find me something"},
		Branches: []evals.Branch{{ID: "back", Then: evals.Utterance{Rejoin: true}}},
		Success:  []evals.Criterion{{Kind: evals.CritStateEquals, Key: "goal_status", Value: "ACHIEVED"}},
	}
	now := time.Now()
	res := evals.Result{Spec: spec, State: map[string]string{"goal_status": "ACHIEVED"}, Transcript: evals.Transcript{
		{Seq: 1, Role: "user", Text: "find me something", At: now},
		{Seq: 2, Role: "agent", Text: "Which day?", At: now},
		{Seq: 3, Role: "event", Text: "back again", At: now, Branch: "back"},
		{Seq: 4, Role: "agent", Text: "Which day?", At: now},
	}}
	n := NewScriptedNarrator()
	_, _ = n.Generate(context.Background(), narrator.Request{Facts: []narrator.Fact{{ID: "f1", Kind: narrator.KindPlanNeedsInput}}})
	w := &world{model: NewScriptedModel("{}"), narr: n, interp: NewScriptedInterpreter(), chooser: NewScriptedChooser()}
	grade(t, w, spec, res)
	if t.Failed() {
		t.Fatal("a run whose criteria held failed")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	runs, err := evalkit.ReadJourneyRuns(f)
	if err != nil || len(runs) != 1 {
		t.Fatalf("%d runs: %v", len(runs), err)
	}
	m := runs[0].Measures
	if runs[0].Lane != evals.ProfileScripted || m == nil || !m.GoalHeld || m.Questions != 1 || m.Duplicates != 1 || !m.Rejoined || !runs[0].Passed() {
		t.Errorf("recorded %+v with measures %+v", runs[0], m)
	}
}
