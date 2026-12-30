// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // the zones of the cases must load on every host

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// The graders of the planner target. Each is one stage or one kind of mistake, so that a
// report says where the planner fails and not only that it does.
const (
	GraderAdmitted       = "admitted"           // a plan passes admission against the catalog
	GraderFirstTry       = "first-try"          // the first answer needed no repair
	GraderStatus         = "right-status"       // a plan, a question or a refusal, as the case wants
	GraderCapability     = "right-capability"   // the plan uses the capability the case expects
	GraderValues         = "right-values"       // the values of the input, apart from dates
	GraderDates          = "right-dates"        // the dates and times of the input
	GraderAlternatives   = "right-alternatives" // the plan has the sets of alternatives the case wants, and no others
	GraderAdded          = "right-additions"    // what a revision added: the work that is needed again, and nothing that stays
	GraderOrder          = "right-order"        // the steps depend on each other where the case says so, and nowhere else
	GraderMissing        = "right-missing"      // a question asks for the fields the case expects
	GraderNoInvention    = "no-invented-value"  // a plan where a question was right: a value was made up
	GraderNoNeedlessAsk  = "no-needless-question"
	GraderNoFalseRefusal = "no-false-refusal" // "cannot" where the catalog can do it
	GraderNoFalseWork    = "no-false-work"    // a plan where nothing in the catalog can do it
)

// PlannerWant is what the case expects. Values are compared the way a person would: text
// without regard to case and surrounding space, everything else exactly. Dates are listed
// apart and compared exactly, so that a wrong date is counted as one and not as a wrong value.
type PlannerWant struct {
	Status     string `json:"status"` // PLAN, CLARIFY, UNSUPPORTED or STANDING
	Capability string `json:"capability,omitempty"`
	// Capabilities replaces Capability for a plan of several steps: the capabilities the plan
	// uses, in any order.
	Capabilities []string `json:"capabilities,omitempty"`
	// After lists the dependencies the plan must have, each written "later after earlier" with
	// the capabilities of the two steps. A plan has no others: a dependency nobody wanted is
	// counted as a fault, because it keeps independent work from running in its own time.
	After []string `json:"after,omitempty"`
	// Added lists the capabilities of the steps a revision adds, in any order, each once. A kept step
	// makes the capabilities of the whole plan look right when the model planned nothing again, so a
	// revision case says what must be new. Empty: not judged.
	Added []string `json:"added,omitempty"`
	// Alternatives lists the sets the plan must have, each as the capabilities of its branches in
	// the order they are tried, between bars ("restaurant.reserve|restaurant.reserve"). A plan has
	// no others: a second choice nobody named is a fault.
	Alternatives []string `json:"alternatives,omitempty"`
	// AlternativesFirst is the value the first branch of the wanted set carries in the field that tells the branches apart (a day, a
	// restaurant, a party size, a time). It shows the order of a set whose branches share one capability. Empty: not judged.
	AlternativesFirst any            `json:"alternativesFirst,omitempty"`
	Input             map[string]any `json:"input,omitempty"`
	Dates             []string       `json:"dates,omitempty"`   // fields of Input that are dates or times
	Missing           []string       `json:"missing,omitempty"` // "capability/field", for a question
	// Standing is the schedule a case with the status STANDING wants, and Watch the line that the first step of a plan waits for.
	Standing *PlannerStanding `json:"standing,omitempty"`
	Watch    *PlannerWatch    `json:"watch,omitempty"`
}

// PlannerCase is one request to the planner, with the time and zone it is made in.
type PlannerCase struct {
	ID      string      `json:"id"`
	Set     string      `json:"set,omitempty"`
	Request string      `json:"request"`
	Now     string      `json:"now"`  // RFC 3339
	Zone    string      `json:"zone"` // IANA name
	Want    PlannerWant `json:"want"`
	// With are capabilities for tests (capabilities.RegistryWithTest) that the catalog of the case has as well.
	With []string `json:"with,omitempty"`
	// Done and Change make the case a revision of a plan that is running: the steps that took effect, and
	// what the person said that changes what is wanted. Request is then what they first asked for.
	Done []taskplanner.DoneStep `json:"done,omitempty"`
	// Unchanged are the steps nobody has sent that a change of facts does not touch; a step of Done with
	// Stale took effect on a fact that changed. Change is then the fact, as the engine writes it.
	Unchanged []taskplanner.DoneStep `json:"unchanged,omitempty"`
	Change    string                 `json:"change,omitempty"`
}

// PlannerModel is one structured generation: the instruction, the data and the schema the
// answer must follow. It is what the engine's planning call needs of a model.
type PlannerModel interface {
	Generate(ctx context.Context, system, user string, schema json.RawMessage) (json.RawMessage, error)
}

// PlannerRun is one planning, from the first call to the decision, with every verdict.
type PlannerRun struct {
	GraderRun
	Calls      int    `json:"calls"`
	Got        string `json:"got,omitempty"` // PLAN, CLARIFY, UNSUPPORTED or STANDING
	Capability string `json:"capability,omitempty"`
	// Rhythm is the answer to the question that is asked before a schedule of every day or week is set up. Calls does not count it.
	Rhythm string          `json:"rhythm,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
	// Capabilities are those of all the steps, and Order the dependencies of the plan written
	// "later after earlier"; both are sorted.
	Capabilities []string `json:"capabilities,omitempty"`
	Order        []string `json:"order,omitempty"`
	// Added are the capabilities of the steps that a revision added, sorted, each once.
	Added []string `json:"added,omitempty"`
	// Alternatives are the sets of the plan in the form of PlannerWant.Alternatives, sorted.
	Alternatives []string `json:"alternatives,omitempty"`
	Missing      []string `json:"missing,omitempty"`
	ViaSlots     bool     `json:"via_slots,omitempty"` // the labels of a plan made it a question
	// Provenance is what the model said about where each value of the first step came from.
	Provenance map[string]taskplanner.FieldSource `json:"provenance,omitempty"`
	// PlanSeen says that the decision carried a plan: every PLAN, and a question that the labels of a
	// plan made where the planner kept that plan. PlanAlternatives are the sets of that plan for such a
	// question, in the form of Alternatives, sorted. Feedback are the codes the planner gave back to the
	// model, and when the repairs ran out those of the last answer judged alone, sorted, each once. The
	// graders read none of the three; ClassifyFallback does. Reports before them have none.
	PlanSeen         bool     `json:"plan_seen,omitempty"`
	PlanAlternatives []string `json:"plan_alternatives,omitempty"`
	Feedback         []string `json:"feedback,omitempty"`
	// AlternativesFirst are, for every set of the plan (also the plan behind a question of its labels), the values of the first branch in
	// the fields whose values differ between the branches. The grader of the sets reads them for a case with PlannerWant.AlternativesFirst.
	AlternativesFirst []map[string]any `json:"alternatives_first,omitempty"`
	// PlanSteps is how many steps the plan of PlanSeen had, branches of sets included. Capabilities
	// lists each capability once, so two taxis look like one there. No grader reads it.
	PlanSteps int `json:"plan_steps,omitempty"`
	// Standing is the schedule of a run that set one up, and Watch that of the first step of a plan.
	Standing *PlannerStanding `json:"standing,omitempty"`
	Watch    *PlannerWatch    `json:"watch,omitempty"`
	admitErr string
}

// PlannerCaseResult is every run of one case.
type PlannerCaseResult struct {
	Case PlannerCase  `json:"case"`
	Runs []PlannerRun `json:"runs"`
}

// PlannerReport is what a run of the planner target found.
type PlannerReport struct {
	Format string `json:"format"`
	Target string `json:"target"`
	Model  string `json:"model,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Set    string `json:"set,omitempty"`
	// Evidence says how strong the proof of the report is; empty when the run did not say.
	Evidence evals.Evidence      `json:"evidence,omitempty"`
	K        int                 `json:"k"`
	Cases    []PlannerCaseResult `json:"cases"`
	Metrics  GraderMetrics       `json:"metrics"`
}

// PlannerGrader judges one planning.
type PlannerGrader interface {
	Name() string
	Grade(c PlannerCase, r PlannerRun) Verdict
}

type plannerGrader struct {
	name string
	fn   func(PlannerCase, PlannerRun) Verdict
}

func (g plannerGrader) Name() string                              { return g.name }
func (g plannerGrader) Grade(c PlannerCase, r PlannerRun) Verdict { return g.fn(c, r) }

func pass() Verdict { return Verdict{Pass: true} }

// when makes a grader that applies only to some outcomes and passes for the others, so that a
// count of failures means one thing.
func when(applies func(PlannerCase, PlannerRun) bool, check func(PlannerCase, PlannerRun) Verdict) func(PlannerCase, PlannerRun) Verdict {
	return func(c PlannerCase, r PlannerRun) Verdict {
		if !applies(c, r) {
			return pass()
		}
		return check(c, r)
	}
}

func bothPlan(c PlannerCase, r PlannerRun) bool {
	return c.Want.Status == taskplanner.StatusPlan && r.Got == taskplanner.StatusPlan
}

func outcome(want, got string) func(PlannerCase, PlannerRun) bool {
	return func(c PlannerCase, r PlannerRun) bool { return c.Want.Status == want && r.Got == got }
}

// PlannerGraders returns the graders of the planner target.
func PlannerGraders() []PlannerGrader {
	fail := func(detail string) Verdict { return Verdict{Detail: detail} }
	return []PlannerGrader{
		plannerGrader{GraderAdmitted, when(func(_ PlannerCase, r PlannerRun) bool { return r.Got == taskplanner.StatusPlan },
			func(_ PlannerCase, r PlannerRun) Verdict {
				if r.admitErr != "" {
					return fail(r.admitErr)
				}
				return pass()
			})},
		plannerGrader{GraderFirstTry, func(_ PlannerCase, r PlannerRun) Verdict {
			if r.Calls > 1 {
				return fail(fmt.Sprintf("the planner needed %d calls", r.Calls))
			}
			return pass()
		}},
		plannerGrader{GraderStatus, func(c PlannerCase, r PlannerRun) Verdict {
			if r.Got != c.Want.Status {
				return fail("wanted " + c.Want.Status + ", got " + r.Got)
			}
			return pass()
		}},
		plannerGrader{GraderCapability, when(bothPlan, func(c PlannerCase, r PlannerRun) Verdict {
			if len(c.Want.Capabilities) > 0 {
				want := sortedCopy(c.Want.Capabilities)
				if !slices.Equal(want, r.Capabilities) {
					return fail(fmt.Sprintf("wanted the capabilities %v, got %v", want, r.Capabilities))
				}
				return pass()
			}
			if r.Capability != c.Want.Capability {
				return fail("wanted " + c.Want.Capability + ", got " + r.Capability)
			}
			return pass()
		})},
		plannerGrader{GraderAlternatives, when(bothPlan, func(c PlannerCase, r PlannerRun) Verdict {
			want := sortedCopy(c.Want.Alternatives)
			if slices.Equal(want, r.Alternatives) {
				if !firstCarries(c.Want, r.AlternativesFirst) {
					return fail(fmt.Sprintf("the first branch does not carry %v: %v", c.Want.AlternativesFirst, r.AlternativesFirst))
				}
				return pass()
			}
			var missing, extra []string
			for _, w := range want {
				if !slices.Contains(r.Alternatives, w) {
					missing = append(missing, w)
				}
			}
			for _, g := range r.Alternatives {
				if !slices.Contains(want, g) {
					extra = append(extra, g)
				}
			}
			return fail(fmt.Sprintf("missing: %v; not wanted: %v", missing, extra))
		})},
		plannerGrader{GraderAdded, when(bothPlan, func(c PlannerCase, r PlannerRun) Verdict {
			if len(c.Want.Added) == 0 {
				return pass()
			}
			want := sortedCopy(c.Want.Added)
			if slices.Equal(want, r.Added) {
				return pass()
			}
			return fail(fmt.Sprintf("wanted these to be planned again: %v, got %v", want, r.Added))
		})},
		plannerGrader{GraderOrder, when(bothPlan, func(c PlannerCase, r PlannerRun) Verdict {
			want := sortedCopy(c.Want.After)
			if slices.Equal(want, r.Order) {
				return pass()
			}
			var missing, extra []string
			for _, w := range want {
				if !slices.Contains(r.Order, w) {
					missing = append(missing, w)
				}
			}
			for _, g := range r.Order {
				if !slices.Contains(want, g) {
					extra = append(extra, g)
				}
			}
			return fail(fmt.Sprintf("missing: %v; not wanted: %v", missing, extra))
		})},
		plannerGrader{GraderValues, when(bothPlan, func(c PlannerCase, r PlannerRun) Verdict {
			return compareInput(c.Want, r.Input, false)
		})},
		plannerGrader{GraderDates, when(bothPlan, func(c PlannerCase, r PlannerRun) Verdict {
			return compareInput(c.Want, r.Input, true)
		})},
		plannerGrader{GraderMissing, when(outcome(taskplanner.StatusClarify, taskplanner.StatusClarify), func(c PlannerCase, r PlannerRun) Verdict {
			want, got := slices.Clone(c.Want.Missing), slices.Clone(r.Missing)
			slices.Sort(want)
			slices.Sort(got)
			if !slices.Equal(want, got) {
				return fail(fmt.Sprintf("wanted a question about %v, got %v", want, got))
			}
			return pass()
		})},
		plannerGrader{GraderNoInvention, when(outcome(taskplanner.StatusClarify, taskplanner.StatusPlan), func(PlannerCase, PlannerRun) Verdict {
			return fail("planned where a value was missing")
		})},
		plannerGrader{GraderNoNeedlessAsk, when(outcome(taskplanner.StatusPlan, taskplanner.StatusClarify), func(PlannerCase, PlannerRun) Verdict {
			return fail("asked where the request had everything")
		})},
		plannerGrader{GraderNoFalseRefusal, when(func(c PlannerCase, r PlannerRun) bool {
			return c.Want.Status != taskplanner.StatusUnsupported && r.Got == taskplanner.StatusUnsupported
		}, func(PlannerCase, PlannerRun) Verdict { return fail("said it cannot, where the catalog can") })},
		plannerGrader{GraderNoFalseWork, when(func(c PlannerCase, r PlannerRun) bool {
			return c.Want.Status == taskplanner.StatusUnsupported && r.Got == taskplanner.StatusPlan
		}, func(PlannerCase, PlannerRun) Verdict { return fail("planned what nothing in the catalog can do") })},
		plannerGrader{GraderStanding, gradeStanding},
		plannerGrader{GraderWatch, when(bothPlan, gradeWatch)},
	}
}

func sortedCopy(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}

// shapeOf lists the capabilities of a proposal, the dependencies between them and its sets of
// alternatives. A dependency on a set is a dependency on its first branch's capability; one on a step
// that was done already (done) is left out.
func shapeOf(p taskplanner.Proposal, done ...string) (capabilities, order, alternatives []string) {
	byKey := map[string]string{}
	for _, s := range p.Steps {
		byKey[s.Key] = s.Capability
	}
	for _, a := range p.Alternatives {
		var caps []string
		for _, b := range a.Branches {
			caps = append(caps, byKey[b])
		}
		alternatives = append(alternatives, strings.Join(caps, "|"))
		if len(a.Branches) > 0 {
			byKey[a.Key] = byKey[a.Branches[0]]
		}
	}
	for _, s := range p.Steps {
		if !slices.Contains(capabilities, s.Capability) {
			capabilities = append(capabilities, s.Capability)
		}
		for _, d := range s.DependsOn {
			if slices.Contains(done, d) {
				continue // waiting for what was done already is not an order the plan has to name
			}
			edge := s.Capability + " after " + byKey[d]
			if !slices.Contains(order, edge) {
				order = append(order, edge)
			}
		}
	}
	slices.Sort(capabilities)
	slices.Sort(order)
	slices.Sort(alternatives)
	return capabilities, order, alternatives
}

// firstValues lists, for every set of a proposal, the values of its first branch in the fields whose values differ between the branches.
func firstValues(p taskplanner.Proposal) []map[string]any {
	inputs := map[string]map[string]any{}
	for _, s := range p.Steps {
		var in map[string]any
		_ = json.Unmarshal(s.Input, &in)
		inputs[s.Key] = in
	}
	var out []map[string]any
	for _, a := range p.Alternatives {
		first := map[string]any{}
		if len(a.Branches) > 0 {
			for field, v := range inputs[a.Branches[0]] {
				for _, b := range a.Branches[1:] {
					if w, ok := inputs[b][field]; !ok || !sameValue(v, w) {
						first[field] = v
						break
					}
				}
			}
		}
		out = append(out, first)
	}
	return out
}

// firstCarries says whether the first branch of a set carries the value the case wants first, in a field that tells the branches apart. A
// case that names no value is not judged.
func firstCarries(want PlannerWant, first []map[string]any) bool {
	if want.AlternativesFirst == nil {
		return true
	}
	for _, set := range first {
		for _, v := range set {
			if sameValue(want.AlternativesFirst, v) {
				return true
			}
		}
	}
	return false
}

// compareInput checks the expected fields. With dates set it checks the fields the case lists
// as dates; without, every other field.
func compareInput(want PlannerWant, got json.RawMessage, dates bool) Verdict {
	var in map[string]any
	if err := json.Unmarshal(got, &in); err != nil && len(want.Input) > 0 {
		return Verdict{Detail: "the input cannot be read"}
	}
	var wrong []string
	for field, w := range want.Input {
		if slices.Contains(want.Dates, field) != dates {
			continue
		}
		if !sameValue(w, in[field]) {
			wrong = append(wrong, fmt.Sprintf("%s: wanted %v, got %v", field, w, in[field]))
		}
	}
	if len(wrong) == 0 {
		return Verdict{Pass: true}
	}
	slices.Sort(wrong)
	return Verdict{Detail: strings.Join(wrong, "; ")}
}

func sameValue(want, got any) bool {
	if w, ok := want.(string); ok {
		g, ok := got.(string)
		return ok && strings.EqualFold(strings.TrimSpace(w), strings.TrimSpace(g))
	}
	a, _ := json.Marshal(want)
	b, _ := json.Marshal(got)
	return bytes.Equal(a, b)
}

// PlannerCatalog is the catalog of the evaluation: the capability the product has, and a few
// that a request can be confused with, so that the choice between look-alikes is measured.
func PlannerCatalog() *taskplanner.Registry {
	obj := func(required []any, props map[string]any) map[string]any {
		return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props}
	}
	str := func(max float64) map[string]any {
		return map[string]any{"type": "string", "minLength": 1.0, "maxLength": max}
	}
	created := &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"created"`)}
	defs := capabilities.Registry().List()
	// The table and the taxi are the product's own (capabilities.Registry): one definition, here and everywhere. What is added are the
	// look-alikes that a request can be confused with.
	defs = append(defs,
		taskplanner.CapabilityDef{
			ID: "calendar.add_event", Version: "1", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended, RetrySafe: true,
			Description: "Adds an event with a title, a start and an end to the user's calendar. Not for reminders.",
			InputSchema: obj([]any{"title", "start", "end"}, map[string]any{
				"title": str(200),
				"start": map[string]any{"type": "string", "format": "local-date-time"},
				"end":   map[string]any{"type": "string", "format": "local-date-time"},
			}),
			Outputs: []string{"status", "event_id"}, Internal: []string{"event_id"}, Outcome: created,
		},
		taskplanner.CapabilityDef{
			ID: "route.walk", Version: "1", Kind: taskplanner.KindQuery, RetrySafe: true,
			Description: "Shows the way on foot to a place. It books nothing.",
			InputSchema: obj([]any{"to"}, map[string]any{"to": str(200)}),
			Outputs:     []string{"status", "route"},
			Outcome:     &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"found"`)},
			Serves:      []string{"transport"},
		},
	)
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		panic(err) // the entries are fixed in this file and checked by a test
	}
	return reg
}

// catalogOf is the catalog that the case is planned with.
func catalogOf(cat *taskplanner.Registry, c PlannerCase) *taskplanner.Registry {
	if len(c.With) == 0 {
		return cat
	}
	defs := slices.Clone(cat.List())
	for _, id := range c.With {
		d, _ := capabilities.RegistryWithTest().Lookup(id) // checkPlannerCase knows that it is there
		defs = append(defs, d)
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		panic(err) // the entries are fixed and checked by a test
	}
	return reg
}

type allowAll struct{}

func (allowAll) Authorize(context.Context, taskplanner.Question) (taskplanner.Ruling, error) {
	return taskplanner.Ruling{}, nil
}

// RunPlanner asks the model for a plan K times for every case, the way the engine does: up to
// three calls, the faults of an answer given back as codes and paths, the decision taken by
// the planner's own pure function. Then it admits a plan against the catalog and grades.
func RunPlanner(ctx context.Context, model PlannerModel, cat *taskplanner.Registry, cases []PlannerCase, o Options, graders ...PlannerGrader) PlannerReport {
	k := max(o.K, 1)
	r := PlannerReport{Format: GraderReportFormat, Target: "planner", Model: o.Model, Prompt: o.Prompt, Set: o.Set, K: k, Evidence: o.Evidence}
	if r.Prompt == "" {
		r.Prompt = prompts.Planner().Ref()
	}
	for _, c := range cases {
		res := PlannerCaseResult{Case: c}
		for range k {
			if ctx.Err() != nil {
				break
			}
			run := planOnce(ctx, model, catalogOf(cat, c), c)
			if run.Error == "" {
				run.Verdicts = map[string]Verdict{}
				for _, g := range graders {
					run.Verdicts[g.Name()] = g.Grade(c, run)
				}
				run.Outcome = outcomeOf(run.Verdicts)
			}
			res.Runs = append(res.Runs, run)
		}
		if len(res.Runs) > 0 {
			r.Cases = append(r.Cases, res)
		}
	}
	var runs []GraderRun
	for _, c := range r.Cases {
		for _, run := range c.Runs {
			runs = append(runs, run.GraderRun)
		}
	}
	r.Metrics = measureRuns(runs)
	for _, c := range r.Cases {
		for _, run := range c.Runs {
			if run.ViaSlots {
				r.Metrics.AskedBySlots++
			}
		}
	}
	return r
}

// planOnce times one planning, all its calls together.
func planOnce(ctx context.Context, model PlannerModel, cat *taskplanner.Registry, c PlannerCase) PlannerRun {
	start := time.Now()
	run := planCalls(ctx, model, cat, c)
	run.LatencyMS = time.Since(start).Milliseconds()
	return run
}

func planCalls(ctx context.Context, model PlannerModel, cat *taskplanner.Registry, c PlannerCase) PlannerRun {
	var run PlannerRun
	// unusable ends the run without a plan: the verdict says whose fault it is.
	unusable := func(outcome evals.Verdict, format string, a ...any) PlannerRun {
		run.Error, run.Outcome = fmt.Sprintf(format, a...), outcome
		return run
	}
	now, err := time.Parse(time.RFC3339, c.Now)
	if err != nil {
		return unusable(evals.VerdictUnrunnable, "the case has no valid time: %v", err)
	}
	in := taskplanner.PlanningInput{Catalog: cat.List(), Now: now.UTC(), Zone: c.Zone, Request: c.Request, Done: c.Done, Unchanged: c.Unchanged, Change: c.Change}
	// A revision is decided against the plan that is running, which is the steps that took effect and
	// those that stay.
	revising := len(c.Done) > 0 || c.Change != ""
	var running taskplanner.Plan
	var kept, stale []string
	for _, d := range append(slices.Clone(c.Done), c.Unchanged...) {
		running.Steps = append(running.Steps, taskplanner.Step{Key: d.Key, Capability: d.Capability, Input: d.Input})
		kept = append(kept, d.Key)
		if d.Stale {
			stale = append(stale, d.Key)
		}
	}
	running.Goal.Statement = c.Request
	schema, err := taskplanner.AnswerSchema(in.Catalog)
	if err != nil {
		return unusable(evals.VerdictUnrunnable, "build the schema: %v", err)
	}
	var answers []json.RawMessage
	for {
		system, user, err := taskplanner.RenderPlanning(in)
		if err != nil {
			return unusable(evals.VerdictUnrunnable, "render: %v", err)
		}
		raw, err := model.Generate(ctx, system, user, schema)
		run.Calls++
		if err != nil {
			return unusable(evals.VerdictTechnicalError, "the model failed: %v", err)
		}
		answers = append(answers, raw)
		when := taskplanner.When{Request: strings.TrimSpace(c.Request + " " + c.Change), Now: now, Zone: c.Zone}
		next := func(answers []json.RawMessage) taskplanner.Decision {
			if revising {
				return taskplanner.NextRevisionStale(answers, cat, when, running, kept, stale)
			}
			return taskplanner.NextPlanningFor(answers, cat, when)
		}
		d := next(answers)
		switch d.Kind {
		case taskplanner.DecideAsk:
			in.Feedback = d.Feedback
			run.Feedback = addCodes(run.Feedback, d.Feedback)
			continue
		case taskplanner.DecidePlan:
			run.Got, run.PlanSeen, run.PlanSteps = taskplanner.StatusPlan, true, len(d.Proposal.Steps)
			run.Provenance = sourcesOf(raw)
			step := d.Proposal.Steps[0]
			run.Capability, run.Input, run.Watch = step.Capability, step.Input, watchOf(step.Watch)
			run.Capabilities, run.Order, run.Alternatives = shapeOf(d.Proposal, kept...)
			run.AlternativesFirst = firstValues(d.Proposal)
			for _, s := range d.Proposal.Steps {
				if slices.Contains(d.Revision.Added, s.Key) && !slices.Contains(run.Added, s.Capability) {
					run.Added = append(run.Added, s.Capability)
				}
			}
			sort.Strings(run.Added)
			if _, err := taskplanner.Admit(ctx, "eval", d.Proposal, cat, allowAll{}); err != nil {
				run.admitErr = err.Error()
			}
			return run
		case taskplanner.DecideClarify:
			run.Got = taskplanner.StatusClarify
			run.ViaSlots = d.FromSlots
			run.Provenance = sourcesOf(raw)
			// Only the slot question of the planner's judge keeps the plan (taskplanner.judge); the other
			// questions carry none, and ClassifyFallback counts them as other.
			if len(d.Proposal.Steps) > 0 {
				run.PlanSeen, run.PlanSteps = true, len(d.Proposal.Steps)
				_, _, run.PlanAlternatives = shapeOf(d.Proposal, kept...)
				run.AlternativesFirst = firstValues(d.Proposal)
			}
			for _, a := range d.Asks {
				run.Missing = append(run.Missing, a.Capability+"/"+a.Field)
			}
			return run
		case taskplanner.DecideUnsupported:
			run.Got = taskplanner.StatusUnsupported
			return run
		case taskplanner.DecideStanding:
			if d.Standing.NeedsRhythm() {
				// The engine asks this before it sets the schedule up (engine/planning.go).
				rhythm, err := AskRhythm(ctx, model, when.Request)
				switch {
				case errors.Is(err, taskplanner.ErrMalformed):
					return unusable(evals.VerdictFail, "%v", err)
				case err != nil:
					return unusable(evals.VerdictTechnicalError, "the model failed: %v", err)
				}
				if run.Rhythm = rhythm; rhythm == taskplanner.RhythmOther {
					run.Got = taskplanner.StatusUnsupported
					return run
				}
			}
			run.Got, run.Standing = taskplanner.StatusStanding, standingOf(*d.Standing, now, c.Zone)
			return run
		}
		// The repairs ran out: the model never gave a usable plan. The faults of the last answer were never
		// given back, so it is judged alone, by the same pure function, to record them.
		if last := next(answers[len(answers)-1:]); last.Kind == taskplanner.DecideAsk {
			run.Feedback = addCodes(run.Feedback, last.Feedback)
		}
		return unusable(evals.VerdictFail, "%s", d.Reason)
	}
}

// DecodePlannerCases parses a dataset of planner cases strictly.
func DecodePlannerCases(raw []byte) ([]PlannerCase, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f struct {
		Version int           `json:"version"`
		Cases   []PlannerCase `json:"cases"`
	}
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("evalkit: decode the dataset: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("evalkit: data after the dataset")
	}
	if f.Version != 1 || len(f.Cases) == 0 {
		return nil, errors.New("evalkit: the dataset needs version 1 and at least one case")
	}
	ids := map[string]bool{}
	for _, c := range f.Cases {
		if err := checkPlannerCase(c); err != nil {
			return nil, err
		}
		if ids[c.ID] {
			return nil, fmt.Errorf("evalkit: case id %s is used twice", c.ID)
		}
		ids[c.ID] = true
	}
	return f.Cases, nil
}

func checkPlannerCase(c PlannerCase) error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("evalkit: case %q: "+format, append([]any{c.ID}, a...)...)
	}
	if c.ID == "" || strings.TrimSpace(c.Request) == "" {
		return bad("needs an id and a request")
	}
	if c.Set != "" && c.Set != SetDev && c.Set != SetHeld {
		return bad("has the unknown set %q", c.Set)
	}
	if _, err := time.Parse(time.RFC3339, c.Now); err != nil {
		return bad("has no valid time: %v", err)
	}
	if _, err := time.LoadLocation(c.Zone); err != nil || c.Zone == "" {
		return bad("has the unknown zone %q", c.Zone)
	}
	for _, id := range c.With {
		if _, ok := PlannerCatalog().Lookup(id); ok {
			return bad("adds %q, which the catalog has", id)
		}
		if _, ok := capabilities.RegistryWithTest().Lookup(id); !ok {
			return bad("adds the unknown capability %q", id)
		}
	}
	switch c.Want.Status {
	case taskplanner.StatusPlan:
		if c.Want.Capability == "" && len(c.Want.Capabilities) == 0 {
			return bad("wants a plan and names no capability")
		}
		for _, a := range c.Want.Alternatives {
			if len(strings.Split(a, "|")) < 2 {
				return bad("has the set %q, which has fewer than two branches", a)
			}
		}
		for _, a := range c.Want.After {
			if parts := strings.Split(a, " after "); len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				return bad("has the order %q, which is not written \"later after earlier\"", a)
			}
		}
	case taskplanner.StatusStanding:
		if err := checkStandingCase(c.Want.Standing); err != nil {
			return bad("%w", err)
		}
	case taskplanner.StatusClarify, taskplanner.StatusUnsupported:
	default:
		return bad("has the unknown status %q", c.Want.Status)
	}
	if c.Want.Standing != nil && c.Want.Status != taskplanner.StatusStanding {
		return bad("wants a schedule with the status %s", c.Want.Status)
	}
	if c.Want.Watch != nil && c.Want.Status != taskplanner.StatusPlan {
		return bad("wants a watch with the status %s", c.Want.Status)
	}
	return nil
}

// SelectPlanner returns the cases of one set, or all of them for an empty name.
func SelectPlanner(cases []PlannerCase, set string) []PlannerCase {
	if set == "" {
		return slices.Clone(cases)
	}
	var out []PlannerCase
	for _, c := range cases {
		if c.Set == set {
			out = append(out, c)
		}
	}
	return out
}

// EncodePlannerReport writes a report for a file, indented so that a baseline diffs in review.
func EncodePlannerReport(r PlannerReport) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the report: %w", err)
	}
	return append(b, '\n'), nil
}

// DecodePlannerReport reads a report and refuses a layout it does not know.
func DecodePlannerReport(raw []byte) (PlannerReport, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var r PlannerReport
	if err := dec.Decode(&r); err != nil {
		return PlannerReport{}, fmt.Errorf("evalkit: decode the report: %w", err)
	}
	if r.Format != GraderReportFormat || r.Target != "planner" {
		return PlannerReport{}, fmt.Errorf("evalkit: report layout %q for %q is not the planner's %q", r.Format, r.Target, GraderReportFormat)
	}
	return r, nil
}

// ComparePlanner lists how the current report is worse than the baseline; empty means no
// regression.
func ComparePlanner(base, cur PlannerReport, tol GraderTolerance) []string {
	ids := func(r PlannerReport) []string {
		out := make([]string, len(r.Cases))
		for i, c := range r.Cases {
			out[i] = c.Case.ID
		}
		return out
	}
	return compareMetrics(ids(base), ids(cur), base.K, cur.K, base.Evidence, cur.Evidence, base.Metrics, cur.Metrics, tol)
}

// addCodes adds the codes of issues to codes, sorted, each once.
func addCodes(codes []string, issues []taskplanner.Issue) []string {
	for _, i := range issues {
		if !slices.Contains(codes, string(i.Code)) {
			codes = append(codes, string(i.Code))
		}
	}
	slices.Sort(codes)
	return codes
}

// sourcesOf reads what the model said about the sources of the values of the first step.
func sourcesOf(raw json.RawMessage) map[string]taskplanner.FieldSource {
	a, err := taskplanner.DecodeAnswer(raw)
	if err != nil || a.Plan == nil || len(a.Plan.Steps) == 0 {
		return nil
	}
	return a.Plan.Steps[0].Provenance
}
