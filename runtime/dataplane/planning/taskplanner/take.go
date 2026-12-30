// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

// Take says that an input nobody gave can have the value that the earlier thing has (robotelos/robotelos#1055): the taxi "there" goes to the
// restaurant of the table, on the day of the table. The owner of the capability declares it, value by value, because only they know that the
// two mean the same. The model neither sees it nor writes such a value. What the person said themselves is never replaced.
type Take struct {
	// Type is the type of the thing, one of Reference.Types.
	Type string `json:"type"`
	// Input is the input that gets the value.
	Input string `json:"input"`
	// Value is the name of a value that the thing keeps (Thing.Keeps). Starts takes the start of the thing instead: its day, its time of the
	// day or both, as the format of the input says. Exactly one of the two is given.
	Value  string `json:"value,omitempty"`
	Starts bool   `json:"starts,omitempty"`
	// Suggest says that the value is likely and not certain, such as the time of the table for the taxi: the person is asked whether it is right.
	Suggest bool `json:"suggest,omitempty"`
}

func checkTakes(d CapabilityDef) error {
	for i, t := range d.Refers.Takes {
		port := d.InputTypes[t.Input]
		switch {
		case !slices.Contains(d.Refers.Types, t.Type):
			return fmt.Errorf("a value is taken from the type %q, which the reference does not accept", t.Type)
		case !inputProperty(d.InputSchema, t.Input):
			return fmt.Errorf("a value is taken for %q, which is not an input", t.Input)
		case port.InPlan || port.Bound || slices.Contains(d.InternalInputs, t.Input):
			return fmt.Errorf("a value is taken for %q, which no person gives or sees", t.Input)
		case t.Starts == (t.Value != ""):
			return fmt.Errorf("the value for %q comes either from the start of the thing or from one value that it keeps", t.Input)
		case t.Starts && !slices.Contains([]string{"date", "local-time", "local-date-time"}, inputFormat(d.InputSchema, t.Input)):
			return fmt.Errorf("the start of a thing is no value for %q", t.Input)
		case slices.ContainsFunc(d.Refers.Takes[:i], func(o Take) bool { return o.Type == t.Type && o.Input == t.Input }):
			return fmt.Errorf("the value for %q is taken twice from the type %q", t.Input, t.Type)
		}
	}
	return nil
}

// From is the value that the thing gives for the input of a capability with this schema; false when it has none, or none that the contract
// of the input allows.
func (t Take) From(thing ListedThing, schema map[string]any) (json.RawMessage, bool) {
	if thing.Type != t.Type {
		return nil, false
	}
	value := thing.Values[t.Value]
	if t.Starts {
		day, clock, _ := strings.Cut(thing.Starts, "T") // a thing for whole days has no time of the day
		text := ""
		switch format := inputFormat(schema, t.Input); {
		case day == "":
		case format == "date":
			text = day
		case clock == "":
		case format == "local-time":
			text = clock
		case format == "local-date-time":
			text = day + "T" + clock + ":00"
		}
		value, _ = json.Marshal(text) // a string is always encoded
	}
	if s := string(value); s == "" || s == "null" || s == `""` {
		return nil, false
	}
	input, err := json.Marshal(map[string]json.RawMessage{t.Input: value})
	if err != nil {
		return nil, false
	}
	for _, is := range inputschema.Validate(schema, input) {
		if is.Code != inputschema.Required {
			return nil, false
		}
	}
	return value, true
}

// TakeOver returns the decision with what nobody gave for the step taken from the thing it is for, and the inputs that got a value. A
// value that is only suggested becomes a question whether it is right; a guess of the model that is on offer already is left as it is.
func (d Decision) TakeOver(key string, thing ListedThing, takes []Take, def CapabilityDef) (Decision, []string, error) {
	at := slices.IndexFunc(d.Proposal.Steps, func(s ProposedStep) bool { return s.Key == key })
	if at < 0 {
		return d, nil, fmt.Errorf("%w: %s", ErrNoSuchStep, key)
	}
	step := d.Proposal.Steps[at]
	fields := map[string]json.RawMessage{}
	if len(step.Input) > 0 {
		if err := json.Unmarshal(step.Input, &fields); err != nil {
			return d, nil, fmt.Errorf("taskplanner: read the input of %s: %w", key, err)
		}
	}
	if fields == nil {
		return d, nil, errors.New("taskplanner: the input of a step is not an object")
	}
	asks := slices.Clone(d.Asks)
	var taken []string
	for _, t := range takes {
		if _, bound := step.Bindings[t.Input]; bound {
			continue
		}
		value, ok := t.From(thing, def.InputSchema)
		if !ok {
			continue
		}
		ask := slices.IndexFunc(asks, func(a Ask) bool { return a.Step == key && a.Field == t.Input })
		_, given := fields[t.Input]
		switch {
		case ask < 0 && (given || t.Suggest), ask >= 0 && asks[ask].Reason == AskInvalid:
			continue // the person gave it, or can do without it
		case ask >= 0 && t.Suggest:
			if asks[ask].Reason != AskMissing {
				continue
			}
			asks[ask].Reason, asks[ask].Assumed = AskConfirm, value
		case ask >= 0:
			asks = slices.Delete(asks, ask, ask+1)
		}
		fields[t.Input] = value
		if !t.Suggest {
			taken = append(taken, t.Input)
		}
	}
	input, err := json.Marshal(fields)
	if err != nil {
		return d, nil, fmt.Errorf("taskplanner: encode the input of %s: %w", key, err)
	}
	d.Asks = asks
	d.Proposal.Steps = slices.Clone(d.Proposal.Steps)
	d.Proposal.Steps[at].Input = input
	return d, taken, nil
}

// undated is the decision over a plan whose only fault is that it leaves out required days: each of them gets a placeholder, as the model
// writes it for every other value that nobody gave, and is asked for. nil when the plan has another fault. An engine that finds the days
// in the thing that the step is for can go on with it.
func undated(p PlanAnswer, asks []Ask, cat Catalog, w When) *Decision {
	loc, err := time.LoadLocation(w.Zone)
	if err != nil {
		return nil
	}
	today := w.Now.In(loc).Format(time.DateOnly)
	p.Steps = slices.Clone(p.Steps)
	for _, a := range asks {
		i := slices.IndexFunc(p.Steps, func(s AnswerStep) bool { return s.Key == a.Step })
		def, ok := cat.Lookup(a.Capability)
		if i < 0 || !ok || inputFormat(def.InputSchema, a.Field) != "date" {
			return nil
		}
		fields := map[string]json.RawMessage{}
		if len(p.Steps[i].Input) > 0 && json.Unmarshal(p.Steps[i].Input, &fields) != nil || fields == nil {
			return nil
		}
		fields[a.Field], _ = json.Marshal(today) // a string is always encoded
		if p.Steps[i].Input, err = json.Marshal(fields); err != nil {
			return nil
		}
		labels := maps.Clone(p.Steps[i].Provenance)
		if labels == nil {
			labels = map[string]FieldSource{}
		}
		labels[a.Field] = FieldSource{Source: SourceDefault}
		p.Steps[i].Provenance = labels
	}
	proposal, err := DerivePlan(p, cat)
	if err != nil || len(CheckDates(w, proposal, cat)) > 0 {
		return nil
	}
	return &Decision{Kind: DecideClarify, Proposal: proposal, Asks: planAsks(p, cat, w.Request), FromSlots: true}
}
