// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"maps"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// saidDates are the dates and times that finished steps of this run were sent with, one entry for each step that has any, in the order
// of the steps. They go into the done and progress facts so that the person hears which day was set
// (docs/architecture/robotelos-agent/DESIGN-TYPED-DATE-ANSWERS.md). Only values of a date format are taken; a time of day is taken only
// beside a date, as alone it names no moment. No other input leaves the plan this way.
func (e *Engine) saidDates(st *runState, planSteps []taskplanner.Step) []map[string]string {
	var out []map[string]string
	for _, s := range planSteps {
		o, ok := st.Ops[opKeyFor(st.Plan, "cap:"+s.Key)]
		if !ok || o.State != steps.StateSucceeded {
			continue
		}
		def, ok := e.capDef(s.Capability)
		if !ok {
			continue
		}
		var input map[string]any
		if json.Unmarshal(o.Input, &input) != nil {
			continue
		}
		props, _ := def.InputSchema["properties"].(map[string]any)
		dates, times := map[string]string{}, map[string]string{}
		for field, v := range input {
			spec, _ := props[field].(map[string]any)
			value, isText := v.(string)
			if !isText {
				continue
			}
			switch spec["format"] {
			case "date", "local-date-time":
				dates[field] = value
			case "local-time":
				times[field] = value
			}
		}
		if len(dates) == 0 {
			continue
		}
		// A date alone has its time beside it; a moment that is complete needs none.
		for field := range dates {
			spec, _ := props[field].(map[string]any)
			if spec["format"] == "date" {
				maps.Copy(dates, times)
				break
			}
		}
		out = append(out, dates)
	}
	return out
}
