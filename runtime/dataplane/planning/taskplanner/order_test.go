// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// The order in which the branches of a set are tried comes from the person's words: the branch whose quoted words come first in the
// request is tried first (design-planner-fallback-ordering.md, point 1). Only the branches of a set are permuted; the steps keep their
// order and their keys.

const fridayOrSaturday = "Book a table on Friday at 19:00, or on Saturday if Friday is not possible"

// dayBranch is a step of x.book on a day, with the words the model quoted for the day.
func dayBranch(key, date, quote string) string {
	return `{"key":"` + key + `","capability":"x.book","input":{"date":"` + date + `","time":"19:00"},"provenance":{` +
		`"date":{"source":"user","confidence":1,"quote":"` + quote + `"},"time":{"source":"user","confidence":1,"quote":"at 19:00"}}}`
}

// twoDays is an answer with the set table of the two branches in the order given.
func twoDays(first, second string, steps ...string) json.RawMessage {
	body := strings.Join(steps, ",")
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table on Friday or Saturday"},"steps":[` + body +
		`],"alternatives":[{"key":"table","branches":["` + first + `","` + second + `"]}]}`)
}

func orderWhen(t *testing.T, request string) When {
	t.Helper()
	return When{Request: request, Now: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC), Zone: "Europe/Berlin"}
}

func branchesOf(t *testing.T, d Decision) []string {
	t.Helper()
	if len(d.Proposal.Alternatives) != 1 {
		t.Fatalf("one set wanted: %+v", d)
	}
	return d.Proposal.Alternatives[0].Branches
}

func stepKeys(p Proposal) []string {
	var out []string
	for _, s := range p.Steps {
		out = append(out, s.Key)
	}
	return out
}

func TestTheBranchTheRequestNamesFirstIsTriedFirst(t *testing.T) {
	cat := bookCatalogWithDay(t)
	answer := twoDays("sat", "fri", dayBranch("sat", "2026-11-21", "Saturday"), dayBranch("fri", "2026-11-20", "Friday"))
	d := NextPlanningFor([]json.RawMessage{answer}, cat, orderWhen(t, fridayOrSaturday))
	if d.Kind != DecidePlan {
		t.Fatalf("a plan: %+v", d)
	}
	if got := branchesOf(t, d); !reflect.DeepEqual(got, []string{"fri", "sat"}) {
		t.Errorf("Friday is named first, so it is tried first: %v", got)
	}
	if got := stepKeys(d.Proposal); !reflect.DeepEqual(got, []string{"sat", "fri"}) {
		t.Errorf("the steps keep their order and their keys, only the set is permuted: %v", got)
	}
	if len(d.ModelOrder) != 0 {
		t.Errorf("the words decided the order, so it is not marked as the model's: %v", d.ModelOrder)
	}
}

func TestAnOrderTheWordsAgreeWithIsNotMarked(t *testing.T) {
	cat := bookCatalogWithDay(t)
	answer := twoDays("fri", "sat", dayBranch("sat", "2026-11-21", "Saturday"), dayBranch("fri", "2026-11-20", "Friday"))
	d := NextPlanningFor([]json.RawMessage{answer}, cat, orderWhen(t, fridayOrSaturday))
	if got := branchesOf(t, d); !reflect.DeepEqual(got, []string{"fri", "sat"}) || len(d.ModelOrder) != 0 {
		t.Errorf("the model's order is the order of the words: %v, marked %v", got, d.ModelOrder)
	}
}

func TestTheBranchOrderOfARevisionFollowsTheWordsOfTheChange(t *testing.T) {
	cat := bookCatalogWithDay(t)
	answer := twoDays("sat", "fri", dayBranch("sat", "2026-11-21", "Saturday"), dayBranch("fri", "2026-11-20", "Friday"))
	var old Plan
	old.Goal.Statement = "A table"
	d := NextRevisionFor([]json.RawMessage{answer}, cat, orderWhen(t, fridayOrSaturday), old, nil)
	if d.Kind != DecidePlan {
		t.Fatalf("a plan: %+v", d)
	}
	if got := branchesOf(t, d); !reflect.DeepEqual(got, []string{"fri", "sat"}) {
		t.Errorf("a revision is ordered by the same rule: %v", got)
	}
}

// A preference written after the choice it overrules ("X if need be, but I prefer Y") is read wrongly: code reads no word, so the
// branch named first is tried first. This test pins that known limit of the rule; the evaluation measures it with four cases.
func TestKnownLimitAPreferenceSentenceIsOrderedByTheChoiceNamedFirst(t *testing.T) {
	cat := bookCatalogWithDay(t)
	request := "Book a table at 19:00 on Saturday if need be, but I prefer Friday"
	answer := twoDays("fri", "sat", dayBranch("sat", "2026-11-21", "Saturday"), dayBranch("fri", "2026-11-20", "Friday"))
	d := NextPlanningFor([]json.RawMessage{answer}, cat, orderWhen(t, request))
	if d.Kind != DecidePlan {
		t.Fatalf("a plan: %+v", d)
	}
	if got := branchesOf(t, d); !reflect.DeepEqual(got, []string{"sat", "fri"}) {
		t.Errorf("the known limit: the choice named first is tried first, against the preference: %v", got)
	}
}

func TestQuotesThatDoNotDecideKeepTheModelsOrderAndMarkIt(t *testing.T) {
	sat := dayBranch("sat", "2026-11-21", "Saturday")
	timed := func(key, date, quote, at, atQuote string) string {
		return `{"key":"` + key + `","capability":"x.book","input":{"date":"` + date + `","time":"` + at + `"},"provenance":{` +
			`"date":{"source":"user","confidence":1,"quote":"` + quote + `"},"time":{"source":"user","confidence":1,"quote":"` + atQuote + `"}}}`
	}
	for _, tc := range []struct {
		name, request string
		fri           string
	}{
		{"a quote is missing", fridayOrSaturday, dayBranch("fri", "2026-11-20", "")},
		{"a quote is not in the request", fridayOrSaturday, dayBranch("fri", "2026-11-20", "next Friday")},
		{"the quotes are equal", fridayOrSaturday, dayBranch("fri", "2026-11-20", "Saturday")},
		{"one quote holds the other", "Book a table on Saturday at 19:00, or on Saturday evening if not", dayBranch("fri", "2026-11-20", "Saturday evening")},
		{"a quote only inside another word", "Book a table on Fridays at 19:00, or on Saturday if not", dayBranch("fri", "2026-11-20", "Friday")},
		{"two fields tell the branches apart", "Book a table on Friday at 19:00, or on Saturday at 20:00 if not", timed("fri", "2026-11-20", "Friday", "20:00", "at 20:00")},
		{"no field tells them apart", fridayOrSaturday, dayBranch("fri", "2026-11-21", "Friday")},
		{"no request", "", dayBranch("fri", "2026-11-20", "Friday")},
		{"two capabilities", fridayOrSaturday, `{"key":"fri","capability":"y.book","input":{"date":"2026-11-20","time":"19:00"},"provenance":{` +
			`"date":{"source":"user","confidence":1,"quote":"Friday"},"time":{"source":"user","confidence":1,"quote":"at 19:00"}}}`},
	} {
		p, err := DecodeAnswer(twoDays("sat", "fri", sat, tc.fri))
		if err != nil {
			t.Fatal(err)
		}
		got, kept := orderBranches(*p.Plan, tc.request)
		if !reflect.DeepEqual(got.Alternatives[0].Branches, []string{"sat", "fri"}) {
			t.Errorf("%s: the model's order stays: %v", tc.name, got.Alternatives[0].Branches)
		}
		if !reflect.DeepEqual(kept, []string{"table"}) {
			t.Errorf("%s: the set is marked as ordered by the model: %v", tc.name, kept)
		}
	}
}

// The quotes of the goal statement are not the person's words: only the request decides.
func TestTheGoalStatementDoesNotDecideTheOrder(t *testing.T) {
	a, err := DecodeAnswer(twoDays("sat", "fri", dayBranch("sat", "2026-11-21", "Saturday"), dayBranch("fri", "2026-11-20", "Friday")))
	if err != nil {
		t.Fatal(err)
	}
	a.Plan.Goal.Statement = "On Friday, or on Saturday"
	got, kept := orderBranches(*a.Plan, "Book a table at 19:00, either day")
	if !reflect.DeepEqual(got.Alternatives[0].Branches, []string{"sat", "fri"}) || !reflect.DeepEqual(kept, []string{"table"}) {
		t.Errorf("words of the goal statement do not count: %v, marked %v", got.Alternatives, kept)
	}
}

func TestOrderingTheBranchesChangesNothingOfTheCallers(t *testing.T) {
	a, err := DecodeAnswer(twoDays("sat", "fri", dayBranch("sat", "2026-11-21", "Saturday"), dayBranch("fri", "2026-11-20", "Friday")))
	if err != nil {
		t.Fatal(err)
	}
	in := *a.Plan
	steps := slices.Clone(in.Steps)
	got, kept := orderBranches(in, fridayOrSaturday)
	if !reflect.DeepEqual(got.Alternatives[0].Branches, []string{"fri", "sat"}) || len(kept) != 0 {
		t.Fatalf("ordered by the words: %v, marked %v", got.Alternatives, kept)
	}
	if !reflect.DeepEqual(in.Alternatives[0].Branches, []string{"sat", "fri"}) {
		t.Errorf("the caller's set is not changed in place: %v", in.Alternatives[0].Branches)
	}
	if !reflect.DeepEqual(got.Steps, steps) {
		t.Errorf("the steps are not touched")
	}
}

func TestAPlanWithoutASetIsNotMarked(t *testing.T) {
	cat := bookCatalogWithDay(t)
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table"},"steps":[` + dayBranch("fri", "2026-11-20", "Friday") + `]}`)
	d := NextPlanningFor([]json.RawMessage{raw}, cat, orderWhen(t, fridayOrSaturday))
	if d.Kind != DecidePlan || d.ModelOrder != nil {
		t.Errorf("no set, no mark: %+v", d)
	}
}

// A plan that was admitted is not ordered again: the order is decided once, when the answer is judged, and admission keeps it.
func TestAnAdmittedPlanKeepsItsOrder(t *testing.T) {
	cat := bookCatalogWithDay(t)
	a, err := DecodeAnswer(twoDays("sat", "fri", dayBranch("sat", "2026-11-21", "Saturday"), dayBranch("fri", "2026-11-20", "Friday")))
	if err != nil {
		t.Fatal(err)
	}
	p, err := DerivePlan(*a.Plan, cat)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Admit(context.Background(), "acct", p, cat, allowAllPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Alternatives, []Alternative{{Key: "table", Branches: []string{"sat", "fri"}}}) {
		t.Errorf("admission keeps the order it was given: %+v", plan.Alternatives)
	}
	// A revision keeps the set of the running plan as it is: a branch of it took effect. Only the new answer is ordered.
	change := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"And Sunday"},"steps":[` +
		dayBranch("sun", "2026-11-22", "Sunday") + `]}`)
	d := NextRevisionFor([]json.RawMessage{change}, cat, orderWhen(t, "Also a table on Sunday at 19:00"), plan, []string{"sat"})
	if d.Kind != DecidePlan {
		t.Fatalf("a revised plan: %+v", d)
	}
	if !reflect.DeepEqual(d.Revision.Proposal.Alternatives, []ProposedAlternative{{Key: "table", Branches: []string{"sat", "fri"}}}) {
		t.Errorf("a running set is not ordered again: %+v", d.Revision.Proposal.Alternatives)
	}
}

// timedStep is a step of capability at a time, with the words the model quoted for the time; extra is more input, its quote in extraQuote.
func timedStep(key, capability, at, atQuote, extra, extraQuote string) string {
	in, prov := `"time":"`+at+`"`, `"time":{"source":"user","confidence":1,"quote":"`+atQuote+`"}`
	if extra != "" {
		in += `,"` + extra + `":"x"`
		prov += `,"` + extra + `":{"source":"user","confidence":1,"quote":"` + extraQuote + `"}`
	}
	return `{"key":"` + key + `","capability":"` + capability + `","input":{` + in + `},"provenance":{` + prov + `}}`
}

// timedSets is an answer with the given steps and sets, each set written as its branch keys.
func timedSets(t *testing.T, steps []string, sets ...[]string) PlanAnswer {
	t.Helper()
	var alts []string
	for i, s := range sets {
		alts = append(alts, `{"key":"set`+string(rune('a'+i))+`","branches":["`+strings.Join(s, `","`)+`"]}`)
	}
	a, err := DecodeAnswer(json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table"},"steps":[` +
		strings.Join(steps, ",") + `],"alternatives":[` + strings.Join(alts, ",") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	return *a.Plan
}

// The review sentence: the reminder's time is said before the booking's 18:00, so the first 18:00 of the request is not the branch's.
// Another field that quotes the words of a branch keeps the model's order.
func TestAnotherFieldQuotingABranchsWordsKeepsTheModelsOrder(t *testing.T) {
	const request = "Remind me at 18:00 to leave, and book a table at 19:00, or at 18:00 if 19:00 is full"
	b19 := timedStep("b19", "x.book", "19:00", "at 19:00", "", "")
	b18 := timedStep("b18", "x.book", "18:00", "at 18:00", "", "")
	for _, tc := range []struct {
		name    string
		steps   []string
		sets    [][]string
		request string
	}{
		{"a same-named field on a step outside the set", []string{timedStep("remind", "x.remind", "18:00", "at 18:00", "", ""), b19, b18}, [][]string{{"b19", "b18"}}, request},
		{"another field holds the branch's words", []string{timedStep("remind", "x.remind", "18:00", "me at 18:00", "", ""), b19, b18}, [][]string{{"b19", "b18"}}, request},
		{"another field of a branch", []string{timedStep("b19", "x.book", "19:00", "at 19:00", "note", "18:00"), timedStep("b18", "x.book", "18:00", "at 18:00", "note", "18:00")}, [][]string{{"b19", "b18"}}, request},
		{"the telling field of another set", []string{
			timedStep("r18", "x.remind", "18:00", "at 18:00", "", ""), timedStep("r17", "x.remind", "17:00", "at 17:00", "", ""), b19, b18,
		}, [][]string{{"b19", "b18"}, {"r18", "r17"}}, "Remind me at 18:00 or at 17:00 to leave, and book a table at 19:00, or at 18:00 if 19:00 is full"},
	} {
		got, kept := orderBranches(timedSets(t, tc.steps, tc.sets...), tc.request)
		if !reflect.DeepEqual(got.Alternatives[0].Branches, []string{"b19", "b18"}) {
			t.Errorf("%s: the model's order stays: %v", tc.name, got.Alternatives[0].Branches)
		}
		if !slices.Contains(kept, "seta") {
			t.Errorf("%s: the set is marked as ordered by the model: %v", tc.name, kept)
		}
	}
}

// Fields are compared as whole words: a party of 2 is not the 20 of 20:00.
func TestAnotherFieldIsComparedAsWholeWords(t *testing.T) {
	steps := []string{timedStep("b20", "x.book", "20:00", "at 20:00", "party", "2"), timedStep("b21", "x.book", "21:00", "at 21:00", "party", "2")}
	got, kept := orderBranches(timedSets(t, steps, []string{"b20", "b21"}), "Book a table for 2 at 21:00, or at 20:00 if 21:00 is full")
	if !reflect.DeepEqual(got.Alternatives[0].Branches, []string{"b21", "b20"}) || len(kept) != 0 {
		t.Errorf("a party of 2 does not hold 20:00, so the words decide: %v, marked %v", got.Alternatives[0].Branches, kept)
	}
}

// When two or more branch quotes each stand more than once in the request, their first mentions do not say which was named first.
func TestBranchQuotesThatEachRepeatKeepTheModelsOrder(t *testing.T) {
	answer := func() PlanAnswer {
		a, err := DecodeAnswer(twoDays("sat", "fri", dayBranch("sat", "2026-11-21", "Saturday"), dayBranch("fri", "2026-11-20", "Friday")))
		if err != nil {
			t.Fatal(err)
		}
		return *a.Plan
	}
	got, kept := orderBranches(answer(), "Friday or Saturday, both work: book a table at 19:00 on Saturday, or on Friday if Saturday is full")
	if !reflect.DeepEqual(got.Alternatives[0].Branches, []string{"sat", "fri"}) || !reflect.DeepEqual(kept, []string{"table"}) {
		t.Errorf("both quotes repeat, so the model's order stays: %v, marked %v", got.Alternatives[0].Branches, kept)
	}
	got, kept = orderBranches(answer(), fridayOrSaturday)
	if !reflect.DeepEqual(got.Alternatives[0].Branches, []string{"fri", "sat"}) || len(kept) != 0 {
		t.Errorf("only Friday repeats, so the words still decide: %v, marked %v", got.Alternatives[0].Branches, kept)
	}
}

// A known limit: when only one branch quote repeats and no field quotes its earlier mention, the earlier mention decides. Here the
// reminder's 18:00 comes first, so 18:00 is tried before the 19:00 the person wants first.
func TestKnownLimitOneRepeatedQuoteNoFieldQuotesIsOrderedByItsEarlierMention(t *testing.T) {
	steps := []string{timedStep("b19", "x.book", "19:00", "at 19:00", "", ""), timedStep("b18", "x.book", "18:00", "18:00", "", "")}
	got, kept := orderBranches(timedSets(t, steps, []string{"b19", "b18"}), "Remind me to leave at 18:00. Book a table at 19:00, or otherwise 18:00")
	if !reflect.DeepEqual(got.Alternatives[0].Branches, []string{"b18", "b19"}) || len(kept) != 0 {
		t.Errorf("the known limit: the earlier mention of 18:00 decides: %v, marked %v", got.Alternatives[0].Branches, kept)
	}
}

// The request of a fact-change revision is written by code from the change, not said by the person: it does not decide the order.
func TestAFactChangeRevisionKeepsTheModelsOrder(t *testing.T) {
	cat := bookCatalogWithDay(t)
	answer := twoDays("sat", "fri", dayBranch("sat", "2026-11-21", "Saturday"), dayBranch("fri", "2026-11-20", "Friday"))
	var old Plan
	old.Goal.Statement = "A table"
	d := NextFactRevision([]json.RawMessage{answer}, cat, orderWhen(t, fridayOrSaturday), old, nil, nil)
	if d.Kind != DecidePlan {
		t.Fatalf("a plan: %+v", d)
	}
	if got := d.Revision.Proposal.Alternatives; len(got) != 1 || !reflect.DeepEqual(got[0].Branches, []string{"sat", "fri"}) {
		t.Errorf("the words of a fact change do not order the branches: %+v", got)
	}
	if !reflect.DeepEqual(d.ModelOrder, []string{"table"}) {
		t.Errorf("the set is marked as ordered by the model: %v", d.ModelOrder)
	}
}
