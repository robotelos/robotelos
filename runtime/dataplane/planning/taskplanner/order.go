// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
	"strings"
)

// orderBranches puts the branches of every set of alternatives in the order in which the person named them: the branch whose words come
// first in the request is tried first ("on Friday, or on Saturday if Friday is not possible" tries Friday first, whatever the model
// listed first). It reads no word of any language; it only finds the words the model quoted in the request
// (design-planner-fallback-ordering.md, point 1).
//
// A set is ordered only when all of these hold, and otherwise keeps the model's order and is returned in kept:
//   - every branch is a step of the answer, once, and all of them call the same capability;
//   - exactly one input field differs between the branches, it is in every branch, and no two branches hold the same value in it;
//   - each branch quotes words for that field (FieldSource.Quote) that are in the request as whole words, compared the way quoteIsIn
//     compares (wordsOf), first occurrence;
//   - the quotes are all different and none holds another;
//   - no other quoted field of the answer quotes the same words as a branch quote, or words that hold it or that it holds, compared as
//     whole words. Only the set's own (branch, telling field) pairs are left out: the same field on a step outside the set, any other
//     field of a branch, and the telling fields of other sets all count ("Remind me at 18:00 to leave, and book a table at 19:00, or at
//     18:00 if 19:00 is full": the reminder quotes "at 18:00" too, so the first 18:00 of the request is not the branch's);
//   - at most one branch quote stands more than once in the request: when two or more repeat, their first mentions do not say which
//     was named first. A single repeated quote still orders ("on Friday, or on Saturday if Friday is not possible").
//
// Known limit: when only one quote repeats and no field quotes its earlier mention ("Remind me to leave at 18:00. Book a table at
// 19:00, or otherwise 18:00" with no quoted reminder time), the earlier mention decides, and 18:00 is tried first.
//
// Only the order of the branches changes: the steps, their keys and their order stay, and nothing of p is changed in place. The words of
// the goal statement are the model's and do not count. A value is never looked for in the request: no quote, no order.
func orderBranches(p PlanAnswer, request string) (PlanAnswer, []string) {
	if len(p.Alternatives) == 0 {
		return p, nil
	}
	steps := map[string]AnswerStep{}
	for _, s := range p.Steps {
		if _, seen := steps[s.Key]; !seen {
			steps[s.Key] = s
		}
	}
	text := " " + wordsOf(request) + " "
	var quoted []quotedField
	for _, s := range p.Steps {
		for f, src := range s.Provenance {
			if q := wordsOf(src.Quote); q != "" {
				quoted = append(quoted, quotedField{step: s.Key, field: f, words: q})
			}
		}
	}
	out := p
	out.Alternatives = make([]AnswerAlternative, len(p.Alternatives))
	var kept []string
	for i, a := range p.Alternatives {
		out.Alternatives[i] = AnswerAlternative{Key: a.Key, Branches: slices.Clone(a.Branches)}
		if order, ok := orderOfSet(a.Branches, steps, text, quoted); ok {
			out.Alternatives[i].Branches = order
			continue
		}
		kept = append(kept, a.Key)
	}
	return out, kept
}

// orderOfSet is the order of the branches by where their quote of the one field that tells them apart stands in text (the request as
// wordsOf writes it, with a space at either end), or false when the words do not decide it. quoted are all quoted fields of the answer.
func orderOfSet(branches []string, steps map[string]AnswerStep, text string, quoted []quotedField) ([]string, bool) {
	if len(branches) < 2 {
		return nil, false
	}
	inputs := make([]map[string]json.RawMessage, len(branches))
	for i, b := range branches {
		s, ok := steps[b]
		if !ok || slices.Index(branches, b) != i || s.Capability != steps[branches[0]].Capability {
			return nil, false
		}
		if json.Unmarshal(s.Input, &inputs[i]) != nil || inputs[i] == nil {
			return nil, false
		}
	}
	field, ok := tellingField(inputs)
	if !ok {
		return nil, false
	}
	quotes := make([]string, len(branches))
	at := map[string]int{}
	for i, b := range branches {
		q := wordsOf(steps[b].Provenance[field].Quote)
		if q == "" {
			return nil, false
		}
		pos := strings.Index(text, " "+q+" ")
		if pos < 0 {
			return nil, false
		}
		for _, other := range quotes[:i] {
			if strings.Contains(q, other) || strings.Contains(other, q) {
				return nil, false
			}
		}
		quotes[i] = q
		at[b] = pos
	}
	repeated := 0
	for _, q := range quotes {
		if wordsCount(text, q) > 1 {
			repeated++
		}
	}
	if repeated > 1 {
		return nil, false
	}
	for _, o := range quoted {
		if o.field == field && slices.Contains(branches, o.step) {
			continue // the set's own (branch, telling field) pair
		}
		for _, q := range quotes {
			if holdsWords(o.words, q) || holdsWords(q, o.words) {
				return nil, false
			}
		}
	}
	order := slices.Clone(branches)
	slices.SortStableFunc(order, func(x, y string) int { return at[x] - at[y] })
	return order, true
}

// quotedField is a field of a step of the answer with the words the model quoted for it, as wordsOf writes them.
type quotedField struct {
	step, field, words string
}

// holdsWords says whether the words a hold the words b as whole words (both as wordsOf writes them): "at 18 00" holds "18 00", but
// "20 00" does not hold "2".
func holdsWords(a, b string) bool {
	return strings.Contains(" "+a+" ", " "+b+" ")
}

// wordsCount is how often the words q stand in text (as wordsOf writes it, with a space at either end) as whole words.
func wordsCount(text, q string) int {
	n := 0
	for i := 0; ; n++ {
		j := strings.Index(text[i:], " "+q+" ")
		if j < 0 {
			return n
		}
		i += j + len(q) + 1 // the space after this mention may begin the next
	}
}

// tellingField is the one input field whose value differs between the branches: it is in every branch, no two branches hold the same
// value in it, and every other field holds one value in all of them.
func tellingField(inputs []map[string]json.RawMessage) (string, bool) {
	fields := map[string]bool{}
	for _, in := range inputs {
		for f := range in {
			fields[f] = true
		}
	}
	found := ""
	for f := range fields {
		values := make([]string, len(inputs))
		present := true
		for i, in := range inputs {
			v, ok := in[f]
			present = present && ok
			values[i] = "\x00absent"
			if ok {
				values[i] = canonicalInput(v)
			}
		}
		distinct := slices.Compact(slices.Sorted(slices.Values(values)))
		switch {
		case len(distinct) == 1:
			continue // the same in every branch
		case found != "" || !present || len(distinct) != len(inputs):
			return "", false // a second field differs, or this one does not tell every branch apart
		}
		found = f
	}
	return found, found != ""
}
