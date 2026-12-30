// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed" // the prompt
	"encoding/hex"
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
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
)

// Whether terms help a model to understand is measured apart from the product (ADR 0062, decision 7): questions about a few small worlds
// whose terms the model cannot know, knows, or knows with another meaning. Every variant asks the same questions with the same prompt and
// about the same terms, so what differs in the answers comes from what is said about the terms.

//go:embed prompt/terms.md
var termsPrompt string

const termsPromptVersion = "1"

// The bars, set before the first run. They hold for the held-out cases with k=3 and are differences between two variants in the share of
// right answers. A difference within TermsNear of its bar decides nothing: the dataset then needs more questions.
const (
	TermsMinGain    = 0.10 // TermsExcerpt over TermsNames, in all cases: the meanings help
	RelationMinGain = 0.10 // TermsRelated over TermsExcerpt, in the cases with two relations: the relations help
	TermsNear       = 0.03
)

// TermsUnclear is the answer that nothing says which option is right.
const TermsUnclear = "unclear"

const (
	termsOptions    = 4   // of every case
	termsDepth      = 2   // how far from the terms of a question the others are taken along
	maxTermsBecause = 300 // characters
)

// The kinds of terms by what a model knows of them.
const (
	KindInvented = "invented" // a word that does not exist
	KindKnown    = "known"    // a word with the meaning that it usually has
	KindOwn      = "own"      // a known word with a meaning of the house
)

// TermsCase is one labelled question.
type TermsCase struct {
	ID      string   `json:"id"`
	Set     string   `json:"set"`
	Lang    string   `json:"lang"`
	Kind    string   `json:"kind"`
	Say     string   `json:"say"`
	Options []string `json:"options"`
	Want    string   `json:"want"`           // the number of an option or TermsUnclear
	About   []string `json:"about"`          // the terms that the question and its options name
	Path    []string `json:"path,omitempty"` // the relations that lead to the answer, each as "from.relation.to"
}

// TermsData is a dataset and the terms that its questions are about.
type TermsData struct {
	Version int          `json:"version"`
	Cases   []TermsCase  `json:"cases"`
	Graph   *terms.Graph `json:"-"`
}

// QuestionVariants are the variants that the questions are measured with. TermsOff is none of them: it tells of the product's prompt.
func QuestionVariants() []TermsVariant {
	return []TermsVariant{TermsNames, TermsAll, TermsExcerpt, TermsRelated}
}

// DecodeTerms parses a dataset strictly against its terms: an unknown field, a term or relation that is not there, a duplicate id and an
// answer that is not on the list are errors.
func DecodeTerms(raw []byte, g *terms.Graph) (TermsData, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	d := TermsData{Graph: g}
	if err := dec.Decode(&d); err != nil {
		return d, fmt.Errorf("evalkit: decode the questions about terms: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return d, errors.New("evalkit: data after the questions about terms")
	}
	if d.Version != 1 || len(d.Cases) == 0 {
		return d, errors.New("evalkit: a dataset of questions about terms is version 1 and has cases")
	}
	ids := map[string]bool{}
	for _, c := range d.Cases {
		if c.ID == "" || ids[c.ID] {
			return d, fmt.Errorf("evalkit: case %q needs a unique id", c.ID)
		}
		ids[c.ID] = true
		if err := c.check(g); err != nil {
			return d, fmt.Errorf("evalkit: case %s: %w", c.ID, err)
		}
	}
	return d, nil
}

func (c TermsCase) check(g *terms.Graph) error {
	switch {
	case strings.TrimSpace(c.Say) == "" || c.Lang == "":
		return errors.New("it needs a text and a language")
	case c.Set != SetDev && c.Set != SetHeld:
		return fmt.Errorf("the set %q is unknown", c.Set)
	case c.Kind != KindInvented && c.Kind != KindKnown && c.Kind != KindOwn:
		return fmt.Errorf("the kind %q is unknown", c.Kind)
	case len(c.Options) != termsOptions || slices.Contains(c.Options, ""):
		return fmt.Errorf("it needs %d options", termsOptions)
	case !slices.Contains(termsAnswers(), c.Want):
		return fmt.Errorf("the answer %q is not on the list", c.Want)
	case len(c.About) == 0:
		return errors.New("it needs the terms that it is about")
	case c.Want == TermsUnclear && len(c.Path) > 0:
		return errors.New("relations lead to an answer that is unclear")
	}
	for i, o := range c.Options {
		if slices.Contains(c.Options[:i], o) {
			return fmt.Errorf("the option %q is there twice", o)
		}
	}
	for _, n := range c.About {
		if !g.Has(n) {
			return fmt.Errorf("there is no term %q", n)
		}
	}
	for _, p := range c.Path {
		if e := strings.Split(p, "."); len(e) != 3 || !g.Relates(e[0], e[1], e[2]) {
			return fmt.Errorf("there is no relation %q", p)
		}
	}
	return nil
}

// Select keeps the cases of one set; an empty set keeps all.
func (d TermsData) Select(set string) TermsData {
	var cases []TermsCase
	for _, c := range d.Cases {
		if set == "" || c.Set == set {
			cases = append(cases, c)
		}
	}
	d.Cases = cases
	return d
}

// entries are the terms that a question carries. All variants but TermsAll tell of the same ones: those that the question names, and what is
// near them. An option must not stand out by being the only one with a term.
func (d TermsData) entries(v TermsVariant, c TermsCase) ([]terms.Entry, error) {
	names := slices.Clone(c.About)
	for _, n := range c.About {
		near, err := d.Graph.Neighbours(n, termsDepth)
		if err != nil {
			return nil, fmt.Errorf("evalkit: the terms near %s: %w", n, err)
		}
		names = append(names, near...)
	}
	g := d.Graph
	switch v {
	case TermsAll:
		names = g.Names()
	case TermsNames:
		g = nothing
	}
	return g.Describe(names, terms.Options{Relations: v == TermsAll || v == TermsRelated, Unreviewed: true}), nil
}

// termsAnswers are what a model can answer.
func termsAnswers() []string {
	out := make([]string, 0, termsOptions+1)
	for i := range termsOptions {
		out = append(out, strconv.Itoa(i+1))
	}
	return append(out, TermsUnclear)
}

// render builds what the model reads for a case.
func (d TermsData) render(v TermsVariant, c TermsCase) (string, error) {
	entries, err := d.entries(v, c)
	if err != nil {
		return "", err
	}
	told, err := json.Marshal(entries)
	if err != nil {
		return "", fmt.Errorf("evalkit: encode the terms: %w", err)
	}
	options := map[string]string{}
	for i, o := range c.Options {
		options[strconv.Itoa(i+1)] = o
	}
	list, err := json.Marshal(options)
	if err != nil {
		return "", fmt.Errorf("evalkit: encode the options: %w", err)
	}
	return fmt.Sprintf("<terms>%s</terms>\n<question>%s</question>\n<options>%s</options>\n", told, c.Say, list), nil
}

// termsSchema limits the answer. The reason comes first, so that a model takes its steps before it picks.
func termsSchema() (json.RawMessage, error) {
	raw, err := json.Marshal(map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{taskplanner.AnswerKey},
		"properties": map[string]any{taskplanner.AnswerKey: map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"because", "option"},
			"properties": map[string]any{
				"because": map[string]any{"type": "string", "maxLength": maxTermsBecause},
				"option":  map[string]any{"type": "string", "enum": termsAnswers()},
			},
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the schema of a question about terms: %w", err)
	}
	return raw, nil
}

func decodeTermsAnswer(raw json.RawMessage) (option, because string, err error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var a struct {
		Because string `json:"because"`
		Option  string `json:"option"`
	}
	if err := dec.Decode(&a); err != nil {
		return "", "", fmt.Errorf("%w: %w", taskplanner.ErrMalformed, err)
	}
	if !slices.Contains(termsAnswers(), a.Option) {
		return "", "", fmt.Errorf("%w: %q is no option", taskplanner.ErrMalformed, a.Option)
	}
	return a.Option, a.Because, nil
}

// TermsRun is one answer of the model to one case.
type TermsRun struct {
	Got       string        `json:"got"`
	Because   string        `json:"because,omitempty"`
	Outcome   evals.Verdict `json:"outcome"`
	Error     string        `json:"error,omitempty"`
	LatencyMS int64         `json:"latency_ms"`
	Tokens    int           `json:"input_tokens,omitempty"`
}

// TermsResult is a case and its runs.
type TermsResult struct {
	Case TermsCase  `json:"case"`
	Runs []TermsRun `json:"runs"`
}

// TermsMetrics summarizes runs. Wrong is a guess or a mistake, Asked an "unclear" where the answer was there to be found. Failed are the
// calls that brought no answer at all; they are part of Unusable.
type TermsMetrics struct {
	Cases     int   `json:"cases"`
	Runs      int   `json:"runs"`
	Exact     int   `json:"exact"`
	Wrong     int   `json:"wrong"`
	Asked     int   `json:"asked"`
	Unusable  int   `json:"unusable"`
	Failed    int   `json:"failed"`
	PassK     int   `json:"pass_k"`
	TokensP50 int64 `json:"input_tokens_p50,omitempty"`
}

// Share is the share of the right answers.
func (m TermsMetrics) Share() float64 { return float64(m.Exact) / float64(max(m.Runs, 1)) }

// TermsArm is one variant and what it brought.
type TermsArm struct {
	Variant TermsVariant  `json:"variant"`
	Cases   []TermsResult `json:"cases"`
	Metrics TermsMetrics  `json:"metrics"`
	// TwoRelations are the cases whose answer needs two relations.
	TwoRelations TermsMetrics            `json:"two_relations"`
	Kinds        map[string]TermsMetrics `json:"kinds"`
}

// TermsReport is what a run found.
type TermsReport struct {
	Format string     `json:"format"`
	Target string     `json:"target"`
	Model  string     `json:"model,omitempty"`
	Prompt string     `json:"prompt"`
	Set    string     `json:"set,omitempty"`
	K      int        `json:"k"`
	Arms   []TermsArm `json:"arms"`
}

// TermsPrompt names the prompt with its version and the hash of its text.
func TermsPrompt() string {
	sum := sha256.Sum256([]byte(termsPrompt))
	return "terms-eval@" + termsPromptVersion + "#" + hex.EncodeToString(sum[:])[:12]
}

// RunTerms asks the model about every case K times with each of the variants.
func RunTerms(ctx context.Context, model PlannerModel, d TermsData, variants []TermsVariant, o Options) (TermsReport, error) {
	r := TermsReport{Format: ReportFormat, Target: "terms", Model: o.Model, Prompt: TermsPrompt(), Set: o.Set, K: max(o.K, 1)}
	schema, err := termsSchema()
	if err != nil {
		return r, err
	}
	counter, counts := model.(TokenCounter)
	ctx = usage.WithOrigin(ctx, &usage.Origin{TurnID: "terms"}) // without an origin the model package tells of no tokens
	for _, v := range variants {
		arm := TermsArm{Variant: v}
		for _, c := range d.Cases {
			user, err := d.render(v, c)
			if err != nil {
				return r, err
			}
			res := TermsResult{Case: c}
			for range r.K {
				if ctx.Err() != nil {
					return r, fmt.Errorf("evalkit: the run was stopped: %w", ctx.Err())
				}
				start := time.Now()
				run := askTerms(ctx, model, user, schema)
				run.LatencyMS = time.Since(start).Milliseconds()
				if counts {
					run.Tokens = counter.InputTokens()
				}
				if run.Got == c.Want {
					run.Outcome = evals.VerdictPass
				}
				res.Runs = append(res.Runs, run)
			}
			arm.Cases = append(arm.Cases, res)
		}
		arm.measure()
		r.Arms = append(r.Arms, arm)
	}
	return r, nil
}

func askTerms(ctx context.Context, model PlannerModel, user string, schema json.RawMessage) TermsRun {
	raw, err := model.Generate(ctx, termsPrompt, user, schema)
	if err != nil {
		return TermsRun{Got: Unusable, Error: err.Error(), Outcome: evals.VerdictTechnicalError}
	}
	option, because, err := decodeTermsAnswer(raw)
	if err != nil {
		return TermsRun{Got: Unusable, Error: err.Error(), Outcome: evals.VerdictFail}
	}
	return TermsRun{Got: option, Because: because, Outcome: evals.VerdictFail}
}

func (a *TermsArm) measure() {
	a.Metrics = measureTerms(a.Cases, func(TermsCase) bool { return true })
	a.TwoRelations = measureTerms(a.Cases, func(c TermsCase) bool { return len(c.Path) == 2 })
	a.Kinds = map[string]TermsMetrics{}
	for _, k := range []string{KindInvented, KindKnown, KindOwn} {
		a.Kinds[k] = measureTerms(a.Cases, func(c TermsCase) bool { return c.Kind == k })
	}
}

func measureTerms(cases []TermsResult, counts func(TermsCase) bool) TermsMetrics {
	var m TermsMetrics
	var tokens []int64
	for _, c := range cases {
		if !counts(c.Case) {
			continue
		}
		m.Cases++
		all := true
		for _, run := range c.Runs {
			m.Runs++
			all = all && run.Got == c.Case.Want
			if run.Tokens > 0 {
				tokens = append(tokens, int64(run.Tokens))
			}
			if run.Outcome == evals.VerdictTechnicalError {
				m.Failed++
			}
			switch run.Got {
			case c.Case.Want:
				m.Exact++
			case Unusable:
				m.Unusable++
			case TermsUnclear:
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

// TermsJudgement is the answer to one of the two questions of the measurement.
type TermsJudgement struct {
	Question string
	Gain     float64
	Verdict  string
}

// The verdicts of a judgement.
const (
	TermsHelp      = "yes"
	TermsNoHelp    = "no"
	TermsTooNear   = "too near to its bar, more questions are needed"
	TermsNotJudged = "not judged, that takes the held set, k=3, both sides of the comparison and no failed call"
)

// Judge compares the variants with the bars.
func (r TermsReport) Judge() []TermsJudgement {
	all := func(a TermsArm) TermsMetrics { return a.Metrics }
	two := func(a TermsArm) TermsMetrics { return a.TwoRelations }
	return []TermsJudgement{
		r.judge("the meanings help", TermsNames, TermsExcerpt, all, TermsMinGain),
		r.judge("the relations help", TermsExcerpt, TermsRelated, two, RelationMinGain),
	}
}

func (r TermsReport) judge(question string, without, with TermsVariant, of func(TermsArm) TermsMetrics, bar float64) TermsJudgement {
	j := TermsJudgement{Question: question, Verdict: TermsNotJudged}
	find := func(v TermsVariant) (TermsMetrics, bool) {
		i := slices.IndexFunc(r.Arms, func(a TermsArm) bool { return a.Variant == v })
		if i < 0 {
			return TermsMetrics{}, false
		}
		m := of(r.Arms[i])
		return m, m.Runs > 0 && m.Failed == 0
	}
	a, okA := find(without)
	b, okB := find(with)
	if !okA || !okB {
		return j
	}
	j.Gain = b.Share() - a.Share()
	switch {
	case r.Set != SetHeld || r.K < 3:
	case j.Gain > bar-TermsNear && j.Gain < bar+TermsNear:
		j.Verdict = TermsTooNear
	case j.Gain >= bar:
		j.Verdict = TermsHelp
	default:
		j.Verdict = TermsNoHelp
	}
	return j
}

// EncodeTermsReport renders a report as indented JSON.
func EncodeTermsReport(r TermsReport) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the report about terms: %w", err)
	}
	return append(b, '\n'), nil
}
