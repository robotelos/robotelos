// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package selector gives resources Kubernetes-style labels and annotations without letting a
// Kubernetes type into the rest of the platform (ADR 0018, decision 15). It parses a label
// selector with the Kubernetes library, so the grammar is not re-implemented, and turns it into
// parameterised SQL over a jsonb column, so a list is filtered and paged by PostgreSQL.
package selector

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Limits that keep one request from making the database do unbounded work.
const (
	// MaxAnnotationBytes is the most all annotation keys and values of one resource may hold.
	MaxAnnotationBytes = 256 * 1024
	// MaxLabels is the most labels one resource may carry.
	MaxLabels = 64
	// MaxExpressionBytes is the longest selector text accepted.
	MaxExpressionBytes = 2048
	// MaxRequirements is the most comma-separated requirements in one selector.
	MaxRequirements = 16
	// MaxValues is the most values in one "in" or "notin" requirement.
	MaxValues = 50
)

// columnName is the only shape of column the SQL builder interpolates. It is a code constant in
// every caller; the check makes a mistake there fail loudly instead of becoming an injection.
var columnName = regexp.MustCompile(`^[a-z_][a-z0-9_]*(\.[a-z_][a-z0-9_]*)?$`)

type requirement struct {
	key    string
	op     selection.Operator
	values []string
}

// Selector is a parsed label selector. The zero value matches everything.
type Selector struct {
	requirements []requirement
}

// Parse reads a selector such as "team=support,tier in (a,b),!legacy". An empty string matches
// everything. The numeric forms (> and <) are not supported.
func Parse(expr string) (Selector, error) {
	if len(expr) > MaxExpressionBytes {
		return Selector{}, fmt.Errorf("label selector is %d bytes, more than the %d allowed", len(expr), MaxExpressionBytes)
	}
	parsed, err := labels.Parse(expr)
	if err != nil {
		return Selector{}, fmt.Errorf("label selector %q: %w", expr, err)
	}
	reqs, _ := parsed.Requirements()
	if len(reqs) > MaxRequirements {
		return Selector{}, fmt.Errorf("label selector has %d requirements, more than the %d allowed", len(reqs), MaxRequirements)
	}
	var out Selector
	for _, r := range reqs {
		if r.Values().Len() > MaxValues {
			return Selector{}, fmt.Errorf("label selector: %q has %d values, more than the %d allowed", r.Key(), r.Values().Len(), MaxValues)
		}
		switch r.Operator() {
		case selection.GreaterThan, selection.LessThan:
			return Selector{}, fmt.Errorf("label selector %q: numeric comparison on %q is not supported", expr, r.Key())
		}
		out.requirements = append(out.requirements, requirement{key: r.Key(), op: r.Operator(), values: r.Values().List()})
	}
	return out, nil
}

// Matches reports whether a label set satisfies the selector, with the Kubernetes rules (an
// absent label satisfies "a!=b" and "a notin (b)"). It is the in-memory twin of SQL, and a test
// holds the two to the same answers.
func (s Selector) Matches(set map[string]string) bool {
	for _, r := range s.requirements {
		v, has := set[r.key]
		var ok bool
		switch r.op {
		case selection.Equals, selection.DoubleEquals:
			ok = has && v == r.values[0]
		case selection.NotEquals:
			ok = !has || v != r.values[0]
		case selection.In:
			ok = has && slices.Contains(r.values, v)
		case selection.NotIn:
			ok = !has || !slices.Contains(r.values, v)
		case selection.Exists:
			ok = has
		case selection.DoesNotExist:
			ok = !has
		}
		if !ok {
			return false
		}
	}
	return true
}

// SQL returns a condition over the jsonb column that holds the labels, and its arguments, with
// placeholders numbered from first ($first, $first+1, ...). An empty selector gives "TRUE".
// Absent labels behave as in Kubernetes: "a!=b" and "a notin (b)" match a resource without a.
//
// Keys and values only ever travel as arguments; the SQL text is built from fixed fragments, so
// its shape depends on the operators and nothing else. The condition can only narrow: it is a
// parenthesised conjunction with no OR. It knows nothing about accounts, so the caller must run
// it in the account's row level security transaction (core.InTx), which is what keeps one tenant
// from reading another's rows however the selector is written.
func (s Selector) SQL(column string, first int) (string, []any, error) {
	if !columnName.MatchString(column) {
		return "", nil, fmt.Errorf("selector: %q is not a plain column name", column)
	}
	if first < 1 {
		return "", nil, errors.New("selector: placeholders are numbered from 1")
	}
	if len(s.requirements) == 0 {
		return "TRUE", nil, nil
	}
	var parts []string
	var args []any
	next := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(first+len(args)-1)
	}
	for _, r := range s.requirements {
		switch r.op {
		case selection.Equals, selection.DoubleEquals:
			parts = append(parts, fmt.Sprintf("(%s @> %s::jsonb)", column, next(oneLabel(r.key, r.values[0]))))
		case selection.NotEquals:
			parts = append(parts, fmt.Sprintf("(NOT %s @> %s::jsonb)", column, next(oneLabel(r.key, r.values[0]))))
		case selection.In:
			k := next(r.key)
			parts = append(parts, fmt.Sprintf("(%s ->> %s = ANY(%s::text[]))", column, k, next(r.values)))
		case selection.NotIn:
			k := next(r.key)
			parts = append(parts, fmt.Sprintf("(NOT COALESCE(%s ->> %s = ANY(%s::text[]), FALSE))", column, k, next(r.values)))
		case selection.Exists:
			parts = append(parts, fmt.Sprintf("(jsonb_exists(%s, %s))", column, next(r.key)))
		case selection.DoesNotExist:
			parts = append(parts, fmt.Sprintf("(NOT jsonb_exists(%s, %s))", column, next(r.key)))
		}
	}
	return "(" + strings.Join(parts, " AND ") + ")", args, nil
}

func oneLabel(key, value string) string {
	raw, _ := json.Marshal(map[string]string{key: value})
	return string(raw)
}

// ValidateLabels applies the Kubernetes rules to a label set: a key is an optional DNS prefix and
// a name of at most 63 characters, and a value is at most 63 characters of letters, digits, '-',
// '_' and '.', starting and ending alphanumerically.
func ValidateLabels(set map[string]string) error {
	var problems []string
	if len(set) > MaxLabels {
		problems = append(problems, fmt.Sprintf("%d labels, more than the %d allowed", len(set), MaxLabels))
	}
	for k, v := range set {
		for _, p := range validation.IsQualifiedName(k) {
			problems = append(problems, fmt.Sprintf("label key %q: %s", k, p))
		}
		for _, p := range validation.IsValidLabelValue(v) {
			problems = append(problems, fmt.Sprintf("label %q value %q: %s", k, v, p))
		}
	}
	return joinProblems(problems)
}

// ValidateAnnotations checks the keys like label keys and bounds the total size. Values are free text.
func ValidateAnnotations(set map[string]string) error {
	var problems []string
	size := 0
	for k, v := range set {
		for _, p := range validation.IsQualifiedName(k) {
			problems = append(problems, fmt.Sprintf("annotation key %q: %s", k, p))
		}
		size += len(k) + len(v)
	}
	if size > MaxAnnotationBytes {
		problems = append(problems, fmt.Sprintf("annotations hold %d bytes, more than the %d allowed", size, MaxAnnotationBytes))
	}
	return joinProblems(problems)
}

func joinProblems(problems []string) error {
	if len(problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(problems, "; "))
}
