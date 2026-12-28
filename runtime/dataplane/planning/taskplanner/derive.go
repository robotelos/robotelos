// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
)

// maxDerivationDepth bounds how far a derived step may itself need a derived step.
const maxDerivationDepth = 3

var errPrecondition = errors.New("a precondition cannot be met")

// ExpandAnswer derives, from the typed contracts of the capabilities, the steps a plan needs and the model did not write. For every typed
// input that the model left out (a precondition), it finds the step that produces that fact for the same thing: a step of the answer if
// there is one, else the one capability of the catalog that produces it and whose own inputs are covered. It adds that step before the
// consumer and binds the input to its output. The model writes the capabilities it means and the values it knows; code writes the rest.
//
// It is deterministic and pure: the same answer and catalog give the same steps with the same keys. A precondition nothing can produce is
// PRECONDITION_UNMET; one that several capabilities could produce is AMBIGUOUS_PRODUCER and the model resolves it by planning the producer
// it means.
func ExpandAnswer(p PlanAnswer, cat Catalog) (PlanAnswer, error) {
	var issues []Issue
	for i, s := range p.Steps {
		if len(s.Bindings) > 0 {
			issues = append(issues, Issue{Code: CodeBindingByModel, Path: fmt.Sprintf("steps[%d].bindings", i)})
		}
	}
	if len(issues) > 0 {
		return PlanAnswer{}, &ValidationError{Issues: issues}
	}
	taken := map[string]bool{}
	for _, s := range p.Steps {
		taken[s.Key] = true
	}
	out := p
	out.Steps = nil
	for i, s := range p.Steps {
		step := s
		var added []AnswerStep
		found, err := expandStep(&step, i, p.Steps, cat, taken, 0, &added)
		if err != nil {
			issues = append(issues, found...)
			continue
		}
		out.Steps = append(out.Steps, added...)
		out.Steps = append(out.Steps, step)
	}
	if len(issues) > 0 {
		sort.SliceStable(issues, func(a, b int) bool { return issues[a].Path < issues[b].Path })
		return PlanAnswer{}, &ValidationError{Issues: issues}
	}
	return out, nil
}

// expandStep binds the typed inputs of one step that the model left out. Added steps are appended to *added in the order they must run.
func expandStep(step *AnswerStep, index int, all []AnswerStep, cat Catalog, taken map[string]bool, depth int, added *[]AnswerStep) ([]Issue, error) {
	def, ok := cat.Lookup(step.Capability)
	if !ok || len(def.InputTypes) == 0 {
		return nil, nil
	}
	input := inputObject(step.Input)
	step.Provenance = maps.Clone(step.Provenance) // the answer of the caller is not changed
	changed := false
	for _, field := range sortedKeys(def.InputTypes) {
		if _, given := input[field]; given && (def.InputTypes[field].InPlan || def.InputTypes[field].Bound || !def.InputTypes[field].FromPerson && !groundedByThePerson(step.Provenance[field])) {
			// A fact of the system that no one can make up, written by the model with no words of the person behind it: it was made up. It is
			// dropped and derived, as if the model had left it out. An input bound only by code (InPlan, Bound) drops it whatever its label.
			delete(input, field)
			delete(step.Provenance, field)
			changed = true
		}
		if _, given := input[field]; given {
			continue
		}
		port := def.InputTypes[field]
		path := fmt.Sprintf("steps[%d].input/%s", index, field)
		if prod, output, found := findProducer(port, input, step.Key, slices.Concat(all, *added), cat); found {
			bind(step, field, prod.Key, output)
			continue
		}
		if port.InPlan {
			continue // no producer in the plan: the input stays empty
		}
		candidates := catalogProducers(port, input, cat)
		switch {
		case len(candidates) == 0 && port.FromPerson:
			continue // the person gives it: the slot stays open and is asked for
		case len(candidates) == 0:
			return []Issue{{Code: CodePrecondition, Path: path, Detail: port.Type}}, errPrecondition
		case len(candidates) > 1:
			return []Issue{{Code: CodeAmbiguousProducer, Path: path, Detail: port.Type + ": " + strings.Join(idsOf(candidates), ", ")}}, errPrecondition
		case depth >= maxDerivationDepth:
			return []Issue{{Code: CodePrecondition, Path: path, Detail: port.Type + ": too deep"}}, errPrecondition
		}
		prod := candidates[0]
		key := derivedKey(step.Key, prod.def.ID, taken)
		taken[key] = true
		derived := AnswerStep{Key: key, Capability: prod.def.ID, Input: prod.input}
		if issues, err := expandStep(&derived, index, all, cat, taken, depth+1, added); err != nil {
			return issues, err
		}
		*added = append(*added, derived)
		bind(step, field, key, prod.output)
	}
	// The inputs filled only by a producer are one producer's values together, such as the time and the provider of one quote: values of
	// two steps would pair what no step made.
	from := ""
	for _, field := range sortedKeys(def.InputTypes) {
		b, bound := step.Bindings[field]
		if !def.InputTypes[field].Bound || !bound {
			continue
		}
		if from != "" && b.Step != from {
			return []Issue{{Code: CodeAmbiguousProducer, Path: fmt.Sprintf("steps[%d].input/%s", index, field), Detail: "bound to " + from + " and " + b.Step}}, errPrecondition
		}
		from = b.Step
	}
	if changed {
		if raw, err := json.Marshal(input); err == nil {
			step.Input = raw
		}
	}
	return nil, nil
}

func bind(step *AnswerStep, field, producerKey, output string) {
	if step.Bindings == nil {
		step.Bindings = map[string]Binding{}
	}
	step.Bindings[field] = Binding{Step: producerKey, Output: output}
	if !slices.Contains(step.DependsOn, producerKey) {
		step.DependsOn = append(step.DependsOn, producerKey)
		sort.Strings(step.DependsOn)
	}
}

type producer struct {
	def    CapabilityDef
	output string
	input  json.RawMessage
}

// findProducer looks among the steps for one whose capability produces the type of the port, about the same thing.
func findProducer(port PortType, consumerInput map[string]json.RawMessage, consumerKey string, steps []AnswerStep, cat Catalog) (AnswerStep, string, bool) {
	for _, s := range steps {
		if s.Key == consumerKey {
			continue
		}
		def, ok := cat.Lookup(s.Capability)
		if !ok {
			continue
		}
		for _, output := range sortedKeys(def.OutputTypes) {
			if def.OutputTypes[output].Type == port.Type && sameThing(port.Of, consumerInput, inputObject(s.Input)) {
				return s, output, true
			}
		}
	}
	return AnswerStep{}, "", false
}

// catalogProducers lists the capabilities of the catalog that produce the type and whose required inputs the consumer's input covers by the
// same name.
func catalogProducers(port PortType, consumerInput map[string]json.RawMessage, cat Catalog) []producer {
	var out []producer
	for _, def := range cat.List() {
		for _, output := range sortedKeys(def.OutputTypes) {
			if def.OutputTypes[output].Type != port.Type {
				continue
			}
			in := map[string]json.RawMessage{}
			covered := true
			for _, r := range requiredFields(def.InputSchema) {
				v, has := consumerInput[r]
				if !has {
					covered = false
					break
				}
				in[r] = v
			}
			if !covered {
				continue
			}
			raw, err := json.Marshal(in)
			if err != nil {
				continue
			}
			out = append(out, producer{def: def, output: output, input: raw})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].def.ID < out[j].def.ID })
	return out
}

// sameThing says that the producer is about the same thing as the consumer: for each input that names the thing, the consumer has a value
// and the producer has the same one.
func sameThing(of []string, consumer, producer map[string]json.RawMessage) bool {
	for _, name := range of {
		c, ok := consumer[name]
		if !ok {
			return false
		}
		p, ok := producer[name]
		if !ok || !bytes.Equal(bytes.TrimSpace(c), bytes.TrimSpace(p)) {
			return false
		}
	}
	return true
}

func inputObject(raw json.RawMessage) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &m)
	}
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	return m
}

func sortedKeys(m map[string]PortType) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func idsOf(ps []producer) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.def.ID
	}
	return out
}

// derivedKey names an added step after the step that needs it and the capability that gives it ("rename_get"): the same on every run, and
// valid as a step key and so as a key of a criterion.
func derivedKey(consumer, capability string, taken map[string]bool) string {
	last := capability
	if _, after, ok := strings.CutLast(capability, "."); ok {
		last = after
	}
	base := consumer + "_" + last
	if len(base) > 60 {
		base = base[:60]
	}
	key := base
	for n := 2; taken[key]; n++ {
		key = fmt.Sprintf("%s_%d", base, n)
	}
	return key
}

// bindingFault says what is wrong with a binding, or "" when it is sound: the producer is a step of the plan, the output is one it
// declares, and the type of the output is the type of the port it feeds.
func bindingFault(field string, b Binding, consumer CapabilityDef, steps []AnswerStep, cat Catalog) string {
	port, typed := consumer.InputTypes[field]
	if !typed {
		return "NOT_A_PORT"
	}
	for _, s := range steps {
		if s.Key != b.Step {
			continue
		}
		def, ok := cat.Lookup(s.Capability)
		if !ok {
			return "UNKNOWN_PRODUCER"
		}
		if !slices.Contains(def.Outputs, b.Output) {
			return "UNKNOWN_OUTPUT"
		}
		if def.OutputTypes[b.Output].Type != port.Type {
			return "TYPE_MISMATCH"
		}
		return ""
	}
	return "UNKNOWN_PRODUCER"
}

// ModelInputSchema is the input schema as the model sees it: an input that has a semantic type is not required of the model, because code
// derives it (ExpandAnswer). The model may still give it, and then it is the model's value and is not derived, unless code alone fills the
// input (InPlan, Bound), which drops what the model wrote. What the person comes back
// with after a handoff is not required either: nobody can know it yet.
func ModelInputSchema(def CapabilityDef) map[string]any {
	def.InputSchema = withoutInternalInputs(def)
	if len(def.InputTypes) == 0 && def.Handoff == nil {
		return def.InputSchema
	}
	out := make(map[string]any, len(def.InputSchema))
	maps.Copy(out, def.InputSchema)
	required, _ := def.InputSchema["required"].([]any)
	kept := make([]any, 0, len(required))
	for _, r := range required {
		if name, ok := r.(string); ok {
			if _, derived := def.InputTypes[name]; derived || def.Handoff != nil {
				continue
			}
		}
		kept = append(kept, r)
	}
	if len(kept) == 0 {
		delete(out, "required")
	} else {
		out["required"] = kept
	}
	return out
}

// withoutInternalInputs is the input schema of def without the inputs that only the system fills.
func withoutInternalInputs(def CapabilityDef) map[string]any {
	props, ok := def.InputSchema["properties"].(map[string]any)
	if !ok || len(def.InternalInputs) == 0 {
		return def.InputSchema
	}
	out := maps.Clone(def.InputSchema)
	props = maps.Clone(props)
	for _, field := range def.InternalInputs {
		delete(props, field)
	}
	out["properties"] = props
	return out
}

// ShownInput is an input of def without what only the system fills: what a person or a model may be told of it.
func (d CapabilityDef) ShownInput(input json.RawMessage) json.RawMessage {
	var in map[string]json.RawMessage
	if len(d.InternalInputs) == 0 || json.Unmarshal(input, &in) != nil {
		return input
	}
	for _, field := range d.InternalInputs {
		delete(in, field)
	}
	return mustInput(in)
}

// capabilityGap says whether the faults of an expansion are only preconditions that nothing can produce. That is not a fault of the answer to
// repair: the catalog cannot give the fact, so no plan exists, and the person is told that this cannot be done (doc 24, D20: UNSUPPORTED with a
// capability gap).
func capabilityGap(err error) (string, bool) {
	ve, ok := errors.AsType[*ValidationError](err)
	if !ok || len(ve.Issues) == 0 {
		return "", false
	}
	var types []string
	for _, is := range ve.Issues {
		if is.Code != CodePrecondition {
			return "", false
		}
		types = append(types, is.Detail)
	}
	return "capability_gap: nothing in the catalog gives " + strings.Join(slices.Compact(slices.Sorted(slices.Values(types))), ", "), true
}

// groundedByThePerson says that the label of a value has the person as its source and the words that gave it. The quote is checked against the
// request where the slots are classified; here it only has to be there.
func groundedByThePerson(l FieldSource) bool {
	return l.Source == SourceUser && strings.TrimSpace(l.Quote) != ""
}

func mustInput(m map[string]json.RawMessage) json.RawMessage {
	b, err := json.Marshal(m)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}
