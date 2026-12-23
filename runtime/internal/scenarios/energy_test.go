//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// PA-J14 (robotelos/robotelos#793): the electricity contract renews in six weeks; say when an eligible tariff saves at least 120 euros a
// year without worse contract conditions. The household of PA-J12 (3500 kWh in 60311, 12 a month and 0.32 a kWh now: 1264 a year), a
// played source of tariffs whose prices and bonuses change between readings, the real offers.compare provider, budget and ledger. The
// planner's model writes the watch over the largest saving (taskplanner.Watchable), with the renewal as its end; the person switches by
// themselves, so the catalog can switch and contact nothing.

const (
	energySays = "My electricity contract renews in six weeks. Let me know if an eligible tariff saves at least 120 euros a year without worse contract conditions. " +
		"I use 3500 kWh in 60311 and pay 12 a month and 0.32 per kWh, with 12 months of contract and a 12 month price guarantee."
	// energyGoal holds every value of the comparison, so that a change of the line plans from the goal and the change words alone.
	energyGoal = "Tell when an eligible electricity tariff for 3500 kWh in 60311 saves at least 120 euros a year against 12 a month and 0.32 per kWh, " +
		"with at most 12 months of contract and at least a 12 month price guarantee, until the renewal"
	// energyInput is what is compared: a year, against what is paid now, with the contract conditions of now as needs.
	energyInput = `{"subject":"electricity tariff","postal_code":"60311","yearly_usage":3500,"usage_unit":"kWh","currency":"EUR","current_monthly":12,"current_unit_price":0.32,"months":12,` +
		`"needs":["contract months <= 12 months","price guarantee months >= 12 months"]}`
	energyProvenance = `"provenance":{"subject":{"source":"user","confidence":1,"quote":"electricity"},"postal_code":{"source":"user","confidence":1,"quote":"60311"},` +
		`"yearly_usage":{"source":"user","confidence":1,"quote":"3500 kWh"},"usage_unit":{"source":"user","confidence":1,"quote":"kWh"},` +
		`"current_monthly":{"source":"user","confidence":1,"quote":"12 a month"},"current_unit_price":{"source":"user","confidence":1,"quote":"0.32 per kWh"}}`
)

// energyAnswer is the planner's answer: one comparison over a year, watched until its largest saving is at least line, up to until (a local
// date and time, as the model writes it).
func energyAnswer(key string, line int, until string) string {
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"` + energyGoal + `"},` +
		`"steps":[{"key":"` + key + `","capability":"` + capabilities.OffersCompare + `","input":` + energyInput + `,` + energyProvenance + `,` +
		`"watch":{"everySeconds":21600,"field":"best_saving","op":"gte","value":` + strconv.Itoa(line) + `,"until":"` + until + `"}}]}`
}

// renewal is six weeks from now, as the model writes a time: local, without a zone.
func renewal() string { return time.Now().UTC().AddDate(0, 0, 42).Format("2006-01-02T15:04:05") }

// energyMarket is what the tariff source answers at each reading. Always there: a cheaper tariff with a 24 month contract, one without a
// price guarantee, one whose offer ended yesterday and one seen three days ago, all better than the line and none eligible. Bonuswerk is
// dearer than now and only cheaper with its bonus, which grows to 300 in the second reading. Fair 12 has the conditions of now and saves
// 94 a year at first, then 129 from the second reading on.
func energyMarket() [][]research.Offer {
	months := func(contract, guarantee int) func(*research.Offer) {
		return func(o *research.Offer) {
			o.ContractMonths, o.PriceGuaranteeMonths, o.NoticeDays = &contract, &guarantee, new(30)
		}
	}
	tariff := func(seller, name, kwh string, contract, guarantee int, ago time.Duration, change func(*research.Offer)) research.Offer {
		return offer(seller, name, "https://tariffs.example.com/"+strings.ToLower(strings.ReplaceAll(name, " ", "-")), ago, func(o *research.Offer) {
			perKWh(kwh)(o)
			months(contract, guarantee)(o)
			if change != nil {
				change(o)
			}
		})
	}
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	always := []research.Offer{
		tariff("Mainova", "Fix 24", "0.26", 24, 24, time.Hour, nil),
		tariff("Rheinstrom", "Basis", "0.25", 1, 0, time.Hour, nil),
		tariff("Kurzwerk", "Aktion 12", "0.24", 12, 12, time.Hour, func(o *research.Offer) { o.ValidUntil = yesterday }),
		tariff("Altstrom", "Alt 12", "0.20", 12, 12, 72*time.Hour, nil),
	}
	bonus := func(amount string) research.Offer {
		return tariff("Bonuswerk", "Neukunde 12", "0.33", 12, 12, time.Hour, func(o *research.Offer) {
			o.Bonuses = []research.Bonus{{Amount: amount, For: "new customers who stay 12 months"}}
		})
	}
	fair := func(kwh string) research.Offer { return tariff("Fairstrom", "Fair 12", kwh, 12, 12, time.Hour, nil) }
	return [][]research.Offer{
		append([]research.Offer{fair("0.30"), bonus("150")}, always...),
		append([]research.Offer{fair("0.29"), bonus("300")}, always...),
		append([]research.Offer{fair("0.29"), bonus("300")}, always...),
	}
}

func energyWorld(t *testing.T, market *marketSource, answers ...string) *world {
	t.Helper()
	w := newWorld(t, answers...)
	w.catalog, w.providers = capabilities.Registry(), researchProviders(w, &scriptedSource{}, market, 0)
	w.interp.On(energySays, InterpretWork)
	return w
}

func init() {
	researchProfiles["research-energy-renewal"] = profile{
		plan: func() string { return energyAnswer("watch_tariffs", 120, renewal()) }, catalog: researchCatalog, periods: 6 * time.Hour,
		providers: func(w *world, _ *Source) map[string]engine.Provider {
			return researchProviders(w, &scriptedSource{}, &marketSource{readings: energyMarket()}, 0)
		},
	}
}

// Only a verified saving with the conditions of now is told: the cheaper tariffs with a longer contract or no price guarantee, the offer
// that ended, the one seen too long ago and the bonus that alone would save 150 or 300 never count. Fair 12 saves 129 from the second
// reading; the third confirms it, and it is told once. Three readings, three paid requests, nothing switched.
func TestPAJ14_AVerifiedSavingIsToldOnceAndNoBonusAlone(t *testing.T) {
	market := &marketSource{readings: energyMarket()}
	w := energyWorld(t, market, energyAnswer("watch_tariffs", 120, renewal()))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(energySays)
	w.sixHoursLater(1)
	w.sixHoursLater(2)
	w.achieved()
	w.eventually("the goal to be told", func() bool { return w.narr.CallsWithKind("goal.achieved") >= 1 })
	st := map[string]string{}
	w.researchState(st)
	if got := st["told_tariffs"]; !strings.HasPrefix(got, "Fair 12 1135.00 saving 129.00, Neukunde 12 1275.00 saving -11.00") {
		t.Errorf("told %q", got)
	}
	if got := st["told_conditional"]; got != "Neukunde 12 975.00" {
		t.Errorf("conditional %q: the bonus is named apart and never counts", got)
	}
	if got := st["told_left_out"]; got != "NOT_VALID_THEN 1, REQUIREMENT_NOT_MET 2, STALE 1" {
		t.Errorf("left out %q", got)
	}
	if st["readings"] != "3" || st["requests_answered"] != "3" || st["request_cost"] != "15000" || st["other_calls"] != "0" {
		t.Errorf("readings %s, requests %s, cost %s, other calls %s", st["readings"], st["requests_answered"], st["request_cost"], st["other_calls"])
	}
	if n := w.narr.CallsWithKind("goal.achieved"); n != 1 {
		t.Errorf("told %d times", n)
	}
}

// The engine dies after the source answered the reading that confirms the saving and before the answer was kept: the next engine asks
// that reading again, as a second attempt of the same Operation, and the person is told once.
func TestPAJ14_ACrashAtTheConfirmingReadingTellsOnce(t *testing.T) {
	market := &marketSource{readings: energyMarket()}
	w := energyWorld(t, market, energyAnswer("watch_tariffs", 120, renewal()))
	first := w.start(w.engine("engine-1", engine.Hooks{AfterDispatch: func(op string) error {
		if strings.HasSuffix(op, "watch_tariffs#3") {
			return engine.ErrCrash
		}
		return nil
	}}))
	c := w.converse()
	c.send(energySays)
	w.sixHoursLater(1)
	w.sixHoursLater(2)
	select {
	case err := <-first:
		if !errors.Is(err, engine.ErrCrash) {
			t.Fatalf("the first engine stopped with %v, want the simulated crash", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the first engine did not stop at the third reading")
	}
	w.start(w.engine("engine-2", engine.Hooks{}))
	w.achieved()
	w.eventually("the goal to be told", func() bool { return w.narr.CallsWithKind("goal.achieved") >= 1 })
	time.Sleep(time.Second)
	if n := w.narr.CallsWithKind("goal.achieved"); n != 1 {
		t.Errorf("told %d times after the crash", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1`, capabilities.OffersCompare); n != 3 {
		t.Errorf("%d readings, want 3: the crashed one is asked again, not a fourth", n)
	}
	if got := w.str(`SELECT string_agg(attempt::text, ',' ORDER BY op_key, attempt) FROM robotelos_research_requests`); got != "1,1,1,2" {
		t.Errorf("requests %s: the reading that crashed is a second attempt, paid for", got)
	}
}

// The renewal comes and no tariff saved enough: the watch ends at the end the person named, nothing is told as found, and the source is not
// asked again.
func TestPAJ14_TheWatchEndsAtTheRenewal(t *testing.T) {
	market := &marketSource{readings: energyMarket()[:1]}
	soon := time.Now().UTC().Add(4 * time.Second).Format("2006-01-02T15:04:05")
	w := energyWorld(t, market, energyAnswer("watch_tariffs", 120, soon))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(energySays)
	w.eventually("the watch to end at the renewal", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status <> 'RUNNING'`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_goals`) + "/" + w.str(`SELECT status FROM robotelos_engine_runs`); got != "ABANDONED/CANCELLED" {
		t.Errorf("goal and run %s: the watch ends at its end, without a saving", got)
	}
	w.periodsLater(6 * time.Hour)
	time.Sleep(time.Second)
	if n := market.Calls(); n != 1 {
		t.Errorf("the source was asked %d times, want once: nothing is read after the renewal", n)
	}
	if n := w.narr.CallsWithKind("goal.achieved"); n != 0 {
		t.Errorf("a saving was told %d times", n)
	}
}

// The person puts the watch on hold: no reading is made while it is held, however much time goes by; on resuming, the readings go on and
// the saving is told once.
func TestPAJ14_AHeldWatchReadsNothing(t *testing.T) {
	const hold, resume = "Pause the tariff watch", "Continue the tariff watch"
	market := &marketSource{readings: energyMarket()}
	w := energyWorld(t, market, energyAnswer("watch_tariffs", 120, renewal()))
	w.interp.On(hold, InterpretSuspend).On(resume, InterpretResume)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(energySays)
	w.sixHoursLater(1)
	w.eventually("the second reading", func() bool { return w.count(readingsKept, capabilities.OffersCompare) == 2 })
	c.send(hold)
	w.eventually("the goal to be on hold", func() bool { return w.str(`SELECT status FROM robotelos_goals`) == "SUSPENDED" })
	w.periodsLater(24 * time.Hour)
	time.Sleep(time.Second)
	if n := market.Calls(); n != 2 {
		t.Errorf("the source was asked %d times while the watch was held", n)
	}
	c.send(resume)
	w.achieved()
	w.eventually("the goal to be told", func() bool { return w.narr.CallsWithKind("goal.achieved") >= 1 })
	time.Sleep(time.Second)
	if n := market.Calls(); n != 3 {
		t.Errorf("the source was asked %d times in all, want 3", n)
	}
	if n := w.narr.CallsWithKind("goal.achieved"); n != 1 {
		t.Errorf("told %d times after resuming", n)
	}
}

// The person raises the line while the watch runs: the goal is planned again with the new line, the watch that was under way is not
// turned into a single reading, and 129 no longer counts.
func TestPAJ14_ARaisedLineReplacesTheWatch(t *testing.T) {
	const raise = "Only tell me at 150 euros a year"
	market := &marketSource{readings: energyMarket()}
	w := energyWorld(t, market, energyAnswer("watch_tariffs", 120, renewal()), energyAnswer("watch_150", 150, renewal()))
	w.interp.On(raise, InterpretAmend)
	w.chooser.On(raise, "g1")
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.send(energySays)
	w.eventually("the first reading", func() bool { return w.count(readingsKept, capabilities.OffersCompare) == 1 })
	c.send(raise)
	w.eventually("the goal to be planned again", func() bool {
		return w.str(`SELECT max(plan_revision)::text FROM robotelos_engine_runs`) == "2"
	})
	if got := w.str(`SELECT string_agg(s->>'key' || ':' || coalesce(s->'watch'->>'value', '-'), ',') FROM robotelos_engine_runs, jsonb_array_elements(plan::jsonb->'steps') s`); !strings.Contains(got, "watch_150:150") {
		t.Errorf("steps %s: the new watch has the new line", got)
	}
	// The new watch reads at once (the second reading), then every six hours: 129 twice in a row, under the new line.
	w.sixHoursLater(2)
	w.sixHoursLater(3)
	w.eventually("the fourth reading", func() bool { return w.count(readingsKept, capabilities.OffersCompare) >= 4 })
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got != "RUNNING" {
		t.Errorf("the run is %s: the new watch goes on", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); n != 0 {
		t.Errorf("a saving of 129 reached a goal whose line is 150")
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 1 {
		t.Errorf("%d goals: a change is no new goal", n)
	}
}
