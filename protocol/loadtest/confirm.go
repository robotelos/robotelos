// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

// Confirming a slow timing (docs/architecture/stress-test-plan.md, ST15b 3b). A timing above its
// limit is measured two more times; it fails only when the median of the three values is above the
// limit too. A count is never confirmed. Like Judge, nothing here asks a backend or reads a clock.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Confirmations is how many times a case with a slow timing is run again.
const Confirmations = 2

// Repeated is one repetition of a case with the answers to the queries about its window.
type Repeated struct {
	Repetition Repetition
	Answers    map[string]Answer
}

// slowTimings are the places in r.Queries of the timings that were above their limit.
func slowTimings(r RunRecord, set QuerySet) []int {
	var out []int
	for i, res := range r.Queries {
		q, ok := set.query(res.Query)
		if ok && q.Kind == QueryTiming && res.Status == StatusFail && res.Value != nil && res.Baseline != nil {
			out = append(out, i)
		}
	}
	return out
}

func (s QuerySet) query(name string) (Query, bool) {
	i := slices.IndexFunc(s.Queries, func(q Query) bool { return q.Name == name })
	if i < 0 {
		return Query{}, false
	}
	return s.Queries[i], true
}

// HasSlowTiming reports whether a judged record has a timing that is to be confirmed.
func HasSlowTiming(r RunRecord, set QuerySet) bool { return len(slowTimings(r, set)) > 0 }

// Confirm re-judges the slow timings of a record that Judge judged, by the repetitions of its
// case. All other results stay as they are. There must be Confirmations repetitions, each with a
// window that ended at least one export interval before now. The record given is not changed.
func Confirm(r RunRecord, set QuerySet, reps []Repeated, now time.Time) (RunRecord, error) {
	if len(reps) != Confirmations {
		return RunRecord{}, fmt.Errorf("confirm run %s: %d repetitions, %d are needed", r.RunID, len(reps), Confirmations)
	}
	var done []Repetition
	for i, rep := range reps {
		w := rep.Repetition.Window
		if w == nil {
			return RunRecord{}, errors.New("confirm run " + r.RunID + ": repetition " + strconv.Itoa(i+1) + " has no window")
		}
		if ready := w.End.Add(set.ExportInterval); now.Before(ready) {
			return RunRecord{}, fmt.Errorf("confirm run %s: the last metrics of repetition %d may still be on the way, retry at %s or later",
				r.RunID, i+1, ready.UTC().Format(time.RFC3339Nano))
		}
		done = append(done, rep.Repetition)
	}
	slow := slowTimings(r, set)
	r.Queries, r.Repetitions = slices.Clone(r.Queries), done
	for _, i := range slow {
		q, _ := set.query(r.Queries[i].Query)
		r.Queries[i] = confirmResult(q, r.Queries[i], reps)
	}
	return r.Judged(), nil
}

// confirmResult is a slow timing judged by its first value and those of the repetitions.
func confirmResult(q Query, res QueryResult, reps []Repeated) QueryResult {
	number := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	c := &Confirmation{}
	res.Confirmation = c
	all, texts := []float64{*res.Value}, []string{number(*res.Value)}
	why := "" // why there is no median: the first query that could not be asked, else the first value that is missing
	asked := true
	for i, rep := range reps {
		a := rep.Answers[res.Query]
		v := a.value(res.Series)
		c.Values = append(c.Values, v)
		switch {
		case (a.Error != "" || a.Unreachable) && asked:
			asked = false
			res.Error, res.Unreachable = a.Error, a.Unreachable
			why = strings.TrimSuffix(fmt.Sprintf("the query could not be asked in repetition %d: %s", i+1, a.Error), ": ")
		case v == nil:
			if why == "" {
				why = fmt.Sprintf("no data in repetition %d", i+1)
			}
		default:
			all, texts = append(all, *v), append(texts, number(*v))
		}
	}
	if why != "" {
		res.Status, res.Reason = StatusNotJudged, "above the limit once, not confirmed: "+why
		return res
	}
	slices.Sort(all)
	median, most := all[len(all)/2], limit(q, *res.Baseline)
	c.Median = &median
	numbers := fmt.Sprintf("values %s, median %s, at most %s", strings.Join(texts, ", "), number(median), number(most))
	if median > most {
		res.Status, res.Reason = StatusFail, "regression confirmed: "+numbers
	} else {
		res.Status, res.Reason = StatusPass, "above the limit once, not confirmed: "+numbers
	}
	return res
}

// value is the number of one series, nil when the answer has none.
func (a Answer) value(series string) *float64 {
	var out *float64
	for _, s := range a.Samples {
		if seriesKey(s.Labels) != series {
			continue
		}
		out = nil
		if !math.IsNaN(s.Value) && !math.IsInf(s.Value, 0) {
			out = &s.Value
		}
	}
	return out
}

// Unconfirmed is the record of a case whose slow timings could not be confirmed, for the reason
// why: they are not judged, so that no unconfirmed value is a FAIL. reps are the repetitions that
// were begun. The record given is not changed.
func Unconfirmed(r RunRecord, set QuerySet, reps []Repetition, why string) RunRecord {
	slow := slowTimings(r, set)
	r.Queries, r.Repetitions = slices.Clone(r.Queries), reps
	for _, i := range slow {
		res := &r.Queries[i]
		res.Status, res.Reason = StatusNotJudged, "above the limit once, not confirmed: "+why+" ("+res.Reason+")"
		res.Confirmation = &Confirmation{Values: []*float64{}}
	}
	return r.Judged()
}
