// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// Sets of cases. The prompt is tuned on dev and judged on held, which it never sees while
// being tuned: an improvement that only memorizes the tuning cases shows up there.
const (
	SetDev  = "dev"
	SetHeld = "held"
)

var labels = []string{Work, ThanksAndWork, Chat, Question, Silent, Answer, Cancel, Approve, Reject, Amend, Suspend, Resume}

// DecodeCases parses a dataset strictly: unknown fields, unknown labels, duplicate ids or
// texts and trailing data are errors, so a typo cannot quietly change what is measured.
func DecodeCases(raw []byte) ([]Case, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f struct {
		Version int    `json:"version"`
		Cases   []Case `json:"cases"`
	}
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("evalkit: decode the dataset: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("evalkit: data after the dataset")
	}
	if f.Version != 1 {
		return nil, fmt.Errorf("evalkit: dataset version %d is not supported", f.Version)
	}
	if len(f.Cases) == 0 {
		return nil, errors.New("evalkit: the dataset has no cases")
	}
	ids, texts := map[string]bool{}, map[string]bool{}
	for _, c := range f.Cases {
		switch {
		case c.ID == "" || strings.TrimSpace(c.Say) == "":
			return nil, fmt.Errorf("evalkit: case %q needs an id and a text", c.ID)
		case !slices.Contains(labels, c.Want):
			return nil, fmt.Errorf("evalkit: case %s has the unknown label %q", c.ID, c.Want)
		case c.Set != "" && c.Set != SetDev && c.Set != SetHeld:
			return nil, fmt.Errorf("evalkit: case %s has the unknown set %q", c.ID, c.Set)
		case c.NoValues && len(c.WantValues) > 0:
			return nil, fmt.Errorf("evalkit: case %s has both noValues and wantValues", c.ID)
		case slices.ContainsFunc(c.NoValueFor, c.wants):
			return nil, fmt.Errorf("evalkit: case %s has a field in noValueFor that it also wants something for", c.ID)
		case ids[c.ID]:
			return nil, fmt.Errorf("evalkit: case id %s is used twice", c.ID)
		case texts[c.Say]:
			return nil, fmt.Errorf("evalkit: case %s repeats a text of another case", c.ID)
		}
		ids[c.ID], texts[c.Say] = true, true
	}
	return f.Cases, nil
}

// Select returns the cases of one set, or all of them for an empty name.
func Select(cases []Case, set string) []Case {
	if set == "" {
		return slices.Clone(cases)
	}
	var out []Case
	for _, c := range cases {
		if c.Set == set {
			out = append(out, c)
		}
	}
	return out
}

// EncodeReport writes a report for a file: indented, so that a baseline diffs in review.
func EncodeReport(r Report) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("evalkit: encode the report: %w", err)
	}
	return append(b, '\n'), nil
}

// DecodeReport reads a report and refuses a layout it does not know.
func DecodeReport(raw []byte) (Report, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var r Report
	if err := dec.Decode(&r); err != nil {
		return Report{}, fmt.Errorf("evalkit: decode the report: %w", err)
	}
	if r.Format != ReportFormat {
		return Report{}, fmt.Errorf("evalkit: report layout %q is not %q", r.Format, ReportFormat)
	}
	return r, nil
}

// Tolerance says how much worse than the baseline a run may be before it is a regression.
// Zero means none. Counts are absolute numbers of runs; ExactDrop is a share (0.02 is two
// percentage points).
type Tolerance struct {
	ExactDrop  float64
	FalseWork  int // runs that created work where none was wanted
	MissedWork int // runs that did not create work where it was wanted
	Unusable   int
}

// Compare lists how the current report is worse than the baseline; empty means no
// regression. Reports of different cases or run counts are not comparable and are named first.
func Compare(base, cur Report, tol Tolerance) []string {
	if len(base.Cases) != len(cur.Cases) || base.K != cur.K || !sameCases(base, cur) {
		return []string{fmt.Sprintf("the reports measure different cases or run counts (%d cases, k=%d against %d cases, k=%d)",
			len(base.Cases), base.K, len(cur.Cases), cur.K)}
	}
	if b, c := max(base.Attempts, 1), max(cur.Attempts, 1); b != c {
		return []string{fmt.Sprintf("the reports allow different attempts per run (%d against %d)", b, c)}
	}
	if !evals.Comparable(base.Evidence, cur.Evidence) {
		return []string{fmt.Sprintf("the reports have different evidence levels (%s against %s) and prove different things", base.Evidence, cur.Evidence)}
	}
	var out []string
	if d := base.Metrics.ExactRate() - cur.Metrics.ExactRate(); d > tol.ExactDrop+1e-9 {
		out = append(out, fmt.Sprintf("exact rate fell from %.1f%% to %.1f%%", 100*base.Metrics.ExactRate(), 100*cur.Metrics.ExactRate()))
	}
	if d := cur.Metrics.Work.FP - base.Metrics.Work.FP; d > tol.FalseWork {
		out = append(out, fmt.Sprintf("false work rose from %d to %d", base.Metrics.Work.FP, cur.Metrics.Work.FP))
	}
	if d := cur.Metrics.Work.FN - base.Metrics.Work.FN; d > tol.MissedWork {
		out = append(out, fmt.Sprintf("missed work rose from %d to %d", base.Metrics.Work.FN, cur.Metrics.Work.FN))
	}
	if d := cur.Metrics.Unusable - base.Metrics.Unusable; d > tol.Unusable {
		out = append(out, fmt.Sprintf("unusable answers rose from %d to %d", base.Metrics.Unusable, cur.Metrics.Unusable))
	}
	return out
}

func sameCases(a, b Report) bool {
	for i := range a.Cases {
		if a.Cases[i].Case.ID != b.Cases[i].Case.ID || a.Cases[i].Case.Want != b.Cases[i].Case.Want {
			return false
		}
	}
	return true
}

// wants says whether the case wants something for the field.
func (c Case) wants(field string) bool {
	_, value := c.WantValues[field]
	_, when := c.WantWhen[field]
	return value || when
}
