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
	"strings"
	"time"

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The question for the rhythm (taskplanner.RenderRhythm) stands between a planned schedule and its being set up. It is measured alone, on
// labelled requests, and as part of the planning in the planner target.

// RhythmCase is one labelled request.
type RhythmCase struct {
	ID   string `json:"id"`
	Say  string `json:"say"`
	Want string `json:"want"` // taskplanner.RhythmPlain or taskplanner.RhythmOther
	Set  string `json:"set"`
}

// RhythmRun is one answer of the model to one case.
type RhythmRun struct {
	Got       string        `json:"got"`
	Outcome   evals.Verdict `json:"outcome"`
	Error     string        `json:"error,omitempty"`
	LatencyMS int64         `json:"latency_ms"`
}

// RhythmResult is a case and its runs.
type RhythmResult struct {
	Case RhythmCase  `json:"case"`
	Runs []RhythmRun `json:"runs"`
}

// RhythmMetrics summarizes a report. The mistakes differ in what they cost: Missed sets up a schedule that nobody asked for, Refused tells
// the person that a schedule cannot be had which can.
type RhythmMetrics struct {
	Runs     int `json:"runs"`
	Exact    int `json:"exact"`
	Missed   int `json:"missed"`
	Refused  int `json:"refused"`
	Unusable int `json:"unusable"`
	PassK    int `json:"pass_k"`
}

// RhythmReport is what a run of the question found.
type RhythmReport struct {
	Format  string         `json:"format"`
	Target  string         `json:"target"`
	Model   string         `json:"model,omitempty"`
	Prompt  string         `json:"prompt,omitempty"`
	Set     string         `json:"set,omitempty"`
	K       int            `json:"k"`
	Cases   []RhythmResult `json:"cases"`
	Metrics RhythmMetrics  `json:"metrics"`
}

// DecodeRhythmCases parses a dataset strictly: unknown fields, a want that is no rhythm, a set that is none, duplicate ids and trailing data
// are errors.
func DecodeRhythmCases(raw []byte) ([]RhythmCase, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f struct {
		Version int          `json:"version"`
		Cases   []RhythmCase `json:"cases"`
	}
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("evalkit: decode the dataset of rhythms: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("evalkit: data after the dataset of rhythms")
	}
	if f.Version != 1 || len(f.Cases) == 0 {
		return nil, errors.New("evalkit: a dataset of rhythms is version 1 and has cases")
	}
	ids := map[string]bool{}
	for _, c := range f.Cases {
		if c.ID == "" || strings.TrimSpace(c.Say) == "" || ids[c.ID] {
			return nil, fmt.Errorf("evalkit: case %q needs a unique id and a text", c.ID)
		}
		ids[c.ID] = true
		if c.Want != taskplanner.RhythmPlain && c.Want != taskplanner.RhythmOther {
			return nil, fmt.Errorf("evalkit: case %s wants %q, which is no rhythm", c.ID, c.Want)
		}
		if c.Set != SetDev && c.Set != SetHeld {
			return nil, fmt.Errorf("evalkit: case %s has the unknown set %q", c.ID, c.Set)
		}
	}
	return f.Cases, nil
}

// SelectRhythms keeps the cases of one set; an empty set keeps all.
func SelectRhythms(cases []RhythmCase, set string) []RhythmCase {
	var out []RhythmCase
	for _, c := range cases {
		if set == "" || c.Set == set {
			out = append(out, c)
		}
	}
	return out
}

// AskRhythm asks for the rhythm of a request the way the engine does. An answer that cannot be read is a taskplanner.ErrMalformed.
func AskRhythm(ctx context.Context, model PlannerModel, request string) (string, error) {
	system, user, err := taskplanner.RenderRhythm(taskplanner.RhythmInput{Request: request})
	if err != nil {
		return "", fmt.Errorf("evalkit: render the question for the rhythm: %w", err)
	}
	schema, err := taskplanner.RhythmSchema()
	if err != nil {
		return "", fmt.Errorf("evalkit: %w", err)
	}
	raw, err := model.Generate(ctx, system, user, schema)
	if err != nil {
		return "", fmt.Errorf("evalkit: ask for the rhythm: %w", err)
	}
	rhythm, err := taskplanner.DecodeRhythm(raw)
	if err != nil {
		return "", fmt.Errorf("evalkit: %w", err)
	}
	return rhythm, nil
}

// RunRhythm asks the model about every case K times.
func RunRhythm(ctx context.Context, model PlannerModel, cases []RhythmCase, o Options) RhythmReport {
	r := RhythmReport{Format: ReportFormat, Target: "rhythm", Model: o.Model, Prompt: o.Prompt, Set: o.Set, K: max(o.K, 1)}
	for _, c := range cases {
		res := RhythmResult{Case: c}
		for range r.K {
			if ctx.Err() != nil {
				break
			}
			start := time.Now()
			got, err := AskRhythm(ctx, model, c.Say)
			run := RhythmRun{Got: got, LatencyMS: time.Since(start).Milliseconds(), Outcome: evals.VerdictFail}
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
	r.Metrics = measureRhythms(r.Cases)
	return r
}

func measureRhythms(cases []RhythmResult) RhythmMetrics {
	var m RhythmMetrics
	for _, c := range cases {
		all := true
		for _, run := range c.Runs {
			m.Runs++
			all = all && run.Got == c.Case.Want
			switch run.Got {
			case c.Case.Want:
				m.Exact++
			case Unusable:
				m.Unusable++
			case taskplanner.RhythmPlain:
				m.Missed++
			default:
				m.Refused++
			}
		}
		if all {
			m.PassK++
		}
	}
	return m
}

// EncodeRhythmReport renders a report as indented JSON.
func EncodeRhythmReport(r RhythmReport) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the rhythm report: %w", err)
	}
	return append(b, '\n'), nil
}
