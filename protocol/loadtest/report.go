// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The files the Writer itself writes into a run directory.
const (
	recordFile = "run.json"
	reportFile = "report.md"
	benchFile  = "all.txt"
)

// minSecretLen is the shortest secret that can be redacted without destroying the files.
const minSecretLen = 8

// Writer writes one run directory, <out>/<run_id> (plan 8.3). No declared secret stays in any
// file of it: what goes through the Writer is redacted when it is written, and Finish redacts
// every file of the directory again, so one put there by something else is covered too. A
// secret that is encoded in another way than JSON or URL escaping (base64, compression, a split
// across lines) is not found. It is not safe for concurrent use.
type Writer struct {
	dir, runID string
	secrets    [][]byte // every spelling of every secret, the longest first
	kinds      map[string]string
	bench      bytes.Buffer
	finished   bool
}

// OutDir resolves an output directory: an absolute one stays, a relative one is taken from the
// repository root, the nearest directory above the working directory that holds go.mod. So the
// package a test runs in never decides where a run is kept.
func OutDir(out string) (string, error) {
	if out == "" {
		return "", errors.New("no output directory for the run")
	}
	if filepath.IsAbs(out) {
		return filepath.Clean(out), nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("resolve output directory %s: %w", out, err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, out), nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("resolve output directory %s: no repository root (go.mod) above the working directory; give an absolute path", out)
		}
		dir = parent
	}
}

// NewRunID names a run by its start, its commit and its suite.
func NewRunID(started time.Time, commit, suite string) string {
	commit = strings.TrimSuffix(commit, "-dirty")
	if len(commit) > 8 {
		commit = commit[:8]
	}
	if commit == "" {
		commit = "unknown"
	}
	return started.UTC().Format("20060102T150405Z") + "-" + commit + "-" + suite
}

// NewWriter creates the directory of a new run below out (see OutDir). The secrets are the
// values that must never reach a file: tokens and passwords. Empty ones, an unset variable, are
// skipped. An existing run directory is never written into.
func NewWriter(out, runID string, secrets ...string) (*Writer, error) {
	w := &Writer{runID: runID, kinds: map[string]string{benchFile: "bench"}}
	for _, s := range secrets {
		if s == "" {
			continue
		}
		if err := CheckSecret(s); err != nil {
			return nil, err
		}
		w.secrets = append(w.secrets, spellings(s)...)
	}
	slices.SortStableFunc(w.secrets, func(a, b []byte) int { return len(b) - len(a) })
	if !w.plainName(runID) {
		return nil, errors.New("the run id must be one file name without a secret")
	}
	root, err := OutDir(out)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o750); err != nil {
		return nil, fmt.Errorf("create output directory: %w", err)
	}
	w.dir = filepath.Join(root, runID)
	if err := os.Mkdir(w.dir, 0o750); err != nil {
		return nil, fmt.Errorf("create run directory: %w", err)
	}
	return w, nil
}

// CheckSecret refuses a secret the Writer could not keep out of its files, so that a runner can
// say so before it runs. An empty one is no secret.
func CheckSecret(s string) error {
	if s != "" && len(s) < minSecretLen {
		return fmt.Errorf("a secret of %d bytes is too short to redact (at least %d)", len(s), minSecretLen)
	}
	return nil
}

// spellings are the forms in which a secret appears in what a runner writes.
func spellings(s string) [][]byte {
	forms := []string{s, url.QueryEscape(s), url.PathEscape(s)}
	for _, html := range []bool{true, false} {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(html)
		if err := enc.Encode(s); err == nil {
			quoted := strings.TrimSuffix(b.String(), "\n")
			forms = append(forms, quoted[1:len(quoted)-1])
		}
	}
	out := make([][]byte, 0, len(forms))
	for _, f := range forms {
		out = append(out, []byte(f))
	}
	return out
}

func (w *Writer) redact(data []byte) []byte {
	for _, s := range w.secrets {
		data = bytes.ReplaceAll(data, s, []byte("[REDACTED]"))
	}
	return data
}

func (w *Writer) holdsSecret(s string) bool { return !bytes.Equal(w.redact([]byte(s)), []byte(s)) }

func (w *Writer) plainName(name string) bool {
	return name != "." && filepath.IsLocal(name) && !strings.ContainsAny(name, `/\`) && !w.holdsSecret(name)
}

// Dir is the run directory.
func (w *Writer) Dir() string { return w.dir }

// AddFile writes a file of the run, redacted. The name is relative to the run directory with
// forward slashes, for example "go-test.json" or "evidence/seed.txt"; kind says what it is.
func (w *Writer) AddFile(kind, name string, data []byte) error {
	switch {
	case w.finished:
		return errors.New("the run is already finished")
	case name == "." || path.Clean(name) != name || !filepath.IsLocal(name) || strings.Contains(name, `\`):
		return fmt.Errorf("%q is not a file name inside the run directory", name)
	case name == recordFile || name == reportFile || name == benchFile:
		return fmt.Errorf("%s is written by the writer", name)
	case w.holdsSecret(name):
		return errors.New("a file name holds a secret")
	}
	if err := w.write(name, data); err != nil {
		return err
	}
	w.kinds[name] = kind
	return nil
}

// AddResult keeps one case of a load scenario as runs/<name>.json and adds its benchmark line
// to all.txt.
func (w *Writer) AddResult(name string, r Result) error {
	if !w.plainName(name) {
		return errors.New("a case name must be one file name without a secret")
	}
	var js, line bytes.Buffer
	if err := r.WriteJSON(&js); err != nil {
		return fmt.Errorf("case %s: %w", name, err)
	}
	if err := r.WriteBench(&line); err != nil {
		return fmt.Errorf("case %s: %w", name, err)
	}
	if err := w.AddFile("result", "runs/"+name+".json", js.Bytes()); err != nil {
		return err
	}
	w.bench.Write(w.redact(line.Bytes()))
	return nil
}

func (w *Writer) write(name string, data []byte) error {
	full := filepath.Join(w.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := os.WriteFile(full, w.redact(data), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

// Finish redacts the directory, judges the record and writes all.txt, run.json and report.md.
// It returns the record as written, whose ExitCode is the runner's exit status. When it returns
// an error there is no verdict: the runner exits with ExitTechnicalError.
func (w *Writer) Finish(r RunRecord) (RunRecord, error) {
	if w.finished {
		return RunRecord{}, errors.New("the run is already finished")
	}
	// First, so that a record that cannot be written does not leave a secret behind.
	if err := w.sweep(); err != nil {
		return RunRecord{}, err
	}
	if r.RunID != "" && r.RunID != w.runID {
		return RunRecord{}, fmt.Errorf("the record is of run %s, the directory of run %s", r.RunID, w.runID)
	}
	r, err := w.clean(r)
	if err != nil {
		return RunRecord{}, err
	}
	r = r.Judged()
	r.Reasons, r.Warnings = orEmpty(r.Reasons), orEmpty(r.Warnings)

	// A copy, so that a Finish tried again after a failed write repeats no line.
	bench := bytes.NewBuffer(slices.Clone(w.bench.Bytes()))
	if err := writeMetricLines(bench, r); err != nil {
		return RunRecord{}, err
	}
	if err := w.write(benchFile, bench.Bytes()); err != nil {
		return RunRecord{}, err
	}
	if r.Artifacts, err = w.artifacts(); err != nil {
		return RunRecord{}, err
	}
	var js bytes.Buffer
	enc := json.NewEncoder(&js)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return RunRecord{}, fmt.Errorf("encode run record: %w", err)
	}
	if err := w.write(recordFile, js.Bytes()); err != nil {
		return RunRecord{}, err
	}
	if err := w.write(reportFile, report(r)); err != nil {
		return RunRecord{}, err
	}
	w.finished = true
	return r, nil
}

// clean returns a redacted copy of the record that shares nothing with the caller's, with the
// writer's fields set, no credentials in the addresses and no null in the JSON.
func (w *Writer) clean(r RunRecord) (RunRecord, error) {
	r.Schema, r.RunID, r.StartedAt, r.Artifacts = RunSchema, w.runID, r.StartedAt.UTC(), nil
	r.Target.Control, r.Target.Conversation = withoutUserinfo(r.Target.Control), withoutUserinfo(r.Target.Conversation)
	js, err := json.Marshal(r)
	if err != nil {
		return RunRecord{}, fmt.Errorf("encode run record: %w", err)
	}
	var c RunRecord
	if err := json.Unmarshal(w.redact(js), &c); err != nil {
		return RunRecord{}, fmt.Errorf("redact run record: %w", err)
	}
	c.Build.Tags, c.Cleanup.Leftovers = orEmpty(c.Build.Tags), orEmpty(c.Cleanup.Leftovers)
	c.Params, c.Objectives.Applied = orEmptyMap(c.Params), orEmpty(c.Objectives.Applied)
	c.Metrics, c.Series, c.Faults = orEmpty(c.Metrics), orEmpty(c.Series), orEmpty(c.Faults)
	c.Oracle, c.Fuzz = orEmpty(c.Oracle), orEmpty(c.Fuzz)
	c.Queries = orEmpty(c.Queries)
	for i := range c.Queries {
		if cf := c.Queries[i].Confirmation; cf != nil {
			cf.Values = orEmpty(cf.Values)
		}
	}
	for i := range c.Repetitions {
		c.Repetitions[i].Metrics = orEmpty(c.Repetitions[i].Metrics)
		for j := range c.Repetitions[i].Metrics {
			c.Repetitions[i].Metrics[j].Outcomes = orEmptyMap(c.Repetitions[i].Metrics[j].Outcomes)
		}
	}
	if c.Load != nil {
		c.Load.Params = orEmptyMap(c.Load.Params)
	}
	for i := range c.Metrics {
		c.Metrics[i].Outcomes = orEmptyMap(c.Metrics[i].Outcomes)
	}
	for i := range c.Series {
		c.Series[i].Values = orEmpty(c.Series[i].Values)
	}
	for i := range c.Oracle {
		c.Oracle[i].Sample = orEmpty(c.Oracle[i].Sample)
	}
	for i := range c.Fuzz {
		c.Fuzz[i].Crashers = orEmpty(c.Fuzz[i].Crashers)
	}
	return c, nil
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func orEmptyMap[V any](m map[string]V) map[string]V {
	if m == nil {
		return map[string]V{}
	}
	return m
}

// withoutUserinfo removes "user:password@" from an address, with or without a scheme.
func withoutUserinfo(addr string) string {
	scheme, rest, found := strings.Cut(addr, "://")
	if !found {
		scheme, rest = "", addr
	} else {
		scheme += "://"
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	at := strings.LastIndex(rest[:end], "@")
	return scheme + rest[at+1:]
}

// sweep redacts every file of the run directory. A name that holds a secret is removed, and
// what is not a plain file is refused: a link could lead out of the directory.
func (w *Writer) sweep() error {
	var refused []error
	err := filepath.WalkDir(w.dir, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(w.dir, full)
		if err != nil {
			return fmt.Errorf("name a run file: %w", err)
		}
		switch {
		case w.holdsSecret(filepath.ToSlash(rel)):
			if err := os.RemoveAll(full); err != nil {
				return fmt.Errorf("remove a file named after a secret: %w", err)
			}
			refused = append(refused, errors.New("removed a file whose name held a secret"))
			if d.IsDir() {
				return filepath.SkipDir
			}
		case d.IsDir():
		case !d.Type().IsRegular():
			refused = append(refused, fmt.Errorf("%s is not a plain file", rel))
		default:
			data, err := os.ReadFile(full)
			if err != nil {
				return fmt.Errorf("read a run file: %w", err)
			}
			if clean := w.redact(data); !bytes.Equal(clean, data) {
				return os.WriteFile(full, clean, 0o600)
			}
		}
		return nil
	})
	if err = errors.Join(append(refused, err)...); err != nil {
		return fmt.Errorf("redact run directory: %w", err)
	}
	return nil
}

// artifacts lists every file of the run directory with its digest, in the order of the walk.
// It runs before the record and the report exist.
func (w *Writer) artifacts() ([]Artifact, error) {
	var out []Artifact
	err := filepath.WalkDir(w.dir, func(full string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(w.dir, full)
		if err != nil {
			return fmt.Errorf("name a run file: %w", err)
		}
		name := filepath.ToSlash(rel)
		data, err := os.ReadFile(full)
		if err != nil {
			return fmt.Errorf("read a run file: %w", err)
		}
		kind := w.kinds[name]
		if kind == "" {
			kind = "file"
		}
		sum := sha256.Sum256(data)
		out = append(out, Artifact{Kind: kind, Path: name, SHA256: hex.EncodeToString(sum[:])})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list artifacts: %w", err)
	}
	return out, nil
}

// writeMetricLines writes one line in Go benchmark format per metric that was measured, named
// BenchmarkStress/<suite>/<metric>/op=<operation>/<param>=<value>..., for benchstat.
func writeMetricLines(out io.Writer, r RunRecord) error {
	part := strings.NewReplacer(" ", "_", "\t", "_", "\n", "_", "\r", "_", "/", "_").Replace
	for _, m := range r.Metrics {
		if m.Count == 0 {
			continue
		}
		var b strings.Builder
		b.WriteString("BenchmarkStress/" + part(r.Suite) + "/" + part(m.Name))
		if m.Op != "" {
			b.WriteString("/op=" + part(m.Op))
		}
		for _, k := range slices.Sorted(maps.Keys(r.Params)) {
			b.WriteString("/" + part(k) + "=" + part(r.Params[k]))
		}
		b.WriteString(" 1")
		add := func(v float64, unit string) {
			b.WriteString(" " + strconv.FormatFloat(v, 'g', -1, 64) + " " + part(unit))
		}
		for i, v := range []float64{m.P50, m.P90, m.P95, m.P99, m.P999} {
			add(v, quantiles[i].name+"-"+m.Unit)
		}
		add(m.Max, "max-"+m.Unit)
		// A unit holds a slash here, which part would replace.
		b.WriteString(" " + strconv.FormatFloat(m.RatePerS, 'g', -1, 64) + " calls/s")
		add(float64(m.Failures), "failures")
		if _, err := fmt.Fprintln(out, b.String()); err != nil {
			return fmt.Errorf("write benchmark line: %w", err)
		}
	}
	return nil
}

// report is report.md, what a person reads first: the verdict and why, then the evidence.
func report(r RunRecord) []byte {
	var b bytes.Buffer
	cell := strings.NewReplacer("|", `\|`, "\r", "", "\n", " ").Replace
	row := func(cells ...string) {
		for _, c := range cells {
			b.WriteString("| " + cell(c) + " ")
		}
		b.WriteString("|\n")
	}
	table := func(head ...string) {
		row(head...)
		b.WriteString(strings.Repeat("|---", len(head)) + "|\n")
	}
	section := func(title string) { b.WriteString("\n## " + title + "\n\n") }
	list := func(title string, items []string) {
		if len(items) == 0 {
			return
		}
		section(title)
		for _, it := range items {
			b.WriteString("- " + cell(it) + "\n")
		}
	}
	count := func(n int64) string { return strconv.FormatInt(n, 10) }
	number := func(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }

	fmt.Fprintf(&b, "# Stress run %s: %s\n\n", cell(r.Suite), r.Verdict)
	commit := r.Git.Commit
	if r.Git.Dirty {
		commit += " (dirty)"
	}
	var params []string
	for _, k := range slices.Sorted(maps.Keys(r.Params)) {
		params = append(params, k+"="+r.Params[k])
	}
	usable, done := "usable", "done"
	if !r.Generator.Usable {
		usable = "NOT usable"
	}
	if !r.Cleanup.Done {
		done = "NOT done"
	}
	e, t := r.Environment, r.Target
	table("Field", "Value")
	row("Run", r.RunID)
	if r.Case != "" {
		row("Case", r.Case)
	}
	row("Category, plane", r.Category+", "+r.Plane)
	row("Started", r.StartedAt.Format(time.RFC3339))
	row("Duration", r.Duration.String())
	row("Commit", commit)
	row("Environment", fmt.Sprintf("%s (%s, %s, GOMAXPROCS %d)", e.Name, e.OS, e.CPU, e.GOMAXPROCS))
	row("Target", fmt.Sprintf("%s (%s, %s, %s)", t.Name, t.Class, t.StatedEnvironment, t.EffectsMode))
	if t.ExpectedEnvironment != "" {
		row("Expected environment", t.ExpectedEnvironment)
	}
	row("Runner", fmt.Sprintf("%s (%s, %s)", r.Runner.ID, r.Runner.Kind, r.Runner.Location))
	row("Seed", strconv.FormatUint(r.Seed, 10))
	row("Params", strings.Join(params, " "))
	row("Generator", usable+", max schedule lag "+r.Generator.MaxScheduleLag.String())
	cleanup := fmt.Sprintf("%s, %d leftovers", done, len(r.Cleanup.Leftovers))
	if r.Cleanup.DataLeftOnDisposable {
		cleanup += "; data was left on a disposable target"
	}
	row("Cleanup", cleanup)

	list("Reasons", r.Reasons)
	list("Warnings", r.Warnings)
	list("Findings", findings(r.Queries))
	if len(r.Metrics) > 0 {
		section("Metrics")
		table("Metric", "Operation", "Unit", "Count", "Rate/s", "p50", "p95", "p99", "max", "Failures", "Outcomes")
		for _, m := range r.Metrics {
			value := number
			if m.Unit == "ns" {
				value = func(v float64) string { return time.Duration(v).String() }
			}
			var outcomes []string
			for _, k := range slices.Sorted(maps.Keys(m.Outcomes)) {
				outcomes = append(outcomes, k+"="+count(m.Outcomes[k]))
			}
			row(m.Name, m.Op, m.Unit, count(m.Count), number(m.RatePerS), value(m.P50), value(m.P95), value(m.P99), value(m.Max),
				count(m.Failures), strings.Join(outcomes, " "))
		}
	}
	if len(r.Oracle) > 0 {
		section("Oracle")
		table("Rule", "Status", "Violations", "Sample")
		for _, o := range r.Oracle {
			row(o.Rule, string(o.Status), count(o.Violations), strings.Join(o.Sample, "; "))
		}
	}
	if len(r.Faults) > 0 {
		section("Faults")
		table("At", "Kind", "Recovered after")
		for _, f := range r.Faults {
			row(f.At.String(), f.Kind, f.RecoveredAfter.String())
		}
	}
	if len(r.Series) > 0 {
		section("Series")
		table("Series", "Process", "Unit", "Interval", "Points", "First", "Last")
		for _, s := range r.Series {
			first, last := "-", "-"
			if n := len(s.Values); n > 0 {
				first, last = number(s.Values[0]), number(s.Values[n-1])
			}
			row(s.Name, s.Process, s.Unit, s.Interval.String(), strconv.Itoa(len(s.Values)), first, last)
		}
	}
	if len(r.Fuzz) > 0 {
		section("Fuzz")
		table("Package", "Target", "Execs", "Crashers")
		for _, f := range r.Fuzz {
			var crashers []string
			for _, c := range f.Crashers {
				crashers = append(crashers, c.CorpusPath+": "+c.Summary)
			}
			row(f.Package, f.Target, count(f.Execs), strings.Join(crashers, "; "))
		}
	}
	list("Leftovers", r.Cleanup.Leftovers)
	section("Artifacts")
	table("Kind", "Path")
	for _, a := range r.Artifacts {
		row(a.Kind, a.Path)
	}
	return b.Bytes()
}
