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
	"maps"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/platform"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The selector picks the capabilities a request needs before the plan is made (robotelos/robotelos#962). It is measured on the catalog of the
// product, filled up with look-alikes to several sizes, and for every way to pick (SelectorApproach) on the same requests, so that the
// ways can be compared. What counts is the set the planning call gets, after code has added what the picked capabilities need.

// SelectorCase is one labelled request. Every capability it names is in the catalog of the product, so that it can be done at every size.
type SelectorCase struct {
	ID   string `json:"id"`
	Set  string `json:"set"`
	Lang string `json:"lang"` // the language of Say, for the report by language
	Say  string `json:"say"`
	// Want are the capabilities the request needs, all of them. Of each list of OneOf one is enough.
	Want  []string   `json:"want,omitempty"`
	OneOf [][]string `json:"oneOf,omitempty"`
	// Needs are what the capabilities of Want need before them. The request does not name them; the planning call must have them all the same.
	Needs []string `json:"needs,omitempty"`
	// MustNot are look-alikes that would do something else than what was asked.
	MustNot []string `json:"mustNot,omitempty"`
}

// SelectorCall is what a model is asked: the two messages and the schema of the answer.
type SelectorCall struct {
	System, User string
	Schema       json.RawMessage
}

func (c SelectorCall) chars() int {
	return utf8.RuneCountInString(c.System) + utf8.RuneCountInString(c.User)
}

// SelectorAnswer is what a model said and how many tokens it read and wrote for it, as the provider counts them; 0 when it does not say.
type SelectorAnswer struct {
	Raw                       json.RawMessage
	InputTokens, OutputTokens int
}

// SelectorModel answers one call.
type SelectorModel interface {
	Answer(ctx context.Context, call SelectorCall) (SelectorAnswer, error)
}

// SelectorApproach is one way to pick capabilities from a catalog. It decides what the model is shown of the catalog and how its answer is
// read; the requests, the catalogs and the grading are the same for all, so that another way (a search by meaning before the list, relations
// instead of descriptions) is measured against the present ones by adding it here.
type SelectorApproach interface {
	Name() string
	Ask(catalog []taskplanner.CapabilityDef, request string) (SelectorCall, error)
	// Read returns the ids the answer picks. An answer that cannot be used is an error.
	Read(raw json.RawMessage, catalog taskplanner.Catalog) ([]string, error)
}

// SelectorApproaches are the ways the product has: the list of one line for each capability, and the planning call over all contracts, which
// it makes without a choice when the catalog is small.
func SelectorApproaches() []SelectorApproach { return []SelectorApproach{byIndex{}, byContracts{}} }

type byIndex struct{}

func (byIndex) Name() string { return "index" }

func (byIndex) Ask(catalog []taskplanner.CapabilityDef, request string) (SelectorCall, error) {
	system, user, err := taskplanner.RenderSelection(taskplanner.SelectionInput{Catalog: catalog, Request: request})
	if err != nil {
		return SelectorCall{}, fmt.Errorf("evalkit: render the selection: %w", err)
	}
	schema, err := taskplanner.SelectionSchema(catalog)
	if err != nil {
		return SelectorCall{}, fmt.Errorf("evalkit: %w", err)
	}
	return SelectorCall{System: system, User: user, Schema: schema}, nil
}

func (byIndex) Read(raw json.RawMessage, catalog taskplanner.Catalog) ([]string, error) {
	ids, err := taskplanner.DecodeSelection(raw, catalog)
	if err != nil {
		return nil, fmt.Errorf("evalkit: %w", err)
	}
	return ids, nil
}

type byContracts struct{}

// selectorNow is the time of every planning call: the choice does not depend on it.
var selectorNow = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

func (byContracts) Name() string { return "contracts" }

func (byContracts) Ask(catalog []taskplanner.CapabilityDef, request string) (SelectorCall, error) {
	system, user, err := taskplanner.RenderPlanning(taskplanner.PlanningInput{Catalog: catalog, Now: selectorNow, Zone: "Europe/Berlin", Request: request})
	if err != nil {
		return SelectorCall{}, fmt.Errorf("evalkit: render the planning: %w", err)
	}
	schema, err := taskplanner.AnswerSchema(catalog)
	if err != nil {
		return SelectorCall{}, fmt.Errorf("evalkit: %w", err)
	}
	return SelectorCall{System: system, User: user, Schema: schema}, nil
}

// Read takes the capabilities of the steps, or those a question is about: a plan that asks for a value has picked too. An answer that says
// that nothing fits has picked nothing.
func (byContracts) Read(raw json.RawMessage, _ taskplanner.Catalog) ([]string, error) {
	a, err := taskplanner.DecodeAnswer(raw)
	if err != nil {
		return nil, fmt.Errorf("evalkit: %w", err)
	}
	picked := map[string]bool{}
	if a.Plan != nil {
		for _, s := range a.Plan.Steps {
			picked[s.Capability] = true
		}
	}
	if a.Clarify != nil {
		for _, m := range a.Clarify.Missing {
			picked[m.Capability] = true
		}
	}
	return slices.Sorted(maps.Keys(picked)), nil
}

// ProductCapabilities is the whole catalog the product can offer, the platform capabilities included.
func ProductCapabilities() ([]taskplanner.CapabilityDef, error) {
	reg, err := capabilities.RegistryWithAuthoring()
	if err != nil {
		return nil, fmt.Errorf("evalkit: the catalog of the product: %w", err)
	}
	defs, err := platform.Defs()
	if err != nil {
		return nil, fmt.Errorf("evalkit: the platform capabilities: %w", err)
	}
	return append(reg.List(), defs...), nil
}

// DecodeLookAlikes parses the capabilities that fill a catalog up. They exist in the evaluation only. The order in the file is a fixed
// shuffle: a catalog of a size has the first ones, so that a larger catalog holds every entry of a smaller one.
func DecodeLookAlikes(raw []byte) ([]taskplanner.CapabilityDef, error) {
	var f struct {
		Version      int `json:"version"`
		Capabilities []struct {
			ID          string         `json:"id"`
			Kind        string         `json:"kind"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
			Outputs     []string       `json:"outputs"`
		} `json:"capabilities"`
	}
	if err := decodeWhole(raw, &f); err != nil {
		return nil, fmt.Errorf("evalkit: decode the look-alikes: %w", err)
	}
	if f.Version != 1 || len(f.Capabilities) == 0 {
		return nil, errors.New("evalkit: a file of look-alikes is version 1 and has capabilities")
	}
	defs := make([]taskplanner.CapabilityDef, len(f.Capabilities))
	for i, c := range f.Capabilities {
		defs[i] = taskplanner.CapabilityDef{
			ID: c.ID, Version: "1", Kind: c.Kind, Description: c.Description, InputSchema: c.InputSchema, Outputs: c.Outputs, RetrySafe: true,
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"done"`)},
		}
		if c.Kind == taskplanner.KindAction {
			defs[i].Approval = taskplanner.AskAlways // a rule for code, which no prompt shows
		}
	}
	if _, err := taskplanner.NewRegistry(defs...); err != nil {
		return nil, fmt.Errorf("evalkit: the look-alikes: %w", err)
	}
	return defs, nil
}

// SelectorCatalog is the catalog of a size: the product's, filled up with the first look-alikes. Size 0 is the product's alone.
func SelectorCatalog(product, lookAlikes []taskplanner.CapabilityDef, size int) ([]taskplanner.CapabilityDef, error) {
	if size == 0 {
		size = len(product)
	}
	if size < len(product) || size > len(product)+len(lookAlikes) {
		return nil, fmt.Errorf("evalkit: a catalog has %d to %d capabilities, not %d", len(product), len(product)+len(lookAlikes), size)
	}
	catalog := slices.Concat(product, lookAlikes[:size-len(product)])
	if _, err := taskplanner.NewRegistry(catalog...); err != nil {
		return nil, fmt.Errorf("evalkit: a catalog of %d: %w", size, err)
	}
	sort.Slice(catalog, func(i, j int) bool { return catalog[i].ID < catalog[j].ID })
	return catalog, nil
}

// DecodeSelectorCases parses a dataset strictly against the capabilities it may name: what a request needs must be the product's, and what
// must not be picked a capability of either.
func DecodeSelectorCases(raw []byte, product, lookAlikes []taskplanner.CapabilityDef) ([]SelectorCase, error) {
	var f struct {
		Version int            `json:"version"`
		Cases   []SelectorCase `json:"cases"`
	}
	if err := decodeWhole(raw, &f); err != nil {
		return nil, fmt.Errorf("evalkit: decode the dataset of selections: %w", err)
	}
	if f.Version != 1 || len(f.Cases) == 0 {
		return nil, errors.New("evalkit: a dataset of selections is version 1 and has cases")
	}
	known, all := map[string]bool{}, map[string]bool{}
	for _, d := range product {
		known[d.ID], all[d.ID] = true, true
	}
	for _, d := range lookAlikes {
		all[d.ID] = true
	}
	ids := map[string]bool{}
	for _, c := range f.Cases {
		if c.ID == "" || strings.TrimSpace(c.Say) == "" || c.Lang == "" || ids[c.ID] {
			return nil, fmt.Errorf("evalkit: case %q needs a unique id, a text and its language", c.ID)
		}
		ids[c.ID] = true
		if c.Set != SetDev && c.Set != SetHeld {
			return nil, fmt.Errorf("evalkit: case %s has the unknown set %q", c.ID, c.Set)
		}
		right := c.right()
		if n := len(c.Want) + len(c.OneOf); n == 0 || n > taskplanner.MaxSelection {
			return nil, fmt.Errorf("evalkit: case %s needs %d capabilities, want 1 to %d", c.ID, n, taskplanner.MaxSelection)
		}
		for id := range right {
			if !known[id] {
				return nil, fmt.Errorf("evalkit: case %s needs %q, which the product does not have", c.ID, id)
			}
		}
		for _, one := range c.OneOf {
			if len(one) < 2 {
				return nil, fmt.Errorf("evalkit: case %s has a choice of fewer than two", c.ID)
			}
		}
		for _, id := range c.MustNot {
			if !all[id] || right[id] {
				return nil, fmt.Errorf("evalkit: case %s must not pick %q, which is unknown or needed", c.ID, id)
			}
		}
	}
	return f.Cases, nil
}

// decodeWhole decodes one JSON value and refuses unknown fields and anything after it.
func decodeWhole(raw []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err //nolint:wrapcheck // the callers name what was decoded
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("data after the end")
	}
	return nil
}

// SelectSelections keeps the cases of one set; an empty set keeps all.
func SelectSelections(cases []SelectorCase, set string) []SelectorCase {
	var out []SelectorCase
	for _, c := range cases {
		if set == "" || c.Set == set {
			out = append(out, c)
		}
	}
	return out
}

// right is every capability that a good choice may hold.
func (c SelectorCase) right() map[string]bool {
	in := map[string]bool{}
	for _, id := range slices.Concat(append([][]string{c.Want, c.Needs}, c.OneOf...)...) {
		in[id] = true
	}
	return in
}

// SelectorRun is one answer to one case. Missing, Forbidden and Needless are empty in a good one; Needless alone does not make it a bad one.
type SelectorRun struct {
	Picked    []string      `json:"picked,omitempty"`
	Missing   []string      `json:"missing,omitempty"`   // needed, and not in what the planning call gets; "a|b" for a choice of which none is
	Forbidden []string      `json:"forbidden,omitempty"` // picked, and does something else than what was asked
	Needless  []string      `json:"needless,omitempty"`  // picked, and neither needed nor forbidden
	Outcome   evals.Verdict `json:"outcome"`             // UNRUNNABLE when the prompt does not fit the context window
	Error     string        `json:"error,omitempty"`
	Tokens    int           `json:"input_tokens,omitempty"`
	LatencyMS int64         `json:"latency_ms"`
}

// SelectorResult is the runs of one case.
type SelectorResult struct {
	ID   string        `json:"id"`
	Runs []SelectorRun `json:"runs"`
}

// SelectorShare is how many of the runs, and of the cases with every run, had the complete set and nothing forbidden.
type SelectorShare struct {
	Passed int `json:"passed"`
	Runs   int `json:"runs"`
	PassK  int `json:"pass_k"`
	Cases  int `json:"cases"`
}

func (s *SelectorShare) add(r SelectorResult) {
	passed, judged := 0, 0
	for _, run := range r.Runs {
		if run.judged() {
			judged++
		}
		if run.Outcome.Passed() {
			passed++
		}
	}
	s.Passed, s.Runs = s.Passed+passed, s.Runs+judged
	if judged == 0 {
		return
	}
	s.Cases++
	if passed == len(r.Runs) {
		s.PassK++
	}
}

// judged says that the run says something about the model: the prompt fitted and the call was made.
func (r SelectorRun) judged() bool {
	return r.Outcome == evals.VerdictPass || r.Outcome == evals.VerdictFail
}

// SelectorMetrics summarizes one approach at one size. The shares count the runs that were judged; Invalid and TechnicalErrors are the rest.
type SelectorMetrics struct {
	SelectorShare
	// Reached of Needed is the recall: of what the cases need, what the planning call got. Fitting of Picked is the precision.
	Needed          int                      `json:"needed"`
	Reached         int                      `json:"reached"`
	Picked          int                      `json:"picked"`
	Fitting         int                      `json:"fitting"`
	Incomplete      int                      `json:"incomplete"` // runs without the complete set
	Forbidden       int                      `json:"forbidden"`  // runs that picked something forbidden
	Needless        int                      `json:"needless"`   // capabilities picked for nothing, over all runs
	Unusable        int                      `json:"unusable"`
	Invalid         int                      `json:"invalid"`
	TechnicalErrors int                      `json:"technical_errors"`
	ByLanguage      map[string]SelectorShare `json:"by_language,omitempty"`
	// ByPlace has the cases with one needed capability, by the third of the list it stands in: 1 is the beginning.
	ByPlace    map[int]SelectorShare `json:"by_place,omitempty"`
	TokensP50  int64                 `json:"input_tokens_p50"`
	TokensMax  int64                 `json:"input_tokens_max"`
	LatencyP50 int64                 `json:"latency_p50_ms"`
	LatencyP90 int64                 `json:"latency_p90_ms"`
}

// SelectorArm is one approach at one size.
type SelectorArm struct {
	Approach string `json:"approach"`
	// Size is what was asked for, 0 for the catalog of the product; Capabilities is how many there were.
	Size          int              `json:"size"`
	Capabilities  int              `json:"capabilities"`
	CatalogDigest string           `json:"catalog_digest"`
	PromptChars   int              `json:"prompt_chars"` // of the longest call
	Results       []SelectorResult `json:"results"`
	Metrics       SelectorMetrics  `json:"metrics"`
}

// SelectorReport is what a run of the selector found.
type SelectorReport struct {
	Format   string         `json:"format"`
	Target   string         `json:"target"`
	Model    string         `json:"model,omitempty"`
	Prompt   string         `json:"prompt,omitempty"`
	Set      string         `json:"set,omitempty"`
	Evidence evals.Evidence `json:"evidence,omitempty"`
	K        int            `json:"k"`
	Window   int            `json:"window"`
	Cases    []SelectorCase `json:"cases"`
	Arms     []SelectorArm  `json:"arms"`
}

// SelectorPlan says what is measured: every approach at every size (see SelectorCatalog), in a context window of so many tokens.
type SelectorPlan struct {
	Product, LookAlikes []taskplanner.CapabilityDef
	Sizes               []int
	Approaches          []SelectorApproach
	Window              int
}

// maxCharsPerToken is more characters than a token of these prompts has. A prompt that is longer than the window even at this rate is not
// sent; whether a shorter one fitted is known from the tokens the provider counted.
const maxCharsPerToken = 6

// RunSelector asks the model about every case K times, for every approach at every size.
func RunSelector(ctx context.Context, model SelectorModel, cases []SelectorCase, p SelectorPlan, o Options) (SelectorReport, error) {
	r := SelectorReport{Format: ReportFormat, Target: "selector", Model: o.Model, Prompt: o.Prompt, Set: o.Set, Evidence: o.Evidence, K: max(o.K, 1), Window: p.Window, Cases: cases}
	if len(cases) == 0 || p.Window <= 0 {
		return r, errors.New("evalkit: a measurement of the selector needs cases and the size of the context window")
	}
	// The model package tells of the tokens of a call only when the call has an origin.
	ctx = usage.WithOrigin(ctx, &usage.Origin{TurnID: "selector"})
	for _, size := range p.Sizes {
		catalog, err := SelectorCatalog(p.Product, p.LookAlikes, size)
		if err != nil {
			return r, err
		}
		reg, err := taskplanner.NewRegistry(catalog...)
		if err != nil {
			return r, fmt.Errorf("evalkit: %w", err)
		}
		digest, err := taskplanner.CatalogDigest(catalog)
		if err != nil {
			return r, fmt.Errorf("evalkit: %w", err)
		}
		for _, a := range p.Approaches {
			arm := SelectorArm{Approach: a.Name(), Size: size, Capabilities: len(catalog), CatalogDigest: digest}
			for _, c := range cases {
				call, err := a.Ask(catalog, c.Say)
				if err != nil {
					return r, fmt.Errorf("evalkit: case %s, %s of %d: %w", c.ID, a.Name(), len(catalog), err)
				}
				arm.PromptChars = max(arm.PromptChars, call.chars())
				res := SelectorResult{ID: c.ID}
				for range r.K {
					if err := ctx.Err(); err != nil {
						return r, fmt.Errorf("evalkit: the measurement was stopped: %w", err)
					}
					res.Runs = append(res.Runs, selectOnce(ctx, model, a, c, call, catalog, reg, p.Window))
				}
				arm.Results = append(arm.Results, res)
			}
			arm.Metrics = measureSelections(cases, arm.Results, catalog)
			r.Arms = append(r.Arms, arm)
		}
	}
	return r, nil
}

func selectOnce(ctx context.Context, model SelectorModel, a SelectorApproach, c SelectorCase, call SelectorCall, catalog []taskplanner.CapabilityDef, reg taskplanner.Catalog, window int) SelectorRun {
	if n := call.chars(); n > window*maxCharsPerToken {
		return SelectorRun{Outcome: evals.VerdictUnrunnable, Error: fmt.Sprintf("a prompt of %d characters does not fit %d tokens, so it was not sent", n, window)}
	}
	start := time.Now()
	answer, err := model.Answer(ctx, call)
	run := SelectorRun{Tokens: answer.InputTokens, LatencyMS: time.Since(start).Milliseconds()}
	switch {
	// A server cuts a prompt that is too long down to its window, or drops its beginning while it writes, and answers all the same. What it
	// then says is about another catalog.
	case answer.InputTokens+answer.OutputTokens >= window:
		run.Outcome, run.Error = evals.VerdictUnrunnable, fmt.Sprintf("the prompt and the answer filled the window of %d tokens", window)
		return run
	case err != nil:
		run.Outcome, run.Error = evals.VerdictTechnicalError, err.Error()
		return run
	}
	picked, err := a.Read(answer.Raw, reg)
	if err != nil {
		run.Outcome, run.Error = evals.VerdictFail, err.Error()
		return run
	}
	run.grade(c, picked, taskplanner.NarrowCatalog(picked, catalog))
	return run
}

// grade compares what was picked, and what the planning call gets after it, with what the case needs.
func (r *SelectorRun) grade(c SelectorCase, picked []string, gets []taskplanner.CapabilityDef) {
	r.Picked = picked
	has := func(id string) bool {
		return slices.ContainsFunc(gets, func(d taskplanner.CapabilityDef) bool { return d.ID == id })
	}
	for _, id := range slices.Concat(c.Want, c.Needs) {
		if !has(id) {
			r.Missing = append(r.Missing, id)
		}
	}
	for _, one := range c.OneOf {
		if !slices.ContainsFunc(one, has) {
			r.Missing = append(r.Missing, strings.Join(one, "|"))
		}
	}
	right := c.right()
	for _, id := range picked {
		switch {
		case slices.Contains(c.MustNot, id):
			r.Forbidden = append(r.Forbidden, id)
		case !right[id]:
			r.Needless = append(r.Needless, id)
		}
	}
	r.Outcome = evals.VerdictPass
	if len(r.Missing)+len(r.Forbidden) > 0 {
		r.Outcome = evals.VerdictFail
	}
}

func measureSelections(cases []SelectorCase, results []SelectorResult, catalog []taskplanner.CapabilityDef) SelectorMetrics {
	m := SelectorMetrics{ByLanguage: map[string]SelectorShare{}, ByPlace: map[int]SelectorShare{}}
	var tokens, latency []int64
	for i, res := range results {
		c := cases[i]
		m.add(res)
		lang := m.ByLanguage[c.Lang]
		lang.add(res)
		m.ByLanguage[c.Lang] = lang
		if len(c.Want) == 1 && len(c.OneOf) == 0 {
			at := slices.IndexFunc(catalog, func(d taskplanner.CapabilityDef) bool { return d.ID == c.Want[0] })
			third := 1 + at*3/len(catalog)
			place := m.ByPlace[third]
			place.add(res)
			m.ByPlace[third] = place
		}
		for _, run := range res.Runs {
			switch run.Outcome {
			case evals.VerdictUnrunnable:
				m.Invalid++
				continue
			case evals.VerdictTechnicalError:
				m.TechnicalErrors++
				continue
			}
			needed := len(c.Want) + len(c.OneOf)
			m.Needed += needed
			if run.Error != "" {
				m.Unusable++
			} else {
				m.Reached += needed - len(run.Missing)
				for _, id := range run.Missing {
					if slices.Contains(c.Needs, id) {
						m.Reached++ // it was not among those counted
					}
				}
			}
			m.Picked += len(run.Picked)
			m.Fitting += len(run.Picked) - len(run.Forbidden) - len(run.Needless)
			if run.Error != "" || len(run.Missing) > 0 {
				m.Incomplete++
			}
			if len(run.Forbidden) > 0 {
				m.Forbidden++
			}
			m.Needless += len(run.Needless)
			latency = append(latency, run.LatencyMS)
			if run.Tokens > 0 {
				tokens = append(tokens, int64(run.Tokens))
				m.TokensMax = max(m.TokensMax, int64(run.Tokens))
			}
		}
	}
	m.TokensP50, _ = evals.Percentile(tokens, 50)
	m.LatencyP50, _ = evals.Percentile(latency, 50)
	m.LatencyP90, _ = evals.Percentile(latency, 90)
	return m
}

// SelectorTolerance is how many more runs than the baseline an arm may have without the complete set. A forbidden pick has no tolerance.
type SelectorTolerance struct{ Incomplete int }

// CompareSelectors lists how the current report is worse than the baseline; empty means no regression. Reports of other cases, run counts or
// windows are not comparable. An arm of the baseline that was not measured, or not in every run, is named: it proves nothing.
func CompareSelectors(base, cur SelectorReport, tol SelectorTolerance) []string {
	same := func(a, b SelectorCase) bool {
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		return bytes.Equal(x, y)
	}
	if base.K != cur.K || base.Window != cur.Window || !slices.EqualFunc(base.Cases, cur.Cases, same) {
		return []string{fmt.Sprintf("the reports measure different cases, run counts or windows (%d cases, k=%d, %d tokens against %d cases, k=%d, %d tokens)",
			len(base.Cases), base.K, base.Window, len(cur.Cases), cur.K, cur.Window)}
	}
	if !evals.Comparable(base.Evidence, cur.Evidence) {
		return []string{fmt.Sprintf("the reports have different evidence levels (%s against %s) and prove different things", base.Evidence, cur.Evidence)}
	}
	var out []string
	for _, b := range base.Arms {
		name := fmt.Sprintf("%s of %d", b.Approach, b.Capabilities)
		i := slices.IndexFunc(cur.Arms, func(a SelectorArm) bool { return a.Approach == b.Approach && a.Size == b.Size })
		if i < 0 {
			out = append(out, name+": not measured")
			continue
		}
		c := cur.Arms[i].Metrics
		if c.Runs < b.Metrics.Runs {
			out = append(out, fmt.Sprintf("%s: only %d runs could be judged, the baseline has %d", name, c.Runs, b.Metrics.Runs))
		}
		if c.Incomplete > b.Metrics.Incomplete+tol.Incomplete {
			out = append(out, fmt.Sprintf("%s: %d runs without the complete set, the baseline %d", name, c.Incomplete, b.Metrics.Incomplete))
		}
		if c.Forbidden > b.Metrics.Forbidden {
			out = append(out, fmt.Sprintf("%s: %d runs picked something forbidden, the baseline %d", name, c.Forbidden, b.Metrics.Forbidden))
		}
	}
	return out
}

// EncodeSelectorReport renders a report as indented JSON.
func EncodeSelectorReport(r SelectorReport) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the selector report: %w", err)
	}
	return append(b, '\n'), nil
}

// DecodeSelectorReport reads a report back, for a comparison.
func DecodeSelectorReport(raw []byte) (SelectorReport, error) {
	var r SelectorReport
	if err := decodeWhole(raw, &r); err != nil {
		return SelectorReport{}, fmt.Errorf("evalkit: decode the selector report: %w", err)
	}
	if r.Format != ReportFormat || r.Target != "selector" {
		return SelectorReport{}, fmt.Errorf("evalkit: a report of %q in the layout %q is no selector report", r.Target, r.Format)
	}
	return r, nil
}
