// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleRunID = "20261125T101500Z-e84bd5ac-cp-load-rest"

func sampleRun() RunRecord {
	return RunRecord{
		Suite: "cp-load-rest", Category: "load", Plane: "control",
		StartedAt: time.Date(2026, 11, 25, 11, 15, 0, 0, time.FixedZone("CET", 3600)),
		Duration:  10 * time.Minute,
		Git:       GitInfo{Commit: "e84bd5ac"},
		Build:     BuildInfo{GoVersion: "go1.27.4", Tags: []string{"integration"}},
		Environment: RunEnvironment{
			Name: "linux-host-1", OS: "linux", CPU: "test-cpu", GOMAXPROCS: 16,
			Postgres: "17.6", PoolMaxConns: 32, Transport: "rest", GeneratorSharesProcess: true,
		},
		Target: RunTarget{
			Name: "local", Class: "started", StatedEnvironment: "local", EffectsMode: "sandbox",
			Control: "in-process", Conversation: "in-process", Build: "unknown",
		},
		Runner:  Runner{ID: "linux-host-1", Kind: "timer", Location: "same host"},
		Cleanup: Cleanup{Done: true},
		Seed:    1,
		Params:  map[string]string{"workers": "24", "accounts": "2"},
		Objectives: Objectives{
			File: "stress/objectives.json", SHA256: "0000",
			Applied: []Objective{{Metric: "latency", Op: "ListAgents", Quantile: "p99", MaxNS: 250000000}},
		},
		Metrics: []Metric{{
			Name: "latency", Op: "ListAgents", Unit: "ns", Count: 12000,
			P50: 1e6, P90: 2e6, P95: 3e6, P99: 4e6, P999: 5e6, Max: 6e6, RatePerS: 20,
			Outcomes: map[string]int64{"OK": 11967, "ABORTED": 33},
		}},
		Series:    []Series{{Name: "goroutines", Process: "gateway", Unit: "count", Interval: 10 * time.Second, Values: []float64{40, 42, 41}}},
		Faults:    []Fault{{At: time.Second, Kind: "pg_terminate_backend", RecoveredAfter: 2 * time.Second}},
		Oracle:    []OracleResult{{Rule: "CP-G1", Status: StatusPass}},
		Generator: Generator{Usable: true},
	}
}

func newWriter(t *testing.T, secrets ...string) *Writer {
	t.Helper()
	w, err := NewWriter(t.TempDir(), sampleRunID, secrets...)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// A checkout may turn the golden files' line ends into CRLF.
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// The record and the benchmark lines of one run are exactly the golden files, and the report
// holds what a person looks for.
func TestTheWriterWritesTheGoldenRunDirectory(t *testing.T) {
	w := newWriter(t)
	got, err := w.Finish(sampleRun())
	if err != nil {
		t.Fatal(err)
	}
	if got.Verdict != VerdictPass || got.ExitCode() != 0 {
		t.Fatalf("verdict %s, exit %d, reasons %v", got.Verdict, got.ExitCode(), got.Reasons)
	}
	if filepath.Base(w.Dir()) != sampleRunID {
		t.Fatalf("run directory %s is not named by the run id", w.Dir())
	}
	// The digest in the golden record is that of the golden benchmark lines.
	sum := sha256.Sum256([]byte(readFile(t, filepath.Join("testdata", "all.golden.txt"))))
	for file, golden := range map[string]string{"run.json": "run.golden.json", "all.txt": "all.golden.txt"} {
		have := readFile(t, filepath.Join(w.Dir(), file))
		want := strings.ReplaceAll(readFile(t, filepath.Join("testdata", golden)), "SHA_OF_ALL", hex.EncodeToString(sum[:]))
		if have != want {
			t.Errorf("%s differs from testdata/%s:\n%s", file, golden, have)
		}
	}
	report := readFile(t, filepath.Join(w.Dir(), "report.md"))
	if !strings.HasPrefix(report, "# Stress run cp-load-rest: PASS\n") {
		t.Errorf("report.md does not start with the verdict:\n%s", report)
	}
	for _, row := range []string{
		"| Run | " + sampleRunID + " |",
		"| Target | local (started, local, sandbox) |",
		"| Seed | 1 |",
		"| Params | accounts=2 workers=24 |",
		"| Generator | usable, max schedule lag 0s |",
		"| Cleanup | done, 0 leftovers |",
		"| latency | ListAgents | ns | 12000 | 20 | 1ms | 3ms | 4ms | 6ms | 0 | ABORTED=33 OK=11967 |",
		"| CP-G1 | PASS | 0 |  |",
		"| 1s | pg_terminate_backend | 2s |",
		"| goroutines | gateway | count | 10s | 3 | 40 | 41 |",
		"| bench | all.txt |",
	} {
		if !strings.Contains(report, row+"\n") {
			t.Errorf("report.md lacks the line %q:\n%s", row, report)
		}
	}
}

// A report of a failed run says why before anything else, and one cell never breaks a table.
func TestTheReportOfAFailedRunNamesReasonsLeftoversAndCrashers(t *testing.T) {
	r := sampleRun()
	r.Oracle = []OracleResult{{Rule: "CP-A1", Status: StatusFail, Violations: 1, Sample: []string{"a|b\nc"}}}
	r.Cleanup.Leftovers = []string{"account stress-1"}
	r.Fuzz = []FuzzResult{{Package: "p", Target: "FuzzX", Execs: 9, Crashers: []Crasher{{CorpusPath: "testdata/fuzz/FuzzX/a", Summary: "panic"}}}}
	r.Objectives.Applied[0].MaxNS = 1
	w := newWriter(t)
	if _, err := w.Finish(r); err != nil {
		t.Fatal(err)
	}
	report := readFile(t, filepath.Join(w.Dir(), "report.md"))
	for _, want := range []string{
		"# Stress run cp-load-rest: FAIL\n", "## Reasons\n", "- rule CP-A1 failed", "- objective missed",
		`| CP-A1 | FAIL | 1 | a\|b c |`, "- account stress-1\n", "| p | FuzzX | 9 | testdata/fuzz/FuzzX/a: panic |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report.md lacks %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "## Warnings") {
		t.Errorf("a missed objective is a reason, not a warning:\n%s", report)
	}
}

// A record written before objectives lost their "enforced" flag still decodes.
func TestARecordWithTheOldEnforcedFlagStillDecodes(t *testing.T) {
	var r RunRecord
	if err := json.Unmarshal([]byte(`{"schema":"robotelos.stressrun/1","objectives":{"file":"f","enforced":false,"applied":[]}}`), &r); err != nil {
		t.Fatal(err)
	}
	if r.Schema != RunSchema || r.Objectives.File != "f" {
		t.Errorf("record %+v", r)
	}
}

// The limit of a query is stored when there is one and left out when there is none; a record
// written before the field existed still loads, with no limit.
func TestTheLimitOfAQueryResultIsOmittedWhenThereIsNone(t *testing.T) {
	without, err := json.Marshal(QueryResult{Query: "q", Status: StatusNotJudged})
	if err != nil || strings.Contains(string(without), `"limit"`) {
		t.Errorf("%s %v", without, err)
	}
	with, err := json.Marshal(QueryResult{Query: "q", Status: StatusPass, Limit: new(1.5)})
	if err != nil || !strings.Contains(string(with), `"limit":1.5`) {
		t.Errorf("%s %v", with, err)
	}
	var back QueryResult
	if err := json.Unmarshal(with, &back); err != nil || back.Limit == nil || *back.Limit != 1.5 {
		t.Errorf("%+v %v", back, err)
	}
	var old QueryResult
	if err := json.Unmarshal([]byte(`{"query":"q","series":"","status":"PASS","value":1,"baseline":null,"error":"","unreachable":false,"reason":""}`), &old); err != nil || old.Limit != nil || old.Status != StatusPass {
		t.Errorf("%+v %v", old, err)
	}
}

// Case results are kept as robotelos-load writes them, with their benchmark lines in all.txt, and
// every file is listed as an artifact with its digest.
func TestResultsAndFilesBecomeArtifacts(t *testing.T) {
	w := newWriter(t)
	if err := w.AddResult("fanout.1", sampleResult()); err != nil {
		t.Fatal(err)
	}
	if err := w.AddFile("go-test", "go-test.json", []byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.AddFile("evidence", "evidence/seed.txt", []byte("7\n")); err != nil {
		t.Fatal(err)
	}
	got, err := w.Finish(sampleRun())
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, a := range got.Artifacts {
		paths = append(paths, a.Path)
		if len(a.SHA256) != 64 {
			t.Errorf("%s: no digest", a.Path)
		}
	}
	want := "all.txt evidence/seed.txt go-test.json runs/fanout.1.json"
	if strings.Join(paths, " ") != want {
		t.Fatalf("artifacts %v, want %s", paths, want)
	}
	all := readFile(t, filepath.Join(w.Dir(), "all.txt"))
	if !strings.Contains(all, "BenchmarkLoad/fanout/") || !strings.Contains(all, "BenchmarkStress/cp-load-rest/") {
		t.Fatalf("all.txt:\n%s", all)
	}
}

// A planted token is in no file of the run directory, whatever way it got in and however it is
// escaped.
func TestASecretIsInNoFileOfTheRunDirectory(t *testing.T) {
	const token = `tok-<planted>&"secret"|x/y+z`
	w := newWriter(t, token, "")
	r := sampleRun()
	r.Params["token"] = token
	r.Target.Control = "https://host.example/x?t=" + url.QueryEscape(token)
	r.Error = "401 for " + token
	r.Metrics[0].Outcomes[token] = 1
	r.Oracle[0].Sample = []string{"row " + token}
	res := sampleResult()
	res.Params["auth"] = token
	if err := w.AddResult("case.1", res); err != nil {
		t.Fatal(err)
	}
	quoted, err := json.Marshal(token)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.AddFile("go-test", "go-test.json", []byte("raw "+token+"\n"+string(quoted)+"\n")); err != nil {
		t.Fatal(err)
	}
	// A file that something else put there, past the writer.
	if err := os.WriteFile(filepath.Join(w.Dir(), "evidence-journal.txt"), []byte("Bearer "+token), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Finish(r); err != nil {
		t.Fatal(err)
	}
	needles := []string{"planted", url.QueryEscape(token)}
	files := 0
	err = filepath.WalkDir(w.Dir(), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		b, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read a run file: %w", err)
		}
		for _, n := range needles {
			if bytes.Contains(b, []byte(n)) {
				t.Errorf("%s holds the token:\n%s", path, b)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 6 {
		t.Fatalf("only %d files were checked", files)
	}
}

// Credentials in an address are removed even when nobody declared them as a secret.
func TestTargetAddressesCarryNoCredentials(t *testing.T) {
	w := newWriter(t)
	r := sampleRun()
	r.Target.Control = "https://alice:hunter2@control.example:8443/api"
	got, err := w.Finish(r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Target.Control != "https://control.example:8443/api" {
		t.Fatalf("control = %q", got.Target.Control)
	}
}

func TestTheWriterRefusesWhatItCannotKeepSafe(t *testing.T) {
	if _, err := NewWriter(t.TempDir(), sampleRunID, "short"); err == nil {
		t.Error("a secret too short to redact was accepted")
	}
	for _, id := range []string{"", ".", "..", "a/b", `a\b`, "x-planted-token"} {
		if _, err := NewWriter(t.TempDir(), id, "planted-token"); err == nil {
			t.Errorf("run id %q was accepted", id)
		}
	}
	w := newWriter(t, "planted-token")
	for _, p := range []string{"", "../x", "/abs", "run.json", "report.md", "all.txt", "evidence/planted-token"} {
		if err := w.AddFile("evidence", p, nil); err == nil {
			t.Errorf("file %q was accepted", p)
		}
	}
	if err := w.AddResult("../x", sampleResult()); err == nil {
		t.Error("a case name with a path was accepted")
	}
	if _, err := NewWriter(filepath.Dir(w.Dir()), sampleRunID); err == nil {
		t.Error("an existing run directory was overwritten")
	}
	r := sampleRun()
	r.RunID = "other"
	if _, err := w.Finish(r); err == nil {
		t.Error("a record of another run was accepted")
	}
}

// A relative output directory is resolved from the repository root (the directory with go.mod),
// never from the package a test happens to run in.
func TestARelativeOutputDirectoryIsResolvedFromTheRepositoryRoot(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	got, err := OutDir("stress-runs")
	if err != nil || got != filepath.Join(root, "stress-runs") {
		t.Fatalf("OutDir = %q, %v; want under %s", got, err, root)
	}
	abs := t.TempDir()
	if got, err := OutDir(abs); err != nil || got != abs {
		t.Fatalf("OutDir(abs) = %q, %v", got, err)
	}
	if _, err := OutDir(""); err == nil {
		t.Error("an empty directory was accepted")
	}
	t.Chdir(t.TempDir())
	if got, err := OutDir("stress-runs"); err == nil {
		t.Errorf("outside a repository a relative directory gave %q", got)
	}
}

func TestRunIDAndLatencyMetric(t *testing.T) {
	r := sampleRun()
	if got := NewRunID(r.StartedAt, "e84bd5ac1234567-dirty", "cp-load-rest"); got != sampleRunID {
		t.Errorf("run id %q", got)
	}
	if got := NewRunID(r.StartedAt, "", "s"); got != "20261125T101500Z-unknown-s" {
		t.Errorf("run id without a commit %q", got)
	}
	m := LatencyMetric("latency", "ListAgents", sampleResult().Steady.Latency, 10*time.Second)
	if m.Unit != "ns" || m.Count != 1000 || m.RatePerS != 100 || m.P50 < 499e6 || m.P50 > 501e6 || m.Max < 999e6 {
		t.Errorf("metric %+v", m)
	}
}

// A secret in the name of a file or a directory cannot be redacted away: it is removed and the run
// reports an error.
func TestAFileOrDirectoryNamedAfterASecretIsRemovedAndReported(t *testing.T) {
	const token = "planted-token-in-a-name"
	w, err := NewWriter(t.TempDir(), sampleRunID, token)
	if err != nil {
		t.Fatal(err)
	}
	named := []string{filepath.Join(w.Dir(), "evidence-"+token+".txt"), filepath.Join(w.Dir(), "dir-"+token)}
	if err := os.WriteFile(named[0], []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(named[1], "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Finish(RunRecord{}); err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("Finish = %v, want an error that does not repeat the secret", err)
	}
	for _, name := range named {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Errorf("%s was kept: %v", filepath.Base(name), err)
		}
	}
}
