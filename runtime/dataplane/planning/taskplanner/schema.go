// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// AnswerKey is the member of the root object that holds the answer. Providers that
// accept structured output only for an object at the root get one; the caller unwraps it.
const AnswerKey = "answer"

// kv is one member of an ordered object.
type kv struct {
	K string
	V any
}

// ordered is a JSON object whose members keep the order they were written in. The grammar
// of a local model follows the order of the properties as sent, and a Go map would send them
// alphabetically: with the status first, the model decides what kind of answer it gives
// before it writes any of it.
type ordered []kv

func (o ordered) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(m.K)
		if err != nil {
			return nil, fmt.Errorf("taskplanner: encode a schema key: %w", err)
		}
		v, err := json.Marshal(m.V)
		if err != nil {
			return nil, fmt.Errorf("taskplanner: encode the schema of %s: %w", m.K, err)
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func enum(vals ...string) ordered { return ordered{{"type", "string"}, {"enum", vals}} }

func bounded(maxLen int) ordered {
	return ordered{{"type", "string"}, {"minLength", 1}, {"maxLength", maxLen}}
}

// AnswerSchema builds the JSON schema that limits a model's answer to what DecodeAnswer
// accepts for this catalog. It is a pure function of the entries: the same catalog gives the
// same bytes, whatever the order of registration.
//
// The decoder of the model enforces it, so the model cannot name a capability that is not in
// the catalog, give a step the input of another capability, write a field the contract does
// not have, or write more than the allowed number of steps. A step is a union of one object
// per capability, each tying the capability's id to its own input schema.
func AnswerSchema(defs []CapabilityDef) (json.RawMessage, error) {
	if len(defs) == 0 {
		return nil, errors.New("taskplanner: a schema without capabilities would allow a plan of nothing")
	}
	sorted := append([]CapabilityDef(nil), defs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })

	var steps, missing []any
	for _, d := range sorted {
		stepRequired := []string{"key", "capability", "input"}
		stepProps := ordered{
			{"key", bounded(64)},
			{"capability", enum(d.ID)},
			{"input", ModelInputSchema(d)},
			{"dependsOn", ordered{{"type", "array"}, {"maxItems", MaxPlanSteps - 1}, {"items", bounded(64)}}},
		}
		if d.Watchable != nil {
			stepProps = append(stepProps, kv{"watch", watchSchema(*d.Watchable)})
		}
		if req := requiredFields(ModelInputSchema(d)); len(req) > 0 {
			// An askable field is labelled when the step fills it or leaves it to the person, and has no label when the request needs none.
			prov := provenanceSchema(append(req, d.Askable...), dayValuedFields(d))
			prov[1] = kv{"required", sortedCopy(req)}
			stepRequired = append(stepRequired, "provenance")
			stepProps = append(stepProps, kv{"provenance", prov})
		} else if refs := append(append(ReferenceFields(d), broughtBack(d)...), d.Askable...); len(refs) > 0 {
			// A step that names a booking by reference, or that hands over, labels the fields it fills, and a field it leaves out has no label:
			// none is required.
			prov := provenanceSchema(refs, dayValuedFields(d))
			prov[1] = kv{"required", []string{}}
			stepRequired = append(stepRequired, "provenance")
			stepProps = append(stepProps, kv{"provenance", prov})
		}
		steps = append(steps, ordered{
			{"type", "object"},
			{"required", stepRequired},
			{"additionalProperties", false},
			{"properties", stepProps},
		})
		if req := requiredFields(d.InputSchema); len(req) > 0 {
			missing = append(missing, ordered{
				{"type", "object"},
				{"required", []string{"capability", "field"}},
				{"additionalProperties", false},
				{"properties", ordered{{"capability", enum(d.ID)}, {"field", enum(req...)}, {"reason", enum(AskInvalid)}}},
			})
		}
	}

	plan := ordered{
		{"type", "object"},
		{"required", []string{"planFormat", "status", "goal", "steps"}},
		{"additionalProperties", false},
		{"properties", ordered{
			{"planFormat", enum(FormatV2)},
			{"status", enum(StatusPlan)},
			{"goal", ordered{
				{"type", "object"},
				{"required", []string{"statement"}},
				{"additionalProperties", false},
				{"properties", ordered{{"statement", bounded(maxStatement)}}},
			}},
			{"steps", ordered{{"type", "array"}, {"minItems", 1}, {"maxItems", MaxPlanSteps}, {"items", ordered{{"anyOf", steps}}}}},
			{"alternatives", ordered{{"type", "array"}, {"maxItems", MaxAlternativeSets}, {"items", ordered{
				{"type", "object"},
				{"required", []string{"key", "branches"}},
				{"additionalProperties", false},
				{"properties", ordered{
					{"key", bounded(64)},
					{"branches", ordered{{"type", "array"}, {"minItems", MinBranches}, {"maxItems", MaxBranches}, {"items", bounded(64)}}},
				}},
			}}}},
		}},
	}
	unsupported := ordered{
		{"type", "object"},
		{"required", []string{"planFormat", "status", "reason"}},
		{"additionalProperties", false},
		{"properties", ordered{
			{"planFormat", enum(FormatV2)},
			{"status", enum(StatusUnsupported)},
			{"reason", bounded(MaxReasonLen)},
		}},
	}
	branches := []any{plan}
	if len(missing) > 0 {
		branches = append(branches, ordered{
			{"type", "object"},
			{"required", []string{"planFormat", "status", "missing", "questions"}},
			{"additionalProperties", false},
			{"properties", ordered{
				{"planFormat", enum(FormatV2)},
				{"status", enum(StatusClarify)},
				{"missing", ordered{{"type", "array"}, {"minItems", 1}, {"maxItems", MaxQuestions}, {"items", ordered{{"anyOf", missing}}}}},
				{"questions", ordered{{"type", "array"}, {"minItems", 1}, {"maxItems", MaxQuestions}, {"items", bounded(MaxQuestionLen)}}},
			}},
		})
	}
	branches = append(branches, unsupported, standingSchema())

	root := ordered{
		{"type", "object"},
		{"required", []string{AnswerKey}},
		{"additionalProperties", false},
		{"properties", ordered{{AnswerKey, ordered{{"anyOf", branches}}}}},
	}
	raw, err := json.Marshal(root)
	if err != nil {
		return nil, fmt.Errorf("taskplanner: encode the answer schema: %w", err)
	}
	return raw, nil
}

// standingSchema is the shape of an answer that sets up a standing schedule (standing.go). It names no capability, so it is the same
// for every catalog. The bounds that depend on the time of the request are checked by CheckStanding.
func standingSchema() ordered {
	units, names := make([]string, len(standingUnits)), make([]string, len(standingDayNames))
	for i, u := range standingUnits {
		units[i] = u.name
	}
	for i, d := range standingDayNames {
		names[i] = d.name
	}
	days := ordered{{"type", "array"}, {"minItems", 1}, {"maxItems", 7}, {"items", enum(names...)}}
	return ordered{
		{"type", "object"},
		{"required", []string{"planFormat", "status", "standing"}},
		{"additionalProperties", false},
		{"properties", ordered{
			{"planFormat", enum(FormatV2)},
			{"status", enum(StatusStanding)},
			{"standing", ordered{
				{"type", "object"},
				{"required", []string{"task"}},
				{"additionalProperties", false},
				{"properties", ordered{
					{"task", bounded(maxStandingTask)},
					{"every", ordered{
						{"type", "object"},
						{"required", []string{"value", "unit"}},
						{"additionalProperties", false},
						{"properties", ordered{{"value", ordered{{"type", "integer"}, {"minimum", 1}, {"maximum", 1000}}}, {"unit", enum(units...)}}},
					}},
					{"calendar", ordered{
						{"type", "object"},
						{"additionalProperties", false},
						{"required", []string{"said", "repeats"}},
						{"properties", ordered{{"said", bounded(200)}, {"repeats", enum(standingRepeats...)}, {"at", ordered{{"type", "string"}, {"pattern", clockTime.String()}}}, {"days", days}, {"zone", bounded(64)}}},
					}},
					{"until", ordered{{"type", "string"}, {"maxLength", 32}}},
					{"maxSlots", ordered{{"type", "integer"}, {"minimum", 0}, {"maximum", MaxStandingSlots}}},
					{"on", ordered{{"type", "array"}, {"minItems", 1}, {"maxItems", MaxWatchKeys}, {"items", bounded(MaxKeyLength)}}},
					{"maxPerDay", ordered{{"type", "integer"}, {"minimum", 1}, {"maximum", MaxStandingPerDay}}},
				}},
			}},
		}},
	}
}

// requiredFields returns the required property names of an input schema, sorted.
func requiredFields(schema map[string]any) []string {
	list, _ := schema["required"].([]any)
	var out []string
	for _, v := range list {
		if s, ok := v.(string); ok && !strings.Contains(s, `"`) {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// provenanceSchema makes the model say, for every required field of a capability, where the
// value came from and how sure it is. Nothing else may be labelled.
func provenanceSchema(required []string, days map[string]bool) ordered {
	sorted := append([]string(nil), required...)
	sort.Strings(sorted)
	// A field that holds a day must say what day it means ("day", empty when the request names none), so that code can work it out.
	label := func(day bool) ordered {
		req := []string{"source", "confidence", "quote"}
		props := ordered{
			{"source", enum(SourceUser, SourceInferred, SourceDerived, SourceDefault)},
			{"confidence", ordered{{"type", "number"}, {"minimum", 0}, {"maximum", 1}}},
			{"quote", ordered{{"type", "string"}, {"maxLength", 200}}},
		}
		if day {
			req = append(req, "day")
			props = append(props, kv{"day", daySchema()})
		}
		return ordered{{"type", "object"}, {"required", req}, {"additionalProperties", false}, {"properties", props}}
	}
	props := make(ordered, 0, len(sorted))
	for _, f := range sorted {
		props = append(props, kv{f, label(days[f])})
	}
	return ordered{
		{"type", "object"},
		{"required", sorted},
		{"additionalProperties", false},
		{"properties", props},
	}
}

// daySchema is the form in which the model says what a day means, the same in every language: nothing (the request names no day), a
// weekday, a number of days from today, or a date. Exactly one of them: a small model that is given all the fields fills them all.
func daySchema() ordered {
	one := func(required []string, props ordered) ordered {
		return ordered{{"type", "object"}, {"required", required}, {"additionalProperties", false}, {"properties", props}}
	}
	return ordered{{"anyOf", []any{
		one([]string{}, ordered{}),
		one([]string{"weekday"}, ordered{{"weekday", enum(Weekdays...)}}),
		one([]string{"in_days"}, ordered{{"in_days", ordered{{"type", "integer"}, {"minimum", 0}, {"maximum", DayHorizon}}}}),
		one([]string{"on_month", "on_day"}, ordered{
			{"on_month", ordered{{"type", "integer"}, {"minimum", 1}, {"maximum", 12}}},
			{"on_day", ordered{{"type", "integer"}, {"minimum", 1}, {"maximum", 31}}},
			{"on_year", ordered{{"type", "integer"}, {"minimum", 2000}, {"maximum", 2200}}},
		}),
	}}}
}

func sortedCopy(fields []string) []string {
	out := append([]string(nil), fields...)
	sort.Strings(out)
	return out
}

// dayValuedFields names the required fields of a capability that hold a day, alone (date) or with a time of day (local-date-time).
func dayValuedFields(def CapabilityDef) map[string]bool {
	out := map[string]bool{}
	props, _ := def.InputSchema["properties"].(map[string]any)
	// A reference field that holds a day is worked out from its label as a required one is (references.go).
	for _, f := range append(append(requiredFields(def.InputSchema), ReferenceFields(def)...), def.Askable...) {
		if format, _ := props[f].(map[string]any)["format"].(string); format == "date" || format == "local-date-time" {
			out[f] = true
		}
	}
	return out
}
