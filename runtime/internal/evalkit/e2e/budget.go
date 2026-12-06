// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
)

// Budgets are the quality thresholds of a run, one entry per environment (local, dev, stg, prod): the numbers a run must stay inside, whatever
// the baseline was. What is good on a laptop's CPU is not what is good on a cloud stage, so each environment names its own ceilings. The
// relative tolerances against a baseline can be set there too.
//
//	{"environments": {"stg": {"stage_p95_ms": {"first_audio_ms": 1500}, "reply_p95_ms": 3000, "min_pass_rate": 1, "max_mean_wer": 0.05, "stage_p95_pct": 20}}}
type Budgets struct {
	Environments map[string]Budget `json:"environments"`
}

// Budget is the thresholds of one environment. A field that is not set (zero) is not checked.
type Budget struct {
	// StageP95MS is the highest P95, in milliseconds, of each stage the run may show (see StageNames).
	StageP95MS map[string]int64 `json:"stage_p95_ms,omitempty"`
	// ReplyP95MS is the highest P95 of the time to the first answer of the agent as the client saw it.
	ReplyP95MS int64 `json:"reply_p95_ms,omitempty"`
	// MinPassRate is the lowest share of runs that pass, from 0 to 1.
	MinPassRate float64 `json:"min_pass_rate,omitempty"`
	// MaxMeanWER is the highest mean word error rate of the speech of a call, from 0 to 1.
	MaxMeanWER float64 `json:"max_mean_wer,omitempty"`
	// StageP95Pct and ReplyP95Pct are the percent a P95 may be above the baseline's, for a comparison; see Tolerance.
	StageP95Pct float64 `json:"stage_p95_pct,omitempty"`
	ReplyP95Pct float64 `json:"reply_p95_pct,omitempty"`
}

var environments = []string{"local", "dev", "stg", "prod"}

// ParseBudgets reads a budget file strictly: an unknown field, environment or stage, or a number that cannot be one, is refused.
func ParseBudgets(raw []byte) (Budgets, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var bs Budgets
	if err := dec.Decode(&bs); err != nil {
		return Budgets{}, fmt.Errorf("e2e: read the budgets: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Budgets{}, errors.New("e2e: read the budgets: data after the budgets")
	}
	names := make([]string, 0, len(bs.Environments))
	for env := range bs.Environments {
		names = append(names, env)
	}
	sort.Strings(names)
	for _, env := range names {
		b := bs.Environments[env]
		if !slices.Contains(environments, env) {
			return Budgets{}, fmt.Errorf("e2e: the budgets name the environment %q; it is local, dev, stg or prod", env)
		}
		for stage, ms := range b.StageP95MS {
			if !slices.Contains(StageNames, stage) {
				return Budgets{}, fmt.Errorf("e2e: the budget of %s names the stage %q; the stages are %v", env, stage, StageNames)
			}
			if ms < 0 {
				return Budgets{}, fmt.Errorf("e2e: the budget of %s gives the stage %s a negative ceiling", env, stage)
			}
		}
		switch {
		case b.ReplyP95MS < 0:
			return Budgets{}, fmt.Errorf("e2e: the budget of %s has a negative reply ceiling", env)
		case b.MinPassRate < 0 || b.MinPassRate > 1:
			return Budgets{}, fmt.Errorf("e2e: the budget of %s has a pass rate outside 0 to 1", env)
		case b.MaxMeanWER < 0 || b.MaxMeanWER > 1:
			return Budgets{}, fmt.Errorf("e2e: the budget of %s has a word error rate outside 0 to 1", env)
		case b.StageP95Pct < 0 || b.ReplyP95Pct < 0:
			return Budgets{}, fmt.Errorf("e2e: the budget of %s has a negative tolerance", env)
		}
	}
	return bs, nil
}

// For is the budget of an environment; ok is false when the file has none for it.
func (b Budgets) For(env string) (Budget, bool) {
	x, ok := b.Environments[env]
	return x, ok
}

// Check lists, in words, each threshold the report is over. A stage the run did not measure is not over anything.
func (b Budget) Check(r Report) []string {
	var out []string
	for _, name := range StageNames {
		ceiling, ok := b.StageP95MS[name]
		st, measured := r.Metrics.Stages[name]
		if ok && ceiling > 0 && measured && st.P95MS > ceiling {
			out = append(out, fmt.Sprintf("the P95 of the stage %s is %d ms, over the budget of %d ms", name, st.P95MS, ceiling))
		}
	}
	m := r.Metrics
	if b.ReplyP95MS > 0 && m.Replies > 0 && m.ReplyP95MS > b.ReplyP95MS {
		out = append(out, fmt.Sprintf("the P95 of the time to the first answer is %d ms, over the budget of %d ms", m.ReplyP95MS, b.ReplyP95MS))
	}
	if b.MinPassRate > 0 && m.Runs > 0 {
		if rate := float64(m.Passed) / float64(m.Runs); rate < b.MinPassRate {
			out = append(out, fmt.Sprintf("the pass rate is %.0f %%, under the budget of %.0f %%", 100*rate, 100*b.MinPassRate))
		}
	}
	if b.MaxMeanWER > 0 && m.Utterances > 0 && m.MeanWER > b.MaxMeanWER {
		out = append(out, fmt.Sprintf("the mean word error rate is %.3f, over the budget of %.3f", m.MeanWER, b.MaxMeanWER))
	}
	return out
}

// Tolerance is the tolerance of a comparison with a baseline: what the flags gave, and for what they left out (zero) what the budget says.
func (b Budget) Tolerance(flags Tolerance) Tolerance {
	if flags.StageP95Pct == 0 {
		flags.StageP95Pct = b.StageP95Pct
	}
	if flags.ReplyP95Pct == 0 {
		flags.ReplyP95Pct = b.ReplyP95Pct
	}
	return flags
}
