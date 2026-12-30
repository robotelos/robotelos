// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
)

// What a new thing is for (ADR 0059 decisions 4, 5 and 9, robotelos/robotelos#981). For each step of a new plan whose capability accepts
// earlier things (taskplanner.Reference), code lists the person's things that fit, and the model says in a small question of its own which
// one is meant: a number of the list, none, or unclear. Unclear asks the person, and so does a pick while the model is not trusted
// (Config.TrustReferences). The person is asked at most once for a request: what the answer leaves open goes on without a relation, and so
// does a step whose question failed. The identifiers stay in the recorded call, which the model is not shown, and the relation is stored with the thing (linkThing).

// referPrefix starts the key of the Operation of the question for a step.
const referPrefix = "refer/"

// How a relation came about, as robotelos_thing_links.basis keeps it.
const (
	basisChosen    = "chosen"    // the model picked it from the list
	basisConfirmed = "confirmed" // the person was asked and named it
)

// referCall is what the model is asked, as it is frozen into the Operation. Only Input is shown to it.
type referCall struct {
	Kind          string                 `json:"kind"`
	PromptVersion string                 `json:"promptVersion"`
	Input         taskplanner.ReferInput `json:"input"`
	Relation      string                 `json:"relation,omitempty"` // none for a step that ends a thing (resolve.go)
	ThingIDs      []string               `json:"thingIds"`           // of Input.Things, in its order
	Trust         bool                   `json:"trust,omitempty"`
	// Takes say which values of the thing the step can have (taskplanner.Take), as declared when the question was asked. With the list
	// above they are the record of where such a value came from.
	Takes []taskplanner.Take `json:"takes,omitempty"`
	// Later are the fields of the step that had no value yet when the question was asked.
	Later []string `json:"later,omitempty"`
	// Settled says that the person was asked about this request already, about another step: they are not asked again.
	Settled bool `json:"settled,omitempty"`
}

// reference is what the answer to a referCall means. At most one of the two is set; neither means that the step is for no earlier thing.
type reference struct {
	thing, basis string
	ask          []int // the numbers of the things that the person has to be asked about
}

// read reads the answer. One that cannot be read, or that names a number that is not on the list, is an unclear one.
func (c referCall) read(answer json.RawMessage) reference {
	asked, once := len(c.Input.Offered) > 0, c.Settled || len(c.Input.Offered) > 0
	picked, err := taskplanner.DecodeRefer(answer, len(c.ThingIDs))
	switch {
	case err == nil && picked == taskplanner.ReferNone:
		return reference{}
	case err != nil || picked == taskplanner.ReferUnclear:
		if once {
			return reference{}
		}
		all := make([]int, len(c.ThingIDs))
		for i := range all {
			all[i] = i + 1
		}
		return reference{ask: all}
	}
	n, _ := strconv.Atoi(picked)
	switch {
	case asked:
		return reference{thing: c.ThingIDs[n-1], basis: basisConfirmed}
	case c.Trust:
		return reference{thing: c.ThingIDs[n-1], basis: basisChosen}
	case once:
		return reference{}
	}
	return reference{ask: []int{n}}
}

// references asks what the steps of a decision are for. held is true while the engine waits for an answer of the model. which are the entries
// of the question to the person, when there is one; without one the plan can be adopted.
func (e *Engine) references(ctx context.Context, st *runState, d taskplanner.Decision, in taskplanner.PlanningInput) (held bool, which []map[string]any, err error) {
	if !e.cfg.KeepThings || st.Request.unattended() || st.Request.Origin.Principal == "" {
		return false, nil, nil
	}
	for i, step := range d.Proposal.Steps {
		def, ok := e.cfg.Catalog.Lookup(step.Capability)
		if !ok || def.Refers == nil {
			continue
		}
		o, made := st.Ops[referPrefix+step.Key]
		if !made {
			call, some, err := e.referCallFor(ctx, st, d.Proposal.Steps, i, *def.Refers, d.Asks, in)
			if err != nil {
				return false, nil, err
			}
			if !some {
				continue
			}
			e.addTerms(&call, def)
			raw, err := json.Marshal(call)
			if err != nil {
				return false, nil, fmt.Errorf("engine: encode the question for a thing: %w", err)
			}
			ask := op{Key: referPrefix + step.Key, Kind: "model", Capability: "planner", Input: raw}
			if e.overBudget(st, ask) {
				continue // the run has no call left for a question that it can do without
			}
			return true, nil, e.createOp(ctx, st, ask)
		}
		if o.State == steps.StateFailed {
			continue
		}
		if o.State != steps.StateSucceeded {
			return true, nil, nil // an Operation that is not finished is handled before planning is reached
		}
		var call referCall
		if err := json.Unmarshal(o.Input, &call); err != nil {
			return false, nil, fmt.Errorf("engine: read the question for a thing of %s: %w", step.Key, err)
		}
		if ask := call.read(o.Result).ask; len(ask) > 0 {
			which = append(which, call.askEntry(ask))
		}
	}
	if st.Request.Asked >= e.maxAsks() {
		return false, nil, nil // the person was asked often enough: what they want is done, without a relation
	}
	return false, which, nil
}

// askEntry is the entry of a plan.needs_input fact that asks which of the things the step is for.
func (c referCall) askEntry(numbers []int) map[string]any {
	options := make([]taskplanner.ListedThing, len(numbers))
	for i, n := range numbers {
		options[i] = c.Input.Things[n-1]
	}
	entry := map[string]any{
		"capability": c.Input.Capability, "field": c.Relation, "reason": taskplanner.AskWhich, "options": options,
		"description": "Which of these things that the user already has the new one is for, or that it is for none of them.",
	}
	if c.Input.More && len(numbers) > 1 {
		entry["more"] = true
	}
	return entry
}

// askingWhich adds the entries to the data of a plan.needs_input fact.
func askingWhich(data map[string]any, which []map[string]any) map[string]any {
	asks, _ := data["ask"].([]map[string]any)
	data["ask"] = slices.Concat(asks, which)
	return data
}

// asksOnlyWhich says whether the data of a plan.needs_input fact asks for nothing but which thing is meant.
func asksOnlyWhich(payload json.RawMessage) bool {
	var data struct {
		Ask []taskplanner.Ask `json:"ask"`
	}
	return json.Unmarshal(payload, &data) == nil && len(data.Ask) > 0 &&
		!slices.ContainsFunc(data.Ask, func(a taskplanner.Ask) bool { return a.Reason != taskplanner.AskWhich })
}

// referCallFor builds the question for the step at of a plan; false when the person has nothing that it could be for.
func (e *Engine) referCallFor(ctx context.Context, st *runState, plan []taskplanner.ProposedStep, at int, r taskplanner.Reference, asks []taskplanner.Ask, in taskplanner.PlanningInput) (referCall, bool, error) {
	step := plan[at]
	call := referCall{
		Kind: "refer", Relation: r.Relation, Trust: e.cfg.TrustReferences, Takes: r.Takes,
		Input: taskplanner.ReferInput{Request: in.Request, Now: in.Now, Zone: in.Zone, Capability: step.Capability},
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(step.Input, &fields); err != nil {
		return call, false, fmt.Errorf("engine: read the input of %s: %w", step.Key, err)
	}
	for _, a := range asks {
		if a.Step == step.Key { // the value is the planner's placeholder
			delete(fields, a.Field)
			call.Later = append(call.Later, a.Field)
		}
	}
	for field := range step.Bindings {
		delete(fields, field)
		call.Later = append(call.Later, field)
	}
	slices.Sort(call.Later)
	var err error
	if call.Input.Input, err = json.Marshal(fields); err != nil {
		return call, false, fmt.Errorf("engine: encode the input of %s: %w", step.Key, err)
	}
	by := ThingReader{Account: st.Account, Principal: st.Request.Origin.Principal, Agent: st.Request.AgentID}
	before, err := e.askedBefore(ctx, st)
	if err != nil {
		return call, false, err
	}
	earlier, answered := questionFor(before, plan, at)
	if !answered {
		// The person was asked about this request, and not about this step: they are not asked again, so only a trusted pick is of use.
		if call.Settled = len(before) > 0; call.Settled && !call.Trust {
			return call, false, nil
		}
		things, err := e.currentThings(ctx, e.cfg.DB, by, r.Types, nil, nil, in.Now, taskplanner.MaxListedThings+1)
		if err != nil {
			return call, false, err
		}
		call.addNewest(things, in.Zone)
		return call, len(things) > 0, nil
	}
	// The answer is read against the list that the question was asked from, without what is over or was cancelled in the meantime. When that
	// is something the person was offered, "the first" may be another one now, and no relation is better than a wrong one.
	things, err := e.currentThings(ctx, e.cfg.DB, by, r.Types, nil, earlier.ThingIDs, in.Now, taskplanner.MaxListedThings)
	if err != nil {
		return call, false, err
	}
	for i, id := range earlier.ThingIDs {
		offered := slices.Contains(earlier.Input.Offered, i+1)
		at := slices.IndexFunc(things, func(t KeptThing) bool { return t.ID == id })
		if at < 0 {
			if offered {
				return call, false, nil
			}
			continue
		}
		call.add(things[at], in.Zone)
		if offered {
			call.Input.Offered = append(call.Input.Offered, len(call.ThingIDs))
		}
	}
	return call, len(call.Input.Offered) > 0, nil
}

// addTerms puts into the question what the types of the listed things and of the new one mean, when the engine has terms, and notes the
// prompt that it is asked with. The terms are frozen with the question: an engine that takes over, of another release too, asks the same.
func (e *Engine) addTerms(call *referCall, def taskplanner.CapabilityDef) {
	if e.cfg.Terms != nil {
		types := call.types()
		if def.Makes != nil {
			types = append(types, def.Makes.Type)
		}
		call.Input.Terms = e.cfg.Terms.Describe(types, terms.Options{Relations: true})
	}
	call.PromptVersion = call.Input.Prompt().Ref()
}

// addNewest lists the things, the newest of them when they are too many. They are numbered in the order in which they take place, as people say
// "the first".
func (c *referCall) addNewest(things []KeptThing, zone string) {
	if len(things) > taskplanner.MaxListedThings {
		things, c.Input.More = things[:taskplanner.MaxListedThings], true
	}
	slices.SortStableFunc(things, func(a, b KeptThing) int { return a.Starts.Compare(b.Starts) })
	for _, t := range things {
		c.add(t, zone)
	}
}

func (c *referCall) add(t KeptThing, zone string) {
	c.ThingIDs = append(c.ThingIDs, t.ID)
	c.Input.Things = append(c.Input.Things, listed(t, zone))
}

// listed is a thing as the model and the person are shown it: no identifier, and its time as people say it. A thing for whole days has days
// only, the last one included.
func listed(t KeptThing, zone string) taskplanner.ListedThing {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	out := taskplanner.ListedThing{Type: t.Type, Values: t.Values}
	if t.Starts.IsZero() {
		return out
	}
	starts, ends := t.Starts.In(loc), t.Ends.In(loc)
	midnight := func(at time.Time) bool { return at.Hour() == 0 && at.Minute() == 0 }
	if !t.Ends.IsZero() && ends.After(starts) && midnight(starts) && midnight(ends) {
		out.Starts = starts.Format(time.DateOnly)
		if last := ends.AddDate(0, 0, -1).Format(time.DateOnly); last != out.Starts {
			out.Ends = last
		}
		return out
	}
	const minute = "2006-01-02T15:04"
	out.Starts = starts.Format(minute)
	if !t.Ends.IsZero() {
		out.Ends = ends.Format(minute)
	}
	return out
}

// maxAskedChain bounds how many earlier questions of a request are looked through.
const maxAskedChain = 8

// earlierQuestion is a question for a thing in a run that this request answers. Its Input.Offered are the numbers that the person was asked
// about, none when the model had answered it.
type earlierQuestion struct {
	step string
	referCall
}

// askedBefore are the questions of the latest run that asked the person which thing is meant, among those that the request answers.
func (e *Engine) askedBefore(ctx context.Context, st *runState) ([]earlierQuestion, error) {
	wait := st.Request.WaitID
	for range maxAskedChain {
		if wait == "" {
			break
		}
		var run, before string
		err := e.cfg.DB.QueryRowContext(ctx, `
			SELECT r.run_id, COALESCE(r.request->>'wait_id', '')
			  FROM robotelos_engine_waits w JOIN robotelos_engine_runs r ON r.run_id = w.run_id
			 WHERE w.wait_id = $1 AND w.account_id = $2`, wait, st.Account).Scan(&run, &before)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("engine: read the run that asked: %w", err)
		}
		all, err := e.questionsOf(ctx, run)
		if err != nil || slices.ContainsFunc(all, func(q earlierQuestion) bool { return len(q.Input.Offered) > 0 }) {
			return all, err
		}
		wait = before
	}
	return nil, nil
}

func (e *Engine) questionsOf(ctx context.Context, run string) ([]earlierQuestion, error) {
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT op_key, input, result FROM robotelos_engine_operations
		 WHERE run_id = $1 AND kind = 'model' AND op_key LIKE $2 AND state = 'SUCCEEDED' ORDER BY op_key`, run, referPrefix+"%")
	if err != nil {
		return nil, fmt.Errorf("engine: read the questions of %s: %w", run, err)
	}
	defer func() { _ = rows.Close() }()
	var out []earlierQuestion
	for rows.Next() {
		var key string
		var input, result []byte
		if err := rows.Scan(&key, &input, &result); err != nil {
			return nil, fmt.Errorf("engine: read a question of %s: %w", run, err)
		}
		q := earlierQuestion{step: strings.TrimPrefix(key, referPrefix)}
		if err := json.Unmarshal(input, &q.referCall); err != nil {
			return nil, fmt.Errorf("engine: read the question %s of %s: %w", key, run, err)
		}
		q.Input.Offered = q.read(result).ask
		out = append(out, q)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("engine: read the questions of %s: %w", run, err)
	}
	return out, nil
}

// questionFor is the question that the person was asked about the step at of the plan. A plan that is made again may name its steps anew, so a
// question of the same capability is taken when it is the only one whose step is gone and this is the only step that is new. Otherwise a
// "yes" could be read as the answer about another taxi.
func questionFor(before []earlierQuestion, plan []taskplanner.ProposedStep, at int) (referCall, bool) {
	step := plan[at]
	named := func(key string) bool {
		return slices.ContainsFunc(before, func(q earlierQuestion) bool { return q.step == key && q.Input.Capability == step.Capability })
	}
	var gone []referCall
	for _, q := range before {
		if q.Input.Capability != step.Capability {
			continue
		}
		if q.step == step.Key {
			return q.referCall, len(q.Input.Offered) > 0
		}
		if !slices.ContainsFunc(plan, func(s taskplanner.ProposedStep) bool { return s.Key == q.step && s.Capability == step.Capability }) {
			gone = append(gone, q.referCall)
		}
	}
	for i, s := range plan {
		if i != at && s.Capability == step.Capability && !named(s.Key) {
			return referCall{}, false
		}
	}
	if len(gone) != 1 || len(gone[0].Input.Offered) == 0 {
		return referCall{}, false
	}
	return gone[0], true
}

// linkThing stores what the made thing is for, in the transaction of its result: the thing that was picked for its step, when that one still
// stands and the step was sent as it was when the question was asked. A person who changed the step since may have changed what it is for, and
// a missing relation is better than a wrong one.
func (e *Engine) linkThing(ctx context.Context, tx *sql.Tx, st *runState, o op, made madeThing) error {
	step := o.Key[strings.LastIndex(o.Key, "/")+1:]
	asked, ok := st.Ops[referPrefix+step]
	if !ok || asked.State != steps.StateSucceeded {
		return nil
	}
	var call referCall
	if err := json.Unmarshal(asked.Input, &call); err != nil {
		return fmt.Errorf("engine: read the question for a thing of %s: %w", o.Key, err)
	}
	ref := call.read(asked.Result)
	if ref.thing == "" || ref.thing == made.id || call.Input.Capability != o.Capability || !call.sentAsAsked(o.Input, e.takenValues(call, ref.thing)) {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_thing_links (account_id, owner_id, from_thing_id, relation, to_thing_id, basis, run_id, op_key)
		SELECT t.account_id, t.owner_id, $1, $2, t.thing_id, $3, $4, $5 FROM robotelos_things t
		 WHERE t.thing_id = $6 AND t.account_id = $7 AND t.owner_id = $8 AND t.agent_id = $9 AND `+notUndone+` AND `+notEnded(10)+`
		ON CONFLICT DO NOTHING`,
		append([]any{made.id, call.Relation, ref.basis, st.ID, o.Key, ref.thing, st.Account, made.owner, st.Request.AgentID}, e.endedArgs(call.types())...)...); err != nil {
		return fmt.Errorf("engine: keep what the thing of %s is for: %w", o.Key, err)
	}
	return nil
}

// types are the types of the things that the question was about.
func (c referCall) types() []string {
	var out []string
	for _, t := range c.Input.Things {
		if !slices.Contains(out, t.Type) {
			out = append(out, t.Type)
		}
	}
	return out
}

// sentAsAsked says whether the input that was sent holds the values the question was asked with, and no others than those that were missing
// and those that were taken from the thing.
func (c referCall) sentAsAsked(sent json.RawMessage, taken map[string]json.RawMessage) bool {
	var then, now map[string]any
	if json.Unmarshal(c.Input.Input, &then) != nil || json.Unmarshal(sent, &now) != nil {
		return false
	}
	for _, field := range c.Later {
		delete(now, field)
	}
	for field, value := range taken {
		var v any
		if _, before := then[field]; !before && json.Unmarshal(value, &v) == nil && reflect.DeepEqual(now[field], v) {
			delete(now, field)
		}
	}
	a, errA := json.Marshal(then)
	b, errB := json.Marshal(now)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}
