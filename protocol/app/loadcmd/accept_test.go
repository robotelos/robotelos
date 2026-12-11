// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/loadtest"
)

// judgedRun runs the real judged path once and returns its record judged again as if the
// generator had kept its schedule, with the exit code of that verdict. A loaded test machine
// may not keep the schedule, and such a run is neither accepted nor passed. Before forcing it,
// judgedRun checks that the tool set the usable flag of the record and of each repetition from
// the schedule lag it recorded; the lag rule itself has its own tests
// (TestUsableRunAllowsAScheduleLagOfUpTo5ms and those of protocol/loadtest). Only the usability
// changes: every other reason stays in the verdict.
func (s *judgeStack) judgedRun(t *testing.T, args ...string) (loadtest.RunRecord, int) {
	t.Helper()
	dir := t.TempDir()
	code, text := s.run(context.Background(), &fakeClock{t: epoch}, dir, args...)
	r := oneRecord(t, dir)
	if code != r.ExitCode() {
		t.Fatalf("exit %d, but the record says %s (exit %d): %s", code, r.Verdict, r.ExitCode(), text)
	}
	if r.Error == "" && !r.Cancelled {
		checkUsableFromLag(t, "the run", r.Generator)
	}
	for _, rep := range r.Repetitions {
		if rep.Error == "" && !rep.Cancelled {
			checkUsableFromLag(t, "a repetition", rep.Generator)
		}
	}
	r.Generator.Usable = true
	for i := range r.Repetitions {
		r.Repetitions[i].Generator.Usable = true
	}
	r = r.Judged()
	return r, r.ExitCode()
}

// checkUsableFromLag fails unless the usable flag the tool wrote follows the schedule-lag rule.
func checkUsableFromLag(t *testing.T, what string, g loadtest.Generator) {
	t.Helper()
	if want := g.MaxScheduleLag <= loadtest.MaxUsableScheduleLag; g.Usable != want {
		t.Fatalf("%s: usable %v with a schedule lag of %v, want %v", what, g.Usable, g.MaxScheduleLag, want)
	}
}

func TestAUsableGeneratorHidesNoFailure(t *testing.T) {
	s := newJudgeStack(t)
	s.baseline(t, "fanout", "fanout", smallLoad, 4) // the stack answers 5
	r, code := s.judgedRun(t, smallRun...)
	if code != loadtest.ExitFail || r.Verdict != loadtest.VerdictFail {
		t.Fatalf("above the baseline: exit %d, %s %v", code, r.Verdict, r.Reasons)
	}
}

func storeRecord(t *testing.T, dir string, r loadtest.RunRecord) {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	d := filepath.Join(dir, r.RunID)
	if err := os.MkdirAll(d, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "run.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// setCommit edits every stored run.json below dir to state a commit.
func setCommit(t *testing.T, dir, commit string) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*", "run.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no stored run below %s: %v", dir, err)
	}
	for _, path := range paths {
		stored, err := loadtest.ReadRecord(path)
		if err != nil {
			t.Fatal(err)
		}
		stored.Record.Git.Commit = commit
		storeRecord(t, dir, stored.Record)
	}
}

func baselineFiles(t *testing.T, stress string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(stress, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "queries.json" {
			return err
		}
		rel, err := filepath.Rel(stress, path)
		if err != nil {
			return fmt.Errorf("name a baseline file: %w", err)
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSixJudgedRunsBecomeABaselineThatTheNextRunPasses(t *testing.T) {
	s := newJudgeStack(t)
	runs := t.TempDir()
	for range 6 {
		r, code := s.judgedRun(t, smallRun...)
		if code != 3 {
			t.Fatalf("before a baseline: exit %d, %v", code, r.Reasons)
		}
		storeRecord(t, runs, r) // below one directory, as --out leaves them
	}
	// A test binary records no commit, as a plain `go run` does.
	code, text := runTool("--accept-baseline", "--stress-dir", s.stress, runs)
	if code != 1 || !strings.Contains(text, "records no commit") || len(baselineFiles(t, s.stress)) != 0 {
		t.Errorf("records without a commit: exit %d, %v: %s", code, baselineFiles(t, s.stress), text)
	}
	setCommit(t, runs, "e84bd5ac")
	code, text = runTool("--accept-baseline", "--stress-dir", s.stress, runs)
	want := []string{"baselines/lab/fanout/fanout.json"}
	if code != 0 || !slices.Equal(baselineFiles(t, s.stress), want) || !strings.Contains(text, "fanout.json") {
		t.Fatalf("exit %d, %v: %s", code, baselineFiles(t, s.stress), text)
	}
	b, err := loadtest.ReadBaseline(s.stress, "lab", "fanout", "fanout")
	if err != nil || b == nil || b.Load == nil || b.Load.Warmup != 3 || b.Load.Runs != 1 || b.Queries["events"].Series[""].N != 6 {
		t.Fatalf("%+v %v", b, err)
	}

	r, code := s.judgedRun(t, smallRun...)
	if code != 0 || r.Verdict != loadtest.VerdictPass {
		t.Fatalf("with the baseline: exit %d, %s %v", code, r.Verdict, r.Reasons)
	}
	r, code = s.judgedRun(t, with("--events", "21")...)
	if code != 3 || r.Verdict != loadtest.VerdictIncomplete || !strings.Contains(strings.Join(r.Reasons, "\n"), "load") {
		t.Fatalf("another load: exit %d, %s %v", code, r.Verdict, r.Reasons)
	}
}

func TestARefusalWritesNoBaselineAtAll(t *testing.T) {
	s := newJudgeStack(t)
	good, short, broken := t.TempDir(), t.TempDir(), t.TempDir()
	r, _ := s.judgedRun(t, smallRun...)
	r.Git.Commit = "e84bd5ac" // a test binary records none
	for i := range 6 {
		r.Case, r.RunID = "good", "good"+strconv.Itoa(i)
		storeRecord(t, good, r)
		if i < 5 {
			r.Case, r.RunID = "short", "short"+strconv.Itoa(i)
			storeRecord(t, short, r)
		}
	}
	if err := os.WriteFile(filepath.Join(broken, "run.json"), []byte(`{"schema":"other"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		dirs []string
		want string
	}{
		"a short group":     {[]string{good, short}, "5 runs"},
		"an unknown record": {[]string{good, broken}, "schema"},
		"a missing dir":     {[]string{good, filepath.Join(good, "none")}, "none"},
		"no records":        {[]string{t.TempDir()}, "no run.json"},
		"given twice":       {[]string{good, good}, "run id"},
	} {
		code, text := runTool(append([]string{"--accept-baseline", "--stress-dir", s.stress}, c.dirs...)...)
		if code != 1 || !strings.Contains(text, c.want) {
			t.Errorf("%s: exit %d: %s", name, code, text)
		}
		if files := baselineFiles(t, s.stress); len(files) != 0 {
			t.Errorf("%s: wrote %v", name, files)
		}
	}
	if code, text := runTool("--accept-baseline", "--stress-dir", s.stress, good); code != 0 || len(baselineFiles(t, s.stress)) != 1 {
		t.Errorf("the good group alone: exit %d: %s", code, text)
	}
	if code, text := runTool("--accept-baseline", "--stress-dir", t.TempDir(), good); code != 1 || !strings.Contains(text, "queries.json") {
		t.Errorf("no queries: exit %d: %s", code, text)
	}
}

func TestAcceptingRefusesRunFlags(t *testing.T) {
	dir := t.TempDir()
	const runFlags = "robotelos-load: --accept-baseline reads stored runs; these flags belong to a run: "
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--accept-baseline"}, "robotelos-load: --accept-baseline needs the directories of the runs after the flags"},
		{[]string{"--accept-baseline", "--judge", dir}, runFlags + "--judge\n"},
		{[]string{"--accept-baseline", "--url", "ws://127.0.0.1:1", dir}, runFlags + "--url\n"},
		{[]string{"--accept-baseline", "--suite", "smoke", dir}, runFlags + "--suite\n"},
		{[]string{"--accept-baseline", "--followers", "3", dir}, runFlags + "--followers\n"},
		{[]string{"--accept-baseline", "--out", dir, dir}, runFlags + "--out\n"},
		{[]string{"--accept-baseline", "--target", "lab", "--judge", dir}, runFlags + "--judge --target\n"},
		// a flag after a directory is not read as one
		{[]string{"--accept-baseline", dir, "--stress-dir", dir}, "robotelos-load: --accept-baseline: give every flag before the first directory"},
		{[]string{"--accept-baseline", dir, "--judge"}, "robotelos-load: --accept-baseline: give every flag before the first directory"},
	} {
		if code, text := runTool(c.args...); code != 2 || !strings.Contains(text, c.want) || !strings.Contains(text, "Run 'robotelos-load --help' for usage.") {
			t.Errorf("%v: exit %d, want 2 and %q: %s", c.args, code, c.want, text)
		}
	}
}
