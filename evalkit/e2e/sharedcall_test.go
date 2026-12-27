// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/evalkit/e2e"
	"github.com/robotelos/robotelos/evalkit/evals"
)

func withBob(s evals.Spec) evals.Spec {
	s.Call = &evals.SharedCall{
		Other:  evals.CallPerson{Name: "Bob", TTSVoice: "am_michael"},
		Before: []evals.CallLine{{By: evals.LineByOther, Say: "Hi Alice."}, {By: evals.LineByUser, Say: "Hi Bob."}},
		Notice: "The assistant is joining.",
		After:  []evals.CallLine{{By: evals.LineByUser, Say: "Bye."}},
	}
	return s
}

const callOnTheWire = `{"other":{"name":"Bob","voice":"am_michael"},"before":[{"by":"other","text":"Hi Alice."},{"by":"user","text":"Hi Bob."}],` +
	`"notice":"The assistant is joining.","after":[{"by":"user","text":"Bye."}]}`

func sentCall(t *testing.T, started map[string]any) string {
	t.Helper()
	b, err := json.Marshal(started["call"])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func jsonOf(t *testing.T, raw string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

var oneAnswer = evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1}

func TestTheHTTPChannelSendsTheSharedCallOnlyWhenThereIsOne(t *testing.T) {
	fc := &fakeCaller{}
	srv := httptest.NewServer(fc.handler())
	t.Cleanup(srv.Close)
	ch := &e2e.HTTPChannel{BaseURL: srv.URL, RobotelosToken: "t"}
	for _, who := range []e2e.Cast{{Voice: "af_bella"}, {Voice: "af_bella", Call: withBob(evals.Spec{}).Call}} {
		side, err := ch.Open(t.Context(), "c", who)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = side.Close() })
	}
	if _, ok := fc.started[0]["call"]; ok {
		t.Errorf("a person alone sent a call: %v", fc.started[0])
	}
	if got := fc.started[1]["call"]; !reflect.DeepEqual(got, jsonOf(t, callOnTheWire)) {
		t.Errorf("call = %s, want %s", sentCall(t, fc.started[1]), callOnTheWire)
	}
	if fc.started[1]["voice"] != "af_bella" || fc.started[1]["conversation_id"] != "c" {
		t.Errorf("the rest of the request: %v", fc.started[1])
	}
}

// The assistant is sent away after the conversation, once: after the timeline, which needs the assistant on the call, and before the hang-up.
func TestTheAssistantIsSentAwayOnceBetweenTheConversationAndTheHangup(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{timeline: goodTimeline}
	o := fast
	o.Channel = c.start(t, tg)
	s := withBob(spec("shared", "hello", oneAnswer, evals.Criterion{Kind: evals.CritAgentSpokeAtLeastMS, N: 100}))
	run := runOneChecked(t, tg, s, o)
	if run.Error != "" || run.CallNotRun {
		t.Fatalf("run = %+v", run)
	}
	want := []string{"POST /v1/calls", "POST /v1/calls/call-1/say", "GET /v1/calls/call-1/timeline", "POST /v1/calls/call-1/dismiss", "DELETE /v1/calls/call-1"}
	if !slices.Equal(c.requests, want) {
		t.Errorf("requests = %q\nwant %q", c.requests, want)
	}
	if !reflect.DeepEqual(c.started["call"], jsonOf(t, callOnTheWire)) {
		t.Errorf("call = %s", sentCall(t, c.started))
	}
}

func TestAnAssistantThatCannotBeSentAwayIsATechnicalErrorAndTheCallStillEnds(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{dismissStatus: http.StatusBadGateway}
	o := fast
	o.Channel = c.start(t, tg)
	run := runOneChecked(t, tg, withBob(spec("stuck", "hello", oneAnswer)), o)
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "502") || !strings.Contains(run.Error, "could not be removed") || len(run.Transcript) != 2 {
		t.Errorf("run = %+v", run)
	}
	if n := len(c.requests); n == 0 || c.requests[n-1] != "DELETE /v1/calls/call-1" {
		t.Errorf("requests = %q, want a hang-up at the end", c.requests)
	}
}

func TestWithoutACallBlockNobodyIsSentAway(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{}
	o := fast
	o.Channel = c.start(t, tg)
	run := runOneChecked(t, tg, spec("alone", "hello", oneAnswer), o)
	if run.Verdict != evals.VerdictPass || slices.Contains(c.requests, "POST /v1/calls/call-1/dismiss") || c.started["call"] != nil {
		t.Errorf("run = %+v, requests %q, start %v", run, c.requests, c.started)
	}
}

// A channel without a second person never runs the spec with one person only.
func TestAChannelThatCannotSendTheAssistantAwayIsAnErrorBeforeAnythingIsSaid(t *testing.T) {
	tg := target(t)
	ch := &speechChannel{t: t, tg: tg, recognize: func(s string) string { return s }}
	o := fast
	o.Channel = ch
	run := runOneChecked(t, tg, withBob(spec("no-bob", "hello", oneAnswer)), o)
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "second person") {
		t.Errorf("run = %+v", run)
	}
	if len(ch.said) != 0 || ch.closed != 1 {
		t.Errorf("said %q, closed %d", ch.said, ch.closed)
	}
}

func TestOverTextTheCallPartIsNotRunAndTheResultSaysSo(t *testing.T) {
	tg := target(t)
	shared, alone := withBob(spec("shared", "hello", oneAnswer)), spec("alone", "hello", oneAnswer)
	r := runChecked(t, tg, []evals.Spec{shared, alone}, fast)
	for i, want := range []bool{true, false} {
		run := r.Specs[i].Runs[0]
		if run.Verdict != evals.VerdictPass || run.CallNotRun != want || len(run.Transcript) != 2 {
			t.Errorf("%s: %+v, want call_not_run %t", r.Specs[i].ID, run, want)
		}
	}
}

// dismissing is a channel whose side sends the assistant away through a function and can do something while it speaks.
type dismissing struct {
	e2e.Channel
	say     func()
	dismiss func(context.Context) error
}

type dismissingSide struct {
	e2e.UserSide
	c dismissing
}

func (d dismissing) Open(ctx context.Context, conversation string, who e2e.Cast) (e2e.UserSide, error) {
	side, err := d.Channel.Open(ctx, conversation, who)
	return dismissingSide{side, d}, err
}

func (s dismissingSide) Say(ctx context.Context, u evals.Utterance) (e2e.Said, error) {
	said, err := s.UserSide.Say(ctx, u)
	s.c.say()
	return said, err
}

func (s dismissingSide) Dismiss(ctx context.Context) error { return s.c.dismiss(ctx) }

// A run that was cancelled or whose own time is over still sends the assistant away, within the limits of the dismissal and of the attempt.
func TestTheDismissalOutlivesTheRunAndKeepsItsOwnLimits(t *testing.T) {
	for name, tc := range map[string]struct {
		deadline time.Duration // of the attempt, from now; zero: none
		most     time.Duration
	}{
		"its own limit":               {0, 120 * time.Second},
		"the deadline of the attempt": {30 * time.Second, 30 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			tg := target(t)
			parent, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			o := fast
			o.Channel = dismissing{
				Channel: &speechChannel{t: t, tg: tg, recognize: func(s string) string { return s }},
				say:     cancel,
				dismiss: func(ctx context.Context) error {
					calls++
					end, ok := ctx.Deadline()
					if left := time.Until(end); ctx.Err() != nil || !ok || left > tc.most || left < tc.most-10*time.Second {
						t.Errorf("context: %v, deadline %v in %v, want one in at most %v", ctx.Err(), ok, left, tc.most)
					}
					return errors.New("gone wrong")
				},
			}
			if tc.deadline > 0 {
				o.Deadline = time.Now().Add(tc.deadline)
			}
			run := e2e.RunOne(parent, tg, withBob(spec("cancelled", "hello", oneAnswer)), o)
			if calls != 1 || run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "gone wrong") {
				t.Errorf("%d dismissals, run = %+v", calls, run)
			}
		})
	}
}

func TestTheAttemptBudgetCountsTheDismissal(t *testing.T) {
	alone := spec("b", "x")
	if got, floor := e2e.AttemptBudget(withBob(alone), fast), e2e.AttemptBudget(alone, fast)+120*time.Second; got < floor {
		t.Errorf("budget %v, want at least %v", got, floor)
	}
}

// The lines of the call are part of what drives the conversation, and a sweep leaves them as they are.
func TestTheLinesOfTheCallAreInTheDrivingDigestAndNoPerturbationTouchesThem(t *testing.T) {
	a, b := withBob(spec("d", "hello")), withBob(spec("d", "hello"))
	b.Call.Before[0].Say = "Hello Alice."
	if e2e.DrivingDigest(a) == e2e.DrivingDigest(b) || e2e.DrivingDigest(a) == e2e.DrivingDigest(spec("d", "hello")) {
		t.Error("the lines of the call do not change the driving digest")
	}
	_, err := e2e.SweepWith(func(specs []evals.Spec) e2e.Report {
		if !reflect.DeepEqual(specs[0].Call, a.Call) {
			t.Errorf("a perturbed call: %+v", specs[0].Call)
		}
		return e2e.Report{}
	}, []evals.Spec{a}, e2e.DefaultPerturbations())
	if err != nil {
		t.Fatal(err)
	}
}

// The spec of the phone lab is the scripted booking inside a call of Alice and Bob. It runs here with the mock agent and a fake caller,
// inspection and provider: this shows that the spec is driven and graded, not that a call or a real agent passes it.
func TestThePhoneSpecIsTheScriptedBookingInsideACall(t *testing.T) {
	load := func(dir, file string) evals.Spec {
		specs, err := e2e.LoadSpecFiles(dir, []string{file})
		if err != nil || len(specs) != 1 {
			t.Fatalf("%s: %v %d", file, err, len(specs))
		}
		return specs[0]
	}
	s, twin := load("testdata/phone", "phone-reserve-table-en.json"), load("testdata/specs", "reserve-table-en.json")
	if issues := evals.Lint(s); len(issues) != 0 {
		t.Errorf("lint: %+v", issues)
	}
	// Nobody hears the accent of Café, so the call books a restaurant whose spelling can be heard.
	booking := func(s evals.Spec) string {
		b, err := json.Marshal([]any{s.Start, s.ExpectedEffects, s.Success})
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "River Café", "Blue Garden")
	}
	if booking(s) != booking(twin) {
		t.Errorf("start, effects and end state are not those of %s: %+v", twin.ID, s)
	}
	if s.Call == nil || s.Persona.TTSVoice != "af_bella" || s.Call.Other != (evals.CallPerson{Name: "Bob", TTSVoice: "am_michael"}) || s.Stop.MaxSeconds != 240 {
		t.Fatalf("call %+v, persona %+v, stop %+v", s.Call, s.Persona, s.Stop)
	}

	tg := withInspect(target(t), newInspection(t, map[string]int{
		"operations_restaurant_reserve_succeeded": 1, "goals_achieved": 1, "runs_completed": 1, "waits_approval": 1,
	}).srv.URL)
	tg.EffectURL = tableProvider(t, `{"restaurant_name":"Blue Garden","party_size":2,"date":"2030-06-15","time":"19:00"}`)
	c := &talkingCaller{split: true} // two messages of the person: the mock agent answers twice, as the real one acknowledges and then reports
	o := fast
	o.Channel = c.start(t, tg)
	o.EffectSettle = 20 * time.Millisecond
	s.Stop.QuietMS = 500 // the mock agent is quick
	run := runOneChecked(t, tg, s, o)
	if run.Verdict != evals.VerdictPass {
		t.Fatalf("%v %q: %+v", run.Verdict, run.Error, run.Findings)
	}
	if said := userSaid(run); len(said) != 3 || said[0] != s.Start.Say || said[1] != "Yes, please book it." || said[2] != "Thank you, that is all." {
		t.Errorf("said %q", said)
	}
	if !slices.Contains(c.requests, "POST /v1/calls/call-1/dismiss") || c.started["call"] == nil {
		t.Errorf("requests %q, start %v", c.requests, c.started)
	}
}
