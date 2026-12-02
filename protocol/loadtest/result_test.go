// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func sampleResult() Result {
	h := NewHistogram()
	for i := 1; i <= 1000; i++ {
		h.Record(time.Duration(i) * time.Millisecond)
	}
	return Result{
		Scenario: "fanout",
		Params:   map[string]string{"subs": "100", "rate": "50"},
		Seed:     7,
		Env:      Env{GoVersion: "go1.27.4", OS: "linux", CPU: "test", GOMAXPROCS: 8, Commit: "abc1234"},
		Steady:   Phase{Duration: 30 * time.Second, Events: 1500, Deliveries: 150000, Latency: h},
	}
}

// The benchmark lines are what benchstat reads: a name, an iteration count of one, then
// value and unit pairs. Parameters are sorted so that a name does not depend on map order.
func TestBenchLinesAreInGoBenchmarkFormat(t *testing.T) {
	var buf bytes.Buffer
	if err := sampleResult().WriteBench(&buf); err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(buf.String())
	if strings.Count(line, "\n") != 0 {
		t.Fatalf("want one line per result, got %q", line)
	}
	re := regexp.MustCompile(`^BenchmarkLoad/fanout/rate=50/subs=100 1( [0-9.e+-]+ [a-z0-9/-]+)+$`)
	if !re.MatchString(line) {
		t.Fatalf("not in benchmark format: %q", line)
	}
	for _, unit := range []string{" p50-ns", " p95-ns", " p99-ns", " max-ns", " events/s", " lost", " duplicates", " reordered", " errors"} {
		if !strings.Contains(line, unit) {
			t.Errorf("missing unit%s in %q", unit, line)
		}
	}
	m := regexp.MustCompile(`([0-9.e+]+) p50-ns`).FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("no p50 in %q", line)
	}
	p50, err := strconv.ParseFloat(m[1], 64)
	if err != nil || p50 < 499e6 || p50 > 501e6 {
		t.Errorf("p50 of 1..1000 ms must be 500 ms within precision, got %q", m[1])
	}
}

// The same result always writes the same line.
func TestBenchLineIsDeterministic(t *testing.T) {
	var a, b bytes.Buffer
	_ = sampleResult().WriteBench(&a)
	_ = sampleResult().WriteBench(&b)
	if a.String() != b.String() {
		t.Fatalf("two writes differ:\n%s\n%s", a.String(), b.String())
	}
}

// The JSON carries the environment and the percentiles, and reads back.
func TestResultJSONCarriesEnvironmentAndPercentiles(t *testing.T) {
	var buf bytes.Buffer
	if err := sampleResult().WriteJSON(&buf); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Scenario string
		Seed     uint64
		Env      Env
		Steady   struct {
			Events      int64
			Percentiles map[string]int64
		}
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, buf.String())
	}
	if got.Scenario != "fanout" || got.Seed != 7 || got.Env.Commit != "abc1234" || got.Env.GOMAXPROCS != 8 {
		t.Fatalf("lost fields: %+v", got)
	}
	if p99 := got.Steady.Percentiles["p99"]; p99 < int64(985*time.Millisecond) || p99 > int64(995*time.Millisecond) {
		t.Fatalf("p99 = %d ns, want about 990 ms", p99)
	}
}

// A run is usable for a comparison only if the generator kept up and nothing was lost.
func TestUsableForComparison(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*Result)
		want bool
	}{
		{"clean", func(*Result) {}, true},
		{"generator at the schedule lag limit", func(r *Result) { r.Steady.MaxScheduleLag = 5 * time.Millisecond }, true},
		{"generator behind its schedule", func(r *Result) { r.Steady.MaxScheduleLag = 5*time.Millisecond + time.Nanosecond }, false},
		{"lost an event", func(r *Result) { r.Steady.Lost = 1 }, false},
		{"duplicate", func(r *Result) { r.Steady.Duplicates = 1 }, false},
		{"reordered", func(r *Result) { r.Steady.Reordered = 1 }, false},
		{"errors", func(r *Result) { r.Steady.Errors = 1 }, false},
	}
	for _, c := range cases {
		r := sampleResult()
		c.mod(&r)
		if got := r.Usable(); got != c.want {
			t.Errorf("%s: Usable = %v, want %v", c.name, got, c.want)
		}
	}
}
