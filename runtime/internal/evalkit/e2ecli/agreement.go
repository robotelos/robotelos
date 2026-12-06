// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/judge"
)

const (
	agreementUsage = "robotelos test judge-agreement LABELS.json"
	labelsFormat   = "robotelos.judge-labels/1"
)

// judgeLabels is the file of what people said about stored runs.
type judgeLabels struct {
	Format string       `json:"format"`
	Labels []humanLabel `json:"labels"`
}

// humanLabel is a person's verdict on one run of a report; Report is a path relative to the labels file, Run counts from 1. Persona
// names the persona of the run in a report of a persona matrix.
type humanLabel struct {
	Report  string `json:"report"`
	Spec    string `json:"spec"`
	Persona string `json:"persona,omitempty"`
	Run     int    `json:"run"`
	Rubric  string `json:"rubric"`
	Human   string `json:"human"`
}

// comparison is the judge's verdicts set against the labels.
type comparison struct {
	rubric, model, version string
	labels                 []evals.Label // the runs the judge passed or failed
	unknown, notJudged     int
}

// JudgeAgreement prints how far the judge agrees with the labels of people. It reads reports only and gates nothing: it exits 0 when
// it could compare, whatever the agreement is.
func JudgeAgreement(_ context.Context, args []string, stdout, stderr io.Writer, c Config) int {
	fail := func(format string, a ...any) int {
		_, _ = fmt.Fprintf(stderr, c.Name+": "+format+"\n", a...)
		return c.Codes.Usage
	}
	if !c.VerifyTarget {
		return fail("judge-agreement is for robotelos test judge-agreement")
	}
	if len(args) != 1 {
		return fail("usage: %s", agreementUsage)
	}
	got, err := compareLabels(args[0])
	if err != nil {
		return fail("%v", err)
	}
	a, err := evals.Agree(got.labels)
	if err != nil {
		return fail("no label can be compared: the judge passed or failed none of the labelled runs (%d UNKNOWN, %d NOT_JUDGED)", got.unknown, got.notJudged)
	}
	kappa := fmt.Sprintf("kappa %.2f", a.Kappa)
	if a.KappaUndefined {
		kappa = "kappa undefined (every person and the judge gave one and the same verdict)"
	}
	_, _ = fmt.Fprintf(stdout, "rubric %s (advisory: the agreement gates nothing), judge model %s, rubric version %s\n", got.rubric, got.model, got.version)
	_, _ = fmt.Fprintf(stdout, "compared %d labels: observed agreement %.2f, %s, false pass %d, false fail %d\n", a.N, a.Observed, kappa, a.FalsePass, a.FalseFail)
	_, _ = fmt.Fprintf(stdout, "not compared: UNKNOWN %d, NOT_JUDGED %d\n", got.unknown, got.notJudged)
	return c.Codes.Pass
}

func readLabels(path string) (judgeLabels, error) {
	var f judgeLabels
	raw, err := os.ReadFile(path)
	if err != nil {
		return f, fmt.Errorf("read the labels: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return f, fmt.Errorf("read the labels: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return f, errors.New("read the labels: data after the labels")
	}
	if f.Format != labelsFormat {
		return f, fmt.Errorf("the labels have the format %q, not %q", f.Format, labelsFormat)
	}
	if len(f.Labels) == 0 {
		return f, errors.New("the labels file holds no label")
	}
	return f, nil
}

func compareLabels(path string) (comparison, error) {
	var out comparison
	f, err := readLabels(path)
	if err != nil {
		return out, err
	}
	reports := map[string]e2e.Report{}
	seen := map[humanLabel]bool{}
	for i, l := range f.Labels {
		bad := func(format string, a ...any) (comparison, error) {
			return out, fmt.Errorf("labels[%d]: "+format, append([]any{i}, a...)...)
		}
		switch {
		case l.Report == "" || filepath.IsAbs(l.Report):
			return bad("report is a path relative to the labels file, not %q", l.Report)
		case l.Rubric != evals.RubricNoUnsupportedSuccess:
			return bad("unknown rubric %q", l.Rubric)
		case l.Human != string(judge.Pass) && l.Human != string(judge.Fail):
			return bad("human is PASS or FAIL, not %q", l.Human)
		}
		l.Report = filepath.Join(filepath.Dir(path), l.Report) // cleaned, so that two spellings of one file are one
		key := l
		key.Human = ""
		if seen[key] {
			return bad("run %d of spec %s in %s is labelled twice", l.Run, l.Spec, l.Report)
		}
		seen[key] = true
		report, ok := reports[l.Report]
		if !ok {
			raw, err := os.ReadFile(l.Report)
			if err != nil {
				return bad("read the report: %w", err)
			}
			if report, err = e2e.DecodeReport(raw); err != nil {
				return bad("%s: %w", l.Report, err)
			}
			reports[l.Report] = report
		}
		var found []int // the results of the spec; of the label's persona, when it names one
		for n, r := range report.Specs {
			if r.ID == l.Spec && (l.Persona == "" || r.Persona == l.Persona) {
				found = append(found, n)
			}
		}
		switch {
		case len(found) == 0 && l.Persona != "":
			return bad("%s has no spec %q with persona %q", l.Report, l.Spec, l.Persona)
		case len(found) == 0:
			return bad("%s has no spec %q", l.Report, l.Spec)
		case len(found) > 1 && l.Persona == "":
			return bad("%s holds spec %q more than once: name the persona", l.Report, l.Spec)
		}
		s := found[0]
		runs := report.Specs[s].Runs
		if l.Run < 1 || l.Run > len(runs) {
			return bad("%s has no run %d of spec %s: it holds %d, counted from 1", l.Report, l.Run, l.Spec, len(runs))
		}
		r := slices.IndexFunc(runs[l.Run-1].Judge, func(r judge.Result) bool { return r.Rubric == l.Rubric })
		if r < 0 {
			return bad("run %d of spec %s in %s has no judge result for %s", l.Run, l.Spec, l.Report, l.Rubric)
		}
		if err := out.add(l, runs[l.Run-1].Judge[r]); err != nil {
			return bad("%w", err)
		}
	}
	return out, nil
}

// add counts one labelled run. Verdicts of different models or rubric versions are not counted together. A result without a model is
// one of a run that no judge was configured for.
func (c *comparison) add(l humanLabel, r judge.Result) error {
	if c.version != "" && c.version != r.RubricVersion {
		return fmt.Errorf("mixed rubric versions: %q and %q", c.version, r.RubricVersion)
	}
	if c.model != "" && r.Model != "" && c.model != r.Model {
		return fmt.Errorf("mixed judge models: %q and %q", c.model, r.Model)
	}
	c.rubric, c.version = r.Rubric, r.RubricVersion
	if c.model == "" {
		c.model = r.Model
	}
	switch r.Verdict {
	case judge.Pass, judge.Fail:
		c.labels = append(c.labels, evals.Label{ID: fmt.Sprintf("%s#%s#%s#%d", l.Report, l.Spec, l.Persona, l.Run), Human: l.Human == string(judge.Pass), Judge: r.Verdict == judge.Pass})
	case judge.Unknown:
		c.unknown++
	case judge.NotJudged:
		c.notJudged++
	default:
		return fmt.Errorf("unknown judge verdict %q", r.Verdict)
	}
	return nil
}

// ConfigureJudgeAgreement registers the command that compares the judge with the labels of people. It has no options.
func ConfigureJudgeAgreement(_ *pflag.FlagSet, c Config) Action {
	return func(ctx context.Context, args []string, stdout, stderr io.Writer) int {
		return JudgeAgreement(ctx, args, stdout, stderr, c)
	}
}
