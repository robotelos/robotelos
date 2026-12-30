// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The questions of a plan's steps (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, step D2). The interpreter is told which
// values the assistant waits for and proposes what the person gave; the engine checks the proposal against each obligation and the
// capability's contract. This file only moves words from one to the other.

// fieldKey names what an open question asks, for the interpreter and in its answer: the field, or "step.field" when more than one open
// question asks for a field of that name, so that two steps of one capability are told apart. When two goals ask the same field of a step of the same name, the ref of the run goes in front (g1.reserve.party_size). It reads no word of the person.
func fieldKey(obligations []engine.Obligation) func(o engine.Obligation, a taskplanner.Ask) string {
	count, perStep := map[string]int{}, map[string]int{}
	for _, o := range obligations {
		for _, a := range o.Asks {
			count[a.Field]++
			perStep[o.Task+"."+a.Field]++
		}
	}
	return func(o engine.Obligation, a taskplanner.Ask) string {
		key := a.Field
		if count[a.Field] > 1 {
			key = o.Task + "." + a.Field
		}
		// The step keys of two goals can be the same (every table request has a "reserve"): the run's ref tells them apart.
		if perStep[o.Task+"."+a.Field] > 1 && o.Ref != "" {
			key = o.Ref + "." + o.Task + "." + a.Field
		}
		return key
	}
}

// openFields lists what the open obligations ask, one entry per field, for the interpreter.
func openFields(obligations []engine.Obligation) []interaction.OpenField {
	key := fieldKey(obligations)
	var out []interaction.OpenField
	for _, o := range obligations {
		for _, a := range o.Asks {
			f := interaction.OpenField{Field: key(o, a), Description: a.Description, Format: dateFormat(o, a.Field), Past: a.Past}
			if len(a.Assumed) > 0 {
				var s string
				if json.Unmarshal(a.Assumed, &s) != nil {
					s = string(a.Assumed) // a number or a boolean was the guess
				}
				f.Assumed = s
			}
			out = append(out, f)
		}
	}
	return out
}

// dateFormat is the format of a field that holds a date, as the question keeps it, and empty for any other field.
func dateFormat(o engine.Obligation, field string) string {
	props, _ := o.Schema["properties"].(map[string]any)
	spec, _ := props[field].(map[string]any)
	if f, _ := spec["format"].(string); f == "date" || f == "local-date-time" {
		return f
	}
	return ""
}

// given is what the person gave for one field, in the form the engine takes it, and whether anything was given. For a field that holds
// a date the day and the time go to the engine as an object, from which it composes the date; they win over a string. For any other
// field the string is the value; a time that the model wrote as a time is that string.
func given(v interaction.Value, format string) (json.RawMessage, bool) {
	var what any
	switch {
	case format != "" && (v.Day != nil || v.Time != ""):
		what = struct {
			Day  *taskplanner.DaySpec `json:"day,omitempty"`
			Time string               `json:"time,omitempty"`
		}{v.Day, v.Time}
	case v.Value != "":
		what = v.Value
	case format == "" && v.Time != "":
		what = v.Time
	default:
		return nil, false
	}
	raw, err := json.Marshal(what)
	return raw, err == nil // strings and numbers always encode
}

// knownFields are the values the person may change, for the interpreter.
func knownFields(changeable []engine.ChangeableValue) []interaction.KnownField {
	var out []interaction.KnownField
	for _, c := range changeable {
		out = append(out, interaction.KnownField{Field: c.Field, Description: c.Description, Now: c.Now})
	}
	return out
}

// splitChanges separates what the person gave into the answer to the open questions and the changes to values that were offered. A name
// that is neither is dropped: the model may write what it likes, and nothing it invents reaches a plan.
func splitChanges[V any](values map[string]V, changeable []engine.ChangeableValue) (answers, changes map[string]V) {
	answers, changes = map[string]V{}, map[string]V{}
	for name, v := range values {
		if field, ok := offeredName(name, changeable); ok {
			changes[field] = v
		} else {
			answers[name] = v
		}
	}
	return answers, changes
}

// answerValues reads what the person gave from the answer of the interpretation, by field.
func answerValues(in interaction.Interpretation) map[string]interaction.Value {
	values := map[string]interaction.Value{}
	for _, act := range in.Acts {
		// A model that writes values on an amendment has given values: while something is asked they are the answer.
		if act.Kind == interaction.ActAnswerInput || act.Kind == interaction.ActAmendWork {
			for _, v := range act.Values {
				values[v.Field] = v
			}
		}
	}
	return values
}

// changeTexts are the changes as text. A change is a string: a time that the model wrote as a time is that string, and a day is not
// taken for a change.
func changeTexts(values map[string]interaction.Value) map[string]string {
	out := make(map[string]string, len(values))
	for name, v := range values {
		out[name] = v.Value
		if v.Value == "" {
			out[name] = v.Time
		}
	}
	return out
}

// notTaken says that an answer was not taken because it is not the person's to give, or the question lapsed or changed in the
// meantime: nothing is changed, and what the person said is no more than words.
func notTaken(err error) bool {
	return errors.Is(err, engine.ErrObligationStale) || errors.Is(err, engine.ErrObligationClosed) || errors.Is(err, engine.ErrObligationExpired) ||
		errors.Is(err, engine.ErrWrongResponder) || errors.Is(err, engine.ErrNothingToAnswer)
}

// answerObligations hands the person's values to the obligations they are for. An obligation whose asked fields are all given is
// answered, and the engine goes on with its step. Of one that is not, what was given is kept on the question, which stays open, and
// the person is asked again for what is still missing. It reports whether any answer was recorded that the engine can take,
// whether one was recorded that it will refuse (and ask again), and the facts the narrator may speak from.
//
// guesses judges the guesses of a spoken answer (nil for a typed one): a guess it does not take is left out of the answer and asked
// again (marked not_heard); a correction of a kept value it does not take holds back the whole answer of that question, as a refused
// correction does.
func (a *Agent) answerObligations(ctx context.Context, account string, last protocol.Event, obligations []engine.Obligation, values map[string]interaction.Value, changes map[string]string, guesses *spokenGuesses) (recorded, refused bool, facts []narrator.Fact, confirm map[string]string, err error) {
	refs := newGuessRefs(partialRefPrefix)
	defer func() { confirm = refs.keys }()
	sort.Slice(obligations, func(i, j int) bool { return obligations[i].ID < obligations[j].ID })
	key := fieldKey(obligations)
	var stillAsked []map[string]any
	var keptBy []keptOf // what the questions that are asked again keep
	var notReplaced []refusedOf
	reopened := a.reopener(ctx, account, last)
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	at := now().UTC()
	held := make([]keptOf, 0, len(obligations))
	for _, o := range obligations {
		held = append(held, keptOf{o, o.Kept()})
	}
	values, corrections := splitCorrections(values, obligations, held)
	about := aboutOf(obligations, values, corrections)
	for _, o := range obligations {
		if o.Handoff && len(about) > 0 && !about[o.ID] {
			continue // the answer is to another question: this one is open for days and is not put again with it
		}
		answer := map[string]json.RawMessage{}
		complete := len(o.Asks) > 0
		for _, ask := range o.Asks {
			raw, ok := given(values[key(o, ask)], dateFormat(o, ask.Field))
			if !ok {
				complete = false
				continue
			}
			answer[ask.Field] = raw
		}
		replace := map[string]json.RawMessage{}
		for field, v := range corrections[o.ID] {
			if raw, ok := given(v, dateFormat(o, field)); ok {
				replace[field] = raw
			}
		}
		unheard, err := guesses.judge(ctx, o, mergedValues(answer, replace), at)
		if err != nil {
			return recorded, refused, facts, confirm, err
		}
		heldCorrection := false
		for field := range unheard {
			if _, ok := answer[field]; ok {
				delete(answer, field)
				complete = false
			}
			if _, ok := replace[field]; ok {
				delete(replace, field)
				heldCorrection = true
				notReplaced = append(notReplaced, refusedOf{o: o, field: field, description: keptDescription(o, field), notHeard: true})
			}
		}
		if heldCorrection {
			// As a refused correction: nothing of the question is taken, and it is asked again with what it keeps.
			for _, ask := range o.Asks {
				entry := askEntry(ask)
				entry["field"] = key(o, ask)
				stillAsked = append(stillAsked, entry)
				refs.mark(entry, confirmKey(o, ask))
			}
			keptBy = appendKept(keptBy, keptOf{o, o.Kept()})
			continue
		}
		whole := answersWhole(o, answer, complete, at)
		version := o.Version
		if whole && len(replace) > 0 {
			// The corrections are made first, and the answer names the version after them. A correction that is refused, or one that waits
			// behind an answer, answers nothing: the answer would be taken with the old value.
			res, err := engine.KeepPart(ctx, a.DB, engine.PartialAnswerRequest{
				AccountID: account, ConversationID: last.ConversationID, TriggerEventID: last.EventID,
				ObligationID: o.ID, Version: o.Version, By: last.Sender, Replace: replace, Words: firstText(last), Now: a.Now,
			})
			if err != nil && notTaken(err) {
				more, held, keys, err := reopened(o)
				if err != nil {
					return recorded, refused, facts, confirm, err
				}
				refs.markAll(more, keys)
				stillAsked = append(stillAsked, more...)
				keptBy = appendKept(keptBy, held)
				continue
			}
			if err != nil {
				return recorded, refused, facts, confirm, fmt.Errorf("goalagent: correct a kept value: %w", err)
			}
			if len(res.Refused) > 0 || res.Pending {
				notReplaced = appendRefused(notReplaced, o, res.Refused)
				for _, ask := range o.Asks {
					entry := askEntry(ask)
					entry["field"] = key(o, ask)
					stillAsked = append(stillAsked, entry)
					refs.mark(entry, confirmKey(o, ask))
				}
				keptBy = appendKept(keptBy, keptOf{o, res.All})
				continue
			}
			version = res.Version
		}
		if whole {
			raw := map[string]json.RawMessage{}
			for name, v := range changes {
				b, err := json.Marshal(v)
				if err != nil {
					return recorded, refused, facts, confirm, fmt.Errorf("goalagent: encode a change: %w", err)
				}
				raw[name] = b
			}
			receipt, err := engine.AnswerObligation(ctx, a.DB, engine.ObligationAnswerRequest{
				AccountID: account, ConversationID: last.ConversationID, TriggerEventID: last.EventID,
				ObligationID: o.ID, Version: version, By: last.Sender, Values: answer, Changes: raw, Words: firstText(last), Now: a.Now,
			})
			changes = nil // they travel with the first answer and are made once
			switch {
			case err == nil && receipt.WillRefuse:
				refused = true
				continue
			case err == nil:
				recorded = true
				continue
			case notTaken(err):
				more, held, keys, err := reopened(o)
				if err != nil {
					return recorded, refused, facts, confirm, err
				}
				refs.markAll(more, keys)
				stillAsked = append(stillAsked, more...)
				keptBy = appendKept(keptBy, held)
				continue
			default:
				return recorded, refused, facts, confirm, fmt.Errorf("goalagent: record the answer: %w", err)
			}
		}
		var kept []string
		// What the question keeps: as it was read, unless this message was kept, after which the engine reports what it keeps then.
		all := o.Kept()
		if len(answer) > 0 || len(replace) > 0 {
			var res engine.PartialAnswerResult
			res, err = engine.KeepPart(ctx, a.DB, engine.PartialAnswerRequest{
				AccountID: account, ConversationID: last.ConversationID, TriggerEventID: last.EventID,
				ObligationID: o.ID, Version: o.Version, By: last.Sender, Values: answer, Replace: replace, Words: firstText(last), Now: a.Now,
			})
			kept, all = res.Kept, res.All
			notReplaced = appendRefused(notReplaced, o, res.Refused)
			if err != nil && notTaken(err) {
				// The question moved on or is not the person's: what is still asked is what the question asks now, if anything.
				more, held, keys, err := reopened(o)
				if err != nil {
					return recorded, refused, facts, confirm, err
				}
				refs.markAll(more, keys)
				stillAsked = append(stillAsked, more...)
				keptBy = appendKept(keptBy, held)
				continue
			}
			if err != nil {
				return recorded, refused, facts, confirm, fmt.Errorf("goalagent: keep a part of the answer: %w", err)
			}
		}
		// What was given and not kept is still asked.
		asking := false
		for _, ask := range o.Asks {
			if slices.Contains(kept, ask.Field) {
				continue
			}
			entry := askEntry(ask)
			entry["field"] = key(o, ask)
			if unheard[ask.Field] {
				entry["not_heard"] = true
			}
			stillAsked = append(stillAsked, entry)
			refs.mark(entry, confirmKey(o, ask))
			asking = true
		}
		if asking {
			keptBy = appendKept(keptBy, keptOf{o, all})
		}
	}
	if len(changes) > 0 {
		// The values were changed without an answer to what is asked: the plan takes them at once and the question stays open.
		raw := map[string]json.RawMessage{}
		for name, v := range changes {
			b, err := json.Marshal(v)
			if err != nil {
				return recorded, refused, facts, confirm, fmt.Errorf("goalagent: encode a change: %w", err)
			}
			raw[name] = b
		}
		// The values are those of the steps of the work that asks: when two goals ask, the change names none of them and is not made.
		runs := map[string]bool{}
		for _, o := range obligations {
			runs[o.RunID] = true
		}
		runID := ""
		if len(runs) == 1 {
			for id := range runs {
				runID = id
			}
		}
		_, err := engine.ChangeValues(ctx, a.DB, engine.ChangeRequest{
			AccountID: account, ConversationID: last.ConversationID, TriggerEventID: last.EventID, Changes: raw, By: last.Sender, RunID: runID,
		})
		switch {
		case err == nil:
			facts = append(facts, workAccepted("w2"))
		case errors.Is(err, engine.ErrNothingToAnswer), errors.Is(err, engine.ErrChangeRefused), errors.Is(err, engine.ErrAmbiguous), errors.Is(err, engine.ErrNotYourWork):
			// Nothing to change, or no such value: what the person said is no more than words, and the question is asked again.
		default:
			return recorded, refused, facts, confirm, fmt.Errorf("goalagent: record the change: %w", err)
		}
	}
	if len(stillAsked) > 0 {
		f := needsInput(partialAskingID, stillAsked, keptEntries(keptBy))
		withRefused(&f, refusedEntries(notReplaced))
		facts = append(facts, f)
	}
	return recorded, refused, facts, confirm, nil
}

// splitCorrections takes from the values those that correct a value a question keeps (issue 44, V1): the name is no open field
// (fieldKey) and fits exactly one kept field, as the field, "step.field" or "ref.step.field". They are returned by question and field;
// every other value stays where it was. held are the questions with what they keep.
func splitCorrections(values map[string]interaction.Value, obligations []engine.Obligation, held []keptOf) (map[string]interaction.Value, map[string]map[string]interaction.Value) {
	key := fieldKey(obligations)
	open := map[string]bool{}
	for _, o := range obligations {
		for _, a := range o.Asks {
			open[key(o, a)] = true
		}
	}
	answers := map[string]interaction.Value{}
	corrections := map[string]map[string]interaction.Value{}
	for name, v := range values {
		if open[name] {
			answers[name] = v
			continue
		}
		var id, field string
		fits := 0
		for _, h := range held {
			for _, f := range h.kept {
				if name == f.Field || name == h.o.Task+"."+f.Field || (h.o.Ref != "" && name == h.o.Ref+"."+h.o.Task+"."+f.Field) {
					id, field = h.o.ID, f.Field
					fits++
				}
			}
		}
		if fits != 1 {
			answers[name] = v
			continue
		}
		if corrections[id] == nil {
			corrections[id] = map[string]interaction.Value{}
		}
		corrections[id][field] = v
	}
	return answers, corrections
}

// refusedOf is a correction of a kept value that was not taken, with why: the faults, or that it took a guess the person was not shown
// to have heard asked (notHeard).
type refusedOf struct {
	o                  engine.Obligation
	field, description string
	faults             []engine.FieldFault
	notHeard           bool
}

// mergedValues are the answer and the corrections of one question, by field.
func mergedValues(answer, replace map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(answer))
	maps.Copy(out, answer)
	maps.Copy(out, replace)
	return out
}

// keptDescription is what a kept field of the question means, or "".
func keptDescription(o engine.Obligation, field string) string {
	for _, k := range o.Kept() {
		if k.Field == field {
			return k.Description
		}
	}
	return ""
}

// appendRefused adds the refused corrections of a question, one per field.
func appendRefused(all []refusedOf, o engine.Obligation, faults []engine.FieldFault) []refusedOf {
	byField := map[string][]engine.FieldFault{}
	var order []string
	for _, f := range faults {
		field, _, _ := strings.Cut(strings.TrimPrefix(f.Path, "/"), "/")
		if _, ok := byField[field]; !ok {
			order = append(order, field)
		}
		byField[field] = append(byField[field], f)
	}
	for _, field := range order {
		description := ""
		for _, k := range o.Kept() {
			if k.Field == field {
				description = k.Description
			}
		}
		all = append(all, refusedOf{o: o, field: field, description: description, faults: byField[field]})
	}
	return all
}

// refusedEntries are the refused corrections as the narrator is given them: which value, what it means and what it accepts. A field is
// named as an asked one is, among the refused fields.
func refusedEntries(of []refusedOf) []map[string]any {
	named := make([]engine.Obligation, 0, len(of))
	for _, r := range of {
		named = append(named, engine.Obligation{ID: r.o.ID, Task: r.o.Task, Ref: r.o.Ref, Asks: []taskplanner.Ask{{Field: r.field}}})
	}
	key := fieldKey(named)
	var out []map[string]any
	for i, r := range of {
		constraint := ""
		for _, f := range r.faults {
			if f.Constraint != "" {
				constraint = f.Constraint
				break
			}
		}
		entry := map[string]any{"field": key(named[i], named[i].Asks[0]), "description": r.description, "constraint": constraint}
		if r.notHeard {
			entry["not_heard"] = true
		}
		out = append(out, entry)
	}
	return out
}

// withRefused adds the refused corrections to a needs_input fact; none adds no member.
func withRefused(f *narrator.Fact, refused []map[string]any) {
	if len(refused) > 0 {
		f.Data["refused"] = refused
	}
}

// reopener returns what to do for an answer that was not taken (design-lost-question.md, L3): the question may have moved on in the
// meantime, so the open questions are read once more, at the first answer that is not taken and not again in the turn. For the
// question it is given, it returns what is still asked as the narrator is given it (named by the fresh list), and what the question
// keeps now, when the question is still listed as open and the person who wrote may answer it. A question that is closed, lapsed or
// answered, and one that is not the person's, asks nothing: the person is not told of what they cannot answer. The engine refuses a
// stale answer before it looks at the responder, so the responder is checked here, on what was read.
func (a *Agent) reopener(ctx context.Context, account string, last protocol.Event) func(o engine.Obligation) ([]map[string]any, keptOf, []string, error) {
	var fresh []engine.Obligation
	var read bool
	return func(o engine.Obligation) ([]map[string]any, keptOf, []string, error) {
		if !read {
			var err error
			if fresh, err = engine.OpenObligationsOf(ctx, a.DB, account, last.ConversationID, ownerOf(ctx)); err != nil {
				return nil, keptOf{}, nil, fmt.Errorf("goalagent: read the open questions again: %w", err)
			}
			read = true
		}
		key := fieldKey(fresh)
		for _, f := range fresh {
			if f.ID != o.ID {
				continue
			}
			if !slices.Contains(f.Responders, last.Sender) { // a question that names no one is nobody's
				return nil, keptOf{}, nil, nil
			}
			var out []map[string]any
			var keys []string
			for _, ask := range f.Asks {
				entry := askEntry(ask)
				entry["field"] = key(f, ask)
				out = append(out, entry)
				keys = append(keys, confirmKey(f, ask)) // "" for a value that is no guess
			}
			if len(out) == 0 {
				return nil, keptOf{}, nil, nil
			}
			return out, keptOf{f, f.Kept()}, keys, nil
		}
		return nil, keptOf{}, nil, nil
	}
}

// askEntry is one open value as the narrator is given it: which field, why it is asked, what it means, and the guess when there is one.
func askEntry(ask taskplanner.Ask) map[string]any {
	entry := map[string]any{"capability": ask.Capability, "field": ask.Field, "reason": ask.Reason, "description": ask.Description}
	if len(ask.Assumed) > 0 {
		var assumed any
		if json.Unmarshal(ask.Assumed, &assumed) == nil {
			entry["assumed"] = assumed
		}
	}
	return entry
}

// keptOf is a question that is asked, with the values it keeps (engine.Obligation.Kept).
type keptOf struct {
	o    engine.Obligation
	kept []engine.KeptField
}

// appendKept adds a question that keeps something; one that keeps nothing adds nothing.
func appendKept(all []keptOf, k keptOf) []keptOf {
	if len(k.kept) == 0 {
		return all
	}
	return append(all, k)
}

// keptEntries are the values the asked questions keep, as the narrator is given them beside what is asked: which field, what it means,
// and the value in the form the contract takes, so that the person is not asked for it again. A field is named as fieldKey names an
// asked one, among the kept fields: the step, and the run, go in front when a name alone would fit two.
func keptEntries(of []keptOf) []map[string]any {
	named := make([]engine.Obligation, 0, len(of))
	for _, k := range of {
		n := engine.Obligation{ID: k.o.ID, Task: k.o.Task, Ref: k.o.Ref}
		for _, f := range k.kept {
			n.Asks = append(n.Asks, taskplanner.Ask{Field: f.Field})
		}
		named = append(named, n)
	}
	key := fieldKey(named)
	var out []map[string]any
	for i, k := range of {
		for j, f := range k.kept {
			out = append(out, map[string]any{"field": key(named[i], named[i].Asks[j]), "description": f.Description, "value": f.Value})
		}
	}
	return out
}

// needsInput is the fact that asks: what is asked, and what is kept when anything is. No kept member when nothing is kept.
func needsInput(id string, asks, kept []map[string]any) narrator.Fact {
	data := map[string]any{"ask": asks}
	if len(kept) > 0 {
		data["kept"] = kept
	}
	return narrator.Fact{ID: id, Kind: narrator.KindPlanNeedsInput, Data: data}
}

// stillAsking is the question again, for a turn that did not answer it. Whatever the person said, whether thanks, a refusal or something
// else that the interpreter did not take for an answer, a question that is open stays open, and the narrator is given it with the reply,
// with what it keeps. Nothing here reads the words of the turn: the same rule holds in every language, and a model that misreads a short
// answer costs the person one more question and never a lost one.
func stillAsking(obligations []engine.Obligation) []narrator.Fact {
	facts, _ := stillAskingRefs(obligations)
	return facts
}

// stillAskingRefs is stillAsking with a ref for each guess it asks to confirm, and the key of each ref.
func stillAskingRefs(obligations []engine.Obligation) ([]narrator.Fact, map[string]string) {
	refs := newGuessRefs(openRefPrefix)
	key := fieldKey(obligations)
	var asks []map[string]any
	var keptBy []keptOf
	for _, o := range obligations {
		for _, ask := range o.Asks {
			entry := askEntry(ask)
			entry["field"] = key(o, ask)
			refs.mark(entry, confirmKey(o, ask))
			asks = append(asks, entry)
		}
		if len(o.Asks) > 0 {
			keptBy = appendKept(keptBy, keptOf{o, o.Kept()})
		}
	}
	if len(asks) == 0 {
		return nil, nil
	}
	return []narrator.Fact{needsInput(stillAskingID, asks, keptEntries(keptBy))}, refs.keys
}

// stillAskingID is the id of the fact stillAsking writes.
const stillAskingID = "n2"

// offeredName finds the offered value that a name points at. The name is exact, or it is a step and a field where the field is the same and
// the step's name is part of the other's key ("taxi.time" for "book_taxi.time"): a model reads the value as it is described and does not
// always copy the step's key. It is the one value that fits, or none: a name that fits two is not guessed, and neither is a bare field,
// which may be the answer to what is asked.
func offeredName(name string, changeable []engine.ChangeableValue) (string, bool) {
	for _, c := range changeable {
		if c.Field == name {
			return c.Field, true
		}
	}
	step, field, ok := strings.Cut(name, ".")
	if !ok || step == "" || field == "" {
		return "", false
	}
	found := ""
	for _, c := range changeable {
		cs, cf, _ := strings.Cut(c.Field, ".")
		if cf != field || (!strings.Contains(cs, step) && !strings.Contains(step, cs)) {
			continue
		}
		if found != "" {
			return "", false
		}
		found = c.Field
	}
	return found, found != ""
}

// resolveAnswerNames gives each value the name the open question uses for it. A model reads a value as it is described and may write the
// step as it thinks of it ("taxi.time" for the field "time" of the step "book_taxi"). The exact name is kept; a name that points at one open
// value (offeredName) is renamed to it; any other is left as it is.
func resolveAnswerNames[V any](values map[string]V, obligations []engine.Obligation) map[string]V {
	key := fieldKey(obligations)
	exact := map[string]bool{}
	var qualified []engine.ChangeableValue
	back := map[string]string{}
	for _, o := range obligations {
		for _, a := range o.Asks {
			exact[key(o, a)] = true
			q := o.Task + "." + a.Field
			qualified = append(qualified, engine.ChangeableValue{Field: q})
			back[q] = key(o, a)
		}
	}
	out := make(map[string]V, len(values))
	maps.Copy(out, values)
	for name, v := range values {
		if exact[name] {
			continue
		}
		if q, ok := offeredName(name, qualified); ok {
			if _, taken := out[back[q]]; !taken {
				delete(out, name)
				out[back[q]] = v
			}
		}
	}
	return out
}

// answersWhole says that the values are recorded as an answer (engine.AnswerObligation): they give every field that is asked, and none
// is one half of a date-and-time field that leaves it incomplete (engine.Obligation.LeavesHalf). Such a half is kept instead
// (engine.KeepPartial): as an answer it would be refused and lost. The engine decides which is which; an invalid half stays an answer, so
// that its refusal tells the reason.
func answersWhole(o engine.Obligation, answer map[string]json.RawMessage, complete bool, at time.Time) bool {
	return complete && !o.LeavesHalf(answer, at)
}

// confirmKey is the key of the guess an ask of the question o asks to confirm (engine.ConfirmationKey), or "" when it asks none.
func confirmKey(o engine.Obligation, ask taskplanner.Ask) string {
	if ask.Reason != taskplanner.AskConfirm {
		return ""
	}
	return engine.ConfirmationKey(o.ID, ask.Field, ask.Assumed)
}

// guessRefs gives each guess a turn asks to confirm a short ref in its entry of a plan.needs_input fact, for the model to name with the
// passage that states the value (narrator.Confirm), and keeps the key of each ref outside what the model is given. The prefix keeps the
// refs of two facts of one turn apart.
type guessRefs struct {
	prefix string
	keys   map[string]string
}

func newGuessRefs(prefix string) *guessRefs {
	return &guessRefs{prefix: prefix, keys: map[string]string{}}
}

// mark gives entry a ref for key; an empty key (no guess) gives none.
func (g *guessRefs) mark(entry map[string]any, key string) {
	if key == "" {
		return
	}
	ref := g.prefix + strconv.Itoa(len(g.keys)+1)
	entry["ref"], g.keys[ref] = ref, key
}

// markAll marks entries with keys, one key per entry; entries and keys of another count are left alone.
func (g *guessRefs) markAll(entries []map[string]any, keys []string) {
	if len(entries) != len(keys) {
		return
	}
	for i := range entries {
		g.mark(entries[i], keys[i])
	}
}

// The ref prefixes of the two facts of a turn that can ask a guess.
const (
	partialRefPrefix = "a" // the question asked again after a partial answer (partialAskingID)
	openRefPrefix    = "b" // the open question asked with the turn (stillAskingID)
)

// confirmationFor are the keys a reply carries (protocol.AgentTurn.AsksConfirmation): of each ref the model quoted with a passage of the
// text (narrator.Message.Confirms), the key, when the ref is one of the question asked again after a partial answer (n1) and the message
// asserts NEEDS_INPUT for it, or one of the open question (n2) when that was given to the narrator (n2Asked) and the message asserts
// NEEDS_INPUT for it. An unknown ref gives nothing.
func confirmationFor(msg narrator.Message, n1, n2 map[string]string, n2Asked bool) []string {
	var out []string
	for _, ref := range msg.QuotedRefs() {
		if k, ok := n1[ref]; ok && asksFor(msg, partialAskingID) {
			out = append(out, k)
		} else if k, ok := n2[ref]; ok && n2Asked && asksFor(msg, stillAskingID) {
			out = append(out, k)
		}
	}
	return out
}

// partialAskingID is the id of the fact answerObligations writes for what is still asked.
const partialAskingID = "n1"
