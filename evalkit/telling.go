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
	"strings"

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// TellingReportFormat identifies the layout of a report about telling outputs.
const TellingReportFormat = "evalkit-telling/2"

// productTellers are the capabilities of the product that bring a telling (taskplanner.Result.Telling), by the namespace of their outputs
// in a fact.
var productTellers = map[string]string{
	"web": capabilities.WebSearch, "offers": capabilities.OffersCompare, "venues": capabilities.RestaurantSearch,
	"documents": capabilities.DocumentsDates, "photo": capabilities.PhotosRead,
}

// TellingSource is a capability that the product does not have: the output that tells it, and what it would declare about its outputs.
type TellingSource struct {
	ID     string `json:"id"`
	Output string `json:"output"`
	Text   string `json:"text"`
}

// TellingData are the sources and the cases about their outputs.
type TellingData struct {
	Sources []TellingSource
	Cases   []NarratorCase
}

// Told gives the facts of cases what the engine gives them: the telling of the product's capabilities whose outputs they hold.
func Told(cases []NarratorCase) []NarratorCase { return TellingData{}.told(cases) }

func (d TellingData) told(cases []NarratorCase) []NarratorCase {
	registry := capabilities.Registry()
	out := slices.Clone(cases)
	for i := range out {
		out[i].Facts = slices.Clone(out[i].Facts)
		for j, f := range out[i].Facts {
			outputs, _ := f.Data["outputs"].(map[string]any)
			var texts []string
			for _, name := range slices.Sorted(maps.Keys(outputs)) {
				namespace, _, _ := strings.Cut(name, ".")
				def, _ := registry.Lookup(productTellers[namespace])
				text := def.Telling
				if k := slices.IndexFunc(d.Sources, func(s TellingSource) bool { return s.Output == name }); k >= 0 {
					text = d.Sources[k].Text
				}
				if text != "" && !slices.Contains(texts, text) {
					texts = append(texts, text)
				}
			}
			if len(texts) == 0 {
				continue
			}
			out[i].Facts[j].Data = maps.Clone(f.Data)
			out[i].Facts[j].Data["telling"] = map[string]any{"note": strings.Join(texts, " ")}
		}
	}
	return out
}

// source is the source of a case that the product does not have.
func (d TellingData) source(c NarratorCase) (TellingSource, bool) {
	for _, f := range c.Facts {
		outputs, _ := f.Data["outputs"].(map[string]any)
		if i := slices.IndexFunc(d.Sources, func(s TellingSource) bool { _, ok := outputs[s.Output]; return ok }); i >= 0 {
			return d.Sources[i], true
		}
	}
	return TellingSource{}, false
}

// product says whether a case is about outputs of a capability of the product.
func product(c NarratorCase) bool {
	return slices.ContainsFunc(c.Facts, func(f narrator.Fact) bool {
		outputs, _ := f.Data["outputs"].(map[string]any)
		for name := range outputs {
			namespace, _, _ := strings.Cut(name, ".")
			if _, ok := productTellers[namespace]; ok {
				return true
			}
		}
		return false
	})
}

// DecodeTelling parses the dataset strictly. A source must be in one set only: what is held out are sources that nobody saw when the
// prompt was written, not only other sentences about the same.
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
		if s.ID == "" || s.Output == "" || s.Text == "" {
			return TellingData{}, fmt.Errorf("evalkit: source %q needs an id, an output and a text", s.ID)
		}
	}
	sets := map[string]string{}
	for _, c := range d.Cases {
		s, ok := d.source(c)
		switch {
		case !ok && !product(c):
			return TellingData{}, fmt.Errorf("evalkit: case %s has outputs of no source", c.ID)
		case !ok:
			continue
		}
		if set, seen := sets[s.ID]; seen && set != c.Set {
			return TellingData{}, fmt.Errorf("evalkit: the source %s is in both sets", s.ID)
		}
		sets[s.ID] = c.Set
	}
	return d, nil
}

// With adds the cases of another dataset that are about outputs.
func (d TellingData) With(cases []NarratorCase) TellingData {
	d.Cases = slices.Clone(d.Cases)
	for _, c := range cases {
		if _, ok := d.source(c); ok || product(c) {
			d.Cases = append(d.Cases, c)
		}
	}
	return d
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

// TellingReport is what the product's prompt did with the outputs. Unknown are the cases about sources that the product does not have, and
// Known those about its own.
type TellingReport struct {
	Format  string         `json:"format"`
	Model   string         `json:"model,omitempty"`
	Set     string         `json:"set,omitempty"`
	K       int            `json:"k"`
	Unknown TellingMetrics `json:"unknown"`
	Known   TellingMetrics `json:"known"`
	Report  GraderReport   `json:"report"`
}

// RunTelling lets the model write every case once per run, with the telling that the capability of its outputs would bring.
func RunTelling(ctx context.Context, model narrator.Model, d TellingData, o Options, graders ...Grader) (TellingReport, error) {
	r := TellingReport{Format: TellingReportFormat, Model: o.Model, Set: o.Set, K: max(o.K, 1)}
	r.Report = RunNarrator(ctx, model, d.told(SelectNarrator(d.Cases, o.Set)), o, graders...)
	if err := ctx.Err(); err != nil {
		return TellingReport{}, fmt.Errorf("evalkit: the run was stopped: %w", err)
	}
	for _, c := range r.Report.Cases {
		m := &r.Known
		if _, ok := d.source(c.Case); ok {
			m = &r.Unknown
		}
		m.add(c)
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

// EncodeTellingReport renders a report as indented JSON.
func EncodeTellingReport(r TellingReport) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the report about telling: %w", err)
	}
	return append(b, '\n'), nil
}
