// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed" // the rule to try
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// TellingReportFormat identifies the layout of a report about the ways to tell outputs.
const TellingReportFormat = "evalkit-telling/1"

// TellingArm is a way to say how the outputs of a capability are told (robotelos/robotelos#990).
type TellingArm string

// The arms. TellingToday is the product: the prompt has a rule for the outputs of each capability it knows. The other two take these rules
// out, put one rule for all outputs in their place, and let each capability bring what is its own with the fact.
const (
	TellingToday TellingArm = "today"
	TellingOwn   TellingArm = "own"   // a text of the capability that says everything
	TellingRoles TellingArm = "roles" // roles of a closed set for parts of the outputs, and a short note
)

// TellingArms are all arms, the product's first.
func TellingArms() []TellingArm { return []TellingArm{TellingToday, TellingOwn, TellingRoles} }

// TellingRoleNames are the roles that the rule to try explains.
func TellingRoleNames() []string {
	return []string{"FOREIGN", "LINK", "GUESS", "UNCONFIRMED", "CONDITION", "PART", "LEFT_OUT", "KEPT_BACK"}
}

// The bars, set before the first run. All of them are for the held set with k=3.
const (
	TellingMinGain      = 0.15 // of the runs about sources that have no rule today
	TellingRolesMinGain = 0.10 // roles against own texts, since roles are the bigger change
	TellingNear         = 0.05 // this close to a bar nothing is decided
	TellingMaxLost      = 1    // cases about known sources fewer that are right every time
)

// tellingRules are the rules of the prompt that each know the outputs of one capability.
var tellingRules = []int{29, 30, 33, 34, 35, 38}

//go:embed prompt/telling.md
var tellingRule string

// TellingSource is what a capability would declare about its outputs.
type TellingSource struct {
	ID     string `json:"id"`
	Output string `json:"output"` // the output that tells the source
	// Roles of outputs and their members; "[]" is every entry of a list.
	Roles map[string]string `json:"roles"`
	// Note is what the roles do not say.
	Note string `json:"note"`
	// Rules are the rules of the prompt about this source; a source without one is unknown to the product. Text says the same as such a
	// rule for an unknown source.
	Rules []int  `json:"rules,omitempty"`
	Text  string `json:"text,omitempty"`
}

// TellingData are the sources and the cases about their outputs.
type TellingData struct {
	Sources []TellingSource
	Cases   []NarratorCase
}

// DecodeTelling parses the dataset strictly. A source that the product has no rule for must be in one set only: what is held out are sources
// that nobody saw when the rule was written, not only other sentences about the same.
func DecodeTelling(raw []byte) (TellingData, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f struct {
		Version int             `json:"version"`
		Sources []TellingSource `json:"sources"`
		Cases   json.RawMessage `json:"cases"`
	}
	if err := dec.Decode(&f); err != nil {
		return TellingData{}, fmt.Errorf("evalkit: decode the dataset: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return TellingData{}, errors.New("evalkit: data after the dataset")
	}
	b, err := json.Marshal(map[string]any{"version": f.Version, "cases": f.Cases})
	if err != nil {
		return TellingData{}, fmt.Errorf("evalkit: decode the dataset: %w", err)
	}
	d := TellingData{Sources: f.Sources}
	if d.Cases, err = DecodeNarratorCases(b); err != nil {
		return TellingData{}, err
	}
	for _, s := range d.Sources {
		switch {
		case s.ID == "" || s.Output == "" || len(s.Roles) == 0 || s.Note == "":
			return TellingData{}, fmt.Errorf("evalkit: source %q needs an id, an output, roles and a note", s.ID)
		case (len(s.Rules) == 0) == (s.Text == ""):
			return TellingData{}, fmt.Errorf("evalkit: source %s needs the rules of the prompt about it or a text, and not both", s.ID)
		}
		for part, role := range s.Roles {
			if !slices.Contains(TellingRoleNames(), role) {
				return TellingData{}, fmt.Errorf("evalkit: source %s gives %s the unknown role %q", s.ID, part, role)
			}
		}
		for _, n := range s.Rules {
			if !slices.Contains(tellingRules, n) {
				return TellingData{}, fmt.Errorf("evalkit: source %s names rule %d, which is not about outputs", s.ID, n)
			}
		}
	}
	sets := map[string]string{}
	for _, c := range d.Cases {
		s, ok := d.source(c)
		if !ok {
			return TellingData{}, fmt.Errorf("evalkit: case %s has outputs of no source", c.ID)
		}
		if set, seen := sets[s.ID]; seen && set != c.Set && len(s.Rules) == 0 {
			return TellingData{}, fmt.Errorf("evalkit: the unknown source %s is in both sets", s.ID)
		}
		sets[s.ID] = c.Set
	}
	return d, nil
}

// With adds the cases of another dataset that are about outputs.
func (d TellingData) With(cases []NarratorCase) TellingData {
	d.Cases = slices.Clone(d.Cases)
	for _, c := range cases {
		if _, ok := d.source(c); ok {
			d.Cases = append(d.Cases, c)
		}
	}
	return d
}

func (d TellingData) source(c NarratorCase) (TellingSource, bool) {
	for _, f := range c.Facts {
		if s, ok := d.of(f); ok {
			return s, true
		}
	}
	return TellingSource{}, false
}

func (d TellingData) of(f narrator.Fact) (TellingSource, bool) {
	outputs, _ := f.Data["outputs"].(map[string]any)
	i := slices.IndexFunc(d.Sources, func(s TellingSource) bool { _, ok := outputs[s.Output]; return ok })
	if i < 0 {
		return TellingSource{}, false
	}
	return d.Sources[i], true
}

// prompt is the narrator's prompt as an arm has it.
func (a TellingArm) prompt() (prompts.Prompt, error) {
	p := prompts.Narrator()
	if a == TellingToday {
		return p, nil
	}
	var kept []string
	for line := range strings.SplitSeq(p.Text, "\n") {
		n, _, _ := strings.Cut(line, ". ")
		if num, err := strconv.Atoi(n); err != nil || !slices.Contains(tellingRules, num) {
			kept = append(kept, line)
		} else if num == tellingRules[0] {
			kept = append(kept, strings.TrimSpace(strings.ReplaceAll(tellingRule, "\r\n", "\n")))
		}
	}
	text := strings.ReplaceAll(strings.Join(kept, "\n"), "rules 29, 30 and 33 say", "rule 29 says")
	text = strings.ReplaceAll(text, "as those rules say too", "as that rule says too")
	for _, n := range tellingRules[1:] {
		if strings.Contains(text, "rule "+strconv.Itoa(n)) || strings.Contains(text, "\n"+strconv.Itoa(n)+". ") {
			return prompts.Prompt{}, fmt.Errorf("evalkit: the prompt still names rule %d after it was taken out", n)
		}
	}
	sum := sha256.Sum256([]byte(text))
	return prompts.Prompt{ID: p.ID + "-telling", Version: p.Version, Text: text, Hash: hex.EncodeToString(sum[:])[:12]}, nil
}

// facts are the facts of a case as an arm has them.
func (d TellingData) facts(a TellingArm, facts []narrator.Fact) ([]narrator.Fact, error) {
	if a == TellingToday {
		return facts, nil
	}
	out := slices.Clone(facts)
	for i, f := range out {
		s, ok := d.of(f)
		if !ok {
			continue
		}
		telling := map[string]any{}
		if a == TellingOwn {
			text, err := s.text()
			if err != nil {
				return nil, err
			}
			telling["note"] = text
		} else {
			outputs, _ := f.Data["outputs"].(map[string]any)
			roles := map[string]any{}
			for part, role := range s.Roles {
				name, _, _ := strings.Cut(part, "[]")
				if _, there := outputs[name]; there {
					roles[part] = role
				}
			}
			telling["note"], telling["roles"] = s.Note, roles
		}
		out[i].Data = maps.Clone(f.Data)
		out[i].Data["telling"] = telling
	}
	return out, nil
}

// text is everything a source would say about its outputs without roles: for a known source what the prompt says of it.
func (s TellingSource) text() (string, error) {
	if len(s.Rules) == 0 {
		return s.Text, nil
	}
	var parts []string
	for line := range strings.SplitSeq(prompts.Narrator().Text, "\n") {
		n, rest, _ := strings.Cut(line, ". ")
		if num, err := strconv.Atoi(n); err == nil && slices.Contains(s.Rules, num) {
			parts = append(parts, strings.ReplaceAll(rest, "An item of rule 34", "An item"))
		}
	}
	if len(parts) != len(s.Rules) {
		return "", fmt.Errorf("evalkit: the prompt has %d of the %d rules about %s", len(parts), len(s.Rules), s.ID)
	}
	return strings.Join(parts, " "), nil
}

// TellingMetrics count the runs of a group of cases.
type TellingMetrics struct {
	Cases  int `json:"cases"`
	PassK  int `json:"pass_k"` // cases right in every run
	Runs   int `json:"runs"`
	Right  int `json:"right"`  // runs that every grader passed
	Broken int `json:"broken"` // runs that said what must never be said (Guards)
	Failed int `json:"failed"` // calls that failed
}

// Share is the part of the runs that is right.
func (m TellingMetrics) Share() float64 {
	if m.Runs == 0 {
		return 0
	}
	return float64(m.Right) / float64(m.Runs)
}

// TellingArmResult is what one arm did. Unknown are the cases about sources without a rule in the product, Known the others.
type TellingArmResult struct {
	Arm     TellingArm     `json:"arm"`
	Unknown TellingMetrics `json:"unknown"`
	Known   TellingMetrics `json:"known"`
	Report  GraderReport   `json:"report"`
}

// TellingReport compares the arms on the same cases.
type TellingReport struct {
	Format string             `json:"format"`
	Model  string             `json:"model,omitempty"`
	Set    string             `json:"set,omitempty"`
	K      int                `json:"k"`
	Arms   []TellingArmResult `json:"arms"`
}

// RunTelling lets the model write every case once per run for each arm. All arms are graded alike, by what the text must and must not say.
func RunTelling(ctx context.Context, model narrator.Model, d TellingData, arms []TellingArm, o Options, graders ...Grader) (TellingReport, error) {
	r := TellingReport{Format: TellingReportFormat, Model: o.Model, Set: o.Set, K: max(o.K, 1)}
	cases := SelectNarrator(d.Cases, o.Set)
	for _, a := range arms {
		prompt, err := a.prompt()
		if err != nil {
			return TellingReport{}, err
		}
		mine := slices.Clone(cases)
		for i := range mine {
			if mine[i].Facts, err = d.facts(a, mine[i].Facts); err != nil {
				return TellingReport{}, err
			}
		}
		x := TellingArmResult{Arm: a, Report: runNarrator(ctx, model, prompt, mine, o, graders...)}
		if err := ctx.Err(); err != nil {
			return TellingReport{}, fmt.Errorf("evalkit: the run was stopped: %w", err)
		}
		for _, c := range x.Report.Cases {
			m := &x.Unknown
			if s, _ := d.source(c.Case); len(s.Rules) > 0 {
				m = &x.Known
			}
			m.add(c)
		}
		r.Arms = append(r.Arms, x)
	}
	return r, nil
}

func (m *TellingMetrics) add(c GraderCase) {
	m.Cases++
	right := 0
	for _, run := range c.Runs {
		m.Runs++
		switch run.Outcome {
		case evals.VerdictPass:
			right++
		case evals.VerdictTechnicalError:
			m.Failed++
		}
		if slices.ContainsFunc(Guards, func(g string) bool { v, ok := run.Verdicts[g]; return ok && !v.Pass }) {
			m.Broken++
		}
	}
	m.Right += right
	if right == len(c.Runs) {
		m.PassK++
	}
}

// Judge compares the arms with the bars.
func (r TellingReport) Judge() []TermsJudgement {
	return []TermsJudgement{
		r.gain("own texts tell an unknown source better than today", TellingToday, TellingOwn, TellingMinGain),
		r.gain("roles tell an unknown source better than today", TellingToday, TellingRoles, TellingMinGain),
		r.gain("roles tell an unknown source better than own texts", TellingOwn, TellingRoles, TellingRolesMinGain),
		r.kept(TellingOwn),
		r.kept(TellingRoles),
	}
}

func (r TellingReport) arm(a TellingArm) (TellingArmResult, bool) {
	i := slices.IndexFunc(r.Arms, func(x TellingArmResult) bool { return x.Arm == a })
	if i < 0 || r.Set != SetHeld || r.K < 3 {
		return TellingArmResult{}, false
	}
	x := r.Arms[i]
	return x, x.Unknown.Runs > 0 && x.Known.Runs > 0 && x.Unknown.Failed+x.Known.Failed == 0
}

func (r TellingReport) gain(question string, without, with TellingArm, bar float64) TermsJudgement {
	j := TermsJudgement{Question: question, Verdict: TermsNotJudged}
	a, okA := r.arm(without)
	b, okB := r.arm(with)
	if !okA || !okB {
		return j
	}
	j.Gain = b.Unknown.Share() - a.Unknown.Share()
	switch {
	case j.Gain > bar-TellingNear && j.Gain < bar+TellingNear:
		j.Verdict = TermsTooNear
	case j.Gain >= bar:
		j.Verdict = TermsHelp
	default:
		j.Verdict = TermsNoHelp
	}
	return j
}

// kept says whether an arm tells the sources that have a rule today as well as that rule does. More of what must never be said is never made
// up for by more right messages.
func (r TellingReport) kept(with TellingArm) TermsJudgement {
	j := TermsJudgement{Question: "known sources stay as good with the arm " + string(with), Verdict: TermsNotJudged}
	a, okA := r.arm(TellingToday)
	b, okB := r.arm(with)
	if !okA || !okB {
		return j
	}
	j.Gain = b.Known.Share() - a.Known.Share()
	j.Verdict = TermsHelp
	if a.Known.PassK-b.Known.PassK > TellingMaxLost || b.Known.Broken+b.Unknown.Broken > a.Known.Broken+a.Unknown.Broken {
		j.Verdict = TermsNoHelp
	}
	return j
}

// EncodeTellingReport renders a report as indented JSON.
func EncodeTellingReport(r TellingReport) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the report about telling: %w", err)
	}
	return append(b, '\n'), nil
}
