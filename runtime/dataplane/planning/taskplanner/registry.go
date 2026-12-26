// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

// MaxDescription bounds a capability's description: it goes into every prompt.
const MaxDescription = 300

var capabilityID = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)

// Registry is a Catalog whose every entry has been checked when it was registered: a
// capability that the planner could not use, or could not check a plan against, is refused
// here, with its id in the error, and not found by a model at run time. It is immutable.
type Registry struct {
	defs   []CapabilityDef // sorted by id
	byID   map[string]CapabilityDef
	digest string
}

var _ Catalog = (*Registry)(nil)

// NewRegistry checks the entries and builds the registry. It needs at least one.
func NewRegistry(defs ...CapabilityDef) (*Registry, error) {
	if len(defs) == 0 {
		return nil, errors.New("taskplanner: a registry without capabilities plans nothing")
	}
	r := &Registry{byID: make(map[string]CapabilityDef, len(defs))}
	for _, d := range defs {
		if err := checkDef(d); err != nil {
			return nil, fmt.Errorf("taskplanner: capability %q: %w", d.ID, err)
		}
		if _, dup := r.byID[d.ID]; dup {
			return nil, fmt.Errorf("taskplanner: capability %q is registered twice", d.ID)
		}
		r.byID[d.ID] = d
		r.defs = append(r.defs, d)
	}
	sort.Slice(r.defs, func(i, j int) bool { return r.defs[i].ID < r.defs[j].ID })
	if err := checkSupersedes(r.byID); err != nil {
		return nil, err
	}
	if err := checkWidgetActions(r.byID); err != nil {
		return nil, err
	}
	var err error
	if r.digest, err = CatalogDigest(r.defs); err != nil {
		return nil, err
	}
	return r, nil
}

// Lookup implements Catalog.
func (r *Registry) Lookup(id string) (CapabilityDef, bool) {
	d, ok := r.byID[id]
	return d, ok
}

// List implements Catalog: a copy, sorted by id.
func (r *Registry) List() []CapabilityDef { return slices.Clone(r.defs) }

// Digest identifies the content of the registry. It does not depend on the order in which
// the entries were registered, and every field of an entry is part of it.
func (r *Registry) Digest() string { return r.digest }

func checkDef(d CapabilityDef) error {
	switch {
	case !capabilityID.MatchString(d.ID):
		return errors.New("the id must be lowercase words joined by dots")
	case d.Version == "":
		return errors.New("a version is required")
	case d.Description == "":
		return errors.New("a description is required: the model reads it")
	case utf8.RuneCountInString(d.Description) > MaxDescription:
		return fmt.Errorf("the description is longer than %d characters", MaxDescription)
	case d.Kind != KindQuery && d.Kind != KindAction:
		return errors.New("the kind must be QUERY or ACTION")
	case len(d.Outputs) == 0:
		return errors.New("the outputs are required: the outcome reads them")
	case d.InputSchema == nil:
		return errors.New("an input schema is required")
	case d.Outcome == nil:
		return errors.New("an outcome is required: the Goal's criteria are derived from it")
	}
	if d.Watchable != nil {
		if err := d.Watchable.check(d); err != nil {
			return err
		}
	}
	if err := inputschema.Check(d.InputSchema); err != nil {
		return fmt.Errorf("input schema: %w", err)
	}
	for _, o := range d.Internal {
		if !slices.Contains(d.Outputs, o) {
			return fmt.Errorf("the internal output %q is not an output", o)
		}
		if o == d.Outcome.Field {
			return fmt.Errorf("the output %q that the outcome reads cannot be internal", o)
		}
	}
	for _, o := range d.OwnWords {
		if !slices.Contains(d.Outputs, o) || slices.Contains(d.Internal, o) {
			return fmt.Errorf("the output %q in the person's own words is not an output the person is told", o)
		}
	}
	for _, o := range d.OptionalOutputs {
		if _, typed := d.OutputTypes[o]; typed || !slices.Contains(d.Outputs, o) || o == d.Outcome.Field {
			return fmt.Errorf("the optional output %q is not an output that nothing else rests on", o)
		}
	}
	for _, field := range d.InternalInputs {
		if !inputProperty(d.InputSchema, field) || slices.Contains(requiredFields(d.InputSchema), field) || slices.Contains(d.Askable, field) {
			return fmt.Errorf("the internal input %q is not an optional input that nobody is asked for", field)
		}
	}
	if d.NotifyOnly && d.Kind != KindAction {
		return errors.New("only an ACTION can be notify-only: a QUERY has no effect")
	}
	if d.Lasting != nil {
		if err := checkLasting(d); err != nil {
			return err
		}
	}
	if d.Makes != nil {
		if err := checkMakes(d); err != nil {
			return err
		}
	}
	if d.Refers != nil {
		if err := checkRefers(d); err != nil {
			return err
		}
	}
	if d.Handoff != nil {
		if err := checkHandoff(d); err != nil {
			return err
		}
	}
	if err := checkQuoted(d); err != nil {
		return err
	}
	if err := checkInPlan(d); err != nil {
		return err
	}
	if err := checkSpans(d); err != nil {
		return err
	}
	if err := checkAskable(d); err != nil {
		return err
	}
	if d.News != nil {
		if err := checkNews(d); err != nil {
			return err
		}
	}
	if d.Presents != nil {
		if err := checkPresents(d); err != nil {
			return err
		}
	}
	return checkOutcome(*d.Outcome, d.Outputs)
}

func checkOutcome(o Outcome, outputs []string) error {
	if !slices.Contains(outputs, o.Field) {
		return fmt.Errorf("the outcome reads %q, which is not an output", o.Field)
	}
	switch o.Op {
	case goals.OpEquals:
		if len(o.Value) == 0 || !json.Valid(o.Value) {
			return errors.New("the outcome needs a JSON value to compare with")
		}
	case goals.OpExists:
		if len(o.Value) != 0 {
			return errors.New("an exists outcome takes no value")
		}
	default:
		return fmt.Errorf("the outcome has the unknown operator %q", o.Op)
	}
	return nil
}

// CatalogDigest identifies the content of a list of capabilities, whatever its order. A
// planning call records it, so that what the model was shown can be told apart later.
func CatalogDigest(defs []CapabilityDef) (string, error) {
	sorted := slices.Clone(defs)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	canonical, err := json.Marshal(sorted) // map keys are sorted by the encoder, the list by id
	if err != nil {
		return "", fmt.Errorf("taskplanner: encode the catalog: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// checkSupersedes checks the declarations of a registry as a whole: the superseded capability is in it and is not the declaring one, the field is
// an input of the declaring capability and an output of the superseded one, and the declarations hold no cycle.
func checkSupersedes(byID map[string]CapabilityDef) error {
	for id, d := range byID {
		for _, s := range d.Supersedes {
			target, ok := byID[s.Capability]
			switch {
			case !ok:
				return fmt.Errorf("taskplanner: capability %q supersedes %q, which is not in the registry", id, s.Capability)
			case s.Capability == id:
				return fmt.Errorf("taskplanner: capability %q supersedes itself", id)
			case s.Field == "":
				return fmt.Errorf("taskplanner: capability %q supersedes %q without the field that names the resource", id, s.Capability)
			case len(s.Reference) > 0 && inputProperty(d.InputSchema, s.Field):
				return fmt.Errorf("taskplanner: capability %q names %q by reference, so %q must not be an input the model can write", id, s.Capability, s.Field)
			case len(s.Reference) == 0 && !inputProperty(d.InputSchema, s.Field):
				return fmt.Errorf("taskplanner: capability %q supersedes %q on %q, which is not an input of %q", id, s.Capability, s.Field, id)
			case !slices.Contains(target.Outputs, s.Field):
				return fmt.Errorf("taskplanner: capability %q supersedes %q on %q, which is not an output of %q", id, s.Capability, s.Field, s.Capability)
			}
			for _, ref := range s.Reference {
				if !inputProperty(d.InputSchema, ref) || !inputProperty(target.InputSchema, ref) {
					return fmt.Errorf("taskplanner: capability %q names %q by %q, which is not an input of both", id, s.Capability, ref)
				}
			}
		}
	}
	// A cycle: following the declarations from a capability leads back to it.
	for id := range byID {
		seen := map[string]bool{}
		stack := []string{id}
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, s := range byID[cur].Supersedes {
				if s.Capability == id {
					return fmt.Errorf("taskplanner: the supersede declarations of %q form a cycle", id)
				}
				if !seen[s.Capability] {
					seen[s.Capability] = true
					stack = append(stack, s.Capability)
				}
			}
		}
	}
	return nil
}

func inputProperty(schema map[string]any, name string) bool {
	props, _ := schema["properties"].(map[string]any)
	_, ok := props[name]
	return ok
}

// Superseders lists the capabilities of a catalog that declare they supersede the capability id, sorted by id.
func Superseders(cat Catalog, id string) []CapabilityDef {
	var out []CapabilityDef
	for _, d := range cat.List() {
		for _, s := range d.Supersedes {
			if s.Capability == id {
				out = append(out, d)
				break
			}
		}
	}
	return out
}

// checkSpans refuses a span that names an output the capability does not have, one that is internal (the person is told about it), or
// one that does not say where its start and its end are.
func checkSpans(d CapabilityDef) error {
	for out, sp := range d.Spans {
		switch {
		case !slices.Contains(d.Outputs, out):
			return fmt.Errorf("the span %q is not an output", out)
		case slices.Contains(d.Internal, out):
			return fmt.Errorf("the span %q is internal, but the person is told about it", out)
		case sp.Start == "" || sp.Start == sp.End:
			return fmt.Errorf("the span %q needs a start, and an end apart from it or none", out)
		}
	}
	return nil
}

// maxNewsKey bounds the members that make an entry the same.
const maxNewsKey = 12

// checkNews refuses news of an output the capability does not have or that is internal (the person is told about it), and news without
// the members that make an entry the same.
func checkNews(d CapabilityDef) error {
	if len(d.News.Outputs) == 0 || len(d.News.Key) == 0 || len(d.News.Key) > maxNewsKey {
		return fmt.Errorf("news needs outputs and between 1 and %d members that make an entry the same", maxNewsKey)
	}
	for _, out := range d.News.Outputs {
		switch {
		case !slices.Contains(d.Outputs, out):
			return fmt.Errorf("the news %q is not an output", out)
		case slices.Contains(d.Internal, out):
			return fmt.Errorf("the news %q is internal, but the person is told about it", out)
		}
	}
	for _, k := range d.News.Key {
		if strings.TrimSpace(k) == "" {
			return errors.New("a member that makes an entry the same has no name")
		}
	}
	return nil
}

// WidgetIcons are the icons a presentation may use: names of the A2UI basic catalog's Icon.
var WidgetIcons = []string{"check", "close", "pause", "play", "stop", "event", "error", "warning", "info", "star"}

// maxPresentedDetails and maxPresentedIcons bound what one presentation names.
const (
	maxPresentedDetails = 8
	maxPresentedIcons   = 16
)

// checkPresents refuses a presentation of an unknown widget, one that reads an output the capability does not have or one that is internal
// (the person is shown it), and one that names no member to show.
func checkPresents(d CapabilityDef) error {
	p := d.Presents
	switch {
	case p.Widget != WidgetList && p.Widget != WidgetTable:
		return fmt.Errorf("the widget %q is none of %s and %s", p.Widget, WidgetList, WidgetTable)
	case !slices.Contains(d.Outputs, p.From):
		return fmt.Errorf("the widget shows %q, which is not an output", p.From)
	case slices.Contains(d.Internal, p.From):
		return fmt.Errorf("the widget shows %q, which is internal", p.From)
	case p.Refs != "" && !slices.Contains(d.Internal, p.Refs):
		return fmt.Errorf("the identifiers of the items, %q, are not an internal output", p.Refs)
	case p.Widget == WidgetList && p.Title == "":
		return errors.New("a list widget needs a title")
	case p.Widget == WidgetTable && (len(p.Details) == 0 || p.Title != "" || p.Status != ""):
		return errors.New("a table widget names its columns in details, and no title or status")
	case len(p.Icons) > 0 && p.Status == "":
		return errors.New("icons need the status they are picked by")
	case len(p.Details) > maxPresentedDetails || len(p.Icons) > maxPresentedIcons:
		return fmt.Errorf("at most %d details and %d icons", maxPresentedDetails, maxPresentedIcons)
	case !protocol.ValidSurfaceID(p.SurfaceID(d.ID)):
		return fmt.Errorf("the capability's id makes no surface id: %q", p.SurfaceID(d.ID))
	}
	if err := checkActionShapes(p); err != nil {
		return err
	}
	for value, icon := range p.Icons {
		if value == "" {
			return errors.New("an icon is picked by a status that is not empty")
		}
		if !slices.Contains(WidgetIcons, icon) {
			return fmt.Errorf("the icon %q for %q is none of %v", icon, value, WidgetIcons)
		}
	}
	return nil
}

// widgetActionID is the form of a widget action's id: the button of item n is <id>-r<n>, an action id of the protocol.
var widgetActionID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,15}$`)

// maxWidgetActions bounds the buttons of one item.
const maxWidgetActions = 3

// checkActionShapes refuses actions of anything but a list, more than maxWidgetActions, an id twice or of the wrong form, an icon of no
// catalog, an action with no input or with a member of no path, and a When without the Status it is picked by.
func checkActionShapes(p *Presentation) error {
	if len(p.Actions) == 0 {
		return nil
	}
	if p.Widget != WidgetList {
		return errors.New("only the items of a list have buttons")
	}
	if len(p.Actions) > maxWidgetActions {
		return fmt.Errorf("at most %d actions", maxWidgetActions)
	}
	seen := map[string]bool{}
	for _, a := range p.Actions {
		switch {
		case !widgetActionID.MatchString(a.ID) || seen[a.ID]:
			return fmt.Errorf("the action id %q is used twice or is not lower case letters, digits and _", a.ID)
		case !slices.Contains(WidgetIcons, a.Icon):
			return fmt.Errorf("the icon %q of the action %s is none of %v", a.Icon, a.ID, WidgetIcons)
		case a.Capability == "" || len(a.Input) == 0 && a.Ref == "":
			return fmt.Errorf("the action %s names no capability or makes no input", a.ID)
		case a.Ref != "" && (p.Refs == "" || a.Input[a.Ref] != ""):
			return fmt.Errorf("the action %s takes an identifier the widget does not have, or makes the same input from a member", a.ID)
		case len(a.When) > 0 && p.Status == "":
			return fmt.Errorf("the action %s is picked by a status the widget does not name", a.ID)
		case slices.Contains(a.When, ""):
			return fmt.Errorf("the action %s is offered for an empty status", a.ID)
		}
		for field, path := range a.Input {
			if field == "" || path == "" {
				return fmt.Errorf("the action %s makes an input field from nothing", a.ID)
			}
		}
		seen[a.ID] = true
	}
	return nil
}

// checkWidgetActions refuses an action whose capability is in the registry but takes none of the inputs the action makes, or is the
// capability that presents the widget. An action whose capability is not in this registry is checked where it is: a catalog of a part
// of the capabilities has no button for what it leaves out.
func checkWidgetActions(byID map[string]CapabilityDef) error {
	for _, d := range byID {
		if d.Presents == nil {
			continue
		}
		for _, a := range d.Presents.Actions {
			if a.Capability == d.ID {
				return fmt.Errorf("taskplanner: capability %q: the action %s does what the widget reads", d.ID, a.ID)
			}
			target, ok := byID[a.Capability]
			if !ok {
				continue
			}
			if target.Outcome == nil {
				return fmt.Errorf("taskplanner: capability %q: the action %s calls %s, which promises no outcome a press could be checked by", d.ID, a.ID, a.Capability)
			}
			props, _ := target.InputSchema["properties"].(map[string]any)
			for field := range a.Input {
				if _, ok := props[field]; !ok {
					return fmt.Errorf("taskplanner: capability %q: the action %s makes the input %q, which %s does not take", d.ID, a.ID, field, a.Capability)
				}
			}
			if a.Ref != "" && !slices.Contains(target.InternalInputs, a.Ref) {
				return fmt.Errorf("taskplanner: capability %q: the action %s gives an identifier as %q, which is no internal input of %s", d.ID, a.ID, a.Ref, a.Capability)
			}
			for field := range a.Input {
				if slices.Contains(target.InternalInputs, field) {
					return fmt.Errorf("taskplanner: capability %q: the action %s fills the internal input %q of %s from a member that is shown", d.ID, a.ID, field, a.Capability)
				}
			}
			required, _ := target.InputSchema["required"].([]any)
			for _, field := range required {
				if name, _ := field.(string); a.Input[name] == "" {
					return fmt.Errorf("taskplanner: capability %q: the action %s does not make the input %v, which %s needs", d.ID, a.ID, field, a.Capability)
				}
			}
		}
	}
	return nil
}

// checkAskable holds the askable fields to optional inputs of the capability, each named once. A required field is asked anyway, and a
// capability that hands over is asked nothing before it is reached.
func checkAskable(d CapabilityDef) error {
	if len(d.Askable) == 0 {
		return nil
	}
	if d.Handoff != nil {
		return errors.New("a capability that hands over has no askable inputs: what it needs is asked when it is reached")
	}
	props, _ := d.InputSchema["properties"].(map[string]any)
	required, references := requiredFields(d.InputSchema), ReferenceFields(d)
	seen := map[string]bool{}
	for _, f := range d.Askable {
		switch {
		case props[f] == nil:
			return fmt.Errorf("the askable input %q is not an input", f)
		case slices.Contains(references, f):
			return fmt.Errorf("the askable input %q names a booking made earlier, which is never asked", f)
		case d.InputTypes[f].Type != "" && !d.InputTypes[f].FromPerson:
			return fmt.Errorf("the askable input %q is produced by another step, not given by the person", f)
		case slices.Contains(required, f):
			return fmt.Errorf("the askable input %q is required, and asked anyway", f)
		case seen[f]:
			return fmt.Errorf("the askable input %q is named twice", f)
		}
		seen[f] = true
	}
	return nil
}
