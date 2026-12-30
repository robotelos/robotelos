//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The interpreter is shown what the running engine offers, as in the product, and not the agent's fallback list: a real model that sees
// no capability for a request answers it in words and never hands it to the planner (robotelos/robotelos#974). Two unrelated catalogs.
func TestTheInterpreterIsShownWhatTheEngineOffers(t *testing.T) {
	for name, catalog := range map[string]func(*testing.T) *taskplanner.Registry{"shop and office": allowanceCatalog, "calendar and messages": familyCatalog} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.catalog = catalog(t)
			w.interp.On("hello", interpretSocial)
			w.start(w.engine("engine-1", engine.Hooks{}))
			conv, err := w.client.Start(w.ctx, "concierge", "Hello")
			if err != nil {
				t.Fatal(err)
			}
			if err := conv.Send(w.ctx, "hello"); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(20 * time.Second)
			for w.interp.Calls() == 0 && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			shown := w.interp.Capabilities()
			if len(shown) == 0 {
				t.Fatal("the interpreter was never asked")
			}
			for _, d := range w.catalog.List() {
				if !slices.Contains(shown[0], d.ID) {
					t.Errorf("the interpreter was not shown %s: %v", d.ID, shown[0])
				}
			}
		})
	}
}
