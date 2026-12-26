//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// plannerWorld is a world whose catalog is a registry the planner can read: descriptions,
// input schemas and outcomes. The model is scripted and answers in the semantic-v2 form.
func plannerWorld(t *testing.T, answers ...string) *world {
	t.Helper()
	w := newWorld(t, answers...)
	w.catalog = RestaurantRegistry()
	return w
}

// requireAchieved is what a successful v2 run leaves behind: facts named after the step,
// the Goal achieved on the criterion derived from the capability's outcome, one effect.
func (w *world) requireAchieved(said []string) {
	w.t.Helper()
	if len(said) < 2 || !strings.Contains(said[0], "On it") || !strings.Contains(said[len(said)-1], "Done:") {
		w.t.Fatalf("the agent said %q", said)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		w.t.Errorf("goal status %s, want ACHIEVED", got)
	}
	if got := w.str(`SELECT value::text FROM robotelos_facts WHERE key = 'reserve.status'`); got != `"confirmed"` {
		w.t.Errorf("the fact the code derived from the step and the capability: reserve.status = %s", got)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		w.t.Errorf("%d reservations took effect, want exactly 1", n)
	}
}

// The model answers in the form that leaves criteria, facts and dependencies to code; the
// run is planned, admitted and achieved, and the call to the model was frozen first.
func TestAV2PlanIsDerivedAdmittedAndAchieved(t *testing.T) {
	w := plannerWorld(t, ReserveAnswer)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.requireAchieved(w.ask("Book a table for two at 19:00", "Done:"))

	input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key = 'm1'`)
	for _, want := range []string{`"restaurant.reserve"`, `"catalogDigest":"sha256:`, `"promptVersion":"task-planner@`, `"Book a table for two at 19:00"`, `"now":`, `"zone":`} {
		if !strings.Contains(input, want) {
			t.Errorf("the input of the planning call must be frozen with %s:\n%s", want, input)
		}
	}
	if got := w.model.Calls(); got != 1 {
		t.Errorf("the model was asked %d times, want 1", got)
	}
}

// A fault of the model goes back as codes and paths, and the second answer is taken.
func TestAFaultyPlanIsRepairedFromCodesAndPathsOnly(t *testing.T) {
	w := plannerWorld(t, BadPartySize, ReserveAnswer)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.requireAchieved(w.ask("Book a table for two at 19:00", "Done:"))

	if got := w.model.Calls(); got != 2 {
		t.Fatalf("the model was asked %d times, want 2", got)
	}
	second := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key = 'm2'`)
	if !strings.Contains(second, "INPUT") || !strings.Contains(second, "steps[0].input/party_size") || !strings.Contains(second, "RANGE") {
		t.Errorf("the repair call must carry the code and the path of the fault:\n%s", second)
	}
	// Look for the model's own words, not for digits: the digest of the catalog is hexadecimal and may contain "99".
	if regexp.MustCompile(`party_size"?s*:s*99`).MatchString(second) || strings.Contains(second, `Reserve a table"`) {
		t.Errorf("the repair call must not carry the model's own earlier answer:\n%s", second)
	}
}

// A value that is missing is asked for, no Goal and no effect result, and the run ends.
func TestAMissingValueIsAskedForAndNothingIsStarted(t *testing.T) {
	w := plannerWorld(t, AskForTime)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask("Book a table for two at 19:00", "Quick question")
	if !strings.Contains(said[len(said)-1], "time") || strings.Contains(said[len(said)-1], "At what time would you like the table?") {
		t.Errorf("the question is worded from the ask, not copied from the model's question: %q", said)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 0 {
		t.Errorf("%d goals: a question creates none", n)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called (%d, %d): a question does nothing", n, inv)
	}
}

func TestARequestNoCapabilityCanServeIsAnsweredAsSuch(t *testing.T) {
	w := plannerWorld(t, CannotSendMail)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask("Book a table for two at 19:00", "I cannot do that")
	if !strings.Contains(said[len(said)-1], "No capability can send email.") {
		t.Errorf("%q", said)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 0 {
		t.Errorf("%d goals", n)
	}
}

// After three calls without a usable plan the run pauses, with a reason, and does nothing.
func TestThePlannerGivesUpAfterTheLimitAndThePausedRunDoesNothing(t *testing.T) {
	w := plannerWorld(t, BadPartySize, NoTime, ExtraField)
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "Book a table for two at 19:00"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	if reason := w.str(`SELECT pause_reason FROM robotelos_engine_runs`); !strings.Contains(reason, "3") {
		t.Errorf("the pause says why: %q", reason)
	}
	if got := w.model.Calls(); got != 3 {
		t.Errorf("the model was asked %d times, want exactly 3", got)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("nothing may be sent for a plan that was never accepted: %d %d", n, inv)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 0 {
		t.Errorf("%d goals", n)
	}
}

// A crash while the repair call is out: another process asks again with the same frozen
// input, and the run is carried through.
func TestACrashDuringTheRepairCallAsksTheSameQuestionAgain(t *testing.T) {
	w := plannerWorld(t, BadPartySize, ReserveAnswer)
	var once sync.Once
	crashed := w.start(w.engine("engine-A", engine.Hooks{AfterDispatch: func(key string) error {
		var err error
		if key == "m2" {
			once.Do(func() { err = engine.ErrCrash })
		}
		return err
	}}))
	said := make(chan []string, 1)
	go func() { said <- w.ask("Book a table for two at 19:00", "Done:") }()
	if err := <-crashed; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("engine A stopped with %v", err)
	}
	before := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key = 'm2'`)
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.requireAchieved(<-said)
	if after := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key = 'm2'`); after != before {
		t.Errorf("the input of a planning call must not change when it is asked again:\n%s\n%s", before, after)
	}
	if got := w.model.Calls(); got != 3 {
		t.Errorf("the model was asked %d times, want 3 (m1, m2 that was lost, m2 again)", got)
	}
}

// What the account may not use is not shown to the model, so it cannot propose it.
func TestTheModelIsOnlyShownWhatTheAccountMayUse(t *testing.T) {
	w := plannerWorld(t, ReserveAnswer)
	w.policy.Deny("taxi.book")
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.requireAchieved(w.ask("Book a table for two at 19:00", "Done:"))
	input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key = 'm1'`)
	if !strings.Contains(input, "restaurant.reserve") || strings.Contains(input, "taxi.book") {
		t.Errorf("the frozen catalog must hold only what the account may use:\n%s", input)
	}
}

// An output that the catalog marks as internal never reaches the narrator, so that it cannot
// be spoken: the closing message is written from the facts it is given.
func TestAnInternalOutputIsNotShownToTheNarrator(t *testing.T) {
	w := plannerWorld(t, ReserveAnswer)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.requireAchieved(w.ask("Book a table for two at 19:00", "Done:"))

	var outputs map[string]any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == "goal.achieved" {
				outputs, _ = f.Data["outputs"].(map[string]any)
			}
		}
	}
	if outputs["reserve.status"] != "confirmed" {
		t.Errorf("what the person may be told must be there: %v", outputs)
	}
	if _, leaked := outputs["reserve.reservation_id"]; leaked {
		t.Errorf("an internal output must not be in the facts of the report: %v", outputs)
	}
}

// needsInput returns the plan.needs_input fact that the narrator was given, if any.
func (w *world) needsInput() map[string]any {
	w.t.Helper()
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == "plan.needs_input" {
				return f.Data
			}
		}
	}
	return nil
}

// A plan that fills a required value with a default is a plan that waits: the person is asked, the
// words are written by the narrator from the fields, the Goal is active and nothing is sent.
func TestAPlanWithAValueNobodyGaveIsAskedAboutAndNothingIsStarted(t *testing.T) {
	w := plannerWorld(t, GuessedParty)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Book a table for two at 19:00", "Quick question")
	w.eventually("the question to be asked", func() bool { return w.openObligations() == 1 })
	if got := w.str(`SELECT string_agg(status, ',') FROM robotelos_goals`); got != "ACTIVE" {
		t.Errorf("goals %q: the plan was adopted and waits for the answer", got)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called (%d, %d)", n, inv)
	}
	data := w.needsInput()
	asks, _ := data["ask"].([]any)
	if len(asks) != 1 {
		t.Fatalf("the fact must list what is asked: %v", data)
	}
	a, _ := asks[0].(map[string]any)
	if a["field"] != "party_size" || a["capability"] != "restaurant.reserve" || a["reason"] != "MISSING" || a["description"] != "How many people come." {
		t.Errorf("the entry names the field, why, and what it means: %v", a)
	}
	if _, shown := a["assumed"]; shown {
		t.Errorf("the value of a default was made up and must not be shown: %v", a)
	}
}

// A guess that the person can confirm is offered with its value.
func TestAGuessIsOfferedForConfirmation(t *testing.T) {
	w := plannerWorld(t, MaybeTwo)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Book a table for two at 19:00", "Quick question")
	w.eventually("the question to be asked", func() bool { return w.openObligations() == 1 })
	asks, _ := w.needsInput()["ask"].([]any)
	if len(asks) != 1 {
		t.Fatalf("%v", asks)
	}
	if a, _ := asks[0].(map[string]any); a["reason"] != "CONFIRM" || a["assumed"] != float64(2) {
		t.Errorf("the guess is shown so that it can be confirmed: %v", a)
	}
}

// A question the model asked itself is listed in the same form. Its words are not passed on: they
// are in the language of the prompt's examples, not of the person.
func TestAQuestionOfTheModelCarriesTheSameListButNotItsOwnWords(t *testing.T) {
	w := plannerWorld(t, AskForTime)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Book a table for two at 19:00", "Quick question")
	data := w.needsInput()
	asks, _ := data["ask"].([]any)
	if _, shown := data["questions"]; len(asks) != 1 || shown {
		t.Errorf("%v", data)
	}
}
