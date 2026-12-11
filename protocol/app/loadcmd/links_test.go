// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/loadtest"
)

const withTempo = `[{"uid":"p","type":"prometheus"},{"uid":"tmp","type":"tempo"}]`

// tracedStack is slowStack whose timing declares the spans a finding is looked up in.
func tracedStack(t *testing.T, sources string, lag ...string) *judgeStack {
	t.Helper()
	s := slowStack(t, lag...)
	s.sources = sources
	path := filepath.Join(s.stress, "queries.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The trace is not part of the hash, so the baseline stays the one of the query.
	traced := strings.Replace(string(data), `"tolerance":0.5`, `"tolerance":0.5,"trace":{"span":"robotelos.store.update"}`, 1)
	if err := os.WriteFile(path, []byte(traced), 0o600); err != nil {
		t.Fatal(err)
	}
	return s
}

// linkedRun is a judged single run: its record, report.md and what was written to stderr.
func linkedRun(t *testing.T, s *judgeStack) (code int, r loadtest.RunRecord, report, stderr string) {
	t.Helper()
	out := t.TempDir()
	code, stderr = s.run(context.Background(), &fakeClock{t: epoch}, out, smallRun...)
	r = oneRecord(t, out)
	matches, err := filepath.Glob(filepath.Join(out, "*", "report.md"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("reports %v: %v: %s", matches, err, stderr)
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	return code, r, string(data), stderr
}

func TestAConfirmedFailureHasLinksInTheRecordTheReportAndOnStderr(t *testing.T) {
	s := tracedStack(t, withTempo, "9", "8", "9")
	code, r, report, stderr := linkedRun(t, s)
	lag := queryResult(t, r, "lag")
	if code != 1 || lag.Status != loadtest.StatusFail || lag.Confirmation == nil {
		t.Fatalf("exit %d, %+v: %s", code, lag, stderr)
	}
	if lag.Links == nil || lag.Links.Explore == "" || lag.Links.Traces == "" || lag.Links.RunTraces == "" {
		t.Fatalf("links %+v: %s", lag.Links, stderr)
	}
	if got := queryResult(t, r, "events"); got.Links != nil {
		t.Errorf("a PASS has links: %+v", got.Links)
	}
	// The window of the first run, not of a repetition.
	if want := "%22to%22%3A%22" + millis(r.Window.Evaluate); !strings.Contains(lag.Links.Explore, want) {
		t.Errorf("%q does not end at the window of the run (%s)", lag.Links.Explore, want)
	}
	if !strings.HasPrefix(lag.Links.Explore, s.url+"/explore?") || len(r.Warnings) != 0 {
		t.Errorf("%q, warnings %v", lag.Links.Explore, r.Warnings)
	}
	for _, link := range []string{lag.Links.Explore, lag.Links.Traces, lag.Links.RunTraces} {
		if !strings.Contains(report, link) {
			t.Errorf("report.md lacks %q:\n%s", link, report)
		}
	}
	want := "finding query lag: " + lag.Reason + "\n  explore: " + lag.Links.Explore + "\n  traces of this run (by run id): " + lag.Links.RunTraces + "\n  traces in the time window: " + lag.Links.Traces + "\n"
	if !strings.Contains(stderr, want) || strings.Contains(stderr, "finding query events") {
		t.Errorf("stderr lacks %q:\n%s", want, stderr)
	}
}

func TestWithoutATempoTheRunSaysSoAndItsVerdictIsTheSame(t *testing.T) {
	code, r, report, stderr := linkedRun(t, tracedStack(t, `[{"uid":"p","type":"prometheus"}]`, "9", "8", "9"))
	lag := queryResult(t, r, "lag")
	if code != 1 || r.Verdict != loadtest.VerdictFail || lag.Links == nil || lag.Links.Explore == "" || lag.Links.Traces != "" {
		t.Fatalf("exit %d, %s %+v: %s", code, r.Verdict, lag.Links, stderr)
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "Tempo") || !strings.Contains(report, "## Warnings") || !strings.Contains(stderr, "WARNING: "+r.Warnings[0]) {
		t.Errorf("warnings %q:\n%s\n%s", r.Warnings, report, stderr)
	}
}

func TestEveryCaseOfASuiteLinksItsFindings(t *testing.T) {
	s := newJudgeStack(t)
	s.sources = withTempo
	out := t.TempDir()
	code, stderr := s.run(context.Background(), &fakeClock{t: epoch}, out, "--suite", "smoke", "--runs", "3")
	if code != 3 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, r := range records(t, out) {
		res := queryResult(t, r, "events") // NOT_JUDGED without a baseline, which is a finding
		if res.Links == nil || res.Links.Explore == "" || res.Links.Traces != "" || len(r.Warnings) != 0 {
			t.Errorf("%s %s: %+v %v", r.Case, res.Status, res.Links, r.Warnings)
		} else if !strings.Contains(stderr, res.Links.Explore) {
			t.Errorf("%s: stderr lacks the link", r.Case)
		}
	}
}

func millis(t time.Time) string { return strconv.FormatInt(t.UnixMilli(), 10) }
