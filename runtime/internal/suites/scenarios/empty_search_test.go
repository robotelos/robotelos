//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A search that finds nothing did not reach what the person asked for (robotelos/robotelos#1053). The goal is not achieved, the person is
// told what was looked for and why nothing fits, and what they change next is about the same goal. Reading what is there, such as the days
// a calendar has free, is an answer also when it is empty.

const (
	thenNinety = "Then up to 90 euro per person"
	noPlaceFit = "I looked and found nothing that fits."
)

// tooDear is a town with one place, which costs more than the person allows.
func tooDear() []research.Venue {
	for _, v := range dinnerVenues() {
		if v.Name == "Osteria Lusso" {
			return []research.Venue{v}
		}
	}
	return nil
}

// atMost is searchPlan at 19:30 with another limit, which the person gave in the words quote.
func atMost(limit, quote string) string {
	p := strings.Replace(searchPlan("19:30"), `"max_price_per_person":60`, `"max_price_per_person":`+limit, 1)
	return strings.Replace(p, "maximum 60 euro per person", quote, 1)
}

func emptyDinnerWorld(t *testing.T, plans ...string) (*world, *venueSource) {
	t.Helper()
	w := newWorld(t, plans...)
	src := &venueSource{venues: tooDear()}
	w.catalog, w.providers = dinnerCatalog(t), dinnerProviders(w, src)
	w.interp.On(dinnerAtSays, InterpretWork).On(thenNinety, InterpretAmend)
	w.start(w.engine("engine-1", engine.Hooks{}))
	return w, src
}

func (w *world) goalStates() string {
	return w.str(`SELECT coalesce(string_agg(g.status || ' ' || r.status || ' ' || r.plan_revision, ', ' ORDER BY r.created_at), '')
		FROM robotelos_goals g JOIN robotelos_engine_runs r ON r.goal_id = g.goal_id`)
}

// stoppedFact is the data of the last fact that said that work stopped, as the model was given it.
func (w *world) stoppedFact() map[string]any {
	var data map[string]any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindWorkStopped {
				data = f.Data
			}
		}
	}
	return data
}

func TestAnEmptySearchIsNotReachedAndAChangeTakesItUp(t *testing.T) {
	w, src := emptyDinnerWorld(t, atMost("60", "maximum 60 euro per person"), atMost("90", "90 euro per person"))
	c := w.converse()
	said := c.say(dinnerAtSays, noPlaceFit)
	if strings.Contains(strings.Join(said, " "), "Done:") {
		t.Errorf("an empty search was told as done: %q", said)
	}
	w.pausedRevisable()
	if got := w.goalStates(); got != "ACTIVE PAUSED 1" {
		t.Errorf("goals: %s", got)
	}
	data := w.stoppedFact()
	if data["reason"] != narrator.StopNothingFound {
		t.Errorf("the stop says %v", data["reason"])
	}
	raw, _ := json.Marshal(data["outputs"])
	if !strings.Contains(string(raw), research.OverBudget) {
		t.Errorf("the person cannot be told why nothing fits: %s", raw)
	}
	if effects, _ := data["effects"].([]any); len(effects) != 0 {
		t.Errorf("a search is told as something that was done: %v", effects)
	}

	c.say(thenNinety, "Done:")
	w.completed()
	if got := w.goalStates(); got != "ACHIEVED COMPLETED 2" {
		t.Errorf("goals: %s, want the same goal reached under a second plan", got)
	}
	if sent := src.sent(); len(sent) != 2 || sent[1].MaxPricePerPerson != "90" {
		t.Errorf("the source was asked %+v", sent)
	}
}

// The time was answered, not said in the request: the planner is told it with the change, so it is neither lost nor asked for again.
func TestAChangeAfterAnEmptySearchKeepsWhatWasAnswered(t *testing.T) {
	second := strings.Replace(atMost("90", "90 euro per person"), `"quote":"19:30"`, `"quote":"`+dinnerTime+`"`, 1)
	w := newWorld(t, searchPlan("00:00"), second)
	src := &venueSource{venues: tooDear()}
	w.catalog, w.providers = dinnerCatalog(t), dinnerProviders(w, src)
	w.interp.On(dinnerSays, InterpretWork).On(dinnerTime, InterpretValues("time", "19:30")).On(thenNinety, InterpretAmend)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(dinnerSays)
	w.eventually("the step to wait for the time", func() bool { return w.openObligations() == 1 })
	c.say(dinnerTime, noPlaceFit)
	w.pausedRevisable()
	c.say(thenNinety, "Done:")
	w.completed()
	if sent := src.sent(); len(sent) != 2 || sent[1].Time != "19:30" || sent[1].MaxPricePerPerson != "90" {
		t.Errorf("the source was asked %+v", sent)
	}
	reqs := w.model.Requests()
	if last := string(reqs[len(reqs)-1].Input); !strings.Contains(last, dinnerTime) {
		t.Errorf("the planner was not told the answer: %s", last)
	}
}

// "Look again" searches again, although nothing about the search changed.
func TestTheSameSearchAskedForAgainLooksAgain(t *testing.T) {
	w, src := emptyDinnerWorld(t, atMost("60", "maximum 60 euro per person"), atMost("60", "maximum 60 euro per person"))
	const again = "Please look again"
	w.interp.On(again, InterpretAmend)
	c := w.converse()
	c.say(dinnerAtSays, noPlaceFit)
	w.pausedRevisable()
	src.mu.Lock()
	src.venues = dinnerVenues()
	src.mu.Unlock()
	c.say(again, "Done:")
	w.completed()
	if n := len(src.sent()); n != 2 {
		t.Errorf("the source was asked %d times, want twice", n)
	}
}

// Of two searches one finds something: the person is told both, and a change searches again only for what is missing.
func TestAChangeKeepsWhatAnotherSearchFound(t *testing.T) {
	const both = "Find news about the railway timetable and offers for a gadget"
	step := func(key, subject string) string {
		return `{"key":"` + key + `","capability":"offers.compare","input":{"subject":"` + subject + `"}}`
	}
	plan := func(steps ...string) string {
		return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"` + both + `"},"steps":[` + strings.Join(steps, ",") + `]}`
	}
	const change = "Then look for a gizmo"
	w := newWorld(t, plan(`{"key":"news","capability":"web.search","input":{"query":"railway timetable"}}`, step("offers", "gadget")), plan(step("gizmo", "gizmo")))
	src := &scriptedSource{pages: newsPages}
	w.research(src, src, 0)
	w.interp.On(both, InterpretWork).On(change, InterpretAmend)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(both, noPlaceFit)
	w.pausedRevisable()
	outputs, _ := w.stoppedFact()["outputs"].(map[string]any)
	if outputs["news.count"] == nil || outputs["offers.count"] == nil {
		t.Errorf("the report holds %v, want both searches", outputs)
	}
	src.mu.Lock()
	src.offers = []research.Offer{offer("Funkwerk", "Flat", "https://plans.example.org/flat", time.Hour, func(*research.Offer) {})}
	src.mu.Unlock()
	c.say(change, "Done:")
	w.completed()
	if n := src.Calls(); n != 3 {
		t.Errorf("the sources were asked %d times, want three: the news are not read again", n)
	}
	if told := w.doneOutputs(); told["news.count"] == nil || told["gizmo.count"] == nil || told["offers.count"] != nil {
		t.Errorf("the result holds %v, want the news and the gizmo and nothing of the search that was replaced", told)
	}
}

// doneOutputs are the outputs of the last fact that said that a goal was reached.
func (w *world) doneOutputs() (out map[string]any) {
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindGoalAchieved {
				out, _ = f.Data["outputs"].(map[string]any)
			}
		}
	}
	return out
}

// The words of the model are missing: the fixed sentence claims neither success nor a fault.
func TestAnEmptySearchIsToldInFixedWordsWhenTheModelFails(t *testing.T) {
	w, _ := emptyDinnerWorld(t, atMost("60", "maximum 60 euro per person"))
	w.narr.FailFor(narrator.KindWorkStopped)
	w.ask(dinnerAtSays, "did not find")
	if n := w.saidTimes(nil, "Done:"); n != 0 {
		t.Errorf("Done was said %d times", n)
	}
}

// Searches that found nothing do not use up the room for open work, and only the last thing the person asked for can be meant by a change.
func TestEmptySearchesDoNotBlockNewWork(t *testing.T) {
	var plans, says []string
	for i := range engine.MaxOpenGoals + 2 {
		n := strconv.Itoa(i)
		say := "Find offers for a gadget number " + n
		says = append(says, say)
		plans = append(plans, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"`+say+`"},"steps":[{"key":"look`+n+`","capability":"offers.compare","input":{"subject":"gadget"}}]}`)
	}
	w := newWorld(t, plans...)
	src := &scriptedSource{}
	w.research(src, src, 0)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	for i, say := range says {
		w.interp.On(say, InterpretWork)
		c.say(say, noPlaceFit)
		w.eventually("the search to stop", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND revisable`) == i+1
		})
	}
	conversation := w.str(`SELECT DISTINCT conversation_id FROM robotelos_engine_runs`)
	items, err := engine.OpenWorkItems(w.ctx, w.appDB(), alice.Account, conversation, engine.Owner{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Ref != "g"+strconv.Itoa(engine.MaxOpenGoals+2) || !items[0].Amendable() {
		t.Errorf("open work: %+v, want the last search alone", items)
	}
}

// A round of something that repeats ends as before when it finds nothing: it is no failure, and the next rounds go on.
func TestARoundThatFindsNothingEndsAndTheScheduleGoesOn(t *testing.T) {
	plan := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Look for offers for a gadget"},"steps":[{"key":"look","capability":"offers.compare","input":{"subject":"gadget"}}]}`
	w := newWorld(t, plan)
	src := &scriptedSource{}
	w.research(src, src, 0)
	conv, err := w.client.Start(w.ctx, "concierge", "Watching")
	if err != nil {
		t.Fatal(err)
	}
	w.standOn("std_empty", conv.ID(), "Look for offers for a gadget", []string{"shop/gadget"}, func(s *engine.Standing) { s.MaxPerPeriod = 5 })
	w.start(w.engine("engine-1", engine.Hooks{}))
	for v := int64(1); v <= 2; v++ {
		if got := w.observe(event("shop/gadget", v)); got.Started != 1 {
			t.Fatalf("event %d: %+v", v, got)
		}
		w.eventually("the round to end", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == int(v)
		})
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`); n != 0 {
		t.Errorf("%d rounds stopped", n)
	}
	if got := w.str(`SELECT status FROM robotelos_standing_goals WHERE standing_id = 'std_empty'`); got != "ACTIVE" {
		t.Errorf("the schedule is %s", got)
	}
}

// Every search of the product promises to find something; what only reads or lists what is there does not.
func TestOnlySearchesPromiseToFind(t *testing.T) {
	var searches []string
	for _, d := range capabilities.Registry().List() {
		if d.Outcome != nil && d.Outcome.Op == "at_least" {
			searches = append(searches, d.ID)
			if d.Kind != taskplanner.KindQuery {
				t.Errorf("%s acts and promises a number", d.ID)
			}
		}
	}
	if got := strings.Join(searches, " "); got != capabilities.OffersCompare+" "+capabilities.RestaurantSearch+" "+capabilities.WebSearch {
		t.Errorf("searches: %s", got)
	}
}
