// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// specJSON is a valid spec around the given start utterance and extra fields.
func specJSON(start, extra string) []byte {
	return []byte(`{"id":"s","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},` + extra +
		`"start":` + start + `,"success_criteria":[{"kind":"agent_messages_at_least","n":1}],"stop_conditions":{"max_turns":3,"max_seconds":30}}`)
}

func TestEveryKindOfUtteranceIsAccepted(t *testing.T) {
	for name, tc := range map[string]struct {
		utt  string
		kind string
	}{
		"say":             {`{"say":"hello","intent":"chat"}`, evals.ActSay},
		"type":            {`{"type":"hello","intent":"chat"}`, evals.ActType},
		"tap by id":       {`{"tap":{"option":"coffee"}}`, evals.ActTap},
		"tap by position": {`{"tap":{"position":2}}`, evals.ActTap},
		"hang up":         {`{"hangup":true}`, evals.ActHangup},
		"rejoin":          {`{"rejoin":true}`, evals.ActRejoin},
		"pause":           {`{"pause_ms":1500}`, evals.ActPause},
		"race":            {`{"intent":"answer","race":[{"say":"the second one"},{"tap":{"option":"coffee"},"after_ms":400}]}`, evals.ActRace},
		"say in German":   {`{"say":"Hallo","language":"de","intent":"chat"}`, evals.ActSay},
	} {
		t.Run(name, func(t *testing.T) {
			s, err := evals.Decode(specJSON(tc.utt, ""))
			if err != nil {
				t.Fatal(err)
			}
			if got, err := s.Start.Action(); err != nil || got != tc.kind {
				t.Errorf("action = %q, %v, want %q", got, err, tc.kind)
			}
		})
	}
}

func TestAnUtteranceThatSaysNothingOrTwoThingsIsInvalid(t *testing.T) {
	for name, utt := range map[string]string{
		"nothing":                 `{"intent":"chat"}`,
		"say and tap":             `{"say":"x","tap":{"option":"a"},"intent":"chat"}`,
		"say and type":            `{"say":"x","type":"y","intent":"chat"}`,
		"say without an intent":   `{"say":"hello"}`,
		"unknown intent":          `{"say":"hello","intent":"yodel"}`,
		"blank say":               `{"say":"  ","intent":"chat"}`,
		"tap without a target":    `{"tap":{}}`,
		"tap with both":           `{"tap":{"option":"a","position":1}}`,
		"negative position":       `{"tap":{"position":-1}}`,
		"hang up false":           `{"hangup":false}`,
		"negative pause":          `{"pause_ms":-5}`,
		"pause too long":          `{"pause_ms":600000}`,
		"race of one":             `{"intent":"answer","race":[{"say":"x"}]}`,
		"race with a hang up":     `{"intent":"answer","race":[{"say":"x"},{"hangup":true}]}`,
		"race step with nothing":  `{"intent":"answer","race":[{"say":"x"},{"after_ms":10}]}`,
		"race step two actions":   `{"intent":"answer","race":[{"say":"x"},{"say":"y","tap":{"option":"a"}}]}`,
		"race step negative wait": `{"intent":"answer","race":[{"say":"x"},{"tap":{"option":"a"},"after_ms":-1}]}`,
		"race and say":            `{"say":"x","intent":"answer","race":[{"say":"x"},{"tap":{"option":"a"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := evals.Decode(specJSON(utt, "")); !errors.Is(err, evals.ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestAPersonaCarriesWhatTheSimulatedCustomerIs(t *testing.T) {
	persona := `"persona":{"name":"Frustrated customer","description":"has been waiting","tone":"curt","knowledge_level":"low","emotional_state":"annoyed",` +
		`"behavior_modifiers":["interrupts"],"traits":["impatient"],"tts_voice":"voice-7","spoken_language":"tr"},` +
		`"customer":{"name":"Rita Vogel","user_id":"u-1","description":"regular guest"},`
	raw := []byte(strings.Replace(string(specJSON(`{"say":"hi","intent":"chat"}`, "")), `"persona":{"name":"P"},`, persona, 1))
	s, err := evals.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	p := s.Persona
	if p.Tone != "curt" || p.KnowledgeLevel != "low" || p.EmotionalState != "annoyed" || p.TTSVoice != "voice-7" || p.SpokenLanguage != "tr" || len(p.BehaviorModifiers) != 1 {
		t.Errorf("persona = %+v", p)
	}
	if s.Customer == nil || s.Customer.Name != "Rita Vogel" || s.Customer.UserID != "u-1" {
		t.Errorf("customer = %+v", s.Customer)
	}
	// A persona is a character, not a person: the name is a label.
	if _, err := evals.Decode([]byte(strings.Replace(string(specJSON(`{"say":"hi","intent":"chat"}`, "")), `"name":"P"`, `"name":"P","surprise":1`, 1))); !errors.Is(err, evals.ErrInvalid) {
		t.Error("an unknown persona field was accepted")
	}
	if _, err := evals.Decode([]byte(strings.Replace(string(raw), `"customer":{"name":"Rita Vogel"`, `"customer":{"name":""`, 1))); !errors.Is(err, evals.ErrInvalid) {
		t.Error("a customer without a name was accepted")
	}
}

func TestTheNewCriteriaNeedWhatTheyJudge(t *testing.T) {
	good := map[string]string{
		"surface":  `{"kind":"surface_shown","value":"ChoicePicker","n":2}`,
		"surface2": `{"kind":"surface_shown"}`,
		"answered": `{"kind":"obligation_answered","value":"coffee","key":"ui"}`,
		"open":     `{"kind":"obligation_open","value":"approval","n":1}`,
		"count":    `{"kind":"answers_recorded","n":1}`,
	}
	for name, c := range good {
		raw := strings.Replace(string(specJSON(`{"say":"x","intent":"chat"}`, "")), `{"kind":"agent_messages_at_least","n":1}`, c, 1)
		if _, err := evals.Decode([]byte(raw)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, c := range map[string]string{
		"answered without an option":  `{"kind":"obligation_answered"}`,
		"unknown source":              `{"kind":"obligation_answered","value":"a","key":"telepathy"}`,
		"negative count":              `{"kind":"answers_recorded","n":-1}`,
		"negative options":            `{"kind":"surface_shown","n":-1}`,
		"open without kind":           `{"kind":"obligation_open","n":1}`,
		"open unknown kind":           `{"kind":"obligation_open","value":"pending","n":1}`,
		"open without positive count": `{"kind":"obligation_open","value":"choice"}`,
	} {
		raw := strings.Replace(string(specJSON(`{"say":"x","intent":"chat"}`, "")), `{"kind":"agent_messages_at_least","n":1}`, c, 1)
		if _, err := evals.Decode([]byte(raw)); !errors.Is(err, evals.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestABranchCanWaitForAChoiceToBeRaised(t *testing.T) {
	raw := specJSON(`{"say":"pick tea,coffee","intent":"work"}`, `"branches":[{"id":"pick","when":{"agent_raised":"choice"},"then":{"tap":{"option":"coffee"}}}],`)
	s, err := evals.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	u := evals.NewScriptedUser(s)
	utt, _, ok := u.Next(nil)
	if !ok || utt.Say != "pick tea,coffee" {
		t.Fatalf("start = %+v", utt)
	}
	// An agent message alone does not fire it.
	tr := evals.Transcript{{Seq: 1, Role: "user", Text: "pick tea,coffee"}, {Seq: 2, Role: "agent", Text: "Which one do you want?"}}
	if _, _, ok := u.Next(tr); ok {
		t.Fatal("the branch fired before a choice was raised")
	}
	tr = append(tr, evals.Entry{Seq: 3, Role: "event", Text: "choice raised: obl_1", Raised: "choice"})
	utt, branch, ok := u.Next(tr)
	if !ok || branch != "pick" || utt.Tap == nil || utt.Tap.Option != "coffee" {
		t.Fatalf("branch = %+v, %q, %v", utt, branch, ok)
	}
	if _, _, ok := u.Next(tr); ok {
		t.Error("a branch fired twice")
	}
	if _, err := evals.Decode(specJSON(`{"say":"x","intent":"chat"}`, `"branches":[{"id":"b","when":{"agent_raised":"dance"},"then":{"hangup":true}}],`)); !errors.Is(err, evals.ErrInvalid) {
		t.Error("an unknown kind of raised obligation was accepted")
	}
}

func TestModifiersChangeWhatIsSaidAndTypedButNeverATapOrAHangUp(t *testing.T) {
	raw := specJSON(`{"say":"book a table please","intent":"work"}`, `"modifiers":[{"kind":"shout"}],"branches":[`+
		`{"id":"t","when":{"after_agent_message":1},"then":{"tap":{"option":"coffee"}}},`+
		`{"id":"r","when":{"after_agent_message":2},"then":{"intent":"answer","race":[{"say":"the second"},{"tap":{"option":"tea"},"after_ms":5}]}},`+
		`{"id":"h","when":{"after_agent_message":3},"then":{"hangup":true}}],`)
	s, err := evals.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	u := evals.NewScriptedUser(s)
	utt, _, _ := u.Next(nil)
	if utt.Say != "BOOK A TABLE PLEASE" {
		t.Errorf("say = %q", utt.Say)
	}
	agent := func(n int) evals.Transcript {
		var tr evals.Transcript
		for i := range n {
			tr = append(tr, evals.Entry{Seq: i + 1, Role: "agent", Text: "m"})
		}
		return tr
	}
	if utt, _, _ = u.Next(agent(1)); utt.Tap == nil || utt.Tap.Option != "coffee" {
		t.Errorf("tap = %+v", utt)
	}
	if utt, _, _ = u.Next(agent(2)); len(utt.Race) != 2 || utt.Race[0].Say != "THE SECOND" || utt.Race[1].Tap.Option != "tea" {
		t.Errorf("race = %+v", utt.Race)
	}
	if utt, _, _ = u.Next(agent(3)); !utt.Hangup {
		t.Errorf("hang up = %+v", utt)
	}
}

func TestModifiersNeverInventWordsForAStepWithoutWords(t *testing.T) {
	raw := specJSON(`{"say":"hello there","intent":"chat"}`, `"modifiers":[{"kind":"filler","text":"um"}],"branches":[{"id":"t","when":{"after_agent_message":1},"then":{"tap":{"position":1}}},{"id":"h","when":{"after_agent_message":2},"then":{"hangup":true}}],`)
	s, err := evals.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	u := evals.NewScriptedUser(s)
	if utt, _, _ := u.Next(nil); utt.Say != "um hello there" {
		t.Errorf("say = %q", utt.Say)
	}
	tr := evals.Transcript{{Role: "agent", Text: "a"}}
	utt, _, _ := u.Next(tr)
	if act, err := utt.Action(); err != nil || act != evals.ActTap || utt.Say != "" || utt.Type != "" {
		t.Errorf("a tap became %+v (%q, %v)", utt, act, err)
	}
	tr = append(tr, evals.Entry{Role: "agent", Text: "b"})
	utt, _, _ = u.Next(tr)
	if act, err := utt.Action(); err != nil || act != evals.ActHangup {
		t.Errorf("a hang-up became %+v (%q, %v)", utt, act, err)
	}
}

func facts() evals.Facts {
	return evals.Facts{
		Obligations: []evals.ObligationFact{
			{ID: "obl_1", Kind: "choice", Status: "answered", Options: []evals.OptionFact{{ID: "tea", Label: "Tea"}, {ID: "coffee", Label: "Coffee"}}, Selected: "coffee", Source: "ui"},
			{ID: "obl_2", Kind: "approval", Status: "open"},
		},
		Surfaces: []evals.SurfaceFact{{ObligationID: "obl_1", Components: []string{"Card", "Column", "Button"}, Fallback: "1. Tea\n2. Coffee"}},
	}
}

func judge(t *testing.T, crit string, f evals.Facts) evals.Finding {
	t.Helper()
	raw := strings.Replace(string(specJSON(`{"say":"x","intent":"chat"}`, "")), `{"kind":"agent_messages_at_least","n":1}`, crit, 1)
	s, err := evals.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	got := evals.Evaluate(s, evals.Result{Spec: s, Facts: &f})
	if len(got) != 1 {
		t.Fatalf("findings = %v", got)
	}
	return got[0]
}

func TestTheSurfaceOfAChoiceIsJudgedByItsComponentsAndOptions(t *testing.T) {
	for name, tc := range map[string]struct {
		crit string
		want bool
	}{
		"a surface":                     {`{"kind":"surface_shown"}`, true},
		"with the component":            {`{"kind":"surface_shown","value":"Button","n":2}`, true},
		"a component that is not there": {`{"kind":"surface_shown","value":"ChoicePicker"}`, false},
		"more options than offered":     {`{"kind":"surface_shown","n":3}`, false},
	} {
		if got := judge(t, tc.crit, facts()); got.Pass != tc.want {
			t.Errorf("%s: pass = %v (%s)", name, got.Pass, got.Detail)
		}
	}
	none := facts()
	none.Surfaces = nil
	if got := judge(t, `{"kind":"surface_shown"}`, none); got.Pass || got.Detail == "" {
		t.Errorf("no surface at all: %+v", got)
	}
	// A surface of an obligation that is not a choice does not count.
	appr := facts()
	appr.Surfaces = []evals.SurfaceFact{{ObligationID: "obl_2", Components: []string{"Button"}}}
	if got := judge(t, `{"kind":"surface_shown"}`, appr); got.Pass {
		t.Error("the surface of an approval counted as the surface of a choice")
	}
}

func TestAnOpenObligationCheckpointRequiresTheDeclaredKindAndCount(t *testing.T) {
	for name, tc := range map[string]struct {
		crit  string
		facts evals.Facts
		want  bool
	}{
		"matching open approval":      {`{"kind":"obligation_open","value":"approval","n":1}`, facts(), true},
		"answered choice is not open": {`{"kind":"obligation_open","value":"choice","n":1}`, facts(), false},
		"wrong kind":                  {`{"kind":"obligation_open","value":"choice","n":1}`, evals.Facts{Obligations: []evals.ObligationFact{{ID: "o", Kind: "approval", Status: "open"}}}, false},
		"not enough open obligations": {`{"kind":"obligation_open","value":"approval","n":2}`, facts(), false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := judge(t, tc.crit, tc.facts); got.Pass != tc.want {
				t.Errorf("pass = %v (%s), want %v", got.Pass, got.Detail, tc.want)
			}
		})
	}
}

func TestAnAnswerIsJudgedByOptionAndSource(t *testing.T) {
	for name, tc := range map[string]struct {
		crit string
		want bool
	}{
		"by id":              {`{"kind":"obligation_answered","value":"coffee"}`, true},
		"by label, any case": {`{"kind":"obligation_answered","value":"COFFEE"}`, true},
		"the other option":   {`{"kind":"obligation_answered","value":"tea"}`, false},
		"from the ui":        {`{"kind":"obligation_answered","value":"coffee","key":"ui"}`, true},
		"from voice":         {`{"kind":"obligation_answered","value":"coffee","key":"voice"}`, false},
	} {
		if got := judge(t, tc.crit, facts()); got.Pass != tc.want {
			t.Errorf("%s: pass = %v (%s)", name, got.Pass, got.Detail)
		}
	}
	open := facts()
	open.Obligations[0].Status = "open"
	open.Obligations[0].Selected = ""
	if got := judge(t, `{"kind":"obligation_answered","value":"coffee"}`, open); got.Pass {
		t.Error("an open choice counted as answered")
	}
	if got := judge(t, `{"kind":"answers_recorded","n":1}`, facts()); !got.Pass {
		t.Errorf("one answer: %+v", got)
	}
	if got := judge(t, `{"kind":"answers_recorded","n":2}`, facts()); got.Pass {
		t.Error("two answers were claimed")
	}
	if got := judge(t, `{"kind":"answers_recorded","n":0}`, evals.Facts{}); !got.Pass {
		t.Errorf("zero answers expected and none given: %+v", got)
	}
}

func TestWithoutFactsTheseCriteriaFailAndSayWhy(t *testing.T) {
	s, _ := evals.Decode(specJSON(`{"say":"x","intent":"chat"}`, ""))
	s.Success = []evals.Criterion{{Kind: evals.CritSurfaceShown}}
	got := evals.Evaluate(s, evals.Result{Spec: s})
	if len(got) != 1 || got[0].Pass || !strings.Contains(got[0].Detail, "facts") {
		t.Errorf("findings = %+v", got)
	}
}

func TestTheClientOfTheCustomerIsPartOfTheSpec(t *testing.T) {
	raw := strings.Replace(string(specJSON(`{"say":"hi","intent":"chat"}`, "")), `"persona":{"name":"P"},`, `"persona":{"name":"P"},"customer":{"name":"Rita","client":{"kind":"voice","renders_widgets":false}},`, 1)
	s, err := evals.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if s.Customer.Client == nil || s.Customer.Client.Kind != "voice" || s.Customer.Client.RendersWidgets == nil || *s.Customer.Client.RendersWidgets {
		t.Errorf("client = %+v", s.Customer.Client)
	}
	bad := strings.Replace(raw, `"kind":"voice"`, `"kind":"toaster"`, 1)
	if _, err := evals.Decode([]byte(bad)); !errors.Is(err, evals.ErrInvalid) {
		t.Errorf("an unknown kind of client was accepted: %v", err)
	}
	crit := strings.Replace(string(specJSON(`{"say":"x","intent":"chat"}`, "")), `{"kind":"agent_messages_at_least","n":1}`, `{"kind":"no_widget_shown"}`, 1)
	if _, err := evals.Decode([]byte(crit)); err != nil {
		t.Errorf("no_widget_shown: %v", err)
	}
}

func TestNoWidgetShownIsJudgedOnWhatTheCustomerWasSent(t *testing.T) {
	text := &evals.Facts{Surfaces: []evals.SurfaceFact{{ObligationID: "o1", Fallback: "1. Tea"}}}
	if f := judge(t, `{"kind":"no_widget_shown"}`, *text); !f.Pass {
		t.Errorf("a surface with its fallback only: %+v", f)
	}
	if f := judge(t, `{"kind":"no_widget_shown"}`, facts()); f.Pass || f.Detail == "" {
		t.Errorf("a surface with components: %+v", f)
	}
	if f := judge(t, `{"kind":"no_widget_shown"}`, evals.Facts{}); !f.Pass {
		t.Errorf("no surface at all: %+v", f)
	}
}
