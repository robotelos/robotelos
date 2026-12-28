//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The question what a new thing is for, with the reviewed terms of its types (ADR 0062, plan 3.63). The scripted model does not read them.
// What is checked is that the right ones reach it, and that what the person gets stays as it is without them.

// termsAsked are the names of the terms in the question to the model with that index, and the question as the model reads it.
func (w *world) termsAsked(i int) ([]string, string) {
	w.t.Helper()
	in, user := w.referAsked(i)
	var names []string
	for _, e := range in.Terms {
		names = append(names, e.Name)
	}
	return names, user
}

// wantReferPrompt checks which prompt the questions about the steps of a plan are recorded with.
func (w *world) wantReferPrompt(prefix string, questions int) {
	w.t.Helper()
	const asked = `SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'refer/%'`
	all := w.count(asked)
	if with := w.count(asked + ` AND (input::jsonb)->>'promptVersion' LIKE '` + prefix + `@%'`); all != questions || with != all {
		w.t.Errorf("%d of %d questions are recorded with the prompt %s, want %d", with, all, prefix, questions)
	}
}

func (w *world) wantInQuestion(user string, texts ...string) {
	w.t.Helper()
	for _, text := range texts {
		if !strings.Contains(user, text) {
			w.t.Errorf("the question misses %q:\n%s", text, user)
		}
	}
}

func TestTB1_TheQuestionCarriesTheTermsOfItsTypesAndNoOthers(t *testing.T) {
	for _, with := range []bool{true, false} {
		t.Run(map[bool]string{true: "with terms", false: "the default"}[with], func(t *testing.T) {
			w := referWorld(t, 1, taxiPlan)
			w.trustReferences = true
			if with {
				w.terms = terms.Release()
			}
			w.model.Refer("1")
			w.bookTables(1)
			w.ask(askTaxiTable, "Done:")
			w.wantRelations("T-1 for R-1 chosen")
			names, user := w.termsAsked(0)
			if !with {
				if names != nil || strings.Contains(user, "<terms>") {
					t.Errorf("the question carries terms that nobody switched on:\n%s", user)
				}
				w.wantReferPrompt("refer", 1)
				return
			}
			if !slices.Equal(names, []string{"reservation", "ride"}) {
				t.Errorf("the question carries the terms %q", names)
			}
			w.wantInQuestion(user, "It stands for the meal", `"dinner"`, "ride can be for reservation")
			w.wantReferPrompt("refer-terms", 1)
		})
	}
}

// The answer of the person is read with the same terms as the request.
func TestTB2_TheAnswerIsReadWithTheSameTerms(t *testing.T) {
	const answer = "the one on Saturday"
	w := referWorld(t, 2, taxiPlan, taxiPlan)
	w.terms = terms.Release()
	w.model.Refer("unclear", "1")
	w.interp.On(answer, InterpretAnswer)
	w.bookTables(2)
	talk := w.converse()
	talk.say(askTaxiTable, "Quick question")
	if got := w.offeredThings(); !slices.Equal(got, []string{"2030-06-15T19:00", "2030-06-16T12:30"}) {
		t.Errorf("the person was offered %q", got)
	}
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
	talk.say(answer, "Done:")
	w.wantRelations("T-1 for R-1 confirmed")
	first, _ := w.referAsked(0)
	second, user := w.referAsked(1)
	if len(first.Terms) == 0 || !reflect.DeepEqual(first.Terms, second.Terms) {
		t.Errorf("the terms are %+v and then %+v", first.Terms, second.Terms)
	}
	w.wantInQuestion(user, "<asked>", "<terms>")
	w.wantReferPrompt("refer-terms", 2)
}

// The ontology says that a reminder can be for a booking. The model reads it of what the person has: a table and a ride.
func TestTB3_ARelationToABookingIsSaidOfTheTableAndTheRide(t *testing.T) {
	w := referWorld(t, 1, taxiPlan, remindPlan)
	catalog := RestaurantCatalog()
	remind, _ := capabilities.Registry().Lookup(capabilities.ReminderCreate)
	catalog[remind.ID] = remind
	reminders, err := capabilities.NewReminders(pgtest.OpenDB(t, w.sch.Engine, 2), "UTC")
	if err != nil {
		t.Fatal(err)
	}
	w.catalog, w.providers[remind.ID] = catalog, reminders
	w.trustReferences, w.terms = true, terms.Release()
	w.interp.On(askRemind, InterpretWork)
	w.model.Refer("1", "1") // the taxi is for the table, the reminder for the taxi, which comes first
	w.bookTables(1)
	w.ask(askTaxiTable, "Done:")
	w.eventually("the taxi to be kept", func() bool { return w.keptThings() == 2 })
	w.ask(askRemind, "Done:")
	w.eventually("the reminder to be kept", func() bool { return w.keptThings() == 3 })
	names, user := w.termsAsked(1)
	if !slices.Equal(names, []string{"reminder", "reservation", "ride"}) {
		t.Errorf("the question carries the terms %q", names)
	}
	w.wantInQuestion(user, "reminder can be for reservation", "reminder can be for ride", "ride can be for reservation")
	if strings.Contains(user, "booking") {
		t.Errorf("the model reads of bookings, which nothing of the person is called:\n%s", user)
	}
	if got := w.relations(); len(got) != 2 || !slices.Contains(got, "T-1 for R-1 chosen") {
		t.Errorf("relations %q, want the one of the taxi and the one of the reminder", got)
	}
}

// A domain that nobody has written terms for works as before: the types are there by name.
func TestTB4_ADomainWithoutTermsIsAskedAboutByName(t *testing.T) {
	w := machineWorld(t)
	w.terms = terms.Release()
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askMachineSlot, "Done:")
	w.ask(askCleaning, "Done:")
	w.wantRelations("C-1 for M-1 chosen")
	_, user := w.termsAsked(0)
	w.wantInQuestion(user, `<term>{"name":"cleaning"}</term>`, `<term>{"name":"machine_slot"}</term>`)
}

// The terms are frozen with the question. An engine that takes over without any, as one of an older release, asks the same question.
func TestTB5_AnEngineThatTakesOverAsksWithTheTermsOfTheFirst(t *testing.T) {
	w := referWorld(t, 1, taxiPlan)
	w.trustReferences, w.terms = true, terms.Release()
	w.model.Refer("1", "1")
	crashed := w.start(w.engine("engine-A", engine.Hooks{AfterDispatch: func(key string) error {
		if strings.HasPrefix(key, "refer/") {
			return engine.ErrCrash // the model has answered and nobody has written it down
		}
		return nil
	}}))
	w.ask(askTableAt, "Done:")
	said := make(chan []string, 1)
	go func() { said <- w.ask(askTaxiTable, "Done:") }()
	if err := <-crashed; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("engine A stopped with %v", err)
	}
	w.terms = nil
	w.start(w.engine("engine-B", engine.Hooks{}))
	<-said
	w.wantRelations("T-1 for R-1 chosen")
	first, _ := w.referAsked(0)
	second, _ := w.referAsked(1)
	if len(first.Terms) != 2 || !reflect.DeepEqual(first, second) {
		t.Errorf("the question was %+v and then %+v", first, second)
	}
	w.wantReferPrompt("refer-terms", 1)
}

// What to cancel is asked with its own prompt, which says the meaning of the types itself. The terms change nothing there.
func TestTB6_CancellingTheDinnerIsAskedWithoutTerms(t *testing.T) {
	w := referWorld(t, 1, planNoDinner)
	w.terms, w.catalog = terms.Release(), RestaurantCatalog()
	cancel := &ender{source: "bistro.example", result: `{"status":"cancelled","reservation_id":"R-1"}`}
	w.providers[capabilities.RestaurantCancel] = cancel
	w.interp.On(askNoDinner, InterpretWork)
	w.model.Refer("1")
	w.bookTables(1)
	c := w.converse()
	c.say(askNoDinner, "yes or no")
	if names, user := w.termsAsked(0); names != nil {
		t.Errorf("the question what to cancel carries terms:\n%s", user)
	}
	w.decideOpen("APPROVE", "evt_yes")
	c.hear("Done:")
	cancel.wantSent(t, `{"reservation_id":"R-1"}`)
}

// A term that no person has confirmed does not reach the model, also not in a relation. The taxi is booked all the same.
func TestTB7_ATermThatNobodyConfirmedIsNotShown(t *testing.T) {
	const by = "---\ntype: Term\ndescription: "
	graph, err := terms.Load(fstest.MapFS{
		"reservation.md": {Data: []byte(by + "An unchecked claim.\ngenerated: { by: agent/1, at: \"2026-01-02T00:00:00Z\" }\n---\n")},
		"ride.md":        {Data: []byte(by + "A way there.\nverified: { by: \"human:ada\", at: \"2026-01-03\" }\n---\n")},
		"robotelos.ontology.yaml": {Data: []byte(`version: 0.3.0.dev0
name: test
concepts:
  - { name: reservation, type: EntityType }
  - name: ride
    type: EntityType
    relationships:
      - { name: for, roles: [{ concept: reservation }], verbalizes: ["{ride} can be for {reservation}"] }
`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	w := referWorld(t, 1, taxiPlan)
	w.trustReferences, w.terms = true, graph
	w.model.Refer("1")
	w.bookTables(1)
	w.ask(askTaxiTable, "Done:")
	w.wantRelations("T-1 for R-1 chosen")
	_, user := w.termsAsked(0)
	w.wantInQuestion(user, `<term>{"name":"reservation"}</term>`, "A way there.")
	if strings.Contains(user, "unchecked") || strings.Contains(user, "can be for") {
		t.Errorf("the model reads what nobody confirmed:\n%s", user)
	}
}
