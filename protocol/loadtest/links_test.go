// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/repo"
)

const storeSpan = "robotelos.store.{robotelos_store_operation}"

// linkQueries are a traced timing, a traced count and a timing and a count without a trace.
func linkQueries() QuerySet {
	trace := &TraceSearch{Span: storeSpan, Except: []string{"claim_turn"}}
	return QuerySet{ExportInterval: time.Minute, Queries: []Query{
		{Name: "store-p99", Expr: `lat{x="a b&c+d"}[$__range]`, Kind: QueryTiming, Suites: []string{"fanout"}, Tolerance: new(0.2), Trace: trace},
		{Name: "store-count", Expr: "n[$__range]", Kind: QueryCount, Suites: []string{"fanout"}, Trace: trace},
		{Name: "lag", Expr: "lag[$__range]", Kind: QueryTiming, Suites: []string{"fanout"}, Tolerance: new(0.2)},
		{Name: "elsewhere", Expr: "e", Kind: QueryCount, Suites: []string{"other"}},
	}}
}

func ofOp(op string, v float64) Sample {
	return Sample{Labels: map[string]string{"robotelos_store_operation": op}, Value: v}
}

// linkRecord is a judged run: update fails (limit 0.012 s), view passes, claim_turn fails, create
// has a short baseline and the series without the label fails.
func linkRecord(t *testing.T) RunRecord {
	t.Helper()
	set := linkQueries()
	r := judgeRun()
	stats := func(most float64, n int) BaselineStats {
		return BaselineStats{Median: most, Min: most, Max: most, N: n}
	}
	op := func(name string) string { return seriesKey(map[string]string{"robotelos_store_operation": name}) }
	base := &Baseline{Environment: "local", Load: judgeLoad(), Queries: map[string]QueryBaseline{
		"store-p99": {Hash: set.Queries[0].Hash(), Series: map[string]BaselineStats{
			op("update"): stats(0.01, 6), op("view"): stats(1, 6), op("claim_turn"): stats(0.01, 6), op("create"): stats(0.01, 2), "": stats(0.0001, 6),
		}},
		"store-count": {Hash: set.Queries[1].Hash(), Series: map[string]BaselineStats{op("update"): stats(3, 6)}},
		"lag":         {Hash: set.Queries[2].Hash(), Series: map[string]BaselineStats{"": stats(1, 6)}},
	}}
	answers := map[string]Answer{
		"store-p99": {Samples: []Sample{
			ofOp("update", 0.25), ofOp("view", 0.5), ofOp("claim_turn", 0.25), ofOp("create", 0.25), {Labels: map[string]string{}, Value: 0.5},
		}},
		"store-count": {Samples: []Sample{ofOp("update", 4)}},
		"lag":         {Samples: []Sample{{Value: 2}}},
	}
	got, err := Judge(r, set, answers, base, r.StartedAt.Add(r.Duration+time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

var oneSources = Sources{Listed: true, Prometheus: "prom-uid", Tempo: []string{"tempo-uid"}}

const opLabel = "robotelos_store_operation="

// pane is what a link says to Explore, checked for its envelope on the way.
type pane struct {
	Datasource string           `json:"datasource"`
	Queries    []map[string]any `json:"queries"`
	Range      struct {
		From string `json:"from"` // a number would not decode into a string: Grafana ignores one
		To   string `json:"to"`
	} `json:"range"`
}

func decodePane(t *testing.T, link, prefix string) pane {
	t.Helper()
	rest, ok := strings.CutPrefix(link, prefix+"/explore?")
	if !ok {
		t.Fatalf("link %q does not start with %s/explore?", link, prefix)
	}
	q, err := url.ParseQuery(rest)
	if err != nil {
		t.Fatal(err)
	}
	if q.Get("schemaVersion") != "1" || q.Get("orgId") != "1" || strings.Contains(rest, "+") {
		t.Errorf("parameters %q", rest)
	}
	var panes map[string]pane
	if err := json.Unmarshal([]byte(q.Get("panes")), &panes); err != nil {
		t.Fatalf("panes %q: %v", q.Get("panes"), err)
	}
	if len(panes) != 1 {
		t.Fatalf("%d panes", len(panes))
	}
	for id, p := range panes {
		if len(id) != 3 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789") != "" || strings.Trim(id, "0123456789") == "" {
			t.Errorf("pane id %q", id)
		}
		return p
	}
	return pane{}
}

func TestOnlyFindingsGetLinks(t *testing.T) {
	r := linkRecord(t)
	got := AddLinks(r, linkQueries(), "http://127.0.0.1:3330", oneSources)
	seen := map[Status]bool{}
	for _, q := range got.Queries {
		seen[q.Status] = true
		finding := q.Status == StatusFail || q.Status == StatusNotJudged
		if linked := q.Links != nil && q.Links.Explore != ""; linked != finding {
			t.Errorf("%s{%s} %s: links %+v", q.Query, q.Series, q.Status, q.Links)
		}
	}
	for _, s := range []Status{StatusPass, StatusFail, StatusNotJudged, StatusNotApplicable} {
		if !seen[s] {
			t.Errorf("the record has no %s result", s)
		}
	}
	for _, q := range r.Queries {
		if q.Links != nil {
			t.Error("the record given was changed")
		}
	}
	again := got.Judged()
	if again.Verdict != r.Verdict || !slices.Equal(again.Reasons, r.Reasons) || len(again.Warnings) != 0 {
		t.Errorf("verdict %s %v, warnings %v", again.Verdict, again.Reasons, again.Warnings)
	}
}

func TestTheExploreLinkAsksWhatWasJudged(t *testing.T) {
	r := linkRecord(t)
	got := AddLinks(r, linkQueries(), "http://127.0.0.1:3330/grafana/", oneSources)
	res := result(t, got, "store-p99", opLabel+`"update"`)
	if res.Links == nil {
		t.Fatal("no links")
	}
	p := decodePane(t, res.Links.Explore, "http://127.0.0.1:3330/grafana")
	ms := func(at time.Time) string { return strconv.FormatInt(at.UnixMilli(), 10) }
	if p.Range.To != ms(r.Window.Evaluate) || p.Range.From != ms(r.Window.Evaluate.Add(-r.Window.Range)) {
		t.Errorf("range %+v", p.Range)
	}
	source := map[string]any{"type": "prometheus", "uid": "prom-uid"}
	want := map[string]any{
		"refId": "A", "datasource": source, "expr": linkQueries().Expressions(r)["store-p99"],
		"range": true, "instant": true, "editorMode": "code",
	}
	if p.Datasource != "prom-uid" || len(p.Queries) != 1 || !reflect.DeepEqual(p.Queries[0], want) {
		t.Errorf("pane %+v, want the query %+v", p, want)
	}
}

func TestATraceLinkSearchesTheSpanOfADeclaredSeries(t *testing.T) {
	rec := linkRecord(t)
	rec.RunID = "run-1.a"
	got := AddLinks(rec, linkQueries(), "http://127.0.0.1:3330", oneSources)
	for _, c := range []struct{ query, series, traceql string }{
		{"store-p99", opLabel + `"update"`, `{ name = "robotelos.store.update" && duration > 12ms }`},
		{"store-p99", opLabel + `"create"`, `{ name = "robotelos.store.create" }`}, // too few runs: no limit is known
		{"store-count", opLabel + `"update"`, `{ name = "robotelos.store.update" }`},
		{"store-p99", opLabel + `"claim_turn"`, ""}, // excepted
		{"store-p99", "", ""}, // the label is missing
		{"lag", "", ""},       // declares no trace
	} {
		res := result(t, got, c.query, c.series)
		if res.Links == nil || res.Links.Explore == "" {
			t.Errorf("%s{%s}: no Explore link", c.query, c.series)
			continue
		}
		if c.traceql == "" {
			if res.Links.Traces != "" || res.Links.RunTraces != "" {
				t.Errorf("%s{%s}: a trace link %q, run link %q", c.query, c.series, res.Links.Traces, res.Links.RunTraces)
			}
			continue
		}
		if res.Links.Traces == "" {
			t.Errorf("%s{%s}: no trace link", c.query, c.series)
			continue
		}
		p := decodePane(t, res.Links.Traces, "http://127.0.0.1:3330")
		want := map[string]any{
			"refId": "A", "datasource": map[string]any{"type": "tempo", "uid": "tempo-uid"}, "queryType": "traceql",
			"query": c.traceql, "limit": float64(20), "tableType": "spans", "filters": []any{},
		}
		if p.Datasource != "tempo-uid" || len(p.Queries) != 1 || !reflect.DeepEqual(p.Queries[0], want) {
			t.Errorf("%s{%s}: %+v, want %+v", c.query, c.series, p.Queries, want)
		}
		run := decodePane(t, res.Links.RunTraces, "http://127.0.0.1:3330")
		wantRun := maps.Clone(want)
		wantRun["query"] = `{ span.robotelos.load.run.id = "run-1.a" } >> ` + c.traceql
		if run.Datasource != "tempo-uid" || len(run.Queries) != 1 || !reflect.DeepEqual(run.Queries[0], wantRun) {
			t.Errorf("%s{%s}: run link %+v, want %+v", c.query, c.series, run.Queries, wantRun)
		}
		if p.Range.From == "" || p.Range.To == "" {
			t.Errorf("range %+v", p.Range)
		}
	}
}

func TestAValueThatIsNoPlainNameGetsNoTraceLink(t *testing.T) {
	set := linkQueries()
	r := judgeRun()
	answers := map[string]Answer{"store-p99": {Samples: []Sample{ofOp(`x" || true`, 1), ofOp("", 1)}}}
	judged, err := Judge(r, set, answers, nil, r.StartedAt.Add(r.Duration+time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, q := range AddLinks(judged, set, "http://127.0.0.1:3330", oneSources).Queries {
		if q.Query != "store-p99" {
			continue
		}
		n++
		if q.Links == nil || q.Links.Explore == "" || q.Links.Traces != "" {
			t.Errorf("%s: %+v", q.Series, q.Links)
		}
	}
	if n != 2 {
		t.Errorf("%d results", n)
	}
}

func TestTheDurationOfATraceSearchIsInAUnitThatReads(t *testing.T) {
	for seconds, want := range map[float64]string{0.012: "12ms", 0.00025: "250us", 2.5: "2500ms", 0.0000125: "12.5us", 0.0123456789: "12.346ms", 0.001: "1ms"} {
		if got := traceDuration(seconds); got != want {
			t.Errorf("%g: %q, want %q", seconds, got, want)
		}
	}
	for _, none := range []float64{0, -1, math.Inf(1), math.NaN(), 1e-12} {
		if got := traceDuration(none); got != "" {
			t.Errorf("%g: %q", none, got)
		}
	}
}

func TestWithoutOneTempoDatasourceThereIsAWarningAndTheSameVerdict(t *testing.T) {
	r := linkRecord(t)
	for _, tempo := range [][]string{nil, {"a", "b"}} {
		got := AddLinks(r, linkQueries(), "http://127.0.0.1:3330", Sources{Listed: true, Prometheus: "prom-uid", Tempo: tempo}).Judged()
		if got.Verdict != r.Verdict || got.ExitCode() != r.ExitCode() || !slices.Equal(got.Reasons, r.Reasons) {
			t.Errorf("%v: verdict %s, was %s", tempo, got.Verdict, r.Verdict)
		}
		if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "Tempo") || !strings.Contains(got.Warnings[0], strconv.Itoa(len(tempo))) {
			t.Errorf("%v: warnings %q", tempo, got.Warnings)
		}
		res := result(t, got, "store-p99", opLabel+`"update"`)
		if res.Links == nil || res.Links.Explore == "" || res.Links.Traces != "" {
			t.Errorf("%v: %+v", tempo, res.Links)
		}
	}
}

func TestWhatCannotBeLinkedIsLeftOut(t *testing.T) {
	r := linkRecord(t)
	linked := func(got RunRecord) (n int) {
		for _, q := range got.Queries {
			if q.Links != nil {
				n++
			}
		}
		return n
	}
	for _, address := range []string{"", "ftp://x", "http://%zz", "127.0.0.1:3330"} {
		if got := AddLinks(r, linkQueries(), address, oneSources); linked(got) != 0 || len(got.Warnings) != 0 {
			t.Errorf("%q: %d links, %v", address, linked(got), got.Warnings)
		}
	}
	// The list of datasources was never read: nothing is known, so nothing is said about Tempo.
	if got := AddLinks(r, linkQueries(), "http://h", Sources{}); linked(got) != 0 || len(got.Warnings) != 0 {
		t.Errorf("no sources: %d links, %v", linked(got), got.Warnings)
	}
	noWindow := r
	noWindow.Window = nil
	if got := AddLinks(noWindow, linkQueries(), "http://h", oneSources); linked(got) != 0 {
		t.Errorf("no window: %d links", linked(got))
	}
}

func TestALinkHoldsNoUserQueryOrFragmentAndKeepsThePath(t *testing.T) {
	got := AddLinks(linkRecord(t), linkQueries(), "https://admin:hunter2secret@g.example/sub/path/?auth_token=zzz#frag", oneSources)
	res := result(t, got, "store-p99", opLabel+`"update"`)
	if res.Links == nil {
		t.Fatal("no links")
	}
	for _, link := range []string{res.Links.Explore, res.Links.Traces} {
		decodePane(t, link, "https://g.example/sub/path")
		for _, bad := range []string{"admin", "hunter2secret", "auth_token", "zzz", "frag"} {
			if strings.Contains(link, bad) {
				t.Errorf("%q in %q", bad, link)
			}
		}
	}
}

// The record on disk holds the links as made: redaction does not break them, and report.md shows them.
func TestALinkSurvivesTheWriterAndIsInTheReport(t *testing.T) {
	r := linkRecord(t)
	r.RunID = "20261127T000000Z-links"
	r = AddLinks(r, linkQueries(), "http://127.0.0.1:3330", oneSources)
	w, err := NewWriter(t.TempDir(), r.RunID, "glsa_token_of_the_test")
	if err != nil {
		t.Fatal(err)
	}
	written, err := w.Finish(r)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := ReadRecord(filepath.Join(w.Dir(), "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := result(t, r, "store-p99", opLabel+`"update"`).Links
	got := result(t, stored.Record, "store-p99", opLabel+`"update"`).Links
	if want == nil || got == nil || *got != *want || written.Verdict != r.Verdict {
		t.Fatalf("stored %+v, made %+v", got, want)
	}
	decodePane(t, got.Explore, "http://127.0.0.1:3330")
	decodePane(t, got.Traces, "http://127.0.0.1:3330")
	decodePane(t, got.RunTraces, "http://127.0.0.1:3330")
	report, err := os.ReadFile(filepath.Join(w.Dir(), "report.md"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(report)) {
		if strings.HasPrefix(line, `- query store-p99{robotelos_store_operation="update"}: regression`) && strings.Contains(line, "[Explore]("+got.Explore+")") && strings.Contains(line, "[Traces, time window]("+got.Traces+")") && strings.Contains(line, "[Traces, this run]("+got.RunTraces+")") {
			return
		}
	}
	t.Errorf("the finding in report.md has no links:\n%s", report)
}

func TestWarningsOfARunnerStayInTheRecord(t *testing.T) {
	r := linkRecord(t)
	r.Warnings = []string{"something to know"}
	if got := r.Judged(); !slices.Equal(got.Warnings, r.Warnings) || got.Verdict != r.Verdict {
		t.Errorf("%s %v", got.Verdict, got.Warnings)
	}
}

func TestQueryWithSourcesNamesTheDatasourcesOfOneList(t *testing.T) {
	var lists int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/datasources" {
			lists++
			_, _ = io.WriteString(w, `[{"uid":"p1","type":"prometheus"},{"uid":"t1","type":"tempo"},{"uid":"t2","type":"tempo"},{"uid":"l","type":"loki"}]`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
	}))
	defer srv.Close()
	answers, src := Grafana{URL: srv.URL}.QueryWithSources(context.Background(), map[string]string{"a": "a", "b": "b"}, time.Unix(1, 0))
	if want := (Sources{Listed: true, Prometheus: "p1", Tempo: []string{"t1", "t2"}}); !reflect.DeepEqual(src, want) || len(answers) != 2 || lists != 1 {
		t.Errorf("sources %+v, %d answers, %d lists", src, len(answers), lists)
	}
}

// A trace block is part of the query file and not of what a query asks: existing baselines stay valid.
func TestTheTraceBlockIsValidatedAndNotHashed(t *testing.T) {
	file := func(trace string) []byte {
		return []byte(`{"export_interval_ns":1,"queries":[{"name":"q","expr":"e","kind":"count","suites":["fanout"],"trace":` + trace + `}]}`)
	}
	set, err := LoadQueries(file(`{"span":"robotelos.store.{robotelos_store_operation}","except":["claim_turn"]}`))
	if err != nil {
		t.Fatal(err)
	}
	q := set.Queries[0]
	if q.Trace == nil || q.Trace.Span != storeSpan || !slices.Equal(q.Trace.Except, []string{"claim_turn"}) {
		t.Errorf("trace %+v", q.Trace)
	}
	if q.Hash() != (Query{Expr: "e", Kind: QueryCount}).Hash() {
		t.Error("the trace block changed the hash")
	}
	for _, bad := range []string{
		`{}`, `{"span":""}`, `{"span":"a b"}`, `{"span":"a\"b"}`, `{"span":"a.{b"}`, `{"span":"a.b}"}`, `{"span":"a.{}"}`,
		`{"span":"a.{b-c}"}`, `{"span":"a","except":[""]}`, `{"span":"a","unknown":1}`,
	} {
		if _, err := LoadQueries(file(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestTheCommittedStoreQueriesDeclareTheirTraces(t *testing.T) {
	set, err := LoadQueries([]byte(readFile(t, repo.Path(t, "stress", "queries.json"))))
	if err != nil {
		t.Fatal(err)
	}
	var traced []string
	for _, q := range set.Queries {
		if q.Trace == nil {
			continue
		}
		traced = append(traced, q.Name)
		if q.Trace.Span != storeSpan || !slices.Equal(q.Trace.Except, []string{"claim_turn"}) {
			t.Errorf("%s: %+v", q.Name, q.Trace)
		}
	}
	if !slices.Equal(traced, []string{"store-operation-p99", "store-operations"}) {
		t.Errorf("traced queries %v", traced)
	}
}

func TestAConfirmedFailureKeepsWhatItsLinksNeed(t *testing.T) {
	set := linkQueries()
	r := linkRecord(t)
	r.Window = new(NewWindow(r.StartedAt, r.Duration, time.Minute))
	slow := map[string]Answer{
		"store-p99": {Samples: []Sample{ofOp("update", 0.3), ofOp("claim_turn", 0.3), {Value: 1}}},
		"lag":       {Samples: []Sample{{Value: 3}}},
	}
	rep := Repeated{Repetition: Repetition{Window: r.Window, Generator: Generator{Usable: true}}, Answers: slow}
	confirmed, err := Confirm(r, set, []Repeated{rep, rep}, r.Window.End.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []RunRecord{confirmed, Unconfirmed(r, set, nil, "why")} {
		res := result(t, AddLinks(got, set, "http://h", oneSources), "store-p99", opLabel+`"update"`)
		if res.Links == nil || res.Links.Explore == "" || res.Links.Traces == "" {
			t.Errorf("%s: links %+v", res.Status, res.Links)
		}
	}
}

// The run-id link needs a run id the server accepts and a trace source: without one of them the
// time-window link is all there is.
func TestNoRunIDLinkWithoutAValidRunIDOrATraceSource(t *testing.T) {
	update := opLabel + `"update"`
	for _, c := range []struct {
		name  string
		runID string
		src   Sources
		set   QuerySet
	}{
		{"no Tempo datasource", "run-1.a", Sources{Listed: true, Prometheus: "prom-uid"}, linkQueries()},
		{"two Tempo datasources", "run-1.a", Sources{Listed: true, Prometheus: "prom-uid", Tempo: []string{"a", "b"}}, linkQueries()},
		{"datasources not listed", "run-1.a", Sources{}, linkQueries()},
		{"an empty run id", "", oneSources, linkQueries()},
		{"a run id the server ignores", `run" || true`, oneSources, linkQueries()},
		{"a query without a trace block", "run-1.a", oneSources, withoutTraceBlock(linkQueries())},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := linkRecord(t)
			r.RunID = c.runID
			got := AddLinks(r, c.set, "http://127.0.0.1:3330", c.src)
			for _, q := range got.Queries {
				if q.Links != nil && q.Links.RunTraces != "" {
					t.Errorf("%s{%s}: run link %q", q.Query, q.Series, q.Links.RunTraces)
				}
			}
			if res := result(t, got, "store-p99", update); c.src.Prometheus != "" && (res.Links == nil || res.Links.Explore == "") {
				t.Errorf("the time-window links are gone: %+v", res.Links)
			}
		})
	}
}

func withoutTraceBlock(set QuerySet) QuerySet {
	set.Queries = slices.Clone(set.Queries)
	for i := range set.Queries {
		set.Queries[i].Trace = nil
	}
	return set
}
