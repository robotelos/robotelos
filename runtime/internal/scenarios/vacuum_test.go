//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// PA-J07 (robotelos/robotelos#786): find a robot vacuum for two floors, carpets and pet hair, up to 700 euros, and say when a good offer
// appears. The real offers.compare provider, budget and ledger over a played shop source whose offers change from one reading to the
// next. The planner's model writes the watch (taskplanner.Watchable): the owner of offers.compare lets it wait for the lowest delivered
// total of the offers that fit, not more often than every six hours, and only once two readings in a row agree. The person buys by
// themselves, so the catalog can buy and contact nothing.

const (
	vacuumSays = "Find a robot vacuum for two floors, carpets and pet hair, up to 700 euros. Tell me when a good offer appears."
	// vacuumInput is what the comparison is asked: what the device must have, in the form "has property".
	vacuumInput = `{"subject":"robot vacuum","currency":"EUR","needs":["has multi-floor maps","has carpet boost","has pet hair brush"]}`
)

// vacuumAnswer is the planner's answer: one comparison that is watched until the lowest total of the offers that fit is 700 or less.
func vacuumAnswer(every int) string {
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Find a robot vacuum for two floors, carpets and pet hair for up to 700 euros and tell when a good offer appears"},` +
		`"steps":[{"key":"watch_offers","capability":"` + capabilities.OffersCompare + `","input":` + vacuumInput + `,` +
		`"provenance":{"subject":{"source":"user","confidence":1,"quote":"robot vacuum"}},` +
		`"watch":{"everySeconds":` + strconv.Itoa(every) + `,"field":"lowest_total","op":"lte","value":700}}]}`
}

// device is an offer for a robot vacuum: bought once, delivered, with the properties it has or has not. The price is what is paid once,
// with the delivery, as the contract of a source states it.
func device(seller, name, price string, ago time.Duration, has map[string]bool, change func(*research.Offer)) research.Offer {
	return offer(seller, name, "https://"+strings.ToLower(strings.ReplaceAll(seller, " ", ""))+".example.com/"+strings.ToLower(strings.ReplaceAll(name, " ", "-")), ago, func(o *research.Offer) {
		o.OneTime, o.Monthly = new(price), new("0")
		for _, p := range []string{"multi-floor maps", "carpet boost", "pet hair brush"} {
			v, stated := has[p]
			if !stated {
				continue
			}
			o.Features = append(o.Features, research.Feature{Name: p, Value: map[bool]string{true: "yes", false: "no"}[v]})
		}
		if change != nil {
			change(o)
		}
	})
}

var vacuumHasAll = map[string]bool{"multi-floor maps": true, "carpet boost": true, "pet hair brush": true}

// vacuumMarket is what the shop source answers at each reading. In every reading a cheap device without a pet hair brush, a sale that
// ended yesterday, an offer seen three days ago and one whose discount is only for subscribers of a newsletter are there and never fit
// under the line. The device that fits costs 729 with its delivery; it drops to 679 for one reading, comes back, and then another seller
// offers a fitting device for 689 for two readings in a row.
func vacuumMarket() [][]research.Offer {
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	always := []research.Offer{
		device("Discount Hall", "Basic 300", "299.00", time.Hour, map[string]bool{"multi-floor maps": true, "carpet boost": true, "pet hair brush": false}, nil),
		device("Outlet", "Clean X2", "599.00", time.Hour, vacuumHasAll, func(o *research.Offer) { o.ValidUntil = yesterday }),
		device("Bargain Store", "Clean X2", "549.00", 72*time.Hour, vacuumHasAll, nil),
		device("Shop B", "Clean X2", "749.00", time.Hour, vacuumHasAll, func(o *research.Offer) {
			o.Bonuses = []research.Bonus{{Amount: "100.00", For: "subscribing to the newsletter"}}
		}),
	}
	fit := func(price string) research.Offer {
		return device("Shop A", "Clean X2", price, time.Hour, vacuumHasAll, nil)
	}
	other := device("Shop C", "Robo S9", "689.00", time.Hour, vacuumHasAll, nil)
	return [][]research.Offer{
		append([]research.Offer{fit("729.00")}, always...),
		append([]research.Offer{fit("679.00")}, always...),
		append([]research.Offer{fit("729.00")}, always...),
		append([]research.Offer{fit("729.00"), other}, always...),
		append([]research.Offer{fit("729.00"), other}, always...),
	}
}

// marketSource answers the next reading of the market at each call, and the last one after.
type marketSource struct {
	mu       sync.Mutex
	readings [][]research.Offer
	calls    int
}

func (m *marketSource) Offers(context.Context, research.OfferQuery) ([]research.Offer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := min(m.calls, len(m.readings)-1)
	m.calls++
	return m.readings[i], nil
}

func (m *marketSource) Calls() int { m.mu.Lock(); defer m.mu.Unlock(); return m.calls }

// readingsKept counts the readings of the watch that the ledger kept.
const readingsKept = `SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1 AND state = 'SUCCEEDED'`

// sixHoursLater lets the period of the watch go by once reading n is kept and the run sleeps until the next one: every time stored for
// the run moves six hours into the past, and the engine looks again.
func (w *world) sixHoursLater(n int) {
	w.t.Helper()
	w.eventually(fmt.Sprintf("reading %d to be kept and the run to sleep", n), func() bool {
		return w.count(readingsKept, capabilities.OffersCompare) >= n &&
			w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING' AND wake_at > now() + interval '1 hour'`) == 1
	})
	w.periodsLater(6 * time.Hour)
}

// periodsLater moves every stored time of the readings d into the past and wakes the runs: the period of a watch went by.
func (w *world) periodsLater(d time.Duration) {
	w.t.Helper()
	w.exec(`UPDATE robotelos_engine_operations SET created_at = created_at - $1 * interval '1 second', updated_at = updated_at - $1 * interval '1 second'`, seconds(d))
	w.exec(`UPDATE robotelos_engine_runs SET wake_at = now() WHERE status = 'RUNNING'`)
}

func init() {
	vacuum := func(perRun int) profile {
		return profile{
			plan: func() string { return vacuumAnswer(21600) }, catalog: researchCatalog, periods: 6 * time.Hour,
			providers: func(w *world, _ *Source) map[string]engine.Provider {
				return researchProviders(w, &scriptedSource{}, &marketSource{readings: vacuumMarket()}, perRun)
			},
		}
	}
	researchProfiles["research-vacuum-watch"] = vacuum(0)
	researchProfiles["research-vacuum-budget"] = vacuum(3)
}

func vacuumWorld(t *testing.T, market *marketSource, perRun int, answers ...string) *world {
	t.Helper()
	w := newWorld(t, answers...)
	w.catalog, w.providers = capabilities.Registry(), researchProviders(w, &scriptedSource{}, market, perRun)
	w.interp.On(vacuumSays, InterpretWork)
	return w
}

// The watch waits six hours between readings, and reads no more often. The cheap device without a pet hair brush, the sale that ended,
// the offer seen too long ago and the price that only counts with a newsletter never cross the line. The drop to 679 for one reading
// tells nothing; the offer of 689 that holds for two readings is told once, with what the device has, and the goal is reached. Every
// reading is a request of its own at the source, nothing else is called, and the planner was asked once.
func TestPAJ07_AGoodOfferIsToldOnceWhenItsDeliveredPriceStaysUnderTheLine(t *testing.T) {
	market := &marketSource{readings: vacuumMarket()}
	w := vacuumWorld(t, market, 0, vacuumAnswer(21600))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(vacuumSays)
	for n := 1; n <= 4; n++ {
		w.sixHoursLater(n)
	}
	w.achieved()
	w.eventually("the goal to be told", func() bool { return w.narr.CallsWithKind("goal.achieved") >= 1 })
	if n := w.count(readingsKept, capabilities.OffersCompare); n != 5 {
		t.Errorf("%d readings, want 5: the drop for one reading does not count", n)
	}
	if got := w.str(`SELECT watch->>'confirm' || '/' || (watch->>'everySeconds') FROM (SELECT jsonb_path_query_first(plan::jsonb, '$.steps[0].watch') AS watch FROM robotelos_engine_runs) p`); got != "2/21600" {
		t.Errorf("the stored watch is %q: two in a row, every six hours", got)
	}
	st := map[string]string{}
	w.researchState(st)
	if got := st["told_offers"]; !strings.HasPrefix(got, "Robo S9 689.00, Clean X2 729.00") {
		t.Errorf("told %q: the fitting offers by their delivered total", got)
	}
	if got := fitOf(toldOffers(w)); !strings.Contains(got, "Robo S9 [multi-floor maps yes ; carpet boost yes ; pet hair brush yes ]") {
		t.Errorf("fit %q: what the device has is told", got)
	}
	if got := st["told_left_out"]; got != "NOT_VALID_THEN 1, REQUIREMENT_NOT_MET 1, STALE 1" {
		t.Errorf("left out %q", got)
	}
	if got := st["told_offers"] + " | " + st["told_conditional"]; got != "Robo S9 689.00, Clean X2 729.00, Clean X2 749.00 | Clean X2 649.00" {
		t.Errorf("told %q: the discount for the newsletter is named apart, never taken off", got)
	}
	if st["other_calls"] != "0" || st["requests_answered"] != "5" || market.Calls() != 5 {
		t.Errorf("other calls %s, requests %s, source calls %d", st["other_calls"], st["requests_answered"], market.Calls())
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); n != 1 {
		t.Errorf("%d goals reached", n)
	}
	if n := w.narr.CallsWithKind("goal.achieved"); n != 1 {
		t.Errorf("the goal was told %d times: the offer is told once", n)
	}
	if n := len(w.model.Requests()); n != 1 {
		t.Errorf("the planner was asked %d times: one plan for all readings", n)
	}
}

// A watch that the model writes more often than the owner of offers.compare allows goes back to it with the reason, and the corrected
// plan runs: the first reading is made at once and the next not before six hours.
func TestPAJ07_AWatchMoreOftenThanAllowedGoesBackToThePlanner(t *testing.T) {
	market := &marketSource{readings: vacuumMarket()}
	w := vacuumWorld(t, market, 0, vacuumAnswer(3600), vacuumAnswer(21600))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(vacuumSays)
	w.eventually("the first reading", func() bool { return w.count(readingsKept, capabilities.OffersCompare) == 1 })
	reqs := w.model.Requests()
	if len(reqs) != 2 || !strings.Contains(string(reqs[1].Input), string(taskplanner.CodeWatch)) {
		t.Fatalf("the planner was asked %d times; the second time with the reason: %v", len(reqs), len(reqs) == 2)
	}
	time.Sleep(time.Second)
	if n := w.count(readingsKept, capabilities.OffersCompare); n != 1 || market.Calls() != 1 {
		t.Errorf("%d readings and %d calls within a second: the period is six hours", n, market.Calls())
	}
}

// The person buys a device by themselves and says so: the goal is abandoned, the watch reads no more however much time goes by, nothing is
// told as found, and nothing was bought or sent.
func TestPAJ07_TheWatchStopsWhenThePersonHasBought(t *testing.T) {
	const bought = "I bought one myself, you can stop looking"
	market := &marketSource{readings: vacuumMarket()}
	w := vacuumWorld(t, market, 0, vacuumAnswer(21600))
	w.interp.On(bought, InterpretCancel)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(vacuumSays)
	w.sixHoursLater(1)
	w.eventually("the second reading", func() bool { return w.count(readingsKept, capabilities.OffersCompare) == 2 })
	c.send(bought)
	c.hear("Stopped")
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	w.periodsLater(12 * time.Hour)
	time.Sleep(time.Second)
	if n := market.Calls(); n != 2 {
		t.Errorf("the source was asked %d times after the person bought, want 2 in all", n)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("goal status %s", got)
	}
	st := map[string]string{}
	w.researchState(st)
	if st["told_offers"] != "" || st["other_calls"] != "0" {
		t.Errorf("told %q, other calls %s", st["told_offers"], st["other_calls"])
	}
}

// A spent research budget ends the watch: each reading costs, so a run that may make three requests asks the source no more; the readings
// after are refused, three in a row end the watch, and no offer is told as found.
func TestPAJ07_ASpentBudgetEndsTheWatch(t *testing.T) {
	market := &marketSource{readings: vacuumMarket()}
	w := vacuumWorld(t, market, 3, vacuumAnswer(21600))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(vacuumSays)
	w.sixHoursLater(1)
	w.sixHoursLater(2)
	// The fourth reading and the two after it are refused without asking the source; three readings that fail in a row end the watch.
	for n := 3; n <= 5; n++ {
		w.sixHoursLater(3)
		w.eventually(fmt.Sprintf("reading %d to be refused", n+1), func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1 AND state = 'FAILED'`, capabilities.OffersCompare) == n-2
		})
	}
	w.eventually("the watch to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status <> 'RUNNING'`) == 1
	})
	if n := market.Calls(); n != 3 {
		t.Errorf("the source was asked %d times with a budget of 3", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); n != 0 {
		t.Errorf("%d goals reached with no offer under the line", n)
	}
}

// The same watch the model writes, over an unrelated source: the place on a waiting list, read every second, until it is third or
// better. Nothing in the planner or the engine knows a price.
func TestPAJ07_TheModelWatchesAnyNumberTheOwnerAllows(t *testing.T) {
	const says = "Tell me when I am among the first three on the waiting list for the allotment garden"
	answer := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Tell when the place on the allotment garden waiting list is third or better"},` +
		`"steps":[{"key":"place","capability":"waitlist.place.get","input":{"list":"allotment garden"},` +
		`"provenance":{"list":{"source":"user","confidence":1,"quote":"allotment garden"}},` +
		`"watch":{"everySeconds":1,"field":"place","op":"lte","value":3}}]}`
	w := newWorld(t, answer)
	defs := watchCatalog(t).List()
	defs = append(defs, taskplanner.CapabilityDef{
		ID: "waitlist.place.get", Version: "1", Description: "Reads the place of the person on a waiting list.", Kind: taskplanner.KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"list"},
			"properties": map[string]any{"list": map[string]any{"type": "string", "minLength": 2.0, "maxLength": 64.0}},
		},
		Outputs: []string{"place"}, Outcome: &taskplanner.Outcome{Field: "place", Op: "exists"},
		Watchable: &taskplanner.Watchable{MinEverySeconds: 1, Fields: []string{"place"}},
	})
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	list := &Source{Answers: []string{`{"place":7}`, `{"place":null}`, `{"place":5}`, `{"place":3}`}}
	w.catalog, w.providers = reg, map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "waitlist.place.get": list}
	w.interp.On(says, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(says, "Done:")
	w.achieved()
	if n := w.count(readingsKept, "waitlist.place.get"); n != 4 {
		t.Errorf("%d readings, want 4: a list that has no place for a moment is a reading of no, not zero", n)
	}
	var watch taskplanner.Watch
	if err := json.Unmarshal([]byte(w.str(`SELECT jsonb_path_query_first(plan::jsonb, '$.steps[0].watch')::text FROM robotelos_engine_runs`)), &watch); err != nil ||
		watch.Until == "" || watch.Confirm != 0 {
		t.Errorf("the stored watch %+v: an end set by code, one reading", watch)
	}
}
