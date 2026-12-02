// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Env says where a result came from. A number without its machine cannot be compared.
type Env struct {
	GoVersion  string `json:"go_version"`
	OS         string `json:"os"`
	CPU        string `json:"cpu"`
	GOMAXPROCS int    `json:"gomaxprocs"`
	Commit     string `json:"commit"`
}

// Phase is what one phase of a run measured. Only the steady phase is compared.
type Phase struct {
	Duration   time.Duration
	Events     int64 // events the senders sent
	Deliveries int64 // events the followers received
	Lost       int64 // an event a follower never received
	Duplicates int64 // an event a follower received twice
	Reordered  int64 // an event a follower received out of sequence
	Errors     int64 // commands or connections that failed
	// MaxScheduleLag is the largest delay between the intended send time of a command and the
	// moment the generator sent it. A generator that is behind its schedule measures itself.
	MaxScheduleLag time.Duration
	Latency        *Histogram // intended send time to receipt at a follower
}

// Result is one run of one scenario.
type Result struct {
	Scenario string
	Params   map[string]string
	Seed     uint64
	Env      Env
	Steady   Phase
	// Server is what the server counted over the whole run (set up, warm-up, measured phase and
	// drain), when the server runs in this process.
	Server  map[string]float64
	Process ProcessDelta
}

// MaxUsableScheduleLag is the schedule delay above which a run is "generator-bound": the
// numbers describe the generator, not the server. At send intervals of 5 to 10 ms it is half
// an interval or more, so "usable" says little there.
const MaxUsableScheduleLag = 5 * time.Millisecond

// Usable reports whether the run may be used in a comparison: the generator kept its schedule
// and every follower saw every event once, in order, with no error.
func (r Result) Usable() bool {
	p := r.Steady
	return p.MaxScheduleLag <= MaxUsableScheduleLag && p.Lost == 0 && p.Duplicates == 0 && p.Reordered == 0 && p.Errors == 0
}

var quantiles = []struct {
	name string
	q    float64
}{{"p50", 0.5}, {"p90", 0.9}, {"p95", 0.95}, {"p99", 0.99}, {"p999", 0.999}}

type jsonPhase struct {
	DurationNS     int64            `json:"duration_ns"`
	Events         int64            `json:"events"`
	Deliveries     int64            `json:"deliveries"`
	Lost           int64            `json:"lost"`
	Duplicates     int64            `json:"duplicates"`
	Reordered      int64            `json:"reordered"`
	Errors         int64            `json:"errors"`
	MaxScheduleLag int64            `json:"max_schedule_lag_ns"`
	Clamped        int64            `json:"clamped"`
	Percentiles    map[string]int64 `json:"percentiles"`
	MaxNS          int64            `json:"max_ns"`
}

type jsonResult struct {
	Scenario string             `json:"scenario"`
	Params   map[string]string  `json:"params"`
	Seed     uint64             `json:"seed"`
	Env      Env                `json:"env"`
	Usable   bool               `json:"usable"`
	Steady   jsonPhase          `json:"steady"`
	Server   map[string]float64 `json:"server,omitempty"`
	Process  ProcessDelta       `json:"process,omitzero"`
}

// WriteJSON writes the result for people and tools.
func (r Result) WriteJSON(w io.Writer) error {
	p := r.Steady
	jp := jsonPhase{
		DurationNS: int64(p.Duration), Events: p.Events, Deliveries: p.Deliveries, Lost: p.Lost,
		Duplicates: p.Duplicates, Reordered: p.Reordered, Errors: p.Errors,
		MaxScheduleLag: int64(p.MaxScheduleLag), Percentiles: map[string]int64{},
	}
	if p.Latency != nil {
		jp.Clamped, jp.MaxNS = p.Latency.Clamped(), int64(p.Latency.Max())
		for _, q := range quantiles {
			jp.Percentiles[q.name] = int64(p.Latency.Quantile(q.q))
		}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(jsonResult{Scenario: r.Scenario, Params: r.Params, Seed: r.Seed, Env: r.Env, Usable: r.Usable(), Steady: jp, Server: r.Server, Process: r.Process}); err != nil {
		return fmt.Errorf("encode result: %w", err)
	}
	return nil
}

// WriteBench writes one line in Go benchmark format, so that benchstat compares load runs with
// the statistics it uses for benchmarks: a name, an iteration count of one, then value and unit
// pairs. Parameters are sorted in the name so that it does not depend on map order.
func (r Result) WriteBench(w io.Writer) error {
	var name strings.Builder
	name.WriteString("BenchmarkLoad/" + r.Scenario)
	for _, k := range slices.Sorted(maps.Keys(r.Params)) {
		name.WriteString("/" + k + "=" + r.Params[k])
	}
	p := r.Steady
	var sb strings.Builder
	sb.WriteString(name.String() + " 1")
	add := func(v float64, unit string) { sb.WriteString(" " + strconv.FormatFloat(v, 'g', -1, 64) + " " + unit) }
	if p.Latency != nil {
		for _, q := range quantiles {
			add(float64(p.Latency.Quantile(q.q)), q.name+"-ns")
		}
		add(float64(p.Latency.Max()), "max-ns")
	}
	if p.Duration > 0 {
		add(float64(p.Events)/p.Duration.Seconds(), "events/s")
	}
	add(float64(p.Lost), "lost")
	add(float64(p.Duplicates), "duplicates")
	add(float64(p.Reordered), "reordered")
	add(float64(p.Errors), "errors")
	_, err := fmt.Fprintln(w, sb.String())
	return err
}
