// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

// Grafana links of the findings of a judged run (docs/architecture/stress-test-plan.md, ST15b 3c).
// A link is a help for a person: nothing here changes a verdict, and what cannot be linked is
// left out. Like Judge, nothing here asks a backend or reads a clock.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

// TraceSearch says in a query file which spans belong to a series: Span is a span name that may
// hold {label} placeholders for labels of the series. A series with an excepted value in a
// placeholder has no spans.
type TraceSearch struct {
	Span   string   `json:"span"`
	Except []string `json:"except,omitempty"`
}

var (
	spanPattern = regexp.MustCompile(`^(?:[A-Za-z0-9_.]|\{[A-Za-z_][A-Za-z0-9_]*\})+$`)
	placeholder = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_]*\}`)
	// plainName is what a label value must be to become part of a TraceQL string.
	plainName = regexp.MustCompile(`^[A-Za-z0-9_.]+$`)
)

func (s TraceSearch) validate() error {
	if !spanPattern.MatchString(s.Span) {
		return errors.New("has a trace span that is not a name with {label} placeholders")
	}
	if slices.Contains(s.Except, "") {
		return errors.New("has an empty value in the except of its trace")
	}
	return nil
}

// span is the span name of a series, false when it has none.
func (s TraceSearch) span(labels map[string]string) (string, bool) {
	ok := true
	name := placeholder.ReplaceAllStringFunc(s.Span, func(p string) string {
		v := labels[p[1:len(p)-1]]
		ok = ok && plainName.MatchString(v) && !slices.Contains(s.Except, v)
		return v
	})
	return name, ok
}

// Links are the addresses at which a finding can be looked at.
type Links struct {
	Explore string `json:"explore,omitempty"` // the query over the window of the run
	Traces  string `json:"traces,omitempty"`  // a search for the spans of the series, in the window of the run
	// RunTraces is a search for the spans of the series below the request spans of this run, by the
	// run id they carry. Set only with a valid run id and a trace source.
	RunTraces string `json:"run_traces,omitempty"`
}

// Sources are the data sources of a Grafana by their uids, from one list of them.
type Sources struct {
	Listed     bool   // the list was read
	Prometheus string // empty unless there is exactly one
	Tempo      []string
}

// AddLinks returns the record with links on the findings of its queries: the results that failed
// or were not judged. They look at the window of the run. grafanaURL is the Grafana the run was
// judged with; user, query and fragment of it are dropped. A warning says when there is no single
// Tempo to search and a finding asked for it. The record given is not changed.
func AddLinks(r RunRecord, set QuerySet, grafanaURL string, src Sources) RunRecord {
	base, ok := linkBase(grafanaURL)
	if !ok || r.Window == nil {
		return r
	}
	ms := func(t time.Time) string { return strconv.FormatInt(t.UnixMilli(), 10) }
	from, to := ms(r.Window.Evaluate.Add(-r.Window.Range)), ms(r.Window.Evaluate)
	exprs := set.Expressions(r)
	r.Queries = slices.Clone(r.Queries)
	tempoMissing := false
	for i := range r.Queries {
		res := &r.Queries[i]
		q, known := set.query(res.Query)
		if !known || (res.Status != StatusFail && res.Status != StatusNotJudged) {
			continue
		}
		var links Links
		if expr := exprs[q.Name]; expr != "" && src.Prometheus != "" {
			links.Explore = exploreURL(base, src.Prometheus, from, to, map[string]any{
				"refId": "A", "datasource": datasource("prometheus", src.Prometheus), "expr": expr,
				"range": true, "instant": true, "editorMode": "code",
			})
		}
		if traceql, ok := traceQuery(q, *res); ok {
			if len(src.Tempo) == 1 {
				tempoPane := func(query string) string {
					return exploreURL(base, src.Tempo[0], from, to, map[string]any{
						"refId": "A", "datasource": datasource("tempo", src.Tempo[0]), "queryType": "traceql", "query": query,
						"limit": 20, "tableType": "spans", "filters": []any{},
					})
				}
				links.Traces = tempoPane(traceql)
				if protocol.ValidRunID(r.RunID) {
					links.RunTraces = tempoPane(runTraceQuery(r.RunID, traceql))
				}
			} else {
				tempoMissing = true
			}
		}
		if links != (Links{}) {
			res.Links = &links
		}
	}
	if tempoMissing && src.Listed {
		r.Warnings = append(slices.Clone(r.Warnings),
			fmt.Sprintf("no trace links: Grafana has %d Tempo datasources, exactly 1 is needed", len(src.Tempo)))
	}
	return r
}

// traceQuery is the TraceQL search for the spans of a finding. A timing with a baseline it can be
// compared with searches only the spans that were slower than the limit.
func traceQuery(q Query, res QueryResult) (string, bool) {
	if q.Trace == nil {
		return "", false
	}
	name, ok := q.Trace.span(res.labels)
	if !ok {
		return "", false
	}
	search := `{ name = "` + name + `"`
	if q.Kind == QueryTiming && res.Baseline != nil && res.Baseline.N >= minBaselineRuns {
		if d := traceDuration(limit(q, *res.Baseline)); d != "" {
			search += " && duration > " + d
		}
	}
	return search + " }", true
}

// traceDuration writes a limit in seconds as a TraceQL duration, in milliseconds or, below one,
// in microseconds, to three decimals. It is empty for what is no duration above zero.
func traceDuration(seconds float64) string {
	value, unit := seconds*1e3, "ms"
	if value < 1 {
		value, unit = seconds*1e6, "us"
	}
	value = math.Round(value*1e3) / 1e3
	if !(value > 0) || math.IsInf(value, 0) {
		return ""
	}
	return strconv.FormatFloat(value, 'f', -1, 64) + unit
}

// linkBase is the address of a Grafana without anything that could be a credential: no user, no
// query and no fragment. The path is kept.
func linkBase(address string) (string, bool) {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = nil, "", false, "", ""
	return strings.TrimSuffix(u.String(), "/"), true
}

func datasource(kind, uid string) map[string]any { return map[string]any{"type": kind, "uid": uid} }

// exploreURL is one Explore pane with one query. The times are strings of epoch milliseconds:
// Grafana ignores numbers without saying so.
func exploreURL(base, uid, from, to string, query map[string]any) string {
	panes, err := json.Marshal(map[string]any{"msc": map[string]any{
		"datasource": uid, "queries": []any{query}, "range": map[string]string{"from": from, "to": to},
	}})
	if err != nil {
		return ""
	}
	// Spaces as %20: not every reader of a query string takes + for a space. A + of the text is %2B.
	return base + "/explore?schemaVersion=1&orgId=1&panes=" + strings.ReplaceAll(url.QueryEscape(string(panes)), "+", "%20")
}

// runTraceQuery restricts a search to the traces whose spans carry the run id: the request spans
// of that run, and below them the spans of the finding. The id is valid (protocol.ValidRunID), so
// it needs no escaping inside the quotes.
func runTraceQuery(runID, search string) string {
	return `{ span.` + protocol.RunIDBaggageKey + ` = "` + runID + `" } >> ` + search
}
