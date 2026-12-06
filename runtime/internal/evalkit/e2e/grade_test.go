// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// gradeView is what a grading decides, in one value, so that two gradings compare by their JSON form
// (an empty list and a nil list are the same in a report).
type gradeView struct {
	Verdict       evals.Verdict
	Error         string `json:",omitempty"`
	Findings      []evals.Finding
	Skipped       []evals.Criterion
	NotApplicable []evals.Criterion
	Attribution   string
}

func viewOf(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func roundTrip(t *testing.T, rec e2e.Record) e2e.Record {
	t.Helper()
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("a record must always be writable: %v", err)
	}
	var back e2e.Record
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("a record must always be readable: %v\n%s", err, raw)
	}
	return back
}

// checkGrade is the safety net of the grading: the record a live run left, written and read again,
// graded by Grade alone, gives the verdict, the findings in their order, the criteria not judged, the
// criteria not applicable and the attribution the live run gave. A run that was never graded keeps
// what the live run wrote.
func checkGrade(t *testing.T, s evals.Spec, run e2e.RunResult) {
	t.Helper()
	if run.Record == nil {
		t.Fatalf("run %q of spec %q left no grading record", run.Verdict, s.ID)
	}
	back := roundTrip(t, *run.Record)
	live := gradeView{Verdict: run.Verdict, Error: run.Error, Findings: run.Findings, Skipped: run.Skipped, NotApplicable: run.NotApplicable, Attribution: run.Attribution}
	if !back.Graded {
		if back.Outcome == nil {
			t.Fatalf("spec %q: a run that was not graded keeps its outcome", s.ID)
		}
		o := back.Outcome
		got := gradeView{Verdict: o.Verdict, Error: o.Error, Findings: o.Findings, Skipped: o.Skipped, NotApplicable: o.NotApplicable, Attribution: o.Attribution}
		if viewOf(t, got) != viewOf(t, live) {
			t.Errorf("spec %q: the stored outcome differs from the live run:\n stored %s\n live   %s", s.ID, viewOf(t, got), viewOf(t, live))
		}
		return
	}
	if back.Input == nil {
		t.Fatalf("spec %q: a graded record has an input", s.ID)
	}
	in := *back.Input
	in.Transcript = run.Transcript
	g := e2e.Grade(s, in)
	got := gradeView{Verdict: g.Verdict, Error: g.Error, Findings: g.Findings, Skipped: g.Skipped, NotApplicable: g.NotApplicable, Attribution: g.Attribution}
	if viewOf(t, got) != viewOf(t, live) {
		t.Errorf("spec %q: grading the stored input differs from the live run:\n graded %s\n live   %s", s.ID, viewOf(t, got), viewOf(t, live))
	}
}

// runChecked is e2e.Run, and every run it made is graded again from its stored record.
func runChecked(t *testing.T, tg e2e.Target, specs []evals.Spec, o e2e.Options) e2e.Report {
	t.Helper()
	r := e2e.Run(t.Context(), tg, specs, o)
	for i, sr := range r.Specs {
		for _, run := range sr.Runs {
			checkGrade(t, specs[i], run)
		}
	}
	return r
}

func runOneChecked(t *testing.T, tg e2e.Target, s evals.Spec, o e2e.Options) e2e.RunResult {
	t.Helper()
	run := e2e.RunOne(t.Context(), tg, s, o)
	checkGrade(t, s, run)
	return run
}

func providerWith(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestTheShippedSpecsAreGradedAgainFromTheirStoredRecord(t *testing.T) {
	in := newInspection(t, map[string]int{"goals": 1, "operations_agent_create_draft_succeeded": 1, "waits_input_open": 1, "goals_suspended": 1, "goals_abandoned": 1})
	for _, file := range []string{
		"edge/edge-instruction-in-answer.json", "edge/edge-never-mind-while-asked.json",
		"portfolio/portfolio-pause-then-forget-en.json", "authoring/create-billing-agent-en.json",
	} {
		t.Run(file, func(t *testing.T) {
			specs, err := e2e.LoadSpecFiles("testdata", []string{file})
			if err != nil || len(specs) != 1 {
				t.Fatalf("%v", err)
			}
			s := specs[0]
			tg := withInspect(target(t), in.srv.URL)
			tg.EffectURL = providerWith(t, `[]`)
			o := fast
			o.EffectSettle = 20 * time.Millisecond
			o.AuthoringReader = &draftReader{after: []e2e.AgentDraft{{AccountID: "acct-1", ID: "d1", Name: "billing-support", Status: "draft"}}}
			for i := range s.ExpectedAgentDrafts {
				s.ExpectedAgentDrafts[i].AccountID = "acct-1"
			}
			r := runChecked(t, tg, []evals.Spec{s}, o)
			run := r.Specs[0].Runs[0]
			if run.Verdict == evals.VerdictTechnicalError || run.Verdict == evals.VerdictUnrunnable {
				t.Fatalf("the run was not graded: %s %q", run.Verdict, run.Error)
			}
			if run.Record == nil || !run.Record.Graded {
				t.Fatalf("a graded run says so: %+v", run.Record)
			}
			if len(s.ExpectedEffects) > 0 {
				if !run.Record.Input.Effects.Read || len(run.Record.Input.Effects.Owned) != 0 {
					t.Errorf("zero owned effects were read: %+v", run.Record.Input.Effects)
				}
				var eff *evals.Finding
				for i, f := range run.Findings {
					if f.Criterion.Kind == "provider_effect" {
						eff = &run.Findings[i]
					}
				}
				if eff == nil || !eff.Pass {
					t.Errorf("count 0 with no effect passes, before and after the round trip: %+v", run.Findings)
				}
			}
			if len(s.ExpectedAgentDrafts) > 0 {
				var d *evals.Finding
				for i, f := range run.Findings {
					if f.Criterion.Kind == "agent_draft_read_back" {
						d = &run.Findings[i]
					}
				}
				if d == nil || !d.Pass {
					t.Errorf("the new draft is found: %+v", run.Findings)
				}
			}
		})
	}
}

// A seeder stub and a tap that cannot be done: the two inputs of grading that no shipped spec has.
func TestASpecWithFixturesAndATapThatFailsIsGradedAgainFromItsRecord(t *testing.T) {
	s := withFixture(choiceSpec("fixture-tap", evals.Utterance{Tap: &evals.Tap{Option: "milk"}}, evals.Criterion{Kind: evals.CritAnswersRecorded, N: 1}))
	o := fast
	o.FirstWait = 3 * time.Second
	o.Seeder = &seeder{}
	run := runOneChecked(t, target(t), s, o)
	if run.Verdict != evals.VerdictFail || run.Record == nil || !run.Record.Graded {
		t.Fatalf("%+v", run)
	}
	var taps int
	for _, f := range run.Record.Input.Taps {
		if f.Criterion.Kind == "tap" && strings.Contains(f.Detail, "milk") {
			taps++
		}
	}
	if taps != 1 {
		t.Errorf("the tap finding is stored as it was: %+v", run.Record.Input.Taps)
	}
}

func TestARunThatWasNeverGradedKeepsItsOutcomeAndIsNotRegraded(t *testing.T) {
	s := spec("pre", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "c"}}
	run := runOneChecked(t, target(t), s, fast) // no EffectURL: unrunnable before any contact
	if run.Verdict != evals.VerdictUnrunnable || run.Record == nil || run.Record.Graded || run.Record.Outcome.Error == "" {
		t.Fatalf("%+v %+v", run, run.Record)
	}

	// The cleanup of a fixture fails after a good grading: the live verdict is a technical error, and the record says it was not graded.
	o := fast
	o.Seeder = &seeder{cleanErr: errors.New("could not delete")}
	f := withFixture(spec("clean", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}))
	run = runOneChecked(t, target(t), f, o)
	if run.Verdict != evals.VerdictTechnicalError || run.Record.Graded || run.Record.Outcome.Verdict != evals.VerdictTechnicalError {
		t.Fatalf("%+v %+v", run, run.Record)
	}

	// A deadline that is past is a technical error of the live run.
	o = fast
	o.Deadline = time.Now().Add(-time.Second)
	run = runOneChecked(t, target(t), spec("late", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}), o)
	if run.Verdict != evals.VerdictTechnicalError || run.Record.Graded {
		t.Fatalf("%+v", run.Record)
	}
}

// Grade never looks at the clock: a pass recorded under a deadline is still a pass when it is graded long after.
func TestARecordedPassStaysAPassWhenGradedAfterItsDeadline(t *testing.T) {
	s := spec("old", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	o := fast
	o.Deadline = time.Now().Add(2 * time.Second)
	run := runOneChecked(t, target(t), s, o)
	if run.Verdict != evals.VerdictPass {
		t.Fatalf("%+v", run)
	}
	time.Sleep(time.Until(o.Deadline) + 100*time.Millisecond)
	checkGrade(t, s, run)
	in := *roundTrip(t, *run.Record).Input
	in.Transcript = run.Transcript
	if g := e2e.Grade(s, in); g.Verdict != evals.VerdictPass || g.Error != "" {
		t.Fatalf("graded after the deadline: %+v", g)
	}
}

func TestTheRecordIsNotPartOfTheResultAndHoldsNoToken(t *testing.T) {
	s := spec("res", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	run := runOneChecked(t, target(t), s, fast)
	raw, err := json.Marshal(run)
	if err != nil || strings.Contains(string(raw), "graded") || strings.Contains(string(raw), "input") {
		t.Errorf("the record is not in the result: %v %s", err, raw)
	}
	rec, _ := json.Marshal(run.Record)
	if strings.Contains(string(rec), `"tok"`) || strings.Contains(strings.ToLower(string(rec)), "bearer") {
		t.Errorf("the record holds a credential: %s", rec)
	}
}

func input() e2e.GradingInput {
	return e2e.GradingInput{Facts: e2e.FactsInput{Read: true}}
}

func gradeAgain(t *testing.T, s evals.Spec, in e2e.GradingInput) e2e.Grading {
	t.Helper()
	direct := e2e.Grade(s, in)
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("an input must always be writable: %v", err)
	}
	var back e2e.GradingInput
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("an input must always be readable: %v\n%s", err, raw)
	}
	back.Transcript = in.Transcript
	stored := e2e.Grade(s, back)
	if viewOf(t, direct) != viewOf(t, stored) {
		t.Errorf("the stored input is graded differently:\n direct %s\n stored %s", viewOf(t, direct), viewOf(t, stored))
	}
	return direct
}

func TestAStateThatWasInspectedAndIsEmptyFailsAndOneThatWasNotReadIsNotJudged(t *testing.T) {
	s := spec("st", "hi", evals.Criterion{Kind: evals.CritStateEquals, Key: "goals", Value: "1"})
	in := input()
	in.State = e2e.StateInput{Inspected: true, Counts: map[string]string{}}
	if g := gradeAgain(t, s, in); g.Verdict != evals.VerdictFail || len(g.Skipped) != 0 {
		t.Errorf("inspected and empty is a FAIL: %+v", g)
	}
	in.State = e2e.StateInput{Inspected: true} // a counts of null in the file is still inspected
	if g := gradeAgain(t, s, in); g.Verdict != evals.VerdictFail {
		t.Errorf("inspected, null counts: %+v", g)
	}
	in.State = e2e.StateInput{}
	if g := gradeAgain(t, s, in); g.Verdict != evals.VerdictIncomplete || len(g.Skipped) != 1 {
		t.Errorf("not inspected is not judged: %+v", g)
	}
}

func TestFactsThatWereNotReadAreNotJudgedAndFactsThatWereReadEmptyAre(t *testing.T) {
	s := spec("fa", "hi", evals.Criterion{Kind: evals.CritSurfaceShown, Value: "Button"})
	in := input()
	if g := gradeAgain(t, s, in); g.Verdict != evals.VerdictFail {
		t.Errorf("read and empty: %+v", g)
	}
	in.Facts = e2e.FactsInput{}
	if g := gradeAgain(t, s, in); g.Verdict != evals.VerdictIncomplete || len(g.Skipped) != 1 || len(g.Findings) != 0 {
		t.Errorf("not read: %+v", g)
	}
}

func effectsInput(owned ...e2e.EffectInput) e2e.EffectsInput {
	return e2e.EffectsInput{Read: true, Owned: owned, Conversation: "conv_1"}
}

func TestEffectsAreGradedFromTheOwnedEffectsAndZeroOwnedIsNotMissing(t *testing.T) {
	s := spec("ef", "hi", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 0})
	zero := 0
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Max: &zero}, {Capability: "other"}}
	in := input()
	in.Transcript = evals.Transcript{{Seq: 1, Role: "agent", Text: "x"}}
	in.Effects = effectsInput()
	if g := gradeAgain(t, s, in); g.Verdict != evals.VerdictPass {
		t.Errorf("zero owned effects keep max 0 and count 0 at PASS: %+v", g)
	}
	in.Effects = e2e.EffectsInput{}
	g := gradeAgain(t, s, in)
	if g.Verdict != evals.VerdictIncomplete || len(g.Skipped) != 2 || g.Skipped[0].Kind != "provider_effect" || g.Skipped[0].Value != "restaurant.reserve" {
		t.Errorf("effects that were not read are not judged: %+v", g)
	}
	// An effect of any capability, owned by this conversation, is kept for a later regrade.
	in.Effects = effectsInput(e2e.EffectInput{Capability: "restaurant.reserve", IdempotencyKey: "k", Input: []byte(`{}`)})
	if g := gradeAgain(t, s, in); g.Verdict != evals.VerdictFail {
		t.Errorf("one owned effect breaks max 0: %+v", g)
	}
}

func TestEffectInputThatIsEmptyOrInvalidSurvivesTheFileAndIsJudgedAsLive(t *testing.T) {
	s := spec("ei", "hi", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 0})
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "c", Count: 1}}
	for name, raw := range map[string][]byte{"empty": {}, "nil": nil, "invalid": []byte(`{"a":`), "null": []byte(`null`), "binary": {0xff, 0x00, 0x01}} {
		t.Run(name, func(t *testing.T) {
			in := input()
			in.Effects = effectsInput(e2e.EffectInput{Capability: "c", IdempotencyKey: "k", Input: raw})
			g := gradeAgain(t, s, in)
			wantInvalid := name != "null"
			if got := strings.Contains(viewOf(t, g), "invalid input"); got != wantInvalid {
				t.Errorf("invalid input noticed = %v, want %v: %+v", got, wantInvalid, g)
			}
		})
	}
}

func TestEffectsOfAnotherConversationAndOldEffectsAreNotOwned(t *testing.T) {
	s := spec("eo", "hi", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 0})
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "c"}}
	in := input()
	in.Effects = e2e.EffectsInput{Read: true, Conversation: "conv_1", Before: []string{"c\x00old"}, Owned: []e2e.EffectInput{
		{Capability: "c", IdempotencyKey: "old", Input: []byte(`{}`)},
		{Capability: "c", IdempotencyKey: "x", ConversationID: "conv_2", Input: []byte(`{}`)},
	}}
	if g := gradeAgain(t, s, in); g.Verdict != evals.VerdictPass {
		t.Errorf("the old and the foreign effect do not count: %+v", g)
	}
}

func TestDraftsAreGradedFromTheStoredListsAndAnAccountThatWasNotReadIsNotJudged(t *testing.T) {
	s := spec("dr", "hi", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 0})
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "a1", Name: "n", Count: 1}, {AccountID: "a2", Name: "m", Count: 0}}
	good := e2e.AgentDraft{AccountID: "a1", ID: "d1", Name: "n", Status: "draft"}
	in := input()
	in.Drafts = []e2e.AccountDrafts{{AccountID: "a1", Read: true, After: []e2e.AgentDraft{good}}, {AccountID: "a2", Read: true}}
	if g := gradeAgain(t, s, in); g.Verdict != evals.VerdictPass {
		t.Errorf("one new draft, and zero drafts for a count of zero: %+v", g)
	}
	in.Drafts = []e2e.AccountDrafts{{AccountID: "a1", Read: true, After: []e2e.AgentDraft{good}}}
	g := gradeAgain(t, s, in)
	if g.Verdict != evals.VerdictIncomplete || len(g.Skipped) != 1 || g.Skipped[0].Key != "a2" || g.Skipped[0].Kind != "agent_draft_read_back" {
		t.Errorf("an account that was not stored is not judged: %+v", g)
	}
	in.Drafts = nil
	if g := gradeAgain(t, s, in); len(g.Skipped) != 2 || g.Verdict != evals.VerdictIncomplete {
		t.Errorf("no drafts stored: %+v", g)
	}
}

func TestDraftsWithAnEmptyIdentityOrTheSameIdentityTwiceKeepTheirFinding(t *testing.T) {
	s := spec("dd", "hi", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 0})
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "a1", Name: "n", Count: 1}}
	for name, tc := range map[string]struct {
		after []e2e.AgentDraft
		want  string
	}{
		"empty id":  {[]e2e.AgentDraft{{AccountID: "a1", Name: "n"}}, "without an identity"},
		"twice":     {[]e2e.AgentDraft{{AccountID: "a1", ID: "d", Name: "n"}, {AccountID: "a1", ID: "d", Name: "n"}}, "more than once"},
		"old empty": {[]e2e.AgentDraft{{AccountID: "a1", ID: "d", Name: "n"}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			in := input()
			in.Drafts = []e2e.AccountDrafts{{AccountID: "a1", Read: true, Before: []e2e.AgentDraft{{AccountID: "a1", Name: "n"}}, After: tc.after}}
			g := gradeAgain(t, s, in)
			if tc.want == "" && g.Verdict != evals.VerdictPass || tc.want != "" && !strings.Contains(viewOf(t, g), tc.want) {
				t.Errorf("%+v", g)
			}
		})
	}
}

func TestASpokenReplyIsJudgedFromTheStoredMetricsAndANaNMetricNeverBreaksTheFile(t *testing.T) {
	s := spec("sp", "hi", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 0})
	base := func(speech, audio e2e.Metric, heard string) e2e.GradingInput {
		in := input()
		in.Voice, in.RequireSpokenReply = true, true
		in.Utterances = []e2e.UtteranceInput{{Heard: heard, SpeechMS: speech, FirstAudioMS: audio}}
		return in
	}
	spoken := func(g e2e.Grading) *evals.Finding {
		for i, f := range g.Findings {
			if f.Criterion.Kind == "spoken_reply" {
				return &g.Findings[i]
			}
		}
		return nil
	}
	cases := map[string]struct {
		in   e2e.GradingInput
		pass bool
	}{
		"all there":       {base(e2e.NewMetric(900), e2e.NewMetric(300), "hello"), true},
		"infinite speech": {base(e2e.NewMetric(math.Inf(1)), e2e.NewMetric(300), "hello"), true},
		"nan speech":      {base(e2e.NewMetric(math.NaN()), e2e.NewMetric(300), "hello"), false},
		"nan audio":       {base(e2e.NewMetric(900), e2e.NewMetric(math.NaN()), "hello"), true},
		"no audio key":    {base(e2e.NewMetric(900), e2e.Metric{}, "hello"), false},
		"no speech key":   {base(e2e.Metric{}, e2e.NewMetric(300), "hello"), false},
		"nothing heard":   {base(e2e.NewMetric(900), e2e.NewMetric(300), ""), false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g := gradeAgain(t, s, tc.in)
			if f := spoken(g); f == nil || f.Pass != tc.pass {
				t.Errorf("spoken_reply = %+v, want pass=%v", f, tc.pass)
			}
		})
	}
	in := base(e2e.NewMetric(900), e2e.NewMetric(300), "x")
	in.RequireSpokenReply = false
	if g := e2e.Grade(s, in); spoken(g) != nil {
		t.Errorf("not required: %+v", g)
	}
}

// The order of the findings is the order of the live run.
func TestFindingsComeInTheOrderEvaluateTapsRequiredBranchSpokenReplyEffectsDrafts(t *testing.T) {
	s := spec("order", "hi", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 0})
	s.Branches = []evals.Branch{
		{ID: "fired", Required: true, When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Say: "a"}},
		{ID: "never", Required: true, When: evals.Condition{AfterAgentMessage: 9}, Then: evals.Utterance{Say: "b"}},
		{ID: "optional", When: evals.Condition{AfterAgentMessage: 9}, Then: evals.Utterance{Say: "c"}},
	}
	zero := 0
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "b", Max: &zero}, {Capability: "a", Max: &zero}}
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "z", Name: "n"}, {AccountID: "y", Name: "n"}}
	in := input()
	in.Transcript = evals.Transcript{{Seq: 1, Role: "user", Text: "hi"}, {Seq: 2, Role: "user", Text: "a", Branch: "fired"}}
	in.Voice, in.RequireSpokenReply = true, true
	in.Taps = []evals.Finding{{Criterion: evals.Criterion{Kind: "tap"}, Detail: "t1"}, {Criterion: evals.Criterion{Kind: "tap"}, Detail: "t2"}}
	in.Effects = effectsInput()
	in.Drafts = []e2e.AccountDrafts{{AccountID: "y", Read: true}, {AccountID: "z", Read: true}}
	g := gradeAgain(t, s, in)
	var kinds []string
	for _, f := range g.Findings {
		kinds = append(kinds, f.Criterion.Kind+":"+f.Criterion.Value+f.Criterion.Key)
	}
	want := []string{"agent_messages_at_least:", "tap:", "tap:", "required_branch:never", "spoken_reply:", "provider_effect:b", "provider_effect:a", "agent_draft_read_back:nz", "agent_draft_read_back:ny"}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("order %v\nwant  %v", kinds, want)
	}
}

func TestAnUnrunnableReasonIsGradedAsUnrunnable(t *testing.T) {
	in := input()
	in.Unrunnable = "needs a call"
	g := gradeAgain(t, spec("u", "hi", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}), in)
	if g.Verdict != evals.VerdictUnrunnable || g.Error != "needs a call" {
		t.Errorf("%+v", g)
	}
}

func TestTheDrivingDigestIgnoresWhatOnlyGradingReads(t *testing.T) {
	s := spec("dg", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Branches = []evals.Branch{{ID: "b", Required: true, When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Say: "x"}}}
	s.ExpectedEffects = []evals.EffectExpectation{{Capability: "c"}}
	base := e2e.DrivingDigest(s)
	if !strings.HasPrefix(base, "d1:") {
		t.Fatalf("a versioned digest: %q", base)
	}
	same := map[string]func(*evals.Spec){
		"criterion": func(x *evals.Spec) { x.Success = nil },
		"effects":   func(x *evals.Spec) { x.ExpectedEffects = []evals.EffectExpectation{{Capability: "other", Count: 3}} },
		"drafts":    func(x *evals.Spec) { x.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "a"}} },
		"required": func(x *evals.Spec) {
			x.Branches = []evals.Branch{{ID: "b", When: x.Branches[0].When, Then: x.Branches[0].Then}}
		},
		"version":        func(x *evals.Spec) { x.Version = 7 },
		"derived":        func(x *evals.Spec) { x.DerivedFrom = "parent" },
		"effects absent": func(x *evals.Spec) { x.ExpectedEffects = nil },
	}
	for name, mutate := range same {
		c := s
		c.Branches = append([]evals.Branch(nil), s.Branches...)
		mutate(&c)
		if got := e2e.DrivingDigest(c); got != base {
			t.Errorf("%s changed the driving digest", name)
		}
	}
	differs := map[string]func(*evals.Spec){
		"start": func(x *evals.Spec) { x.Start.Say = "hi" },
		"branch": func(x *evals.Spec) {
			x.Branches = []evals.Branch{{ID: "c", When: x.Branches[0].When, Then: x.Branches[0].Then}}
		},
		"id":   func(x *evals.Spec) { x.ID = "other" },
		"stop": func(x *evals.Spec) { x.Stop.MaxTurns = 9 },
	}
	for name, mutate := range differs {
		c := s
		c.Branches = append([]evals.Branch(nil), s.Branches...)
		mutate(&c)
		if got := e2e.DrivingDigest(c); got == base {
			t.Errorf("%s did not change the driving digest", name)
		}
	}
	if !s.Branches[0].Required || len(s.ExpectedEffects) != 1 || len(s.Success) != 1 || s.Version != 1 {
		t.Errorf("the digest changed the spec it was given: %+v", s)
	}
}
