// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/protocol/loadtest"
)

// timing adds a timing query, "lag", to the count query of the stack.
func (s *judgeStack) timing(t *testing.T) {
	t.Helper()
	queries := `{"export_interval_ns":15000000000,"queries":[{"name":"events","expr":"c[$__range]","kind":"count","suites":["fanout","smoke"]},` +
		`{"name":"lag","expr":"l[$__range]","kind":"timing","suites":["fanout","smoke"],"tolerance":0.5}]}`
	if err := os.WriteFile(filepath.Join(s.stress, "queries.json"), []byte(queries), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	if s.set, err = loadtest.LoadQueries([]byte(queries)); err != nil {
		t.Fatal(err)
	}
}

// limits writes a baseline of both queries: events may be the number given and the lag 4*1.5 = 6.
func (s *judgeStack) limits(t *testing.T, suite, caseName string, load loadtest.Load, events float64) {
	t.Helper()
	b := loadtest.Baseline{Environment: "lab", Load: &load, Queries: map[string]loadtest.QueryBaseline{}}
	for i, most := range []float64{events, 4} {
		q := s.set.Queries[i]
		b.Queries[q.Name] = loadtest.QueryBaseline{Hash: q.Hash(), Series: map[string]loadtest.BaselineStats{"": {Median: most, Min: most, Max: most, N: 6}}}
	}
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.stress, "baselines", "lab", suite)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, caseName+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// slowStack answers the lag query of a single run with the values in turn.
func slowStack(t *testing.T, lag ...string) *judgeStack {
	t.Helper()
	s := newJudgeStack(t)
	s.timing(t)
	s.limits(t, "fanout", "fanout", smallLoad, 5)
	s.values = map[string][]string{"l": lag}
	return s
}

// askedFor are the times and expressions of the asks whose expression starts with name.
func (s *judgeStack) askedFor(name string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, a := range s.asked {
		if _, expr, _ := strings.Cut(a, " "); strings.HasPrefix(expr, name+"[") {
			out = append(out, a)
		}
	}
	return out
}

func queryResult(t *testing.T, r loadtest.RunRecord, name string) loadtest.QueryResult {
	t.Helper()
	i := slices.IndexFunc(r.Queries, func(q loadtest.QueryResult) bool { return q.Query == name })
	if i < 0 {
		t.Fatalf("no result of %s: %+v", name, r.Queries)
	}
	return r.Queries[i]
}

func runFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func benchLines(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for line := range strings.Lines(string(data)) {
		if strings.HasPrefix(line, "BenchmarkLoad/") {
			n++
		}
	}
	return n
}

func TestASlowTimingOfASingleRunIsConfirmedByTwoMoreRunsOfIt(t *testing.T) {
	s := slowStack(t, "9", "5", "6")
	var cpuProfiles atomic.Int32
	p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/debug/pprof/profile" {
			cpuProfiles.Add(1)
		}
		_, _ = w.Write([]byte{0x1f, 0x8b, 0x08})
	}))
	t.Cleanup(p.Close)
	out, c := t.TempDir(), &fakeClock{t: epoch}
	bench := filepath.Join(t.TempDir(), "bench.txt")
	args := with("--bench", bench, "--cpuprofile", filepath.Join(t.TempDir(), "cpu.pprof"), "--pprof-url", p.URL, "--pprof-dir", t.TempDir(), "--pprof-seconds", "1")
	var stdout, stderr bytes.Buffer
	args = append(args, "--judge", "--target", "lab", "--transport", "ws", "--out", out, "--stress-dir", s.stress)
	code := runWith(context.Background(), c.clock(), args, &stdout, &stderr)
	text := stderr.String()
	r := oneRecord(t, out)
	q := queryResult(t, r, "lag")
	if !passOrIncomplete(code) || q.Status != loadtest.StatusPass || q.Value == nil || *q.Value != 9 {
		t.Fatalf("exit %d, %+v %v: %s", code, q, r.Reasons, text)
	}
	if q.Confirmation == nil || len(q.Confirmation.Values) != 2 || *q.Confirmation.Values[0] != 5 || *q.Confirmation.Values[1] != 6 || *q.Confirmation.Median != 6 {
		t.Errorf("confirmation %+v", q.Confirmation)
	}
	lag, events := s.askedFor("l"), s.askedFor("c")
	if len(lag) != 3 || len(events) != 3 || len(r.Repetitions) != 2 || len(c.sleeps) != 6 {
		t.Fatalf("lag %v, events %v, %d repetitions, %d sleeps", lag, events, len(r.Repetitions), len(c.sleeps))
	}
	previous := *r.Window
	for i, rep := range r.Repetitions {
		w := rep.Window
		if w == nil || !w.Start.After(previous.Evaluate) || rep.Error != "" || rep.Cancelled || len(rep.Metrics) != 1 {
			t.Fatalf("repetition %d: %+v", i+1, rep)
		}
		// The time and the range of the queries are those of the repetition, not of the first run.
		want := strconv.FormatInt(w.Evaluate.Unix(), 10) + ".000 l[" + strconv.Itoa(int(w.Range.Seconds())) + "s]"
		if lag[i+1] != want {
			t.Errorf("repetition %d was asked %q, want %q", i+1, lag[i+1], want)
		}
		previous = *w
	}
	if got := runFiles(t, filepath.Join(out, r.RunID, "runs")); !slices.Equal(got, []string{"1.json", "repeat1.1.json", "repeat2.1.json"}) {
		t.Errorf("run files %v", got)
	}
	if n := benchLines(t, filepath.Join(out, r.RunID, "all.txt")); n != 1 {
		t.Errorf("%d benchmark lines in the record", n)
	}
	if n := benchLines(t, bench); n != 1 {
		t.Errorf("%d benchmark lines in --bench", n)
	}
	if n := strings.Count(stdout.String(), `"scenario"`); n != 1 {
		t.Errorf("%d results on stdout", n)
	}
	if n := cpuProfiles.Load(); n != 1 {
		t.Errorf("%d CPU profiles of the server", n)
	}
}

func TestAConfirmedSlowTimingIsFAIL(t *testing.T) {
	s := slowStack(t, "9", "9", "9")
	out := t.TempDir()
	code, text := s.run(context.Background(), &fakeClock{t: epoch}, out, smallRun...)
	r := oneRecord(t, out)
	if code != 1 || r.Verdict != loadtest.VerdictFail || len(r.Repetitions) != 2 || queryResult(t, r, "lag").Status != loadtest.StatusFail {
		t.Fatalf("exit %d, %s %v: %s", code, r.Verdict, r.Reasons, text)
	}
}

func TestNothingIsRepeatedWhenNoTimingIsSlow(t *testing.T) {
	for name, events := range map[string]float64{"all within": 5, "a count above": 4} {
		s := slowStack(t)
		s.limits(t, "fanout", "fanout", smallLoad, events)
		out, c := t.TempDir(), &fakeClock{t: epoch}
		code, text := s.run(context.Background(), c, out, smallRun...)
		r := oneRecord(t, out)
		if len(s.asked) != 2 || len(c.sleeps) != 2 || len(r.Repetitions) != 0 {
			t.Errorf("%s: asked %v, %d sleeps, %d repetitions", name, s.asked, len(c.sleeps), len(r.Repetitions))
		}
		if q := queryResult(t, r, "events"); events == 4 && (code != 1 || q.Status != loadtest.StatusFail || q.Confirmation != nil) {
			t.Errorf("%s: exit %d, %+v: %s", name, code, q, text)
		}
	}
}

func TestARepetitionThatCannotSayLeavesTheSlowTimingNotJudged(t *testing.T) {
	for value, want := range map[string]int{"": 3, "NaN": 3, "error": 4, "unreachable": 4} {
		s := slowStack(t, "9", "9", value)
		out := t.TempDir()
		code, text := s.run(context.Background(), &fakeClock{t: epoch}, out, smallRun...)
		r := oneRecord(t, out)
		if q := queryResult(t, r, "lag"); code != want || q.Status != loadtest.StatusNotJudged || q.Confirmation == nil {
			t.Errorf("%q: exit %d, want %d: %+v %v: %s", value, code, want, q, r.Reasons, text)
		}
	}
}

// notConfirmed checks a record whose slow lag could not be confirmed.
func notConfirmed(t *testing.T, r loadtest.RunRecord) {
	t.Helper()
	q := queryResult(t, r, "lag")
	if q.Status != loadtest.StatusNotJudged || q.Confirmation == nil || len(q.Confirmation.Values) != 0 ||
		!strings.Contains(q.Reason, "not confirmed") || r.Verdict == loadtest.VerdictFail || r.Verdict == loadtest.VerdictPass {
		t.Errorf("%s: %+v %s %v", r.Case, q, r.Verdict, r.Reasons)
	}
}

func TestACancelBeforeOrDuringARepetitionStillWritesTheRecordWithoutAFAIL(t *testing.T) {
	// Sleeps 3 and 4 are the pauses before and after the load of the first repetition.
	for name, at := range map[string]int{"between the judgement and the repetitions": 0, "before the load": 3, "after the load": 4, "in the second": 6} {
		s := slowStack(t, "9", "9", "9")
		ctx, cancel := context.WithCancel(context.Background())
		c := &fakeClock{t: epoch}
		if at == 0 {
			c.onNow = func() { // the first reading after both queries were answered
				if len(s.askedFor("l")) == 1 && len(s.askedFor("c")) == 1 {
					cancel()
				}
			}
		} else {
			c.onWait = func(n int) {
				if n == at {
					cancel()
				}
			}
		}
		out := t.TempDir()
		code, text := s.run(ctx, c, out, smallRun...)
		cancel()
		r := oneRecord(t, out)
		if code != 5 || !r.Cancelled {
			t.Errorf("%s: exit %d, cancelled %v: %s", name, code, r.Cancelled, text)
		}
		notConfirmed(t, r)
		if at == 0 && (len(c.sleeps) != 2 || len(r.Repetitions) != 0) {
			t.Errorf("%s: %d sleeps, %d repetitions", name, len(c.sleeps), len(r.Repetitions))
		}
		if at > 0 && (len(r.Repetitions) == 0 || !r.Repetitions[len(r.Repetitions)-1].Cancelled) {
			t.Errorf("%s: repetitions %+v", name, r.Repetitions)
		}
	}
}

// slowSuite is a smoke suite whose first two cases have a limit.
func slowSuite(t *testing.T, lag ...string) *judgeStack {
	t.Helper()
	s := newJudgeStack(t)
	s.timing(t)
	s.limits(t, "smoke", "fanout-followers-2", smokeFanoutLoad, 5)
	many := loadtest.Load{Scenario: "many", Params: map[string]string{"conversations": "2", "followers_per": "2", "events": "6", "interval": "100ms"}, Warmup: 2, Runs: 3, Transport: "ws"}
	s.limits(t, "smoke", "many-conversations-2", many, 5)
	s.values = map[string][]string{"l": lag}
	return s
}

func caseRecords(t *testing.T, out string) map[string]loadtest.RunRecord {
	t.Helper()
	byCase := map[string]loadtest.RunRecord{}
	for _, r := range records(t, out) {
		byCase[r.Case] = r
	}
	return byCase
}

func TestASuiteRepeatsOnlyTheSlowCaseAndKeepsItsBenchmarkSamples(t *testing.T) {
	s := slowSuite(t, "9", "5", "5", "5", "9", "9")
	out, c := t.TempDir(), &fakeClock{t: epoch}
	code, text := s.run(context.Background(), c, out, "--suite", "smoke", "--runs", "3")
	rs := caseRecords(t, out)
	slow := rs["fanout-followers-2"]
	if code != 1 || slow.Verdict != loadtest.VerdictFail || len(slow.Repetitions) != 2 {
		t.Fatalf("exit %d, %s %d repetitions %v: %s", code, slow.Verdict, len(slow.Repetitions), slow.Reasons, text)
	}
	if len(s.askedFor("l")) != 6 || len(c.sleeps) != 12 {
		t.Errorf("asked %d times, %d sleeps", len(s.askedFor("l")), len(c.sleeps))
	}
	for name, r := range rs {
		if name != slow.Case && (len(r.Repetitions) != 0 || len(runFiles(t, filepath.Join(out, r.RunID, "runs"))) != 3) {
			t.Errorf("%s was repeated: %+v", name, r.Repetitions)
		}
	}
	want := []string{"1.json", "2.json", "3.json", "repeat1.1.json", "repeat1.2.json", "repeat1.3.json", "repeat2.1.json", "repeat2.2.json", "repeat2.3.json"}
	if got := runFiles(t, filepath.Join(out, slow.RunID, "runs")); !slices.Equal(got, want) {
		t.Errorf("run files %v", got)
	}
	if n := benchLines(t, filepath.Join(out, slow.RunID, "all.txt")); n != 3 {
		t.Errorf("%d benchmark lines in the record", n)
	}
	if n := benchLines(t, filepath.Join(out, "all.txt")); n != 12 {
		t.Errorf("%d benchmark lines of the suite", n)
	}
	if got := runFiles(t, filepath.Join(out, "runs")); len(got) != 12 {
		t.Errorf("run files of the suite %v", got)
	}
}

func TestARepetitionThatFailsStopsTheConfirmationsAndWritesEveryRecord(t *testing.T) {
	s := slowSuite(t, "9", "9")
	c := &fakeClock{t: epoch}
	c.onWait = func(n int) {
		if n == 9 { // the quiet before the load of the first repetition
			_ = s.server.Close()
		}
	}
	out := t.TempDir()
	code, text := s.run(context.Background(), c, out, "--suite", "smoke", "--runs", "3")
	rs := caseRecords(t, out)
	if code != 4 || len(rs) != 4 || len(s.askedFor("l")) != 4 {
		t.Fatalf("exit %d, %d records, asked %d times: %s", code, len(rs), len(s.askedFor("l")), text)
	}
	first, second := rs["fanout-followers-2"], rs["many-conversations-2"]
	notConfirmed(t, first)
	notConfirmed(t, second)
	if first.Verdict != loadtest.VerdictTechnicalError || len(first.Repetitions) != 1 || first.Repetitions[0].Error == "" || first.Cancelled {
		t.Errorf("first: %s %+v", first.Verdict, first.Repetitions)
	}
	if second.Verdict != loadtest.VerdictIncomplete || len(second.Repetitions) != 0 || second.Cancelled {
		t.Errorf("second: %s %+v %v", second.Verdict, second.Repetitions, second.Reasons)
	}
}

func TestASuiteThatEndsEarlyConfirmsNothing(t *testing.T) {
	s := slowSuite(t, "9")
	c := &fakeClock{t: epoch}
	c.onWait = func(n int) {
		if n == 3 { // the quiet before the load of the second case
			_ = s.server.Close()
		}
	}
	out := t.TempDir()
	code, text := s.run(context.Background(), c, out, "--suite", "smoke", "--runs", "3")
	rs := caseRecords(t, out)
	if code != 4 || len(rs) != 2 || len(s.askedFor("l")) != 1 || len(c.sleeps) != 3 {
		t.Fatalf("exit %d, %d records, asked %d times, %d sleeps: %s", code, len(rs), len(s.askedFor("l")), len(c.sleeps), text)
	}
	r := rs["fanout-followers-2"]
	notConfirmed(t, r)
	if len(r.Repetitions) != 0 {
		t.Errorf("repetitions %+v", r.Repetitions)
	}
}

func TestAcceptingNamesWhatWasAboveItsLimitOnce(t *testing.T) {
	s := newJudgeStack(t)
	s.timing(t)
	r, _ := s.judgedRun(t, smallRun...)
	r.Git.Commit = "e84bd5ac" // a test binary records none
	i := slices.IndexFunc(r.Queries, func(q loadtest.QueryResult) bool { return q.Query == "lag" })
	runs := t.TempDir()
	queries := r.Queries
	for n := range 6 {
		r.RunID, r.Queries = "run"+strconv.Itoa(n), slices.Clone(queries)
		if n == 2 {
			r.Queries[i].Status = loadtest.StatusPass
			r.Queries[i].Confirmation = &loadtest.Confirmation{Values: []*float64{new(1.0), new(1.0)}, Median: new(1.0)}
		}
		storeRecord(t, runs, r)
	}
	code, text := runTool("--accept-baseline", "--stress-dir", s.stress, runs)
	if code != 0 || !strings.Contains(text, "above its limit once") || !strings.Contains(text, filepath.Join("run2", "run.json")) ||
		!strings.Contains(text, "lag") || strings.Contains(text, "run3") {
		t.Fatalf("exit %d: %s", code, text)
	}
	b, err := loadtest.ReadBaseline(s.stress, "lab", "fanout", "fanout")
	if err != nil || b == nil || b.Queries["lag"].Series[""] != (loadtest.BaselineStats{Median: 5, Min: 5, Max: 5, N: 6}) {
		t.Fatalf("%+v %v", b, err)
	}
}
