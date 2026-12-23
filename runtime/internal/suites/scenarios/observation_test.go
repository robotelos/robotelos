//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// An observation is an event about a key. It wakes the runs whose watch names the key, brings their next reading forward and decides
// nothing. The watch below reads every 30 seconds and is woken by events, so every test finishes in seconds and a test that did not
// work would wait for the period.

// slowly makes the period of the watch of a plan n seconds.
func slowly(plan string, n int) string {
	return strings.Replace(plan, `"everySeconds":1`, fmt.Sprintf(`"everySeconds":%d`, n), 1)
}

// keyedPrice is the price watch of a camera that an event about "price/camera" wakes, with a gap of two seconds between the readings
// that events cause.
func keyedPrice() string {
	return slowly(priceWatchWith(inSeconds(120), `"keys":["price/camera"],"gapSeconds":2`), 30)
}

// observe delivers an event as an ingress does: with the role of the engine, for the account that the ingress has verified.
func (w *world) observe(o engine.Observation) engine.Observed {
	w.t.Helper()
	if o.AccountID == "" {
		o.AccountID = alice.Account
	}
	got, err := engine.Observe(w.ctx, pgtest.OpenDB(w.t, w.sch.Engine, 2), o)
	if err != nil {
		w.t.Fatal(err)
	}
	return got
}

func (w *world) startWatching(shop *Source, engines int) (conv string) {
	w.t.Helper()
	for i := 1; i <= engines; i++ {
		w.start(w.engine(fmt.Sprintf("engine-%d", i), engine.Hooks{}))
	}
	c, err := w.client.Start(w.ctx, "concierge", "Camera")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := c.Send(w.ctx, "Tell me when the camera costs less than 800"); err != nil {
		w.t.Fatal(err)
	}
	w.eventually("the first reading", func() bool { return shop.Reads() >= 1 })
	return c.ID()
}

// E1: an event about the key wakes the watch at once; an event about another key does not.
func TestE1_OnlyTheRunsThatWatchTheKeyWake(t *testing.T) {
	shop := &Source{Answers: prices(900, 780)}
	w := watchWorld(t, keyedPrice(), shop)
	w.startWatching(shop, 1)
	if got := w.observe(engine.Observation{Key: "price/other", Version: 1}); got.Applied || got.Woken != 0 {
		t.Fatalf("an event about another key: %+v, want not kept and no run woken", got)
	}
	time.Sleep(1500 * time.Millisecond)
	if shop.Reads() != 1 {
		t.Fatalf("%d reads after an event about another key, want 1", shop.Reads())
	}
	if got := w.observe(engine.Observation{Key: "price/camera", Version: 1}); !got.Applied || got.Woken != 1 {
		t.Fatalf("an event about the key: %+v, want applied and one run woken", got)
	}
	w.eventually("the watch to read again and be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
	})
}

// E2: a duplicate and an older version change nothing: no wake, no reading.
func TestE2_DuplicateAndOlderEventsChangeNothing(t *testing.T) {
	shop := &Source{Answers: prices(900, 900, 780)}
	w := watchWorld(t, keyedPrice(), shop)
	w.startWatching(shop, 2)
	if got := w.observe(engine.Observation{Key: "price/camera", Version: 5}); got.Woken != 1 {
		t.Fatalf("the first event woke %d runs, want 1", got.Woken)
	}
	w.eventually("the second reading", func() bool { return shop.Reads() == 2 })
	for _, v := range []int64{5, 4, 1} {
		if got := w.observe(engine.Observation{Key: "price/camera", Version: v}); got.Applied || got.Woken != 0 {
			t.Fatalf("version %d after 5: %+v, want nothing", v, got)
		}
	}
	time.Sleep(3 * time.Second) // longer than the gap: a third reading would show now
	if shop.Reads() != 2 {
		t.Fatalf("%d reads after duplicate and older events, want 2", shop.Reads())
	}
	if got := w.observe(engine.Observation{Key: "price/camera", Version: 6}); got.Woken != 1 {
		t.Fatalf("a newer event woke %d runs, want 1", got.Woken)
	}
	w.eventually("the goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
	})
}

// E3: an event for a run that is finished is kept and wakes nothing.
func TestE3_AnEventForAFinishedRunIsDropped(t *testing.T) {
	shop := &Source{Answers: prices(780)}
	w := watchWorld(t, keyedPrice(), shop)
	w.startWatching(shop, 1)
	w.eventually("the goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
	})
	w.eventually("the run to be completed", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	got := w.observe(engine.Observation{Key: "price/camera", Version: 1})
	if got.Applied || got.Woken != 0 {
		t.Fatalf("an event after the end: %+v, want dropped and no run woken", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_observations`); n != 0 {
		t.Fatalf("%d observations kept for a key that nothing watches", n)
	}
}

// E4: an event of another account never wakes a run, whatever its key; and the application role cannot write an event at all.
func TestE4_AForeignEventWakesNothing(t *testing.T) {
	shop := &Source{Answers: prices(900, 780)}
	w := watchWorld(t, keyedPrice(), shop)
	w.startWatching(shop, 1)
	if got := w.observe(engine.Observation{AccountID: "acct_other", Key: "price/camera", Version: 1}); got.Applied || got.Woken != 0 {
		t.Fatalf("an event of another account: %+v, want dropped (nothing of that account watches it) and no run woken", got)
	}
	time.Sleep(1500 * time.Millisecond)
	if shop.Reads() != 1 {
		t.Fatalf("%d reads after a foreign event, want 1", shop.Reads())
	}
	_, err := w.appDB().ExecContext(w.ctx, `INSERT INTO robotelos_observations (account_id, key, version) VALUES ($1, 'price/camera', 99)`, alice.Account)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "42501" {
		t.Fatalf("the application role wrote an observation, or failed otherwise (%v): only an ingress with the role of the engine may", err)
	}
	// The event of the right account still wakes the run, and its version is not shadowed by the foreign one.
	if got := w.observe(engine.Observation{Key: "price/camera", Version: 1}); got.Woken != 1 {
		t.Fatalf("the right account's event woke %d runs, want 1", got.Woken)
	}
}

// E5: a storm for one key, delivered through several connections while several engines run, makes one reading per window.
func TestE5_AStormIsOneReadingPerWindow(t *testing.T) {
	shop := &Source{Answers: prices(900)}
	w := watchWorld(t, keyedPrice(), shop)
	w.startWatching(shop, 3)
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 1; i <= 25; i++ {
				w.observe(engine.Observation{Key: "price/camera", Version: int64(g*25 + i)})
			}
		}(g)
	}
	wg.Wait()
	w.eventually("the reading that the storm causes", func() bool { return shop.Reads() >= 2 })
	time.Sleep(1500 * time.Millisecond) // shorter than the gap: a reading per event would have shown long ago
	if r := shop.Reads(); r != 2 {
		t.Fatalf("%d reads for a storm of 100 events, want 2: the one at the start and one for the storm", r)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_observations WHERE key = 'price/camera'`); n != 1 {
		t.Fatalf("%d observation rows for one key, want 1", n)
	}
}
