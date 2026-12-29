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
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// The question which earlier thing a new one is for (taskplanner.RenderRefer) stands between a plan and its first step. It is measured alone,
// on labelled requests over a few lists of things. The engine stores a pick without asking the person only when the model has met the bar
// below (engine.Config.TrustReferences).

// ReferBar is what the model has to meet in the held-out cases with k=3.
type ReferBar struct {
	For                           string // what the bar is for
	MaxWrong, MaxMissed, MinExact float64
}

// EndingBar is the bar for the question which thing is to be cancelled, set before its first run. The person is always shown the thing and
// asked for a yes, so a model below the bar cancels nothing by itself; a capability that cancels goes into the product's catalog only with a
// model that meets it. A wrong thing in the question may be approved by someone who does not read it, a missed one tells the person that
// there is nothing to cancel, and what is left open costs them another sentence.
var EndingBar = ReferBar{"offering a capability that cancels", 0.02, 0.05, 0.85}

// TrustBar is the bar for storing a pick without asking (ReferMaxWrong).
var TrustBar = ReferBar{"storing a pick without asking", ReferMaxWrong, ReferMaxMissed, ReferMinExact}

// The bar for storing a pick without asking, set before the first run: it holds for the held-out cases with k=3. A wrong thing is stored
// and nobody notices, so it is nearly excluded. A missed thing loses the relation without a word. What is left costs a question.
const (
	ReferMaxWrong  = 0.01 // share of the runs that pick a thing that is not meant
	ReferMaxMissed = 0.05 // share of the runs that say none where a thing is meant or may be
	ReferMinExact  = 0.85 // share of the runs that are right
)

// ReferCase is one labelled request.
type ReferCase struct {
	ID         string          `json:"id"`
	Set        string          `json:"set"`
	Want       string          `json:"want"` // a number of the list, taskplanner.ReferNone or taskplanner.ReferUnclear
	List       string          `json:"list"`
	Capability string          `json:"capability"`
	Input      json.RawMessage `json:"input"`
	Say        string          `json:"say"`
	Offered    []int           `json:"offered,omitempty"` // what the person was asked about, when Say holds the answer
}

// ReferData is a dataset: the cases, and the lists of things that they name.
type ReferData struct {
	Version int                                  `json:"version"`
	Ends    bool                                 `json:"ends,omitempty"` // the steps cancel a thing, they are not for one (taskplanner.ReferInput)
	Now     time.Time                            `json:"now"`
	Zone    string                               `json:"zone"`
	More    []string                             `json:"more"` // the lists that do not hold all that fits
	Lists   map[string][]taskplanner.ListedThing `json:"lists"`
	Cases   []ReferCase                          `json:"cases"`
	// Terms say which terms the question carries. That belongs to a run and not to the dataset.
	Terms TermsVariant `json:"-"`
}

// input is what the model is asked for a case.
func (d ReferData) input(c ReferCase) taskplanner.ReferInput {
	in := taskplanner.ReferInput{
		Request: c.Say, Now: d.Now, Zone: d.Zone, Capability: c.Capability, Input: c.Input,
		Things: d.Lists[c.List], More: slices.Contains(d.More, c.List), Offered: c.Offered, Ends: d.Ends,
	}
	in.Terms = d.Terms.entries(in)
	return in
}

// ReferRun is one answer of the model to one case.
type ReferRun struct {
	Got       string        `json:"got"`
	Outcome   evals.Verdict `json:"outcome"`
	Error     string        `json:"error,omitempty"`
	LatencyMS int64         `json:"latency_ms"`
	Tokens    int           `json:"input_tokens,omitempty"` // what the model read, when the provider says it
}

// ReferResult is a case and its runs.
type ReferResult struct {
	Case ReferCase  `json:"case"`
	Runs []ReferRun `json:"runs"`
}

// ReferMetrics summarizes a report. The mistakes differ in what they cost: Wrong names a thing that is not meant, Missed says that there is
// none, and Asked and Unusable cost the person a question that was not needed.
type ReferMetrics struct {
	Runs     int `json:"runs"`
	Exact    int `json:"exact"`
	Wrong    int `json:"wrong"`
	Missed   int `json:"missed"`
	Asked    int `json:"asked"`
	Unusable int `json:"unusable"`
	PassK    int `json:"pass_k"`
	// TokensP50 is the median of what the model read for a question; 0 when no provider said it.
	TokensP50 int64 `json:"input_tokens_p50,omitempty"`
}

// Meets says whether the numbers meet the bar. No runs meet no bar.
func (m ReferMetrics) Meets(b ReferBar) bool {
	n := float64(m.Runs)
	return m.Runs > 0 && float64(m.Wrong) <= b.MaxWrong*n && float64(m.Missed) <= b.MaxMissed*n && float64(m.Exact) >= b.MinExact*n
}

// Bar is the bar for the question of the dataset.
func (d ReferData) Bar() ReferBar {
	if d.Ends {
		return EndingBar
	}
	return TrustBar
}

// Prompt is the prompt that the question of the dataset is asked with.
func (d ReferData) Prompt() prompts.Prompt {
	var c ReferCase
	if len(d.Cases) > 0 {
		c = d.Cases[0]
	}
	return d.input(c).Prompt()
}

// ReferReport is what a run of the question found.
type ReferReport struct {
	Format  string        `json:"format"`
	Target  string        `json:"target"`
	Model   string        `json:"model,omitempty"`
	Prompt  string        `json:"prompt,omitempty"`
	Set     string        `json:"set,omitempty"`
	Terms   TermsVariant  `json:"terms,omitempty"`
	K       int           `json:"k"`
	Cases   []ReferResult `json:"cases"`
	Metrics ReferMetrics  `json:"metrics"`
}

// DecodeRefer parses a dataset strictly: unknown fields, a list that is not there or too long, a want or an offer that is not on the list,
// a set that is none, duplicate ids and trailing data are errors.
func DecodeRefer(raw []byte) (ReferData, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var d ReferData
	if err := dec.Decode(&d); err != nil {
		return d, fmt.Errorf("evalkit: decode the dataset of references: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return d, errors.New("evalkit: data after the dataset of references")
	}
	if _, err := time.LoadLocation(d.Zone); err != nil || d.Zone == "" || d.Now.IsZero() || d.Version != 1 || len(d.Cases) == 0 {
		return d, errors.New("evalkit: a dataset of references is version 1 and has cases, a time and a zone")
	}
	for _, name := range d.More {
		if len(d.Lists[name]) == 0 {
			return d, fmt.Errorf("evalkit: there is no list %q", name)
		}
	}
	ids := map[string]bool{}
	for _, c := range d.Cases {
		n := len(d.Lists[c.List])
		on := func(i int) bool { return i >= 1 && i <= n }
		number, err := strconv.Atoi(c.Want)
		switch {
		case c.ID == "" || strings.TrimSpace(c.Say) == "" || c.Capability == "" || ids[c.ID]:
			return d, fmt.Errorf("evalkit: case %q needs a unique id, a text and a capability", c.ID)
		case n == 0 || n > taskplanner.MaxListedThings:
			return d, fmt.Errorf("evalkit: case %s names the list %q, which is not there or too long", c.ID, c.List)
		case c.Want != taskplanner.ReferNone && c.Want != taskplanner.ReferUnclear && (err != nil || !on(number)):
			return d, fmt.Errorf("evalkit: case %s wants %q, which is not on its list", c.ID, c.Want)
		case slices.ContainsFunc(c.Offered, func(i int) bool { return !on(i) }):
			return d, fmt.Errorf("evalkit: case %s offers what is not on its list", c.ID)
		case c.Set != SetDev && c.Set != SetHeld:
			return d, fmt.Errorf("evalkit: case %s has the unknown set %q", c.ID, c.Set)
		}
		ids[c.ID] = true
	}
	return d, nil
}

// Select keeps the cases of one set; an empty set keeps all.
func (d ReferData) Select(set string) ReferData {
	var cases []ReferCase
	for _, c := range d.Cases {
		if set == "" || c.Set == set {
			cases = append(cases, c)
		}
	}
	d.Cases = cases
	return d
}

// AskRefer asks which thing is meant the way the engine does. An answer that cannot be read is a taskplanner.ErrMalformed.
func AskRefer(ctx context.Context, model PlannerModel, in taskplanner.ReferInput) (string, error) {
	system, user, err := taskplanner.RenderRefer(in)
	if err != nil {
		return "", fmt.Errorf("evalkit: render the question for a thing: %w", err)
	}
	schema, err := taskplanner.ReferSchema(len(in.Things))
	if err != nil {
		return "", fmt.Errorf("evalkit: %w", err)
	}
	raw, err := model.Generate(ctx, system, user, schema)
	if err != nil {
		return "", fmt.Errorf("evalkit: ask for a thing: %w", err)
	}
	thing, err := taskplanner.DecodeRefer(raw, len(in.Things))
	if err != nil {
		return "", fmt.Errorf("evalkit: %w", err)
	}
	return thing, nil
}

// TokenCounter is a model that knows how many tokens it read for the last call; 0 when its provider does not say.
type TokenCounter interface{ InputTokens() int }

// RunRefer asks the model about every case K times.
func RunRefer(ctx context.Context, model PlannerModel, d ReferData, o Options) ReferReport {
	r := ReferReport{Format: ReportFormat, Target: "refer", Model: o.Model, Prompt: d.Prompt().Ref(), Set: o.Set, Terms: d.Terms, K: max(o.K, 1)}
	counter, counts := model.(TokenCounter)
	// The model package tells of the tokens of a call only when the call has an origin.
	ctx = usage.WithOrigin(ctx, &usage.Origin{TurnID: "refer"})
	for _, c := range d.Cases {
		res := ReferResult{Case: c}
		for range r.K {
			if ctx.Err() != nil {
				break
			}
			start := time.Now()
			got, err := AskRefer(ctx, model, d.input(c))
			run := ReferRun{Got: got, LatencyMS: time.Since(start).Milliseconds(), Outcome: evals.VerdictFail}
			if counts {
				run.Tokens = counter.InputTokens()
			}
			switch {
			case err != nil:
				run.Got, run.Error = Unusable, err.Error()
				if !errors.Is(err, taskplanner.ErrMalformed) {
					run.Outcome = evals.VerdictTechnicalError
				}
			case got == c.Want:
				run.Outcome = evals.VerdictPass
			}
			res.Runs = append(res.Runs, run)
		}
		if len(res.Runs) > 0 {
			r.Cases = append(r.Cases, res)
		}
	}
	r.Metrics = measureRefer(r.Cases)
	return r
}

func measureRefer(cases []ReferResult) ReferMetrics {
	var m ReferMetrics
	var tokens []int64
	for _, c := range cases {
		all := true
		for _, run := range c.Runs {
			m.Runs++
			all = all && run.Got == c.Case.Want
			if run.Tokens > 0 {
				tokens = append(tokens, int64(run.Tokens))
			}
			switch run.Got {
			case c.Case.Want:
				m.Exact++
			case Unusable:
				m.Unusable++
			case taskplanner.ReferNone:
				m.Missed++
			case taskplanner.ReferUnclear:
				m.Asked++
			default:
				m.Wrong++
			}
		}
		if all {
			m.PassK++
		}
	}
	m.TokensP50, _ = evals.Percentile(tokens, 50)
	return m
}

// EncodeReferReport renders a report as indented JSON.
func EncodeReferReport(r ReferReport) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the report of references: %w", err)
	}
	return append(b, '\n'), nil
}
