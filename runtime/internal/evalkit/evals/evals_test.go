// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

const specJSON = `{
  "id": "book-table", "version": 1, "use_case": "restaurant booking", "goal": "a confirmed table",
  "persona": {"name": "Alice", "traits": ["impatient"]},
  "modifiers": [{"kind": "typos", "seed": 7, "rate": 1}],
  "start": {"say": "Book a table for two at 19:00", "intent": "work"},
  "branches": [{"id": "thanks", "when": {"agent_said_contains": "done"}, "then": {"say": "Thanks", "intent": "chat"}}],
  "success_criteria": [{"kind": "agent_said", "value": "done"}, {"kind": "state_equals", "key": "runs", "value": "1"}],
  "stop_conditions": {"max_turns": 6, "max_seconds": 30}
}`

func TestSpecDecodeIsStrict(t *testing.T) {
	if _, err := Decode([]byte(specJSON)); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"unknown field":    strings.Replace(specJSON, `"goal"`, `"extra": 1, "goal"`, 1),
		"unknown intent":   strings.Replace(specJSON, `"intent": "work"`, `"intent": "shout"`, 1),
		"unknown modifier": strings.Replace(specJSON, `"typos"`, `"swear"`, 1),
		"no criteria":      strings.Replace(specJSON, `"success_criteria": [`, `"success_criteria": [], "x": [`, 1),
		"branch no cond":   strings.Replace(specJSON, `"when": {"agent_said_contains": "done"}`, `"when": {}`, 1),
		"no stop":          strings.Replace(specJSON, `"max_turns": 6`, `"max_turns": 0`, 1),
		"trailing":         specJSON + `{}`,
		"not json":         `hello`,
	}
	for name, raw := range cases {
		if _, err := Decode([]byte(raw)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestExpectedEffectContractsAreValidated(t *testing.T) {
	raw := strings.Replace(specJSON, `"success_criteria":`, `"expected_effects":[{"capability":"restaurant.reserve","count":1,"input":{"party_size":2}}], "success_criteria":`, 1)
	if _, err := Decode([]byte(raw)); err != nil {
		t.Fatalf("valid expected effect: %v", err)
	}
	cases := map[string]string{
		"blank capability": strings.Replace(raw, `"restaurant.reserve"`, `" "`, 1),
		"negative count":   strings.Replace(raw, `"count":1`, `"count":-1`, 1),
		"invalid input":    strings.Replace(raw, `"party_size":2`, `"party_size":NaN`, 1),
		"duplicate capability": strings.Replace(raw,
			`"expected_effects":[{"capability":"restaurant.reserve","count":1,"input":{"party_size":2}}]`,
			`"expected_effects":[{"capability":"restaurant.reserve","count":1},{"capability":"restaurant.reserve","count":0}]`, 1),
	}
	for name, input := range cases {
		if _, err := Decode([]byte(input)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
}

func TestExpectedEffectWindowsAreValidated(t *testing.T) {
	with := func(effect string) string {
		return strings.Replace(specJSON, `"success_criteria":`, `"expected_effects":[`+effect+`], "success_criteria":`, 1)
	}
	valid := map[string]string{
		"max only":          `{"capability":"x","max":1}`,
		"min only":          `{"capability":"x","min":2}`,
		"window":            `{"capability":"x","min":1,"max":2}`,
		"min equals max":    `{"capability":"x","min":2,"max":2}`,
		"max zero is none":  `{"capability":"x","max":0}`,
		"min zero, max one": `{"capability":"x","min":0,"max":1}`,
		"exact as before":   `{"capability":"x","count":1}`,
	}
	for name, effect := range valid {
		if _, err := Decode([]byte(with(effect))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	invalid := map[string]struct{ effect, want string }{
		"count with max":  {`{"capability":"x","count":1,"max":2}`, "count"},
		"count with min":  {`{"capability":"x","count":1,"min":1}`, "count"},
		"min above max":   {`{"capability":"x","min":3,"max":2}`, "min"},
		"negative min":    {`{"capability":"x","min":-1}`, "min"},
		"negative max":    {`{"capability":"x","max":-1}`, "max"},
		"bounds nothing":  {`{"capability":"x","min":0}`, "bounds nothing"},
		"min zero no max": {`{"capability":"x","min":0,"count":0}`, "bounds nothing"},
	}
	for name, tc := range invalid {
		_, err := Decode([]byte(with(tc.effect)))
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want ErrInvalid naming %q", name, err, tc.want)
		}
	}
	if err := func() error { _, err := Decode([]byte(with(`{"capability":"x","count":1,"max":2}`))); return err }(); err == nil ||
		!strings.Contains(err.Error(), "count") || !strings.Contains(err.Error(), "min") || !strings.Contains(err.Error(), "max") {
		t.Errorf("the message names count, min and max: %v", err)
	}
	s, err := Decode([]byte(with(`{"capability":"x","min":0,"max":1}`)))
	if err != nil {
		t.Fatal(err)
	}
	if e := s.ExpectedEffects[0]; e.Min == nil || *e.Min != 0 || e.Max == nil || *e.Max != 1 {
		t.Errorf("min and max decode as set values: %+v", e)
	}
}

func TestExpectedAgentDraftReadBackContractsAreValidated(t *testing.T) {
	raw := strings.Replace(specJSON, `"success_criteria":`, `"expected_agent_drafts":[{"account_id":"acct-1","count":1,"name":"Billing helper","model_id":"model-1","model_version_id":"model-ver-2"}], "success_criteria":`, 1)
	s, err := Decode([]byte(raw))
	if err != nil || len(s.ExpectedAgentDrafts) != 1 || s.ExpectedAgentDrafts[0].ModelVersionID != "model-ver-2" {
		t.Fatalf("valid expected draft: spec=%+v err=%v", s.ExpectedAgentDrafts, err)
	}
	for name, input := range map[string]string{
		"missing account": strings.Replace(raw, `"account_id":"acct-1",`, ``, 1),
		"missing name":    strings.Replace(raw, `"name":"Billing helper",`, ``, 1),
		"zero count":      strings.Replace(raw, `"count":1`, `"count":0`, 1),
		"duplicate scope": strings.Replace(raw,
			`"model_version_id":"model-ver-2"}]`,
			`"model_version_id":"model-ver-2"},{"account_id":"acct-1","count":1,"name":"Billing helper","model_id":"model-1","model_version_id":"model-ver-2"}]`, 1),
	} {
		if _, err := Decode([]byte(input)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
}

func TestModifiersAreDeterministicAndChangeTheText(t *testing.T) {
	mods := []Modifier{{Kind: ModTypos, Seed: 7, Rate: 1}}
	a := ApplyModifiers("Book a table for two at seven", mods, 0)
	b := ApplyModifiers("Book a table for two at seven", mods, 0)
	if a != b {
		t.Errorf("not repeatable: %q vs %q", a, b)
	}
	if a == "Book a table for two at seven" {
		t.Error("the typo modifier changed nothing")
	}
	if ApplyModifiers("hello", []Modifier{{Kind: ModShout}}, 0) != "HELLO" {
		t.Error("shout")
	}
	if got := ApplyModifiers("hello", []Modifier{{Kind: ModFiller, Text: "um,"}}, 0); got != "um, hello" {
		t.Errorf("filler: %q", got)
	}
}

func TestScriptedUserFollowsBranchesOnce(t *testing.T) {
	spec, _ := Decode([]byte(specJSON))
	u := NewScriptedUser(spec)
	first, branch, ok := u.Next(nil)
	if !ok || branch != "" || first.Intent != IntentWork || first.Say == "Book a table for two at 19:00" {
		t.Fatalf("start %+v %q %v", first, branch, ok)
	}
	tr := Transcript{{Role: "user"}, {Role: "agent", Text: "On it"}}
	if _, _, ok := u.Next(tr); ok {
		t.Error("the branch fired before its condition")
	}
	tr = append(tr, Entry{Role: "agent", Text: "Done: table"})
	x, branch, ok := u.Next(tr)
	if !ok || branch != "thanks" || x.Intent != IntentChat {
		t.Fatalf("branch %+v %q %v", x, branch, ok)
	}
	if _, _, ok := u.Next(tr); ok {
		t.Error("a branch fired twice")
	}
}

func TestEvaluateChecksEveryCriterion(t *testing.T) {
	spec, _ := Decode([]byte(specJSON))
	res := Result{Transcript: Transcript{{Role: "agent", Text: "On it"}}, State: map[string]string{"runs": "1"}}
	fs := Evaluate(spec, res)
	if Passed(fs) || fs[0].Pass || !fs[1].Pass {
		t.Fatalf("%+v", fs)
	}
	res.Transcript = append(res.Transcript, Entry{Role: "agent", Text: "Done: table"})
	if !Passed(Evaluate(spec, res)) {
		t.Fatal("should pass now")
	}
	more := []Criterion{{Kind: CritAgentNeverSaid, Value: "paid"}, {Kind: CritMinAgentMessages, N: 3}, {Kind: CritMaxAgentMessages, N: 1}}
	spec.Success = more
	fs = Evaluate(spec, res)
	if !fs[0].Pass || fs[1].Pass || fs[2].Pass {
		t.Errorf("%+v", fs)
	}
}

func TestPassPowK(t *testing.T) {
	if PassAt1(10, 8) != 0.8 {
		t.Error("pass@1")
	}
	// All trials passed: reliable at any k.
	if PassPowK(8, 8, 8) != 1 {
		t.Error("all passed")
	}
	// 8 of 10 passed: all 8 drawn trials pass in 1 of 45 draws, not 80%.
	if got := PassPowK(10, 8, 8); math.Abs(got-1.0/45) > 1e-12 {
		t.Errorf("pass^8 = %v", got)
	}
	if PassPowK(5, 2, 3) != 0 || PassPowK(5, 5, 6) != 0 {
		t.Error("impossible cases must be 0")
	}
}

func TestCassetteRecordsThenReplaysAndMissesOnChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "narrator.json")
	rec, err := NewCassette(path, Record)
	if err != nil {
		t.Fatal(err)
	}
	live := &countingNarrator{answer: `{"text":"On it.","asserts":[{"kind":"WORK_ACCEPTED","fact":"w1"}]}`}
	req := narrator.Request{Prompt: prompts.Narrator(), Facts: []narrator.Fact{{ID: "w1", Kind: narrator.KindWorkAccepted}}}
	if _, err := (RecordedNarrator{Inner: live, Cassette: rec}).Generate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if err := rec.Save(); err != nil || rec.Len() != 1 {
		t.Fatalf("%v %d", err, rec.Len())
	}

	replay, err := NewCassette(path, Replay)
	if err != nil {
		t.Fatal(err)
	}
	r := RecordedNarrator{Cassette: replay} // no live model at all
	got, err := r.Generate(context.Background(), req)
	if err != nil || !strings.Contains(string(got), "On it.") || live.calls != 1 {
		t.Fatalf("%s %v live calls %d", got, err, live.calls)
	}
	// Another request, or another prompt version, is a miss, never a stale pass.
	other := req
	other.Facts = []narrator.Fact{{ID: "w2", Kind: narrator.KindWorkAccepted}}
	if _, err := r.Generate(context.Background(), other); !errors.Is(err, ErrNoRecording) {
		t.Errorf("changed request: %v", err)
	}
	newer := req
	newer.Prompt.Hash = "000000000000"
	if _, err := r.Generate(context.Background(), newer); !errors.Is(err, ErrNoRecording) {
		t.Errorf("changed prompt: %v", err)
	}
	if _, err := NewCassette(filepath.Join(t.TempDir(), "missing.json"), Replay); err == nil {
		t.Error("replaying a missing cassette must fail")
	}
}

func TestCassetteDoesNotRecordFailures(t *testing.T) {
	c, _ := NewCassette(filepath.Join(t.TempDir(), "x.json"), Record)
	_, err := c.Do("t", "p", map[string]int{"a": 1}, func() (json.RawMessage, error) { return nil, errors.New("503") })
	if err == nil || c.Len() != 0 {
		t.Fatalf("%v, %d recordings", err, c.Len())
	}
}

type countingNarrator struct {
	answer string
	calls  int
}

func (c *countingNarrator) Generate(context.Context, narrator.Request) (json.RawMessage, error) {
	c.calls++
	return json.RawMessage(c.answer), nil
}

// A criterion can be for one profile of the system under test; an unknown profile is refused,
// so that a typo does not silently switch a check off.
func TestACriterionMayNameTheProfileItIsFor(t *testing.T) {
	ok := strings.Replace(specJSON, `{"kind": "agent_said", "value": "done"}`, `{"kind": "agent_said", "value": "done", "profile": "scripted"}`, 1)
	s, err := Decode([]byte(ok))
	if err != nil || s.Success[0].Profile != ProfileScripted {
		t.Fatalf("%v %+v", err, s.Success)
	}
	bad := strings.Replace(specJSON, `{"kind": "agent_said", "value": "done"}`, `{"kind": "agent_said", "value": "done", "profile": "scriptd"}`, 1)
	if _, err := Decode([]byte(bad)); err == nil {
		t.Error("an unknown profile must be refused")
	}
	if !(Criterion{}).AppliesTo(ProfileLive) || !(Criterion{Profile: ProfileScripted}).AppliesTo(ProfileScripted) || (Criterion{Profile: ProfileScripted}).AppliesTo(ProfileLive) {
		t.Error("a criterion without a profile applies to every profile, one with a profile only to it")
	}
}
