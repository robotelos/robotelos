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

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
)

// TermsVariant says what a question is told about the types of the things in it (ADR 0062). The variants are measured on the same cases, so
// that what differs in the answers comes from the terms.
type TermsVariant string

// The variants. Of a type that has no term every variant but TermsOff tells the name, so that all of them ask with the same prompt.
const (
	TermsOff     TermsVariant = "off"     // the product: no terms, a sentence of the prompt says what two of the types are
	TermsNames   TermsVariant = "names"   // the types of the question by name only
	TermsAll     TermsVariant = "all"     // every term with its relations, whatever the question is about
	TermsExcerpt TermsVariant = "excerpt" // meaning and words of the types of the question
	TermsRelated TermsVariant = "related" // the excerpt with the relations
)

// TermsVariants are all variants, the product's first.
func TermsVariants() []TermsVariant {
	return []TermsVariant{TermsOff, TermsNames, TermsAll, TermsExcerpt, TermsRelated}
}

// entries are the terms of a question: those of the listed things and of the thing that its capability makes.
func (v TermsVariant) entries(in taskplanner.ReferInput) []terms.Entry {
	if v == TermsOff || v == "" {
		return nil
	}
	var types []string
	for _, t := range in.Things {
		types = append(types, t.Type)
	}
	if d, ok := capabilities.RegistryWithTest().Lookup(in.Capability); ok && d.Makes != nil {
		types = append(types, d.Makes.Type)
	}
	g := terms.Release()
	if v == TermsAll {
		types = append(types, g.Names()...)
	}
	if v == TermsNames {
		g = nothing
	}
	// A term that nobody has confirmed yet can be measured.
	return g.Describe(types, terms.Options{Relations: v == TermsAll || v == TermsRelated, Unreviewed: true})
}

// nothing is a graph without terms: it knows the types by their names only.
var nothing = &terms.Graph{}

// ReferMaxLostCases is how many cases fewer a run may have right every time before it is worse than its baseline. It was set before the
// first run with terms.
const ReferMaxLostCases = 1

// CompareRefer says in what a run is worse than a baseline of the same cases; nothing when it is not. More wrong things are never made up for
// by more right ones, since nobody notices a wrong one.
func CompareRefer(baseline, now ReferReport) []string {
	ids := func(r ReferReport) []string {
		var out []string
		for _, c := range r.Cases {
			out = append(out, c.Case.ID)
		}
		slices.Sort(out)
		return out
	}
	a, b := baseline.Metrics, now.Metrics
	if baseline.K != now.K || a.Runs != b.Runs || !slices.Equal(ids(baseline), ids(now)) {
		return []string{fmt.Sprintf("the reports measure different cases or run counts (%d runs, k=%d against %d runs, k=%d)", b.Runs, now.K, a.Runs, baseline.K)}
	}
	var out []string
	if b.PassK < a.PassK-ReferMaxLostCases {
		out = append(out, fmt.Sprintf("%d cases are right in every run, %d before", b.PassK, a.PassK))
	}
	if b.Wrong > a.Wrong {
		out = append(out, fmt.Sprintf("%d wrong things, %d before", b.Wrong, a.Wrong))
	}
	return out
}

// DecodeReferReport reads a report of RunRefer.
func DecodeReferReport(raw []byte) (ReferReport, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var r ReferReport
	if err := dec.Decode(&r); err != nil {
		return r, fmt.Errorf("evalkit: decode the report of references: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return r, errors.New("evalkit: data after the report of references")
	}
	if r.Format != ReportFormat || r.Target != "refer" {
		return r, fmt.Errorf("evalkit: %s, %s is no report of references", r.Format, r.Target)
	}
	return r, nil
}
