// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goals

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
)

// Operators of a criterion.
const (
	OpEquals = "equals" // the fact has exactly this JSON value
	OpExists = "exists" // the fact has any value
	// OpAtLeast: the fact is a number that is not smaller than this one. A search promises it of the number of things it found, so that
	// one that found nothing did not reach the goal (robotelos/robotelos#1053).
	OpAtLeast = "at_least"
)

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Criterion is one condition on a fact that must hold for a Goal to be achieved.
// Its Key is stable identity; the Fact is the name of the fact it reads.
type Criterion struct {
	Key   string          `json:"key"`
	Fact  string          `json:"fact"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value,omitempty"`
}

func (c Criterion) validate() error {
	if !keyPattern.MatchString(c.Key) {
		return fmt.Errorf("criterion key %q must be a lowercase identifier", c.Key)
	}
	if c.Fact == "" {
		return fmt.Errorf("criterion %q names no fact", c.Key)
	}
	switch c.Op {
	case OpEquals:
		if len(c.Value) == 0 || !json.Valid(c.Value) {
			return fmt.Errorf("criterion %q needs a JSON value", c.Key)
		}
	case OpExists:
		if len(c.Value) != 0 {
			return fmt.Errorf("criterion %q: exists takes no value", c.Key)
		}
	case OpAtLeast:
		if _, ok := Number(c.Value); !ok {
			return fmt.Errorf("criterion %q needs a number", c.Key)
		}
	default:
		return fmt.Errorf("criterion %q has an unknown operator %q", c.Key, c.Op)
	}
	return nil
}

// Truth is a three-valued result. Unknown never becomes False: a fact that has not
// been observed yet is not a fact that failed.
type Truth string

const (
	True    Truth = "TRUE"
	False   Truth = "FALSE"
	Unknown Truth = "UNKNOWN"
)

// CriterionResult is the truth of one criterion.
type CriterionResult struct {
	Key   string `json:"key"`
	Truth Truth  `json:"truth"`
}

// Evaluation is the outcome of evaluating all criteria against a set of facts.
type Evaluation struct {
	Results []CriterionResult // sorted by key
}

// Satisfied reports whether every criterion is TRUE.
func (e Evaluation) Satisfied() bool {
	if len(e.Results) == 0 {
		return false
	}
	for _, r := range e.Results {
		if r.Truth != True {
			return false
		}
	}
	return true
}

// Evaluate is pure: the same criteria and facts always give the same result. facts
// maps a fact name to its JSON value; a missing name means not observed.
func Evaluate(criteria []Criterion, facts map[string]json.RawMessage) Evaluation {
	out := make([]CriterionResult, 0, len(criteria))
	for _, c := range criteria {
		v, ok := facts[c.Fact]
		r := CriterionResult{Key: c.Key, Truth: Unknown}
		switch {
		case !ok:
		case c.Op == OpExists:
			r.Truth = True
		case c.Op == OpEquals:
			r.Truth = False
			if sameJSON(v, c.Value) {
				r.Truth = True
			}
		case c.Op == OpAtLeast:
			r.Truth = False
			if got, isNumber := Number(v); isNumber {
				if least, ok := Number(c.Value); ok && got >= least {
					r.Truth = True
				}
			}
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return Evaluation{Results: out}
}

// Number reads a JSON number; ok is false for every other value, null among them.
func Number(v json.RawMessage) (n float64, ok bool) {
	var p *float64
	if json.Unmarshal(v, &p) != nil || p == nil {
		return 0, false
	}
	return *p, true
}

// sameJSON compares two JSON values by meaning, not by spelling.
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	da, db := json.NewDecoder(bytes.NewReader(a)), json.NewDecoder(bytes.NewReader(b))
	da.UseNumber()
	db.UseNumber()
	if da.Decode(&x) != nil || db.Decode(&y) != nil {
		return false
	}
	ja, _ := json.Marshal(x) // map keys are sorted by encoding/json
	jb, _ := json.Marshal(y)
	return bytes.Equal(ja, jb)
}
