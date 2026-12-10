// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
)

// NextFactRevision is NextRevisionStale for a revision that a changed fact caused, not the person: the revised plan must still deliver
// every outcome the goal promised and has not durably reached (DroppedOutcomes). An answer that leaves one out goes back to the model
// with a DROPPED_OUTCOME issue on the repair path, within MaxPlanningCalls. Decision.Dropped carries every such issue the answers so far
// raised, so that the engine can stop the run when the revision ends without a plan. A revision the person asked for (NextRevisionStale,
// NextRevisionFor) is never checked: the person may drop part of the goal.
func NextFactRevision(answers []json.RawMessage, cat Catalog, w When, old Plan, kept, stale []string) Decision {
	if len(answers) == 0 {
		return Decision{Kind: DecideStop, Reason: "no answer of the planner to decide on"}
	}
	d := decide(answers, reviseJudge(cat, w, old, kept, stale, true))
	d.Dropped = RaisedDroppedOutcomes(answers, cat, w, old, kept, stale)
	return d
}

// RaisedDroppedOutcomes lists the DROPPED_OUTCOME issues that the answers of a fact-change revision raised, each once, in the order they
// were first raised. It is a pure function of the answers.
func RaisedDroppedOutcomes(answers []json.RawMessage, cat Catalog, w When, old Plan, kept, stale []string) []Issue {
	judgeOne := reviseJudge(cat, w, old, kept, stale, true)
	var out []Issue
	for i, raw := range answers {
		issues, _, err := judgeOne(raw, i > 0)
		if err != nil {
			continue
		}
		for _, is := range issues {
			if is.Code == CodeDroppedOutcome && !slices.Contains(out, is) {
				out = append(out, is)
			}
		}
	}
	return out
}

// outcomeUnit is a step or a set of alternatives that promises one criterion of the goal, with the capabilities of its steps.
type outcomeUnit struct {
	key  string
	caps []string
}

// DroppedOutcomes says which outcomes of the old plan a revision caused by a changed fact leaves out. Demanded are the criteria of the
// old plan whose step (or set) the revision cancels, and those of a stale step: what a stale step promised is no longer true, so it is
// demanded again (a deliberate deviation from issue #292, which exempted them). Only a criterion owner that the revision adds may cover
// a demanded one; a kept step covers only its own outcome and a stale step never covers itself. A new unit covers a demanded one when
// each of its capabilities is one of the demanded unit's capabilities, or has an outcome and shares a non-empty Serves purpose with one
// of them. A set is one unit, and the cover is one to one: a maximum bipartite matching, demanded and added units each in the byte order
// of their keys, so that of two outcomes that compete for one new step the one with the earlier key is covered. The order of the steps
// does not change the result. Each outcome left out is one issue, path "outcomes.<key>", detail its capabilities in order, joined by ",".
func DroppedOutcomes(old Plan, rev Revision, stale []string, cat Catalog) []Issue {
	oldOwner := ownerMap(old.Alternatives)
	ownerOf := func(m map[string]string, k string) string {
		if o, ok := m[k]; ok {
			return o
		}
		return k
	}
	keptOwner, staleOwner := map[string]bool{}, map[string]bool{}
	for _, k := range rev.Kept {
		keptOwner[ownerOf(oldOwner, k)] = true
	}
	for _, k := range stale {
		staleOwner[ownerOf(oldOwner, k)] = true
	}
	var demanded []outcomeUnit
	for _, c := range old.Goal.Criteria {
		if keptOwner[c.Key] && !staleOwner[c.Key] {
			continue
		}
		u := outcomeUnit{key: c.Key}
		for _, s := range old.Steps {
			if ownerOf(oldOwner, s.Key) == c.Key && !slices.Contains(u.caps, s.Capability) {
				u.caps = append(u.caps, s.Capability)
			}
		}
		if len(u.caps) == 0 {
			continue // a criterion that no step of the plan promises cannot be told apart, and is not judged here
		}
		sort.Strings(u.caps)
		demanded = append(demanded, u)
	}
	if len(demanded) == 0 {
		return nil
	}
	sort.Slice(demanded, func(i, j int) bool { return demanded[i].key < demanded[j].key })

	newOwner := ownerMap(rev.Proposal.Alternatives)
	promised := map[string]bool{}
	for _, c := range rev.Proposal.Goal.SuccessCriteria {
		promised[c.Key] = true
	}
	byKey := map[string]*outcomeUnit{}
	for _, s := range rev.Proposal.Steps {
		if !slices.Contains(rev.Added, s.Key) {
			continue
		}
		o := ownerOf(newOwner, s.Key)
		if !promised[o] {
			continue
		}
		u, ok := byKey[o]
		if !ok {
			u = &outcomeUnit{key: o}
			byKey[o] = u
		}
		u.caps = append(u.caps, s.Capability)
	}
	added := make([]outcomeUnit, 0, len(byKey))
	for _, u := range byKey {
		added = append(added, *u)
	}
	sort.Slice(added, func(i, j int) bool { return added[i].key < added[j].key })

	covers := func(a, d outcomeUnit) bool {
		for _, c := range a.caps {
			if !slices.ContainsFunc(d.caps, func(dc string) bool { return capCovers(c, dc, cat) }) {
				return false
			}
		}
		return len(a.caps) > 0
	}
	// Kuhn's augmenting paths: deterministic for the fixed orders above.
	match := make([]int, len(added)) // added -> demanded, or -1
	for i := range match {
		match[i] = -1
	}
	var try func(d int, seen []bool) bool
	try = func(d int, seen []bool) bool {
		for a := range added {
			if seen[a] || !covers(added[a], demanded[d]) {
				continue
			}
			seen[a] = true
			if match[a] < 0 || try(match[a], seen) {
				match[a] = d
				return true
			}
		}
		return false
	}
	var issues []Issue
	for d := range demanded {
		if !try(d, make([]bool, len(added))) {
			issues = append(issues, Issue{Code: CodeDroppedOutcome, Path: "outcomes." + demanded[d].key, Detail: strings.Join(demanded[d].caps, ",")})
		}
	}
	return issues
}

// capCovers says whether a step of capability b can stand for one of capability d: the same capability, or b has an outcome and serves
// a purpose d serves, in the words of the owner of the catalog.
func capCovers(b, d string, cat Catalog) bool {
	if b == d {
		return true
	}
	bd, ok := cat.Lookup(b)
	if !ok || bd.Outcome == nil {
		return false
	}
	dd, ok := cat.Lookup(d)
	if !ok {
		return false
	}
	return slices.ContainsFunc(bd.Serves, func(p string) bool { return p != "" && slices.Contains(dd.Serves, p) })
}

// ownerMap maps each branch of a set to the key of its set.
func ownerMap(alts any) map[string]string {
	out := map[string]string{}
	switch as := alts.(type) {
	case []Alternative:
		for _, a := range as {
			for _, b := range a.Branches {
				out[b] = a.Key
			}
		}
	case []ProposedAlternative:
		for _, a := range as {
			for _, b := range a.Branches {
				out[b] = a.Key
			}
		}
	}
	return out
}
