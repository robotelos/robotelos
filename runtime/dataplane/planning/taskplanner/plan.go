// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
)

// CapabilityDef is what the runtime knows about a capability: the contract the plan
// is pinned to. Outputs lists the fields of its result a plan may turn into facts.
type CapabilityDef struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	// Description tells the model what the capability does, in one or two sentences. It is
	// written by the owner of the capability and trusted.
	Description string `json:"description"`
	// Kind says whether the capability only reads (QUERY) or has an effect (ACTION).
	Kind string `json:"kind"`
	// Serves names what the capability is for, in words of the owner's own ("transport"): a plain
	// lowercase word, compared for equality and nothing else. Capabilities that serve the same purpose
	// may stand for each other in a set of alternatives although they return different things: a
	// taxi and the way on foot both get a person there.
	Serves []string `json:"serves,omitempty"`

	Input
	Result
	Rules
	Effect
	Repetition

	// Presents says which prefabricated widget shows the capability's result, and which members of the result fill it (ADR 0054). The
	// owner of the capability declares it; the model does not choose it. Without it the result is told in words only.
	Presents *Presentation `json:"presents,omitempty"`
}

// Input is what a step gives to the capability, and where the values may come from.
type Input struct {
	// InputSchema describes the input of a step in the profile of package inputschema.
	InputSchema map[string]any `json:"inputSchema"`
	// InputTypes give a semantic type to inputs. An input with a type that the model did not give is a precondition: some step must produce
	// a fact of that type for the same thing before this step runs. The planner derives the producer (ExpandAnswer); the model does not.
	InputTypes map[string]PortType `json:"inputTypes,omitempty"`
	// InternalInputs lists optional inputs that only the system fills, such as the identifier behind a button (WidgetAction.Ref). The
	// model is not shown them (ModelInputSchema) and a person is told neither the input nor its value (ShownInput).
	InternalInputs []string `json:"internalInputs,omitempty"`
	// Askable names optional input fields that some requests need and others do not: the postal code and the yearly usage of a tariff,
	// which a product bought once has no use for. The model decides whether this request needs one; when it does and the request does
	// not give it, it labels the field "default" as it would a required one, and the person is asked for it. A field the model leaves
	// out and does not label is not asked. The owner of the capability declares them; code accepts no other optional field as missing.
	Askable []string `json:"askable,omitempty"`
	// Quoted names optional inputs that hold the person's own words, a text or a list of texts, such as what a message they send must say:
	// an entry that the request does not write is dropped before the plan is admitted (quoted.go), so that a value the planner took from a
	// result, a guess or its own idea never stands there. The owner of the capability declares them.
	Quoted []string `json:"quoted,omitempty"`
	// Handoff says that the required inputs are what the person comes back with after doing something themselves (handoff.go). The owner
	// of the capability declares it.
	Handoff *Handoff `json:"handoff,omitempty"`
}

// Result is what the capability brings: what of it counts as done, and who may see which part.
type Result struct {
	Outputs []string `json:"outputs"`
	// OptionalOutputs lists outputs that a result may leave out, because there is nothing to say: the round under way of a schedule that has
	// none. Any other output that a result does not have makes the result unreadable, and the run stops for a person to look at.
	OptionalOutputs []string `json:"optionalOutputs,omitempty"`
	// OutputTypes give a semantic type to outputs: an output with a type is the effect that makes that fact true (see Input.InputTypes).
	OutputTypes map[string]PortType `json:"outputTypes,omitempty"`
	// Outcome is what the result must show for the step to count as done. The Goal's
	// criteria are derived from it, so every criterion is reachable by construction.
	Outcome *Outcome `json:"outcome"`
	// Internal lists outputs that are for the system and not for the person, such as the
	// identifier of a row. They are recorded as facts but never shown to the narrator.
	Internal []string `json:"internal,omitempty"`
	// OwnWords lists outputs that hold what the person wrote themselves, such as the task of a schedule they set up. A link or a number in
	// them is the person's and is told and shown; in any other output it is taken for somebody else's (narrator.Shield).
	OwnWords []string `json:"ownWords,omitempty"`
	// Private says which entries of the result are told only to the person themselves (private.go). The engine takes them out of the result
	// where others read along; the provider only marks them.
	Private *Private `json:"private,omitempty"`
	// Spans says which outputs are times that something takes up: an appointment, a maintenance window, a shift, a reservation of a
	// machine. The owner of the capability declares where in the output its start and its end are, and what it takes up. The engine
	// compares the spans a goal recorded and tells the person where two take up the same holder at once (spans.go in package engine);
	// the model does not decide it.
	Spans map[string]Span `json:"spans,omitempty"`
	// Telling says how the outputs are told: what they are, and what must be said of them or left out. The owner of the capability writes
	// it. The narrator gets it with the outputs, so that its prompt knows no capability (ADR 0067). Without it the outputs are told by the
	// general rules alone.
	Telling string `json:"telling,omitempty"`
}

// Rules say what is allowed: when a person has to agree, and when a call may be sent again. They are for the owner of the capability to declare;
// the model cannot.
type Rules struct {
	// Approval says whether a step that uses the capability waits for the person's yes before anything is sent. The owner of the
	// capability declares it; the model cannot. Every ACTION declares one, or the registry refuses it, so that nobody can forget it
	// (robotelos/robotelos#874). A QUERY changes nothing and needs none.
	Approval ApprovalRule `json:"approval,omitempty"`
	// RetrySafe says that calling it again with the same idempotency key cannot
	// repeat its effect. The engine re-dispatches an operation whose outcome is
	// unknown only if the capability is retry-safe and the provider has no record
	// of it.
	RetrySafe bool `json:"retrySafe"`
	// EngineOnly says that no model plans with the capability and none is shown it: only a plan that the engine writes has it, about a thing
	// that code found (wentwith.go in package engine).
	EngineOnly bool `json:"engineOnly,omitempty"`
	// WrongDateIsCheap says that a wrong date costs little to put right: a day that the person's words gave and nothing known confirms is
	// then set without asking, and the person is told which date it is (DESIGN-TYPED-DATE-ANSWERS.md). Unset, such a day is asked back.
	WrongDateIsCheap bool `json:"wrongDateIsCheap,omitempty"`
	// AnsweredLater says that the provider may take a request and answer it later (later.go).
	AnsweredLater *AnsweredLater `json:"answeredLater,omitempty"`
}

// Effect says which things of the person come to be, end or belong together through the capability.
type Effect struct {
	// Makes says what thing the capability's result stands for (thing.go): a reservation, a ride. The owner of the capability declares it;
	// it is no part of what the model is shown.
	Makes *Thing `json:"makes,omitempty"`
	// Lasting says that the effect of the capability holds until a time and can be undone by the world before then (lasting.go). The
	// owner of the capability declares it; it is no part of what the model is shown.
	Lasting *Lasting `json:"lasting,omitempty"`
	// Ends says that the capability puts an end to a thing of a type (ending.go): restaurant.cancel ends a reservation. The owner of the
	// capability declares it. The engine finds the thing, puts its identifier in, and can tell that a step that books the same thing again
	// after a cancel is a new booking and not a repeat (docs/architecture/design-superseding-capabilities.md).
	Ends *Ending `json:"ends,omitempty"`
	// Refers says that the thing the capability makes can be for an earlier one (refer.go): a ride for a reservation. The owner of the
	// capability declares it; it is no input and no part of what the planner's model is shown.
	Refers *Reference `json:"refers,omitempty"`
}

// Repetition says how the capability behaves when it is read again and again, in a watch or in a standing goal.
type Repetition struct {
	// NoWatch says that no step may read it over and over (a watch): each reading costs money at a source, and what may repeat such
	// readings on its own is not decided (robotelos/robotelos#294).
	NoWatch bool `json:"noWatch,omitempty"`
	// Watchable lets the planner's model write a watch over it (see Watchable). Without it, only an explicit plan watches it.
	Watchable *Watchable `json:"watchable,omitempty"`
	// SharedAnswer says that the answer depends on the input alone and not on who asks (a public price, a public page): one reading
	// may serve every watch of the same input in its window (epic #592, R2). Only a capability that reads (QUERY) is shared. The owner
	// of the capability sets it; the model cannot. It promises that the provider ignores the account and the subject of a call: a
	// reading made for one account serves another.
	SharedAnswer bool `json:"sharedAnswer,omitempty"`
	// News says which outputs are lists whose entries a standing goal tells once (ADR 0056 decision 5): in a round, an entry that the goal
	// already told, with the same values of Key, is left out of what the person is told, and one whose values changed is told again. The
	// engine keeps what each standing goal told (news.go in package engine); the model does not decide it. Outside a round it does nothing.
	News *News `json:"news,omitempty"`
}

// The widgets a capability can present its result with (ADR 0054, package widgets).
const (
	WidgetList  = "list"  // one row per item: a title, details below it, an icon for its status
	WidgetTable = "table" // one row per item, the same members in columns
)

// Presentation binds a widget to a capability's result. From is the output that holds the items, a list of objects; the other fields
// name members of an item, by path ("last.at" is member at of member last). No label is written: a widget shows the result's own values,
// and the status as an icon, so it reads the same in every language.
type Presentation struct {
	Widget string `json:"widget"`
	From   string `json:"from"`
	// Title is the member shown first and largest (list).
	Title string `json:"title,omitempty"`
	// Details are the members shown after the title (list), or the columns (table), in order.
	Details []string `json:"details,omitempty"`
	// Refs is an internal output with the identifier of each item of From, a list of strings in the same order. A button finds its item by
	// it (WidgetAction.Ref); it is never shown.
	Refs string `json:"refs,omitempty"`
	// Status is the member whose value picks an icon from Icons (list); a value without one shows no icon.
	Status string            `json:"status,omitempty"`
	Icons  map[string]string `json:"icons,omitempty"`
	// Actions are the buttons of each item of a list (ADR 0054, decisions 4 to 6). A press runs the action's capability as a goal of one
	// step, with an input made from the item, and then reads this capability again, so that the widget shows what changed.
	Actions []WidgetAction `json:"actions,omitempty"`
}

// WidgetAction is a button of each item of a list widget. ID names it (the item's button is ID-r<n>), Icon shows it (no label is written),
// Capability is what a press does, and Input makes its input: each field of the capability's input from a member of the item, by path.
// When, if set, are the values of the presentation's Status for which the item has the button (a running thing can be paused, not
// resumed). An item that lacks a member the input needs has no button.
type WidgetAction struct {
	ID         string            `json:"id"`
	Icon       string            `json:"icon"`
	Capability string            `json:"capability"`
	Input      map[string]string `json:"input,omitempty"`
	// Ref is the internal input of Capability that takes the item's identifier (Presentation.Refs), so that a press acts on this item and
	// no other one that reads the same.
	Ref  string   `json:"ref,omitempty"`
	When []string `json:"when,omitempty"`
}

// SurfaceID is the id of the surface that shows capability's result: one per capability and widget in a conversation, so that a later
// result replaces it (ADR 0054, decision 6).
func (p Presentation) SurfaceID(capability string) string {
	return "srf_" + p.Widget + ":" + capability
}

// Span names the members of an output that hold a time something takes up. The output is one object or a list of them. A member is a
// name or a dotted path into nested objects ("when.start"). Start and End hold RFC 3339 times or dates (midnight in the person's zone);
// without End the span is a point in time, such as a deadline. Label, when set, holds the words that name the thing. Holder, when set,
// holds what the span takes up (a machine, a room, a vehicle): only spans with the same holder overlap. Without Holder a span takes up
// the time of the person the goal is for.
type Span struct {
	Start  string `json:"start"`
	End    string `json:"end,omitempty"`
	Label  string `json:"label,omitempty"`
	Holder string `json:"holder,omitempty"`
}

// News names the list outputs of a capability whose entries a standing goal tells once, and the members of an entry whose values make it
// the same entry: an entry whose values of all of them were told before is not told again. A member is a name or a dotted path. Every
// output named holds entries of the same shape, so one entry in two outputs (all items, and those with a time) is told in both or in none.
type News struct {
	Outputs []string `json:"outputs"`
	Key     []string `json:"key"`
}

// PortType is the semantic type of an input or an output: a stable name of a kind of fact ("thing.version") and the inputs that say which
// thing the fact is about ("id"). The names in Of are inputs of the capability; a producer and a consumer are about the same thing when the
// values of those inputs are equal.
type PortType struct {
	Type string   `json:"type"`
	Of   []string `json:"of,omitempty"`
	// FromPerson says that the person can give the value when nothing produces it (a quantity, a choice): the input then stays open and is asked
	// for. Without it a typed input that nothing produces is a fact of the system that the catalog cannot give, a capability gap.
	FromPerson bool `json:"fromPerson,omitempty"`
	// InPlan says that the input is bound only to a producer among the steps of the same plan, and no producer is added for it: without one
	// it stays empty. It is for an optional input that a step can use when an earlier step finds it (the facts read from a photo that a draft
	// names) and does without otherwise. Whatever the model wrote there is dropped, also with a label of the person, so that a guess it copied
	// cannot stand in for the fact; the person's words belong in an input of their own. A revision that does not plan the producer again
	// binds nothing, and once bound, the step runs only after its producer succeeded. An InPlan input is optional and not FromPerson.
	InPlan bool `json:"inPlan,omitempty"`
	// Bound says that only a producer fills the input, never the model and never the person's words: whatever the model wrote is dropped,
	// and the input is bound to a producer of the plan, or to one code can add from the catalog; a plan with neither is refused. All the
	// Bound inputs of a step are bound to one producer. It is for a value that must be one a step made, such as the time a quote offered that
	// an appointment is kept at; a yes to the step is for the values bound (engine.approvalFingerprint). A Bound input is not FromPerson and
	// not InPlan.
	Bound bool `json:"bound,omitempty"`
}

// Outcome is a condition on the result of a capability, in the form of a Goal criterion
// without its key and fact name (the planner derives those).
type Outcome struct {
	Field string          `json:"field"` // one of the capability's Outputs
	Op    string          `json:"op"`    // goals.OpEquals, goals.OpExists or goals.OpAtLeast
	Value json.RawMessage `json:"value,omitempty"`
}

// Kinds of capability.
const (
	KindQuery  = "QUERY"
	KindAction = "ACTION"
)

// Catalog is the set of capabilities the runtime can call. List is sorted by id, so that
// what the model is shown does not depend on the order of a map.
type Catalog interface {
	Lookup(id string) (CapabilityDef, bool)
	List() []CapabilityDef
}

// Question is what a Policy is asked before a capability is offered, planned or sent (ADR 0035 decision 10). None of it comes from a model.
type Question struct {
	Account string
	// Person is the principal the run acts for, empty when nobody started it.
	Person     string
	Capability string
	// Class is KindQuery or KindAction; empty for the key of the ReAct strategy, which names no single capability.
	Class string
	// Server and Tool are the tool that the release pins to carry the capability out (ADR 0058); empty for compiled-in code.
	Server, Tool string
}

// Ruling names the rule that answered, for an admission as for a refusal.
type Ruling struct {
	Rule string
	// Version is the version of the account's rules, 0 when it has none.
	Version int64
}

// Policy decides whether a person of an account may use a capability. ErrNotAuthorized is a refusal; any other error means that there is
// no answer, which is no permission.
type Policy interface {
	Authorize(ctx context.Context, q Question) (Ruling, error)
}

// ErrNotAuthorized is returned by a Policy that refuses.
var ErrNotAuthorized = errors.New("taskplanner: the person may not use this capability")

// Plan is the admitted, compiled result: the PlanRevision. It is stored with the
// run and never changes; a new plan is a new revision.
type Plan struct {
	Format string `json:"format"`
	Digest string `json:"digest"`
	// Needs is the lowest PlanFormat an engine must know to run the plan (planformat.go); 0, which is not written, stands for 1.
	Needs int      `json:"needs,omitempty"`
	Goal  PlanGoal `json:"goal"`
	Steps []Step   `json:"steps"` // in an order that respects the dependencies
	// Alternatives are the sets of steps that stand for each other. The branches of a set are
	// together in Steps, in the order they are tried.
	Alternatives []Alternative   `json:"alternatives,omitempty"`
	Pins         []CapabilityPin `json:"pins"`
}

// Alternative is a set of steps of which the first that is not refused is the one that counts.
type Alternative struct {
	Key      string   `json:"key"`
	Branches []string `json:"branches"`
}

// PlanGoal is the part of the plan that becomes the Goal.
type PlanGoal struct {
	Statement string            `json:"statement"`
	Criteria  []goals.Criterion `json:"criteria"`
}

// Step is one capability call of the plan.
type Step struct {
	Key        string            `json:"key"`
	Capability string            `json:"capability"`
	Input      json.RawMessage   `json:"input"`
	DependsOn  []string          `json:"dependsOn"`
	Produces   map[string]string `json:"produces"`
	// Bindings say that an input is the output of an earlier step of the plan. The engine puts the recorded output into the input when it
	// sends the step, so the plan holds the reference and its digest does not change with the world.
	Bindings map[string]Binding `json:"bindings,omitempty"`
	// Approval is set from the capability when the plan is admitted: the step waits for the
	// person's yes, which is given for exactly this step (ApprovalFingerprint).
	Approval bool `json:"approval,omitempty"`
	// Confirm is set by an answer whose date is in doubt (DESIGN-TYPED-DATE-ANSWERS.md): the step waits for a yes as with Approval.
	Confirm bool `json:"confirm,omitempty"`
	// Satisfies is the key of the set of alternatives the step is a branch of, when the branches do not
	// promise the same result: the set is satisfied when one of them has what its own capability
	// promises (SatisfiedWhen), and the Goal reads that the set is satisfied.
	Satisfies     string   `json:"satisfies,omitempty"`
	SatisfiedWhen *Outcome `json:"satisfiedWhen,omitempty"`
	// Open are the fields of the input that are still the planner's placeholder and wait for the person. The tree puts an AwaitInput
	// before the step while any are open, so that the step is never sent with a value nobody gave. An answer fills them and clears the list.
	Open []string `json:"open,omitempty"`
	// OpKey is the name of the Operation of a step that a revision pinned anew after it was sent: the step keeps the name it was sent
	// under. It is no part of what the step does (StepIdentity); empty, the name follows from that.
	OpKey string `json:"opKey,omitempty"`
	// AfterRefusal says that the step may still run after an earlier step of the plan was refused (robotelos/robotelos#49), when it
	// needs no approval or confirmation and every step it depends on succeeded. Only the runtime sets it (WithStepAfterRefusal): a
	// proposal has no such field and Admit never sets it. In this release nothing in production sets it.
	AfterRefusal bool `json:"afterRefusal,omitempty"`
	// Watch makes the step an observation over time: the engine calls the capability every period until the condition holds or the
	// horizon passes, and the behavior tree holds the step as one leaf for all of it (see Watch).
	Watch *Watch `json:"watch,omitempty"`
	// Said is what the person said when they changed the plan, for a step that ends a thing (WithEndings). The words may name another
	// thing, so they are part of what the step is.
	Said string `json:"said,omitempty"`
	// Instead says that the step makes a thing of a type that the plan also ends (WithEndings): only the person's own yes lets it go, none
	// given in advance, and what it makes is not what the plan ends.
	Instead bool `json:"instead,omitempty"`
	// Beside are the keys of the steps that took effect before the person changed the plan and made a thing of the type that this step
	// makes (WithBeside, robotelos/robotelos#1010). Nothing in the plan ends those things, so the step would leave the person with two:
	// only their own yes lets it go, none given in advance, and the question says what stays.
	Beside []string `json:"beside,omitempty"`
	// Handoff is set from the capability when the plan is admitted: while the step has open values, the steps before it run, and the
	// person is asked when it is reached (handoff.go).
	Handoff *Handoff `json:"handoff,omitempty"`
	// InternalInputs is set from the capability when the plan is admitted: inputs that only the system fills, which are no values a person
	// is told of or may change.
	InternalInputs []string `json:"internalInputs,omitempty"`
	// OptionalOutputs is set from the capability when the plan is admitted: outputs that the result may leave out.
	OptionalOutputs []string `json:"optionalOutputs,omitempty"`
}

// CapabilityPin records the contract version the plan was admitted against.
type CapabilityPin struct {
	Capability string `json:"capability"`
	Version    string `json:"version"`
}

// Admit checks authority for every capability the plan uses, then compiles it. The
// proposal must have passed Validate.
func Admit(ctx context.Context, accountID string, p Proposal, cat Catalog, pol Policy) (Plan, error) {
	if err := Validate(p, cat); err != nil {
		return Plan{}, err
	}
	pins := map[string]string{}
	defs := map[string]CapabilityDef{}
	for _, s := range p.Steps {
		if _, done := pins[s.Capability]; done {
			continue
		}
		def, _ := cat.Lookup(s.Capability) // Validate found it
		if _, err := pol.Authorize(ctx, Question{Account: accountID, Capability: s.Capability, Class: def.Kind}); err != nil {
			return Plan{}, fmt.Errorf("admit %s: %w", s.Capability, err)
		}
		pins[s.Capability] = def.Version
		defs[s.Capability] = def
	}
	return compile(p, pins, defs)
}

// Compile is deterministic: the same proposal and pins always give the same plan and
// digest. Steps are ordered by dependency; among the steps that are ready, the one the
// planner wrote first comes first (issue 495), so the written order is part of the plan.
// A stored plan is verified by its digest and never compiled again, so plans compiled
// under the earlier tie-break (smallest key) keep their order.
func Compile(p Proposal, pins map[string]string) (Plan, error) {
	return compile(p, pins, nil)
}

// compile is Compile with the definitions of the capabilities, from which a step takes what their owners declared; without them it takes
// nothing.
func compile(p Proposal, pins map[string]string, defs map[string]CapabilityDef) (Plan, error) {
	ordered, err := order(p.Steps, p.Alternatives, defs)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{
		Format: Format,
		Goal:   PlanGoal{Statement: p.Goal.Statement, Criteria: p.Goal.SuccessCriteria},
	}
	for _, s := range ordered {
		deps := append([]string(nil), s.DependsOn...)
		sort.Strings(deps)
		in := s.Input
		if len(in) == 0 {
			in = json.RawMessage(`{}`)
		}
		plan.Steps = append(plan.Steps, Step{Key: s.Key, Capability: s.Capability, Input: compact(in), DependsOn: deps, Produces: s.Produces, Bindings: s.Bindings, Watch: s.Watch, Approval: asksFirst(defs, s.Capability), Handoff: defs[s.Capability].Handoff, InternalInputs: defs[s.Capability].InternalInputs, OptionalOutputs: defs[s.Capability].OptionalOutputs, Open: s.Open, Satisfies: s.Satisfies, SatisfiedWhen: s.SatisfiedWhen})
	}
	for _, a := range p.Alternatives {
		plan.Alternatives = append(plan.Alternatives, Alternative{Key: a.Key, Branches: append([]string(nil), a.Branches...)})
	}
	sort.Slice(plan.Alternatives, func(i, j int) bool { return plan.Alternatives[i].Key < plan.Alternatives[j].Key })
	for c, v := range pins {
		plan.Pins = append(plan.Pins, CapabilityPin{Capability: c, Version: v})
	}
	sort.Slice(plan.Pins, func(i, j int) bool { return plan.Pins[i].Capability < plan.Pins[j].Capability })
	return sealed(plan)
}

// order sorts steps topologically; among the ready ones, the one written first in the proposal comes
// first. A set of alternatives is one unit, named by its key: it waits for what its branches wait for,
// what waits for it waits for all of it, its branches stay together, in the order they are tried, and
// it ranks by the first written of its branches. A step that waits for the person to do something (defs, Handoff) comes after every ready
// step that does not wait for it: the tree is a sequence, and work that has nothing to do with the wait must not stand still for weeks.
func order(steps []ProposedStep, alts []ProposedAlternative, defs map[string]CapabilityDef) ([]ProposedStep, error) {
	member := membersOf(alts)
	unit := func(k string) string {
		if set, ok := member[k]; ok {
			return set
		}
		return k
	}
	byKey := map[string]ProposedStep{}
	for _, s := range steps {
		byKey[s.Key] = s
	}
	type node struct {
		steps []ProposedStep
		deps  map[string]bool
		rank  int  // the smallest index in steps of what the node holds
		waits bool // it holds a handoff
	}
	nodes := map[string]*node{}
	for _, a := range alts {
		n := &node{deps: map[string]bool{}, rank: len(steps)}
		for _, b := range a.Branches {
			if s, ok := byKey[b]; ok {
				n.steps = append(n.steps, s)
			}
		}
		nodes[a.Key] = n
	}
	for i, s := range steps {
		u := unit(s.Key)
		n, ok := nodes[u]
		if !ok {
			n = &node{steps: []ProposedStep{s}, deps: map[string]bool{}, rank: i}
			nodes[u] = n
		}
		n.rank = min(n.rank, i)
		n.waits = n.waits || defs[s.Capability].Handoff != nil
		for _, d := range s.DependsOn {
			if du := unit(d); du != u {
				n.deps[du] = true
			}
		}
	}
	var out []ProposedStep
	done := map[string]bool{}
	for len(nodes) > 0 {
		var ready []string
		for k, n := range nodes {
			ok := true
			for d := range n.deps {
				if !done[d] {
					ok = false
					break
				}
			}
			if ok {
				ready = append(ready, k)
			}
		}
		if len(ready) == 0 {
			return nil, fmt.Errorf("%w: dependency cycle", ErrMalformed)
		}
		// Written order first; the key only separates nodes of the same rank, which a valid proposal
		// with unique keys never has.
		sort.Slice(ready, func(i, j int) bool {
			a, b := nodes[ready[i]], nodes[ready[j]]
			if a.waits != b.waits {
				return b.waits
			}
			if a.rank != b.rank {
				return a.rank < b.rank
			}
			return ready[i] < ready[j]
		})
		k := ready[0]
		out = append(out, nodes[k].steps...)
		done[k] = true
		delete(nodes, k)
	}
	return out, nil
}

// digest hashes the plan with its Digest field empty. The encoding is encoding/json
// of structs and string-keyed maps, which is deterministic (map keys are sorted).
// It is not RFC 8785: it is good enough while a digest is only compared with one
// computed by this code, and must be replaced by a canonical encoder before a
// digest is pinned by another system.
func digest(p Plan) (string, error) {
	p.Digest = ""
	raw, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("taskplanner: encode plan: %w", err)
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// Verify recomputes the digest, so a plan read back from storage is known to be the
// plan that was admitted.
func (p Plan) Verify() error {
	want, err := digest(p)
	if err != nil {
		return err
	}
	if want != p.Digest {
		return fmt.Errorf("%w: stored %s, computed %s", ErrPlanDigest, p.Digest, want)
	}
	return nil
}

func compact(raw json.RawMessage) json.RawMessage {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return raw
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}
