// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"fmt"
	"slices"
	"time"
)

// Verdict is what a run says.
type Verdict string

// The verdicts of a run.
const (
	VerdictPass           Verdict = "PASS"
	VerdictFail           Verdict = "FAIL"
	VerdictIncomplete     Verdict = "INCOMPLETE"
	VerdictTechnicalError Verdict = "TECHNICAL_ERROR"
)

// Status is what one oracle rule says.
type Status string

// The statuses of a rule.
const (
	StatusPass          Status = "PASS"
	StatusFail          Status = "FAIL"
	StatusNotApplicable Status = "NOT_APPLICABLE"
	StatusNotJudged     Status = "NOT_JUDGED"
)

// The exit codes of a runner, those of the eval proposal (section 5.3).
const (
	ExitPass           = 0
	ExitFail           = 1
	ExitUsage          = 2
	ExitIncomplete     = 3
	ExitTechnicalError = 4
	ExitCancelled      = 5
)

// Judged returns the record with its verdict and reasons. A failure wins over a run
// that could not be carried out, which wins over one that cannot say. A run in which nothing
// was measured or judged cannot say. The warnings of the record stay: they change no verdict.
func (r RunRecord) Judged() RunRecord {
	failed, technical, incomplete, judged := r.assess()
	if !judged {
		incomplete = append(incomplete, "nothing was measured or judged")
	}
	switch {
	case len(failed) > 0:
		r.Verdict = VerdictFail
	case len(technical) > 0:
		r.Verdict = VerdictTechnicalError
	case len(incomplete) > 0:
		r.Verdict = VerdictIncomplete
	default:
		r.Verdict = VerdictPass
	}
	r.Reasons = slices.Concat(failed, technical, incomplete)
	return r
}

// assess is what the parts of the record say against a PASS, and whether anything was measured
// or judged at all. Accepting a baseline reads it too.
func (r RunRecord) assess() (failed, technical, incomplete []string, judged bool) {
	for _, o := range r.Oracle {
		switch {
		case o.Status == StatusFail || o.Violations > 0:
			judged = true
			failed = append(failed, fmt.Sprintf("rule %s failed with %d violations", o.Rule, o.Violations))
		case o.Status == StatusPass:
			judged = true
		case o.Status == StatusNotApplicable:
		default:
			incomplete = append(incomplete, fmt.Sprintf("rule %s was not judged (status %q)", o.Rule, o.Status))
		}
	}
	for _, m := range r.Metrics {
		judged = judged || m.Count > 0
	}
	failed = append(failed, metricFailures(r.Metrics)...)
	for _, f := range r.Fuzz {
		judged = judged || f.Execs > 0 || len(f.Crashers) > 0
		if len(f.Crashers) > 0 {
			failed = append(failed, fmt.Sprintf("fuzz target %s has %d crashers", f.Target, len(f.Crashers)))
		}
	}
	for _, q := range r.Queries {
		switch {
		case q.Error != "" || q.Unreachable:
			technical = append(technical, q.Finding())
		case q.Status == StatusFail:
			judged = true
			failed = append(failed, q.Finding())
		case q.Status == StatusPass:
			judged = true
		case q.Status == StatusNotApplicable:
		default:
			incomplete = append(incomplete, q.Finding())
		}
	}
	missed, unjudged := objectives(r.Metrics, r.Objectives.Applied)
	failed, incomplete = append(failed, missed...), append(incomplete, unjudged...)
	if r.Error != "" {
		technical = append(technical, errorReason+r.Error)
	}
	if !r.Generator.Usable {
		incomplete = append(incomplete, unusableReason)
	}
	// A repetition of the case is held to what the first run is held to, so that nothing it did
	// stays hidden.
	for i, rep := range r.Repetitions {
		prefix := func(into *[]string, reasons ...string) {
			for _, reason := range reasons {
				*into = append(*into, fmt.Sprintf("repetition %d: %s", i+1, reason))
			}
		}
		missed, unjudged := objectives(rep.Metrics, r.Objectives.Applied)
		prefix(&failed, metricFailures(rep.Metrics)...)
		prefix(&failed, missed...)
		prefix(&incomplete, unjudged...)
		if rep.Error != "" {
			prefix(&technical, errorReason+rep.Error)
		}
		if !rep.Generator.Usable {
			prefix(&incomplete, unusableReason)
		}
		if rep.Cancelled {
			prefix(&incomplete, cancelledReason)
		}
	}
	if !r.Cleanup.Done {
		incomplete = append(incomplete, "the cleanup was not done")
	}
	if n := len(r.Cleanup.Leftovers); n > 0 {
		incomplete = append(incomplete, fmt.Sprintf("the cleanup left %d resources", n))
	}
	if r.Cancelled {
		incomplete = append(incomplete, cancelledReason)
	}
	return failed, technical, incomplete, judged
}

// What a run, or a repetition of it, says about how it went.
const (
	errorReason     = "the run could not be carried out: "
	unusableReason  = "the generator was not usable"
	cancelledReason = "the run was cancelled"
)

func metricFailures(metrics []Metric) []string {
	var out []string
	for _, m := range metrics {
		if m.Failures > 0 {
			out = append(out, fmt.Sprintf("%s %s: %d failures", m.Name, m.Op, m.Failures))
		}
	}
	return out
}

// objectives are the objectives the metrics miss and those they cannot be held against.
func objectives(metrics []Metric, applied []Objective) (missed, unjudged []string) {
	for _, o := range applied {
		name := o.Metric + " " + o.Op + " " + o.Quantile
		got, ok := quantile(metrics, o)
		switch {
		case !ok:
			unjudged = append(unjudged, "objective not judged, no such measurement in ns: "+name)
		case got > float64(o.MaxNS):
			missed = append(missed, fmt.Sprintf("objective missed: %s is %s, at most %s", name, time.Duration(got), time.Duration(o.MaxNS)))
		}
	}
	return missed, unjudged
}

// quantile is the measured value an objective limits.
func quantile(metrics []Metric, o Objective) (float64, bool) {
	for _, m := range metrics {
		if m.Name != o.Metric || m.Op != o.Op || m.Unit != "ns" || m.Count == 0 {
			continue
		}
		v, ok := map[string]float64{"p50": m.P50, "p90": m.P90, "p95": m.P95, "p99": m.P99, "p999": m.P999, "max": m.Max}[o.Quantile]
		return v, ok
	}
	return 0, false
}

// ExitCode is the exit status that goes with the record. A cancelled run says so whatever its
// verdict is, and a record that was never judged is a technical error.
func (r RunRecord) ExitCode() int {
	switch {
	case r.Cancelled:
		return ExitCancelled
	case r.Verdict == VerdictPass:
		return ExitPass
	case r.Verdict == VerdictFail:
		return ExitFail
	case r.Verdict == VerdictIncomplete:
		return ExitIncomplete
	}
	return ExitTechnicalError
}
