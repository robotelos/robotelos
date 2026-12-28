// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
)

// AnsweredLater says that the provider of an action may take a request and answer it later (ADR 0061). The call then succeeds and the
// action is not done: what was asked for is kept, what depends on it waits, and Read says how it ended. The owner of the capability
// declares it; it is no part of what the model is shown.
type AnsweredLater struct {
	// Requested is the condition on the result that says the request was taken and not yet answered.
	Requested Outcome `json:"requested"`
	// Read is the id of the capability that reads one of what this capability makes: a QUERY of the same catalog.
	Read string `json:"read"`
	// EverySeconds is how often Read is called while no event brings it forward.
	EverySeconds int `json:"everySeconds"`
	// WithinSeconds is the longest time an answer may take.
	WithinSeconds int `json:"withinSeconds"`
}

func checkAnsweredLater(d CapabilityDef) error {
	l := d.AnsweredLater
	if d.Kind != KindAction || d.Outcome == nil || d.Makes == nil && d.Ends == nil {
		return errors.New("only an ACTION that promises an outcome and makes or ends a thing can be answered later")
	}
	if l.Requested.Op != goals.OpEquals || !json.Valid(l.Requested.Value) || !slices.Contains(d.Outputs, l.Requested.Field) {
		return errors.New("the requested condition compares an output with a JSON value")
	}
	if l.Requested.Field == d.Outcome.Field && string(l.Requested.Value) == string(d.Outcome.Value) {
		return errors.New("requested cannot be what the capability promises")
	}
	if l.Read == "" || l.EverySeconds <= 0 || l.WithinSeconds <= 0 {
		return errors.New("an answer that comes later needs the capability that reads it, how often and the longest time it may take")
	}
	return nil
}

// checkReadings holds a registry to the readings its capabilities name.
func checkReadings(byID map[string]CapabilityDef) error {
	for id, d := range byID {
		if d.AnsweredLater == nil {
			continue
		}
		if read, ok := byID[d.AnsweredLater.Read]; !ok || read.Kind != KindQuery {
			return fmt.Errorf("taskplanner: capability %q: %q is not a QUERY of the catalog that reads what it asked for", id, d.AnsweredLater.Read)
		}
	}
	return nil
}
