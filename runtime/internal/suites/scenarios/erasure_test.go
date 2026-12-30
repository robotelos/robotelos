//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/retention"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The erasure of a person's things ends their open work through the engine and then erases (ADR 0066 decision 5).

func TestAnErasureStopsTheOpenWorkThroughTheEngineAndThenErasesTheThings(t *testing.T) {
	// The table is booked and kept; the taxi is on its way to the provider and does not come back until the run is stopped.
	w := newWorld(t, tableThenTaxi, ReserveAnswer)
	const both = "Book a table for two at 19:00 and a taxi for 18:00"
	w.interp.On(both, InterpretWork)
	taxi := making("taxi.example", confirmed("T-1"))
	held := &bookedThenSilent{Provider: taxi, source: taxi.Source(), entered: make(chan struct{})}
	w.providers = map[string]engine.Provider{
		capabilities.RestaurantReserve: making("bistro.example", confirmed("R-1")),
		capabilities.TaxiBook:          held,
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	if err := w.converse().conv.Send(w.ctx, both); err != nil {
		t.Fatal(err)
	}
	select {
	case <-held.entered:
	case <-time.After(30 * time.Second):
		t.Fatal("the taxi never reached the provider")
	}
	if n := w.keptThings(); n != 1 {
		t.Fatalf("%d things, want the table", n)
	}
	p, err := retention.New(pgtest.OpenDB(t, w.sch.Retention, 2), retention.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	account, _ := w.ids()
	res, err := p.Erase(w.ctx, account, w.starter())
	if !errors.Is(err, retention.ErrStillOpen) || res.Asked != 1 {
		t.Fatalf("with open work: %+v, %v", res, err)
	}
	w.eventually("the engine to stop the run", func() bool {
		res, err = p.Erase(w.ctx, account, w.starter())
		return err == nil
	})
	if res.Things == 0 || w.keptThings() != 0 {
		t.Fatalf("erased %+v, %d things left", res, w.keptThings())
	}
}
