// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/widgets"
)

// widgetsOf renders the widgets of the plan's steps whose capability presents its result (ADR 0054): one per capability, from the value
// the step recorded, in the order of the steps; a later step of the same capability replaces an earlier one's. A result that holds
// nothing to show has no widget, and one that cannot be rendered is told in words only: the report never waits for a widget.
func (e *Engine) widgetsOf(runID string, plan *taskplanner.Plan, recorded map[string]json.RawMessage) []map[string]any {
	if plan == nil {
		return nil
	}
	var (
		order []string
		byID  = map[string]map[string]any{}
	)
	for _, s := range plan.Steps {
		def, ok := e.cfg.Catalog.Lookup(s.Capability)
		if !ok || def.Presents == nil {
			continue
		}
		for fact, field := range s.Produces {
			value, ok := recorded[fact]
			if field != def.Presents.From || !ok {
				continue
			}
			w, err := widgets.Render(def.ID, *def.Presents, value)
			if err != nil {
				if !errors.Is(err, widgets.ErrNothing) {
					e.log.Warn("a widget was not rendered", "run", runID, "capability", def.ID, "error", err)
				}
				continue
			}
			if _, seen := byID[w.ID]; !seen {
				order = append(order, w.ID)
			}
			byID[w.ID] = map[string]any{"id": w.ID, "messages": w.Messages, "fallback": w.Fallback}
		}
	}
	if len(order) > protocol.MaxMessageSurfaces {
		e.log.Warn("more widgets than a report holds: the last are left out", "run", runID, "widgets", len(order))
		order = order[:protocol.MaxMessageSurfaces]
	}
	out := make([]map[string]any, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out
}
