// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import "time"

// RunSchema names the format of run.json. Design: docs/architecture/stress-test-plan.md, 8.2.
const RunSchema = "robotelos.stressrun/1"

// RunRecord is the record of one run of a suite: an envelope around the results. Durations are
// written in nanoseconds. Schema, RunID, Verdict, Reasons and Artifacts are set by the Writer;
// the runner fills the rest, with Warnings for what it has to say beside the verdict. The zero
// values of Generator and Cleanup say "not usable" and "not done", so a runner that forgets
// them does not get a PASS.
type RunRecord struct {
	Schema      string            `json:"schema"`
	RunID       string            `json:"run_id"`
	Suite       string            `json:"suite"`
	Case        string            `json:"case,omitempty"` // the case of a suite, empty for a single run
	Scenario    string            `json:"scenario,omitempty"`
	Window      *Window           `json:"window,omitempty"` // of a judged run
	Category    string            `json:"category"`         // fuzz, race, load, soak or integrity
	Plane       string            `json:"plane"`            // control or data
	StartedAt   time.Time         `json:"started_at"`
	Duration    time.Duration     `json:"duration_ns"`
	Git         GitInfo           `json:"git"`
	Build       BuildInfo         `json:"build"`
	Environment RunEnvironment    `json:"environment"`
	Target      RunTarget         `json:"target"`
	Runner      Runner            `json:"runner"`
	Caps        Caps              `json:"caps"`
	Cleanup     Cleanup           `json:"cleanup"`
	Seed        uint64            `json:"seed"`
	Params      map[string]string `json:"params"`
	Load        *Load             `json:"load,omitempty"` // of a load run
	Objectives  Objectives        `json:"objectives"`
	Metrics     []Metric          `json:"metrics"`
	Series      []Series          `json:"series"`
	Faults      []Fault           `json:"faults"`
	Oracle      []OracleResult    `json:"oracle"`
	Fuzz        []FuzzResult      `json:"fuzz"`
	Queries     []QueryResult     `json:"queries"` // the fixed queries and what they say
	// Repetitions are the further runs of the case that were made to confirm a slow timing.
	Repetitions []Repetition `json:"repetitions,omitempty"`
	Generator   Generator    `json:"generator"`
	Cancelled   bool         `json:"cancelled"` // the run was stopped before its end
	Error       string       `json:"error"`     // why the run could not be carried out
	Verdict     Verdict      `json:"verdict"`
	Reasons     []string     `json:"reasons"`  // why the verdict is not PASS
	Warnings    []string     `json:"warnings"` // what does not change the verdict
	Artifacts   []Artifact   `json:"artifacts"`
}

// Load is the load a run put on its target. A baseline is of one load, and a run of another is
// not compared with it. The drain and the seed are not part of it.
type Load struct {
	Scenario  string            `json:"scenario"`
	Params    map[string]string `json:"params"` // those of the scenario, as in the record
	Warmup    int               `json:"warmup"` // events before the measured ones; not in Params, which name benchmarks
	Runs      int               `json:"runs"`
	Transport string            `json:"transport"`
	// Agent is the agent the conversations of the load were created with. A record or a baseline
	// written before loads named their agent has none, which reads as the mock (AgentOrMock).
	Agent string `json:"agent,omitempty"`
}

// GitInfo is the source the run was made from.
type GitInfo struct {
	Commit string `json:"commit"`
	Dirty  bool   `json:"dirty"`
}

// BuildInfo says how the runner was built.
type BuildInfo struct {
	GoVersion string   `json:"go_version"`
	Race      bool     `json:"race"`
	Tags      []string `json:"tags"`
}

// RunEnvironment is the machine and the stack, with the resource limits that applied.
type RunEnvironment struct {
	Name                   string `json:"name"`
	OS                     string `json:"os"`
	CPU                    string `json:"cpu"`
	GOMAXPROCS             int    `json:"gomaxprocs"`
	MemoryBytes            uint64 `json:"memory_bytes"`
	Postgres               string `json:"postgres"`
	PoolMaxConns           int    `json:"pool_max_conns"`
	Transport              string `json:"transport"`
	GeneratorSharesProcess bool   `json:"generator_shares_process"`
}

// RunTarget is what the run was made against. Control and Conversation are addresses; the
// Writer removes the user part of a URL.
type RunTarget struct {
	Name              string `json:"name"`
	Class             string `json:"class"`
	StatedEnvironment string `json:"stated_environment"` // only what the server states
	// ExpectedEnvironment is what the caller of the runner says the target is.
	ExpectedEnvironment string `json:"expected_environment,omitempty"`
	EffectsMode         string `json:"effects_mode"`
	Control             string `json:"control"`
	Conversation        string `json:"conversation"`
	Build               string `json:"build"` // "unknown" when the target states none
	Shared              bool   `json:"shared"`
}

// Runner is the process that made the run.
type Runner struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Location string `json:"location"`
}

// Caps are the limits that applied; zero means no cap was set.
type Caps struct {
	CallsPerS   float64       `json:"calls_per_s"`
	Connections int           `json:"connections"`
	Duration    time.Duration `json:"duration_ns"`
	Rows        int64         `json:"rows"`
}

// Cleanup is the removal of what the run created. A run with a leftover cannot be PASS.
type Cleanup struct {
	Done      bool     `json:"done"`
	Leftovers []string `json:"leftovers"`
	// DataLeftOnDisposable says that data was left on a target its owner calls disposable.
	DataLeftOnDisposable bool `json:"data_left_on_disposable,omitempty"`
}

// Objectives are the absolute limits the run was held against. A missed one is FAIL.
type Objectives struct {
	File    string      `json:"file"`
	SHA256  string      `json:"sha256"`
	Applied []Objective `json:"applied"`
}

// Objective is the largest value one quantile (p50, p90, p95, p99, p999 or max) of one metric
// of one operation may have.
type Objective struct {
	Metric   string `json:"metric"`
	Op       string `json:"op"`
	Quantile string `json:"quantile"`
	MaxNS    int64  `json:"max_ns"`
}

// Metric is what was measured for one operation, in Unit.
type Metric struct {
	Name     string           `json:"name"`
	Op       string           `json:"op"`
	Unit     string           `json:"unit"`
	Count    int64            `json:"count"`
	P50      float64          `json:"p50"`
	P90      float64          `json:"p90"`
	P95      float64          `json:"p95"`
	P99      float64          `json:"p99"`
	P999     float64          `json:"p999"`
	Max      float64          `json:"max"`
	RatePerS float64          `json:"rate_per_s"`
	Outcomes map[string]int64 `json:"outcomes"`
	// Failures counts the outcomes the suite does not accept. Any one makes the run FAIL.
	Failures int64 `json:"failures"`
}

// LatencyMetric is the Metric of a latency histogram recorded over d. The caller adds the
// outcomes and the failures.
func LatencyMetric(name, op string, h *Histogram, d time.Duration) Metric {
	m := Metric{
		Name: name, Op: op, Unit: "ns", Count: h.Count(),
		P50: float64(h.Quantile(0.5)), P90: float64(h.Quantile(0.9)), P95: float64(h.Quantile(0.95)),
		P99: float64(h.Quantile(0.99)), P999: float64(h.Quantile(0.999)), Max: float64(h.Max()),
	}
	if d > 0 {
		m.RatePerS = float64(m.Count) / d.Seconds()
	}
	return m
}

// Series is one resource of one process, sampled every Interval.
type Series struct {
	Name     string        `json:"name"`
	Process  string        `json:"process"`
	Unit     string        `json:"unit"`
	Interval time.Duration `json:"interval_ns"`
	Values   []float64     `json:"values"`
}

// Fault is a fault the run injected, At after its start.
type Fault struct {
	At             time.Duration `json:"at_ns"`
	Kind           string        `json:"kind"`
	RecoveredAfter time.Duration `json:"recovered_after_ns"`
}

// OracleResult is one rule of the integrity check. A property a test asserts is a rule too.
type OracleResult struct {
	Rule       string   `json:"rule"`
	Status     Status   `json:"status"`
	Violations int64    `json:"violations"`
	Sample     []string `json:"sample"`
}

// FuzzResult is one fuzz target that ran.
type FuzzResult struct {
	Package  string        `json:"package"`
	Target   string        `json:"target"`
	Fuzztime time.Duration `json:"fuzztime_ns"`
	Execs    int64         `json:"execs"`
	Crashers []Crasher     `json:"crashers"`
}

// Crasher is an input that made a fuzz target fail.
type Crasher struct {
	CorpusPath string `json:"corpus_path"`
	Summary    string `json:"summary"`
}

// Generator says whether the numbers describe the system under test and not the generator.
type Generator struct {
	Usable         bool          `json:"usable"`
	MaxScheduleLag time.Duration `json:"max_schedule_lag_ns"`
}

// Artifact is a file of the run directory.
type Artifact struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"` // relative to the run directory, with forward slashes
	SHA256 string `json:"sha256"`
}

// QueryResult is what one query of stress/queries.json says about the run, for one label set.
// Value is nil when there was no data; it is never NaN or infinite. Reason is set whenever there
// is something to tell a person: a failure, why it was not judged, or an improvement.
type QueryResult struct {
	Query  string `json:"query"`
	Hash   string `json:"hash,omitempty"` // Query.Hash of the query as it stands in the query file
	Series string `json:"series"`         // the label set, empty for a series without labels or no data
	// Status is PASS, FAIL, NOT_APPLICABLE or NOT_JUDGED.
	Status      Status         `json:"status"`
	Value       *float64       `json:"value"`
	Baseline    *BaselineStats `json:"baseline"`
	Error       string         `json:"error"`       // why the backend gave no answer
	Unreachable bool           `json:"unreachable"` // the backend could not be reached
	Reason      string         `json:"reason"`
	// Limit is the largest value the baseline allowed for this series. It is set whenever the value
	// was compared with a baseline, and kept through a confirmation.
	Limit *float64 `json:"limit,omitempty"`
	// Confirmation is set on a timing that was above its limit in the first run.
	Confirmation *Confirmation `json:"confirmation,omitempty"`
	// Links is set on a finding: where to look at it in the Grafana the run was judged with.
	Links *Links `json:"links,omitempty"`

	labels map[string]string // of the series in the run, for the links; not stored
}

// Confirmation is what the repetitions say about a timing that was above its limit. Values are
// those of the repetitions, in order, null where one had none, and empty when the timing could
// not be confirmed at all. Median is of the first value and those, null unless all are there.
type Confirmation struct {
	Values []*float64 `json:"values"`
	Median *float64   `json:"median"`
}

// Repetition is one further run of a whole case, with its own window.
type Repetition struct {
	Window    *Window   `json:"window"` // nil when the repetition did not get so far
	Metrics   []Metric  `json:"metrics"`
	Generator Generator `json:"generator"`
	Cancelled bool      `json:"cancelled"`
	Error     string    `json:"error"`
}

// BaselineStats is what the accepted runs measured for one series of one query.
type BaselineStats struct {
	Median float64 `json:"median"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	N      int     `json:"n"`
}
