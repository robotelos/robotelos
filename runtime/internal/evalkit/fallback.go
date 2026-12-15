// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit

import (
	"fmt"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// FallbackClass is why a run of a case that wants a set of alternatives failed.
type FallbackClass string

// The classes, in the order they are tried: a run is in the first that fits.
const (
	// FallbackSetRefused: the planner gave a set back as a fault (a code ALTERNATIVE_*).
	FallbackSetRefused FallbackClass = "set refused"
	// FallbackNoUsablePlan: the repairs ran out and the run ended without a plan.
	FallbackNoUsablePlan FallbackClass = "no usable plan"
	// FallbackWrongOrder: the plan has a wanted set with its branches in another order. For a set whose
	// branches share one capability ("restaurant.reserve|restaurant.reserve") it is seen only when the case
	// names the value of the first branch (PlannerWant.AlternativesFirst) and the first branch does not carry it.
	FallbackWrongOrder FallbackClass = "wrong order"
	// FallbackNoSet: the plan has no set at all, also a plan that became a question of its labels.
	FallbackNoSet FallbackClass = "no set"
	// FallbackOther: none of these, with the text of the run.
	FallbackOther FallbackClass = "other"
)

// FallbackClasses lists the classes in the order they are tried.
var FallbackClasses = []FallbackClass{FallbackSetRefused, FallbackNoUsablePlan, FallbackWrongOrder, FallbackNoSet, FallbackOther}

// codesNotRecorded is what Codes says for a run of several calls that recorded no code: a report from
// before the codes were recorded.
const codesNotRecorded = "not recorded"

// FallbackFailure is one failed run and its class.
type FallbackFailure struct {
	Case     string
	Class    FallbackClass
	ViaSlots bool   // the labels of a plan made the question
	Text     string // what the run did, for the class other
	Calls    int
	// Codes are the feedback codes of the run, joined; "not recorded" for a run of several calls
	// without any, which is a report from before they were recorded.
	Codes string
}

// FallbackGroup is the runs of the class other with one text, apart for the questions the labels made.
type FallbackGroup struct {
	ViaSlots bool
	Text     string
	Runs     int
	Cases    []string // the case of each run, in the order of the report
}

// FallbackSplit is the split of the failed runs of the cases that want a set of alternatives.
type FallbackSplit struct {
	Runs     int // runs of the cases that want a set
	Failed   int // runs with an error or a verdict that does not pass
	Counts   map[FallbackClass]int
	Failures []FallbackFailure
	Other    []FallbackGroup
}

// ClassifyFallback puts every failed run of a case that wants a set of alternatives in exactly one
// class, from the recorded report alone: it calls no model. A run failed when it has an error, a
// verdict of the whole run that is not PASS, or a grader that did not pass.
//
// Only the planner's slot question of a plan (taskplanner.judge) keeps the plan; a question from other
// paths, and every question of a report before PlanSeen, is other, with "not recorded" in its text.
func ClassifyFallback(r PlannerReport) FallbackSplit {
	s := FallbackSplit{Counts: map[FallbackClass]int{}}
	for _, c := range r.Cases {
		if len(c.Case.Want.Alternatives) == 0 {
			continue
		}
		for _, run := range c.Runs {
			s.Runs++
			if !failedRun(run) {
				continue
			}
			s.Failed++
			f := classifyRun(c.Case, run)
			s.Counts[f.Class]++
			s.Failures = append(s.Failures, f)
			if f.Class == FallbackOther {
				s.addOther(f)
			}
		}
	}
	slices.SortStableFunc(s.Other, func(a, b FallbackGroup) int {
		if a.ViaSlots != b.ViaSlots {
			if a.ViaSlots {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Text, b.Text)
	})
	return s
}

func (s *FallbackSplit) addOther(f FallbackFailure) {
	for i := range s.Other {
		if g := &s.Other[i]; g.ViaSlots == f.ViaSlots && g.Text == f.Text {
			g.Runs++
			g.Cases = append(g.Cases, f.Case)
			return
		}
	}
	s.Other = append(s.Other, FallbackGroup{ViaSlots: f.ViaSlots, Text: f.Text, Runs: 1, Cases: []string{f.Case}})
}

func failedRun(run PlannerRun) bool {
	if run.Error != "" || (run.Outcome != "" && run.Outcome != evals.VerdictPass) {
		return true
	}
	for _, v := range run.Verdicts {
		if !v.Pass {
			return true
		}
	}
	return false
}

func classifyRun(c PlannerCase, run PlannerRun) FallbackFailure {
	f := FallbackFailure{Case: c.ID, ViaSlots: run.ViaSlots, Calls: run.Calls, Codes: strings.Join(run.Feedback, ",")}
	if f.Codes == "" && run.Calls > 1 {
		f.Codes = codesNotRecorded
	}
	plan := run.Got == taskplanner.StatusPlan || run.PlanSeen
	sets := run.PlanAlternatives
	if run.Got == taskplanner.StatusPlan {
		sets = run.Alternatives
	}
	switch {
	case slices.ContainsFunc(run.Feedback, func(code string) bool { return strings.HasPrefix(code, "ALTERNATIVE_") }):
		f.Class = FallbackSetRefused
	case run.Error != "" && run.Outcome == evals.VerdictFail:
		f.Class = FallbackNoUsablePlan
	case plan && reordered(c.Want.Alternatives, sets),
		plan && len(sets) > 0 && slices.Equal(sortedCopy(c.Want.Alternatives), sets) && !firstCarries(c.Want, run.AlternativesFirst):
		f.Class = FallbackWrongOrder
	case plan && len(sets) == 0:
		f.Class = FallbackNoSet
	default:
		f.Class, f.Text = FallbackOther, otherText(c, run, plan, sets)
	}
	return f
}

// reordered says whether a set of got has the branches of a wanted set in another order.
func reordered(want, got []string) bool {
	for _, g := range got {
		for _, w := range want {
			if g != w && slices.Equal(sortedCopy(strings.Split(g, "|")), sortedCopy(strings.Split(w, "|"))) {
				return true
			}
		}
	}
	return false
}

// otherText says what a run that fits no class did, so that runs with the same text are grouped.
func otherText(c PlannerCase, run PlannerRun, plan bool, sets []string) string {
	switch {
	case run.Error != "":
		return "unusable: " + run.Error
	case plan:
		what := "a plan"
		if run.Got == taskplanner.StatusClarify {
			what = "a question from the labels of a plan"
		}
		if !slices.Equal(sortedCopy(c.Want.Alternatives), sets) {
			return fmt.Sprintf("%s with the sets %v, not %v", what, sets, sortedCopy(c.Want.Alternatives))
		}
		return fmt.Sprintf("%s with the wanted sets that failed %v", what, failedGraders(run))
	case run.Got == taskplanner.StatusClarify && run.ViaSlots:
		return "a question from the labels of a plan; the plan was not recorded"
	case run.Got == taskplanner.StatusClarify:
		return "a question the model wrote"
	case run.Got == taskplanner.StatusUnsupported:
		return "said it cannot"
	}
	return "no outcome recorded"
}

func failedGraders(run PlannerRun) []string {
	var out []string
	for name, v := range run.Verdicts {
		if !v.Pass {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}
