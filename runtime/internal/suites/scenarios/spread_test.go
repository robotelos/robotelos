//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"fmt"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// R1 (epic #592, M7): watches that begin at the same instant do not read at the same instant for ever. Twenty people ask at once; every
// watch reads every four seconds, and the engines spread each reading by up to two. By the third reading the crowd is spread over more than
// a second, and every watch still reads no sooner than its period and no later than its period and the spread, on the database clock.
func TestR1_WatchesThatBeganTogetherDoNotReadTogether(t *testing.T) {
	const people, every, jitter = 20, 4 * time.Second, 2 * time.Second
	plans := make([]string, people)
	for i := range plans {
		plans[i] = slowly(priceWatch(inSeconds(60)), int(every.Seconds()))
	}
	w := newWorld(t, plans...)
	w.crowd()
	w.catalog = watchCatalog(t)
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "shop.price.get": &Source{Answers: prices(900)}}
	w.interp.On("Tell me when the camera costs less than 800", InterpretWork)
	w.watchJitter = jitter
	for i := 1; i <= 3; i++ {
		w.start(w.engine(fmt.Sprintf("engine-%d", i), engine.Hooks{}))
	}
	for i := range people {
		w.request(fmt.Sprintf("Camera %d", i), "Tell me when the camera costs less than 800")
	}
	w.eventually("every watch to make its third reading", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE '%#3' AND state = 'SUCCEEDED'`) == people
	})
	// What the spread adds to the period, per watch: without it every watch waits about the period, whenever it began.
	if rangeMs := w.count(`SELECT (EXTRACT(EPOCH FROM max(gap) - min(gap)) * 1000)::int FROM (
		SELECT b.created_at - a.updated_at AS gap FROM robotelos_engine_operations a JOIN robotelos_engine_operations b ON b.run_id = a.run_id
		 WHERE a.op_key LIKE '%#2' AND b.op_key = replace(a.op_key, '#2', '#3')) g`); rangeMs < int(jitter.Milliseconds()/2) {
		t.Errorf("the waits of %d watches after their second reading differ by %d ms at most: nothing spread them", people, rangeMs)
	}
	// The gap between the end of a reading and the start of the next, per watch, on the database clock.
	rows, err := w.admin.Query(`
		SELECT a.run_id, EXTRACT(EPOCH FROM b.created_at - a.updated_at)
		  FROM robotelos_engine_operations a JOIN robotelos_engine_operations b ON b.run_id = a.run_id
		 WHERE a.op_key LIKE '%#2' AND b.op_key = replace(a.op_key, '#2', '#3')`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() {
		var run string
		var gap float64
		if err := rows.Scan(&run, &gap); err != nil {
			t.Fatal(err)
		}
		n++
		// A small slack above for the poll of the engines and the claim; none below: the period is a floor.
		if gap < every.Seconds() || gap > (every+jitter+2*time.Second).Seconds() {
			t.Errorf("run %s read again %.2f s after its last reading, want between %v and %v", run, gap, every, every+jitter)
		}
	}
	if n != people {
		t.Errorf("%d gaps measured, want %d", n, people)
	}
}
