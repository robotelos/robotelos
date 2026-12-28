// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A provider may take a request and answer it later (ADR 0061, robotelos/robotelos#1033). The call succeeded and the action is not done:
// what was asked for exists, so it is kept as a thing and its provider's reports are waited for, and what depends on the step waits.

// asked says whether the result says that the request was taken and is not answered yet.
func asked(def taskplanner.CapabilityDef, result json.RawMessage) bool {
	var fields map[string]json.RawMessage
	return def.AnsweredLater != nil && json.Unmarshal(result, &fields) == nil && promiseHolds(def.AnsweredLater.Requested, fields)
}

// made says whether the result shows that there is something to keep: what the capability promises, or a request that was taken.
func made(def taskplanner.CapabilityDef, result json.RawMessage) bool {
	var fields map[string]json.RawMessage
	return def.Outcome == nil || asked(def, result) || json.Unmarshal(result, &fields) == nil && promiseHolds(*def.Outcome, fields)
}

// markUnanswered notes the Operations of the run whose request is not answered yet.
func (e *Engine) markUnanswered(st *runState) {
	for key, o := range st.Ops {
		if o.Kind != "capability" || o.State != steps.StateSucceeded {
			continue
		}
		if def, ok := e.cfg.Catalog.Lookup(o.Capability); ok && asked(def, o.Result) {
			if st.Unanswered == nil {
				st.Unanswered = map[string]bool{}
			}
			st.Unanswered[key] = true
		}
	}
}
