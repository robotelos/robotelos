// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
)

// The proposals that code writes instead of the model: the plan of a button's press, and the step that reads a widget again (ADR 0054,
// decisions 5 and 6). They are admitted like any other proposal (Admit), which checks their inputs against the capabilities' contracts.

// The keys of the steps of a press's plan, and the prefixes of their facts.
const (
	PressStep = "press"
	// RefreshStep is the step that reads a widget again. Nobody asked for it: it may be left out of a plan that is refused with it.
	RefreshStep = "show_again"
)

// Press is what a button does: a capability with an input made from its item, whose title names the goal.
type Press struct {
	Capability string
	Input      json.RawMessage
	Title      string
}

// WidgetSource is a widget that can be read again: the call that read it, and the capabilities its buttons use.
type WidgetSource struct {
	Capability string
	Input      json.RawMessage
	Buttons    []string
}

// ProposePress is the plan of a press: one step, the button's capability, whose outcome is the goal's only criterion, and then the step
// that reads the widget again, when shown names one. ok is false when the catalogue does not have the button's capability.
func ProposePress(cat Catalog, b Press, shown *WidgetSource) (p Proposal, ok bool) {
	def, ok := cat.Lookup(b.Capability)
	if !ok || def.Outcome == nil {
		return Proposal{}, false
	}
	p.PlanFormat, p.Intent = Format, "GOAL"
	p.Goal.Statement = clip(b.Title, maxStatement)
	fact := PressStep + "." + def.Outcome.Field
	p.Goal.SuccessCriteria = []goals.Criterion{{Key: "done", Fact: fact, Op: def.Outcome.Op, Value: def.Outcome.Value}}
	// Only the field the outcome reads is recorded: it is in every result that reaches the outcome, and an output that a result may leave
	// out would make the step's result unreadable.
	p.Steps = []ProposedStep{{Key: PressStep, Capability: b.Capability, Input: b.Input, DependsOn: []string{}, Produces: map[string]string{fact: def.Outcome.Field}}}
	if shown != nil {
		if step, ok := readAgain(cat, *shown, RefreshStep, []string{PressStep}); ok {
			p.Steps = append(p.Steps, step)
		}
	}
	return p, true
}

// ReadingAgain is the plan with the step that reads one widget again: the first of shown whose buttons do what a step of the plan does and
// that the plan does not read after that. The plan keeps its steps, and gets one only while it has room for it.
func (p Proposal) ReadingAgain(cat Catalog, shown []WidgetSource) Proposal {
	return p.readingAgain(cat, shown, RefreshStep, MaxPlanSteps)
}

// ReadingAgainRevised is ReadingAgain for the plan of a revision, which has room for MaxRevisedSteps. The step gets a key of its own in every
// revision: with the key of an earlier plan it would find the Operation of that step, which was done before the change or was cancelled.
func (p Proposal) ReadingAgainRevised(cat Catalog, shown []WidgetSource, revision int) Proposal {
	return p.readingAgain(cat, shown, RefreshStep+"_"+strconv.Itoa(revision), MaxRevisedSteps)
}

func (p Proposal) readingAgain(cat Catalog, shown []WidgetSource, key string, room int) Proposal {
	if len(p.Steps) >= room {
		return p
	}
	last := map[string]int{} // the place of the last step of a capability
	for i, s := range p.Steps {
		if s.Key == key {
			return p
		}
		last[s.Capability] = i
	}
	for _, w := range shown {
		var after []string
		changed := -1
		for i, s := range p.Steps {
			if slices.Contains(w.Buttons, s.Capability) {
				after, changed = append(after, s.Key), i
			}
		}
		if read, ok := last[w.Capability]; len(after) == 0 || (ok && read > changed) {
			continue
		}
		slices.Sort(after)
		if step, ok := readAgain(cat, w, key, after); ok {
			p.Steps = append(slices.Clone(p.Steps), step)
		}
		return p
	}
	return p
}

// WithoutReadingAgain is the plan without the step that reads a widget again, and whether it had one.
func (p Proposal) WithoutReadingAgain() (Proposal, bool) {
	n := len(p.Steps)
	if n < 2 || !isRefresh(p.Steps[n-1].Key) {
		return p, false
	}
	p.Steps = p.Steps[:n-1]
	return p, true
}

// isRefresh says that a step with this key reads a widget again (RefreshStep, with a number in a revision).
func isRefresh(key string) bool {
	return key == RefreshStep || strings.HasPrefix(key, RefreshStep+"_")
}

// readAgain is the step that reads the widget w again after the steps after: its presented output, under a fact of its own. The step is
// left out when the catalogue no longer has the capability.
func readAgain(cat Catalog, w WidgetSource, key string, after []string) (ProposedStep, bool) {
	def, ok := cat.Lookup(w.Capability)
	if !ok || def.Presents == nil {
		return ProposedStep{}, false
	}
	return ProposedStep{
		Key: key, Capability: w.Capability, Input: w.Input, DependsOn: after,
		Produces: map[string]string{key + "." + def.Presents.From: def.Presents.From},
	}, true
}

// clip is s cut to at most n bytes, at the end of a character.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimSpace(s[:n])
}
