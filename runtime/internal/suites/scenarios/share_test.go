//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// R2 (epic #592, M7): many watches of one input read the source once per window, when the capability says that its answer depends on the
// input alone. Pinned on two unrelated sources: a price and the status of an item.

// sharedCatalog is the catalog of the watches with the answers of the shop and of the catalogue declared shared, or not.
func sharedCatalog(t *testing.T, shared bool) *taskplanner.Registry {
	t.Helper()
	defs := watchCatalog(t).List()
	for i := range defs {
		if defs[i].ID == "shop.price.get" || defs[i].ID == "catalog.item.get" {
			defs[i].SharedAnswer = shared
		}
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

type shareCase struct {
	name, capability, request string
	plan                      func() string
	answers                   []string
}

func shareCases() []shareCase {
	return []shareCase{
		{name: "price", capability: "shop.price.get", request: "Tell me when the camera costs less than 800",
			plan: func() string { return slowly(priceWatch(inSeconds(60)), 2) }, answers: prices(900, 900, 790)},
		{name: "status", capability: "catalog.item.get", request: "Tell me when the permit is approved",
			plan: func() string {
				return slowly(itemWatch("permit", `"field":"status","op":"eq","value":"approved"`, inSeconds(60)), 2)
			},
			answers: []string{`{"status":"pending"}`, `{"status":"pending"}`, `{"status":"approved"}`}},
	}
}

func (c shareCase) world(t *testing.T, people int, shared bool) (*world, *Source) {
	plans := make([]string, people)
	for i := range plans {
		plans[i] = c.plan()
	}
	src := &Source{Answers: c.answers}
	w := newWorld(t, plans...)
	w.crowd()
	w.catalog = sharedCatalog(t, shared)
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, c.capability: src}
	w.interp.On(c.request, InterpretWork)
	for i := 1; i <= 3; i++ {
		w.start(w.engine(fmt.Sprintf("engine-%d", i), engine.Hooks{}))
	}
	for i := range people {
		w.request(fmt.Sprintf("Watch %d", i), c.request)
	}
	return w, src
}

// R2: thirty watches of one input, three engines: every watch sees the change and reaches its goal, and the source is read about once per
// period, not once per watch.
func TestR2_ManyWatchesOfOneInputReadTheSourceOncePerWindow(t *testing.T) {
	for _, c := range shareCases() {
		t.Run(c.name, func(t *testing.T) {
			const people = 30
			w, src := c.world(t, people, true)
			w.eventually("every goal to be achieved", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == people
			})
			readings := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1 AND state = 'SUCCEEDED'`, c.capability)
			copies := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1 AND shared_from IS NOT NULL`, c.capability)
			if readings < people {
				t.Errorf("%d readings, want at least %d: every watch reads until it sees the change", readings, people)
			}
			// One call per window, and a few more where a lead ended just as another watch was due. The windows are the time the readings
			// took, in periods.
			windows := w.count(`SELECT ceil(EXTRACT(EPOCH FROM max(updated_at) - min(created_at)) / 2)::int FROM robotelos_engine_operations WHERE capability = $1`, c.capability)
			if calls := src.Calls(); calls > windows+4 {
				t.Errorf("the source was called %d times for %d readings (%d copies): want about one call per period", calls, readings, copies)
			}
			if calls := src.Calls(); calls+copies != readings {
				t.Errorf("%d calls and %d copies for %d readings: a reading was neither", calls, copies, readings)
			}
			if bad := w.count(`SELECT count(*) FROM robotelos_engine_operations c JOIN robotelos_engine_operations l
				ON c.shared_from = l.run_id || '/' || l.op_key WHERE l.shared_from IS NOT NULL OR NOT l.share_lead`); bad != 0 {
				t.Errorf("%d copies were taken from a reading that did not call the source", bad)
			}
			// The window: a copy is never older than the watch's period when it was made (database clock), and never the reading that the
			// watch already had.
			if old := w.count(`SELECT count(*) FROM robotelos_engine_operations c JOIN robotelos_engine_operations l
				ON c.shared_from = l.run_id || '/' || l.op_key WHERE l.updated_at <= c.created_at - interval '2 seconds'`); old != 0 {
				t.Errorf("%d copies were older than the period", old)
			}
			if twice := w.count(`SELECT count(*) FROM (SELECT run_id, shared_from FROM robotelos_engine_operations WHERE shared_from IS NOT NULL
				GROUP BY run_id, shared_from HAVING count(*) > 1) d`); twice != 0 {
				t.Errorf("%d watches copied one reading twice", twice)
			}
			t.Logf("%d calls, %d copies, %d readings", src.Calls(), copies, readings)
		})
	}
}

// R2: a capability that does not declare a shared answer is read by every watch for itself, however many watch the same input.
func TestR2_AnAnswerThatIsNotDeclaredSharedIsNeverShared(t *testing.T) {
	c := shareCases()[0]
	const people = 5
	w, src := c.world(t, people, false)
	w.eventually("every goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == people
	})
	if copies := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE shared_from IS NOT NULL OR share_lead`); copies != 0 {
		t.Errorf("%d readings took part in sharing without the declaration", copies)
	}
	if readings := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1 AND state = 'SUCCEEDED'`, c.capability); src.Calls() != readings {
		t.Errorf("%d calls for %d readings", src.Calls(), readings)
	}
}

// R2: a reading is never older than the period of the watch that copies it. A watch that reads every 30 seconds makes a reading; a watch of
// the same input that reads every 2 seconds and begins 3 seconds later reads the source for itself.
func TestR2_AReadingOlderThanThePeriodIsNotCopied(t *testing.T) {
	src := &Source{Answers: prices(900)}
	w := newWorld(t, slowly(priceWatch(inSeconds(60)), 30), slowly(priceWatch(inSeconds(60)), 2))
	w.catalog = sharedCatalog(t, true)
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "shop.price.get": src}
	w.interp.On("Tell me when the camera costs less than 800", InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.request("Slow", "Tell me when the camera costs less than 800")
	w.eventually("the first reading", func() bool { return src.Calls() == 1 })
	time.Sleep(3 * time.Second)
	w.request("Fast", "Tell me when the camera costs less than 800")
	w.eventually("the second watch to read", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'shop.price.get' AND state = 'SUCCEEDED'`) == 2
	})
	if src.Calls() != 2 {
		t.Errorf("the source was called %d times: the second watch copied a reading older than its period", src.Calls())
	}
}

// R2: an event brings a reading forward, inside the period; that reading must not copy the reading the watch already has, or the event
// would change nothing.
func TestR2_AReadingThatAnEventBringsForwardIsNotTheWatchsOwnLastReading(t *testing.T) {
	src := &Source{Answers: prices(900, 780)}
	w := newWorld(t, keyedPrice())
	w.catalog = sharedCatalog(t, true)
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "shop.price.get": src}
	w.interp.On("Tell me when the camera costs less than 800", InterpretWork)
	w.startWatching(src, 1)
	time.Sleep(2500 * time.Millisecond) // past the gap after the reading
	w.observe(engine.Observation{Key: "price/camera", Version: 1})
	w.eventually("the watch to read again and be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
	})
	if src.Calls() != 2 {
		t.Errorf("%d calls, want 2", src.Calls())
	}
}

// R2: the engine of a lead dies while the source answers. The watches after it do not wait for a reading that will never come, the lead's
// run reads again when it is taken over, and no reading ends failed or in doubt for it.
func TestR2_ALeadWhoseEngineDiesHoldsNobodyUp(t *testing.T) {
	c := shareCases()[0]
	const people = 5
	plans := make([]string, people)
	for i := range plans {
		plans[i] = c.plan()
	}
	src := &Source{Answers: c.answers}
	w := newWorld(t, plans...)
	w.crowd()
	w.catalog = sharedCatalog(t, true)
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, c.capability: src}
	w.interp.On(c.request, InterpretWork)
	var once sync.Once
	w.fleet(engine.Hooks{AfterDispatch: func(key string) error {
		crash := false
		once.Do(func() { crash = strings.Contains(key, "/watch#") })
		if crash {
			return engine.ErrCrash
		}
		return nil
	}})
	w.start(w.engine("engine-steady", engine.Hooks{}))
	for i := range people {
		w.request(fmt.Sprintf("Watch %d", i), c.request)
	}
	w.eventually("every goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == people
	})
	if bad := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1 AND state <> 'SUCCEEDED'`, c.capability); bad != 0 {
		t.Errorf("%d readings did not succeed", bad)
	}
}
