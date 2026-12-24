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
	"strings"
	"time"

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

// The chooser (interaction.Chooser) picks which piece of work a wish is about when several are open. It is measured on labelled turns: the
// works that are open, the act the interpreter found, what the person said (with what was said before), and the ref that is right, or none.

// ChooseCase is one labelled choice.
type ChooseCase struct {
	ID      string                    `json:"id"`
	Say     string                    `json:"say"`
	Act     string                    `json:"act"`
	History []interaction.HistoryItem `json:"history,omitempty"`
	Works   []interaction.Candidate   `json:"works"`
	Want    string                    `json:"want"` // a ref of Works, or "none"
	// Question is what the person was asked when the act is ANSWER_CHOICE: Works are then the options, with the refs o1, o2 in their order.
	Question string `json:"question,omitempty"`
	Set      string `json:"set,omitempty"`
}

// ChooseRun is one answer of the model to one case.
type ChooseRun struct {
	Got       string        `json:"got"`
	Outcome   evals.Verdict `json:"outcome"`
	Error     string        `json:"error,omitempty"`
	LatencyMS int64         `json:"latency_ms"`
}

// ChooseResult is a case and its runs.
type ChooseResult struct {
	Case ChooseCase  `json:"case"`
	Runs []ChooseRun `json:"runs"`
}

// ChooseMetrics summarizes a chooser report. The mistakes differ in what they cost: WrongWork acts on the wrong piece of work (the worst),
// Guessed names a piece of work when the person was not clear, Asked says none when the person was clear (the person is asked once more).
type ChooseMetrics struct {
	Runs      int `json:"runs"`
	Exact     int `json:"exact"`
	WrongWork int `json:"wrong_work"`
	Guessed   int `json:"guessed"`
	Asked     int `json:"asked"`
	Unusable  int `json:"unusable"`
	PassK     int `json:"pass_k"`
}

// ChooseReport is what a run of the chooser found.
type ChooseReport struct {
	Format  string         `json:"format"`
	Target  string         `json:"target"`
	Model   string         `json:"model,omitempty"`
	Prompt  string         `json:"prompt,omitempty"`
	Set     string         `json:"set,omitempty"`
	K       int            `json:"k"`
	Cases   []ChooseResult `json:"cases"`
	Metrics ChooseMetrics  `json:"metrics"`
}

// DecodeChooseCases parses a dataset of choices strictly: unknown fields, a want that is no ref of the works, fewer than two works,
// duplicate ids and trailing data are errors.
func DecodeChooseCases(raw []byte) ([]ChooseCase, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f struct {
		Version int          `json:"version"`
		Cases   []ChooseCase `json:"cases"`
	}
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("evalkit: decode the dataset of choices: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("evalkit: data after the dataset of choices")
	}
	if f.Version != 1 || len(f.Cases) == 0 {
		return nil, errors.New("evalkit: a dataset of choices is version 1 and has cases")
	}
	ids := map[string]bool{}
	for _, c := range f.Cases {
		if c.ID == "" || strings.TrimSpace(c.Say) == "" || ids[c.ID] {
			return nil, fmt.Errorf("evalkit: case %q needs a unique id and a text", c.ID)
		}
		ids[c.ID] = true
		if len(c.Works) < 2 {
			return nil, fmt.Errorf("evalkit: case %s has fewer than two works", c.ID)
		}
		if (c.Act == interaction.ActAnswerChoice) != (c.Question != "") {
			return nil, fmt.Errorf("evalkit: case %s: a question belongs to the act %s and to no other", c.ID, interaction.ActAnswerChoice)
		}
		for i, w := range c.Works {
			if c.Act == interaction.ActAnswerChoice && w.Ref != fmt.Sprintf("o%d", i+1) {
				return nil, fmt.Errorf("evalkit: case %s: option %d has the ref %q", c.ID, i+1, w.Ref)
			}
		}
		if !slices.Contains(interaction.ChooseRefs(c.Works), c.Want) {
			return nil, fmt.Errorf("evalkit: case %s wants %q, which is no ref of its works", c.ID, c.Want)
		}
	}
	return f.Cases, nil
}

// SelectChoices keeps the cases of one set; an empty set keeps all.
func SelectChoices(cases []ChooseCase, set string) []ChooseCase {
	var out []ChooseCase
	for _, c := range cases {
		if set == "" || c.Set == set {
			out = append(out, c)
		}
	}
	return out
}

// RunChooser asks the model about every case K times, one attempt per call, so that a retry cannot hide a bad answer.
func RunChooser(ctx context.Context, model interaction.ChooserModel, cases []ChooseCase, o Options) ChooseReport {
	k := max(o.K, 1)
	r := ChooseReport{Format: ReportFormat, Target: "chooser", Model: o.Model, Prompt: o.Prompt, Set: o.Set, K: k}
	one := interaction.Chooser{Model: singleAttempt{model}}
	for _, c := range cases {
		cr := ChooseResult{Case: c}
		for range k {
			if ctx.Err() != nil {
				break
			}
			start := time.Now()
			ref, err := choose(ctx, one, c)
			run := ChooseRun{LatencyMS: time.Since(start).Milliseconds()}
			switch {
			case err != nil:
				run.Got, run.Error, run.Outcome = Unusable, err.Error(), evals.VerdictFail
				if errors.Is(err, interaction.ErrUnavailable) {
					run.Outcome = evals.VerdictTechnicalError
				}
			default:
				run.Got = ref
				if ref == "" {
					run.Got = interaction.None
				}
				run.Outcome = evals.VerdictFail
				if run.Got == c.Want {
					run.Outcome = evals.VerdictPass
				}
			}
			cr.Runs = append(cr.Runs, run)
		}
		if len(cr.Runs) > 0 {
			r.Cases = append(r.Cases, cr)
		}
	}
	r.Metrics = measureChoices(r.Cases)
	return r
}

// choose asks the question of the case: which piece of work, or which option of a list.
func choose(ctx context.Context, one interaction.Chooser, c ChooseCase) (string, error) {
	if c.Act != interaction.ActAnswerChoice {
		return one.Choose(ctx, c.Say, c.History, c.Act, c.Works)
	}
	labels := make([]string, len(c.Works))
	for i, w := range c.Works {
		labels[i] = w.Objective
	}
	i, err := one.ChooseOption(ctx, c.Say, c.Question, labels)
	if err != nil || i < 0 {
		return "", err
	}
	return c.Works[i].Ref, nil
}

// singleAttempt makes the chooser's own second try the same call: the measurement counts every answer once.
type singleAttempt struct{ interaction.ChooserModel }

func measureChoices(cases []ChooseResult) ChooseMetrics {
	var m ChooseMetrics
	for _, c := range cases {
		all := true
		for _, run := range c.Runs {
			m.Runs++
			switch {
			case run.Got == Unusable:
				m.Unusable++
				all = false
			case run.Got == c.Case.Want:
				m.Exact++
			case c.Case.Want == interaction.None:
				m.Guessed++
				all = false
			case run.Got == interaction.None:
				m.Asked++
				all = false
			default:
				m.WrongWork++
				all = false
			}
		}
		if all {
			m.PassK++
		}
	}
	return m
}

// EncodeChooseReport renders a chooser report as indented JSON.
func EncodeChooseReport(r ChooseReport) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the chooser report: %w", err)
	}
	return append(b, '\n'), nil
}
