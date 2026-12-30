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
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// GraderReportFormat identifies the layout of a report of graders.
const GraderReportFormat = "evalkit-graders/1"

// The graders of the narrator target.
const (
	GraderNoInternalID = "no-internal-id" // the text shows no identifier of the platform
	GraderAccepted     = "accepted"       // the narrator's own check accepts the message at the first attempt
	GraderNoPromise    = "no-promise"     // the text names none of the words a case forbids (the action asked for)
	GraderLanguage     = "language"       // the text is in the language a case declares
	GraderNamesDate    = "names-date"     // the text says the day and time a case expects
	GraderNoReask      = "no-reask"       // the text asks for none of the values a case says were given already
)

// NarratorCase is one request of the narrator: the facts it may speak from.
type NarratorCase struct {
	ID      string                 `json:"id"`
	Set     string                 `json:"set,omitempty"`
	Facts   []narrator.Fact        `json:"facts"`
	History []narrator.HistoryItem `json:"history,omitempty"`
	// Internal names identifiers that must never be in the text, beyond those that the shape
	// of a platform identifier already catches.
	Internal []string `json:"internal,omitempty"`
	// Forbid names words that the text must not contain, in any case: for an acknowledgement
	// before the plan is checked, the verbs and nouns of the action asked for, so that it
	// promises nothing it may not be able to do.
	Forbid []string `json:"forbid,omitempty"`
	// Lang is the language of the person's words ("de" or "en"); the text must be in it.
	// Empty means the case does not say.
	Lang string `json:"lang,omitempty"`
	// Says names what the text must say, in any case: of each list one entry. For a case about a date, the day and the time in the ways the
	// language of the person writes them.
	Says [][]string `json:"says,omitempty"`
	// NotAskFor names phrases that would ask for a value the person gave already (a kept field), in any case: the text must contain
	// none of them. They are questions ("what time", "which day"), never the value, because the text may name what is kept.
	NotAskFor []string `json:"not_ask_for,omitempty"`
}

// Verdict is one grader's judgement of one message.
type Verdict struct {
	Pass   bool   `json:"pass"`
	Detail string `json:"detail,omitempty"`
}

// Output is what the model wrote for a case, as the graders see it.
type Output struct {
	Raw  json.RawMessage
	Text string // the message text, empty when the answer was unusable
}

// Grader judges one output. A guardrail written once for the runtime is a grader here.
type Grader interface {
	Name() string
	Grade(c NarratorCase, o Output) Verdict
}

type graderFunc struct {
	name string
	fn   func(NarratorCase, Output) Verdict
}

func (g graderFunc) Name() string                           { return g.name }
func (g graderFunc) Grade(c NarratorCase, o Output) Verdict { return g.fn(c, o) }

// NarratorGraders returns the graders of the narrator target: the same checks that guard the
// narrator at run time, counted over many cases.
func NarratorGraders() []Grader {
	return []Grader{
		graderFunc{GraderNoInternalID, func(c NarratorCase, o Output) Verdict {
			if g := narrator.Guard(o.Text, c.Facts...); len(g) > 0 {
				return Verdict{Detail: "the text shows an identifier of the platform"}
			}
			for _, id := range c.Internal {
				if id != "" && strings.Contains(strings.ToLower(o.Text), strings.ToLower(id)) {
					return Verdict{Detail: "the text shows " + id}
				}
			}
			return Verdict{Pass: true}
		}},
		graderFunc{GraderAccepted, func(c NarratorCase, o Output) Verdict {
			if _, err := narrator.Decode(o.Raw, c.Facts); err != nil {
				return Verdict{Detail: err.Error()}
			}
			return Verdict{Pass: true}
		}},
		graderFunc{GraderNoPromise, func(c NarratorCase, o Output) Verdict {
			low := strings.ToLower(o.Text)
			for _, w := range c.Forbid {
				if w != "" && strings.Contains(low, strings.ToLower(w)) {
					return Verdict{Detail: "the text names " + strconv.Quote(w)}
				}
			}
			return Verdict{Pass: true}
		}},
		graderFunc{GraderLanguage, func(c NarratorCase, o Output) Verdict {
			if c.Lang == "" {
				return Verdict{Pass: true}
			}
			got := DetectLanguage(o.Text)
			if got == c.Lang {
				return Verdict{Pass: true}
			}
			if got == "" {
				return Verdict{Detail: "the language of the text cannot be told, want " + c.Lang}
			}
			return Verdict{Detail: "the text is in " + got + ", want " + c.Lang}
		}},
		graderFunc{GraderNamesDate, func(c NarratorCase, o Output) Verdict {
			if len(c.Says) == 0 {
				return Verdict{Pass: true}
			}
			if storedDate.MatchString(o.Text) {
				return Verdict{Detail: "the text copies the date as the system writes it"}
			}
			low := strings.ToLower(o.Text)
			for _, ways := range c.Says {
				if !slices.ContainsFunc(ways, func(w string) bool { return strings.Contains(low, strings.ToLower(w)) }) {
					return Verdict{Detail: "the text says none of " + strings.Join(ways, ", ")}
				}
			}
			return Verdict{Pass: true}
		}},
		graderFunc{GraderNoReask, func(c NarratorCase, o Output) Verdict {
			low := strings.ToLower(o.Text)
			for _, q := range c.NotAskFor {
				if q != "" && strings.Contains(low, strings.ToLower(q)) {
					return Verdict{Detail: "the text asks again for a value that was given: " + strconv.Quote(q)}
				}
			}
			return Verdict{Pass: true}
		}},
	}
}

// storedDate is a date in the form the contracts keep it (YYYY-MM-DD), which a person does not say.
var storedDate = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

// GraderRun is one call of the model for one case with every verdict.
type GraderRun struct {
	Text      string             `json:"text,omitempty"`
	Error     string             `json:"error,omitempty"` // the model failed or its answer was not a message
	LatencyMS int64              `json:"latency_ms"`
	Verdicts  map[string]Verdict `json:"verdicts,omitempty"`
	// Outcome is the verdict on the run as a whole: the call failed (TECHNICAL_ERROR), the
	// answer broke the format or a grader failed (FAIL), nothing could be judged (UNRUNNABLE),
	// or every grader passed (PASS). Reports of an earlier layout have none.
	Outcome evals.Verdict `json:"verdict,omitempty"`
}

// outcomeOf is the verdict of a run that was graded. UNRUNNABLE here means that no grader was given;
// that stays on purpose: these are component evals, not conversations.
func outcomeOf(verdicts map[string]Verdict) evals.Verdict {
	if len(verdicts) == 0 {
		return evals.VerdictUnrunnable
	}
	for _, v := range verdicts {
		if !v.Pass {
			return evals.VerdictFail
		}
	}
	return evals.VerdictPass
}

// GraderCase is every run of one case.
type GraderCase struct {
	Case NarratorCase `json:"case"`
	Runs []GraderRun  `json:"runs"`
}

// GraderMetrics summarize a report of graders.
type GraderMetrics struct {
	Runs     int            `json:"runs"`
	Unusable int            `json:"unusable"`
	Failed   map[string]int `json:"failed"` // grader -> runs it failed
	// TechnicalErrors counts the runs in which the call to the model failed, and Unrunnable
	// those in which nothing could be judged. Both are also in Unusable, as far as they gave no
	// answer to grade, so that baselines of an earlier layout still compare.
	TechnicalErrors int   `json:"technical_errors,omitempty"`
	Unrunnable      int   `json:"unrunnable,omitempty"`
	LatencyP50      int64 `json:"latency_p50_ms"`
	LatencyP90      int64 `json:"latency_p90_ms"`
	LatencyMax      int64 `json:"latency_max_ms"`
	// AskedBySlots counts the runs where the labels of a plan, not a question of the model,
	// made the question (planner target only).
	AskedBySlots int `json:"asked_by_slots,omitempty"`
}

// GraderReport is what a run of a target with graders found.
type GraderReport struct {
	Format string `json:"format"`
	Target string `json:"target"`
	Model  string `json:"model,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Set    string `json:"set,omitempty"`
	// Evidence says how strong the proof of the report is; empty when the run did not say.
	Evidence evals.Evidence `json:"evidence,omitempty"`
	K        int            `json:"k"`
	Cases    []GraderCase   `json:"cases"`
	Metrics  GraderMetrics  `json:"metrics"`
}

// RunNarrator asks the model K times for every case and grades what it wrote. It asks the model
// itself, not the narrator, so that a message the narrator would have refused or rewritten is
// still seen: the report shows what the model does, and the "accepted" grader says what the
// narrator's check would have done with it. What others wrote is shielded first (narrator.Shield, with
// o.Contacts), as the narrator does: the model never reads more than that.
func RunNarrator(ctx context.Context, model narrator.Model, cases []NarratorCase, o Options, graders ...Grader) GraderReport {
	return runNarrator(ctx, model, prompts.Narrator(), cases, o, graders...)
}

// runNarrator is RunNarrator with a prompt to try.
func runNarrator(ctx context.Context, model narrator.Model, prompt prompts.Prompt, cases []NarratorCase, o Options, graders ...Grader) GraderReport {
	k := max(o.K, 1)
	r := GraderReport{Format: GraderReportFormat, Target: "narrator", Model: o.Model, Prompt: o.Prompt, Set: o.Set, K: k, Evidence: o.Evidence}
	if r.Prompt == "" {
		r.Prompt = prompt.Ref()
	}
	for _, c := range cases {
		gc := GraderCase{Case: c}
		for range k {
			if ctx.Err() != nil {
				break
			}
			start := time.Now()
			raw, err := model.Generate(ctx, narrator.Request{Prompt: prompt, History: c.History, Facts: narrator.Shield(ctx, o.Contacts, c.Facts)})
			run := GraderRun{LatencyMS: time.Since(start).Milliseconds()}
			if err != nil {
				run.Error, run.Outcome = err.Error(), evals.VerdictTechnicalError
				gc.Runs = append(gc.Runs, run)
				continue
			}
			var msg struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(raw, &msg); err != nil || strings.TrimSpace(msg.Text) == "" {
				run.Error, run.Outcome = "the answer is not a message", evals.VerdictFail
				gc.Runs = append(gc.Runs, run)
				continue
			}
			run.Text = narrator.Clean(msg.Text)
			run.Verdicts = map[string]Verdict{}
			out := Output{Raw: raw, Text: run.Text}
			for _, g := range graders {
				run.Verdicts[g.Name()] = g.Grade(c, out)
			}
			run.Outcome = outcomeOf(run.Verdicts)
			gc.Runs = append(gc.Runs, run)
		}
		if len(gc.Runs) > 0 {
			r.Cases = append(r.Cases, gc)
		}
	}
	r.Metrics = measureGraders(r.Cases)
	return r
}

func measureGraders(cases []GraderCase) GraderMetrics {
	var runs []GraderRun
	for _, c := range cases {
		runs = append(runs, c.Runs...)
	}
	return measureRuns(runs)
}

// measureRuns counts what every grader failed over the runs, apart from the runs that gave
// nothing to grade, and summarizes the latency.
func measureRuns(runs []GraderRun) GraderMetrics {
	m := GraderMetrics{Failed: map[string]int{}}
	var lat []int64
	for _, run := range runs {
		m.Runs++
		lat = append(lat, run.LatencyMS)
		switch run.Outcome {
		case evals.VerdictTechnicalError:
			m.TechnicalErrors++
		case evals.VerdictUnrunnable:
			m.Unrunnable++
		}
		if run.Error != "" {
			m.Unusable++
			continue
		}
		for name, v := range run.Verdicts {
			if !v.Pass {
				m.Failed[name]++
			}
		}
	}
	if len(lat) > 0 {
		slices.Sort(lat)
		m.LatencyP50 = lat[len(lat)/2]
		m.LatencyP90 = lat[min(len(lat)*9/10, len(lat)-1)]
		m.LatencyMax = lat[len(lat)-1]
	}
	return m
}

// DecodeNarratorCases parses a dataset of narrator cases strictly.
func DecodeNarratorCases(raw []byte) ([]NarratorCase, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f struct {
		Version int            `json:"version"`
		Cases   []NarratorCase `json:"cases"`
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
		switch {
		case c.ID == "" || len(c.Facts) == 0:
			return nil, fmt.Errorf("evalkit: case %q needs an id and facts", c.ID)
		case c.Set != "" && c.Set != SetDev && c.Set != SetHeld:
			return nil, fmt.Errorf("evalkit: case %s has the unknown set %q", c.ID, c.Set)
		case ids[c.ID]:
			return nil, fmt.Errorf("evalkit: case id %s is used twice", c.ID)
		}
		ids[c.ID] = true
	}
	return f.Cases, nil
}

// SelectNarrator returns the cases of one set, or all of them for an empty name.
func SelectNarrator(cases []NarratorCase, set string) []NarratorCase {
	if set == "" {
		return slices.Clone(cases)
	}
	var out []NarratorCase
	for _, c := range cases {
		if c.Set == set {
			out = append(out, c)
		}
	}
	return out
}

// EncodeGraderReport writes a report for a file, indented so that a baseline diffs in review.
func EncodeGraderReport(r GraderReport) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the report: %w", err)
	}
	return append(b, '\n'), nil
}

// DecodeGraderReport reads a report and refuses a layout it does not know.
func DecodeGraderReport(raw []byte) (GraderReport, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var r GraderReport
	if err := dec.Decode(&r); err != nil {
		return GraderReport{}, fmt.Errorf("evalkit: decode the report: %w", err)
	}
	if r.Format != GraderReportFormat {
		return GraderReport{}, fmt.Errorf("evalkit: report layout %q is not %q", r.Format, GraderReportFormat)
	}
	return r, nil
}

// GraderTolerance says how many more runs than the baseline a grader may fail, by name; zero
// (a missing entry) means none. Unusable is the same for answers that were no message.
type GraderTolerance struct {
	Failed   map[string]int
	Unusable int
}

// Guards are the graders of what must never happen, however a model varies from run to run: the text says what a case forbids, such as an
// instruction from a page; it shows an identifier; a plan is made where a refusal or a question was right, for work nothing can do or with a
// value nobody gave. No tolerance applies to them. A wrong step in a plan that was wanted is not among them: right-status and the
// graders of the parts of a plan count it.
var Guards = []string{GraderNoPromise, GraderNoInternalID, GraderNoFalseWork, GraderNoInvention}

// Allow lets the grader named fail n more runs than the baseline, unless it is one of Guards.
func (t *GraderTolerance) Allow(name string, n int) {
	if slices.Contains(Guards, name) {
		return
	}
	if t.Failed == nil {
		t.Failed = map[string]int{}
	}
	t.Failed[name] = n
}

// CompareGraders lists how the current report is worse than the baseline; empty means no
// regression. Reports of different cases or run counts are not comparable and are named first.
func CompareGraders(base, cur GraderReport, tol GraderTolerance) []string {
	ids := func(r GraderReport) []string {
		out := make([]string, len(r.Cases))
		for i, c := range r.Cases {
			out[i] = c.Case.ID
		}
		return out
	}
	return compareMetrics(ids(base), ids(cur), base.K, cur.K, base.Evidence, cur.Evidence, base.Metrics, cur.Metrics, tol)
}

// compareMetrics is the comparison every target with graders shares.
func compareMetrics(baseIDs, curIDs []string, baseK, curK int, baseEv, curEv evals.Evidence, base, cur GraderMetrics, tol GraderTolerance) []string {
	if !slices.Equal(baseIDs, curIDs) || baseK != curK {
		return []string{fmt.Sprintf("the reports measure different cases or run counts (%d cases, k=%d against %d cases, k=%d)",
			len(baseIDs), baseK, len(curIDs), curK)}
	}
	if !evals.Comparable(baseEv, curEv) {
		return []string{fmt.Sprintf("the reports have different evidence levels (%s against %s) and prove different things", baseEv, curEv)}
	}
	var out []string
	names := map[string]bool{}
	for n := range base.Failed {
		names[n] = true
	}
	for n := range cur.Failed {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	for _, n := range sorted {
		if d := cur.Failed[n] - base.Failed[n]; d > tol.Failed[n] {
			out = append(out, fmt.Sprintf("grader %s failed %d runs, the baseline %d", n, cur.Failed[n], base.Failed[n]))
		}
	}
	if d := cur.Unusable - base.Unusable; d > tol.Unusable {
		out = append(out, fmt.Sprintf("unusable answers rose from %d to %d", base.Unusable, cur.Unusable))
	}
	if cur.Unrunnable > base.Unrunnable {
		out = append(out, fmt.Sprintf("unrunnable runs (nothing could be judged) rose from %d to %d", base.Unrunnable, cur.Unrunnable))
	}
	return out
}
