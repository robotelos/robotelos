// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/widgets"
)

// widgetsOf renders the widgets of the plan's steps whose capability presents its result (ADR 0054): one per capability, from the value
// the step recorded, in the order of the steps; a later step of the same capability replaces an earlier one's. A result that holds
// nothing to show has no widget, and one that cannot be rendered is told in words only: the report never waits for a widget.
func (e *Engine) widgetsOf(st *runState, recorded map[string]json.RawMessage) []map[string]any {
	plan := st.Plan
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
			w, err := widgets.Render(def.ID, e.presentable(def), value, refsOf(st, s, def.Presents.Refs), slices.Contains(def.OwnWords, field))
			if err != nil {
				if !errors.Is(err, widgets.ErrNothing) {
					e.log.Warn("a widget was not rendered", "run", st.ID, "capability", def.ID, "error", err)
				}
				continue
			}
			if _, seen := byID[w.ID]; !seen {
				order = append(order, w.ID)
			}
			byID[w.ID] = surfaceOf(w, def.ID, s.Input)
		}
	}
	if len(order) > protocol.MaxMessageSurfaces {
		e.log.Warn("more widgets than a report holds: the last are left out", "run", st.ID, "widgets", len(order))
		order = order[:protocol.MaxMessageSurfaces]
	}
	out := make([]map[string]any, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out
}

// refsOf reads the identifiers of the items that step s showed from its result, where output holds them; nil for none. They are read from
// the result and not from the facts, because a plan need not record them and no fact with an identifier reaches a report.
func refsOf(st *runState, s taskplanner.Step, output string) []string {
	if output == "" {
		return nil
	}
	o, ok := st.Ops[opKeyFor(st.Plan, s.Key)]
	if !ok {
		o, _, _ = lastCycleOp(st.Ops, opKeyFor(st.Plan, s.Key))
	}
	var (
		result map[string]json.RawMessage
		refs   []string
	)
	if json.Unmarshal(o.Result, &result) != nil || json.Unmarshal(result[output], &refs) != nil {
		return nil
	}
	return refs
}

// shownInput is an input of a capability without what only the system fills (taskplanner.CapabilityDef.InternalInputs).
func (e *Engine) shownInput(capability string, input json.RawMessage) json.RawMessage {
	if def, ok := e.cfg.Catalog.Lookup(capability); ok {
		return def.ShownInput(input)
	}
	return input
}

// surfaceOf is the widget as the report posts it. Beside what is shown it keeps what each button does ("bound", never sent to a client)
// and the call that read what it shows ("source"), so that a press can be done and the widget read again (ADR 0054, decisions 4 to 6).
func surfaceOf(w widgets.Surface, capability string, input json.RawMessage) map[string]any {
	out := map[string]any{"id": w.ID, "messages": w.Messages, "fallback": w.Fallback}
	if len(w.Actions) == 0 {
		return out
	}
	bound := map[string]any{}
	for _, a := range w.Actions {
		bound[a.ID] = map[string]any{"capability": a.Capability, "input": a.Input, "title": a.Title}
	}
	out["actions"], out["bound"] = w.ActionIDs(), bound
	out["source"] = map[string]any{"capability": capability, "input": input}
	return out
}

// presentable is the presentation of def with only the buttons the engine can do: a button whose capability is not in its catalog would
// be pressed in vain.
func (e *Engine) presentable(def taskplanner.CapabilityDef) taskplanner.Presentation {
	p := *def.Presents
	p.Actions = nil
	for _, a := range def.Presents.Actions {
		if _, ok := e.cfg.Catalog.Lookup(a.Capability); ok {
			p.Actions = append(p.Actions, a)
		}
	}
	return p
}
