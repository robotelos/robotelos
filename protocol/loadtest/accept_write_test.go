// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A plain `go run` records neither a commit nor a dirty tree, so such a run could be of any code.
func TestRunsWithoutACommitAreRefusedEachByName(t *testing.T) {
	runs := storedRuns(t, 6)
	for i := range runs {
		runs[i].Record.Git = GitInfo{}
	}
	got, err := AcceptBaselines(runs, judgeQueries())
	if got != nil || err == nil {
		t.Fatalf("accepted %+v, %v", got, err)
	}
	for _, run := range runs {
		want := run.Path + ": it records no commit: run robotelos-load with commit information (`go run -buildvcs=true` or `go build`)"
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error lacks %q: %v", want, err)
		}
	}
}

// filesBelow lists every file below dir, temporaries included.
func filesBelow(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return fmt.Errorf("name a file: %w", err)
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBaselinesThatDifferOnlyInCaseAreNotWritten(t *testing.T) {
	b := accepted(t, storedRuns(t, 6))
	first := BaselineID{Environment: "a", Suite: "s", Case: "c"}
	for name, other := range map[string][2]BaselineID{
		"environment": {{"Lab", "s", "c", ""}, {"lab", "s", "c", ""}},
		"suite":       {{"lab", "S", "c", ""}, {"lab", "s", "c", ""}},
		"case":        {{"lab", "s", "C", ""}, {"lab", "s", "c", ""}},
		"a directory": {{"Lab", "s", "c", ""}, {"lab", "s", "d", ""}},
	} {
		dir := t.TempDir()
		paths, err := WriteBaselines(dir, map[BaselineID]Baseline{first: b, other[0]: b, other[1]: b})
		if err == nil || !strings.Contains(err.Error(), "only in case") || len(paths) != 0 {
			t.Errorf("%s: %v %v", name, paths, err)
		}
		if files := filesBelow(t, dir); len(files) != 0 {
			t.Errorf("%s: wrote %v", name, files)
		}
	}
}

func TestABaselineThatDiffersOnlyInCaseFromOneOnDiskIsNotWritten(t *testing.T) {
	b := accepted(t, storedRuns(t, 6))
	first, target := BaselineID{Environment: "a", Suite: "s", Case: "c"}, BaselineID{Environment: "lab", Suite: "s", Case: "c"}
	for name, c := range map[string]struct {
		existing BaselineID
		want     string
	}{
		"environment": {BaselineID{"Lab", "s", "other", ""}, "Lab"},
		"suite":       {BaselineID{"lab", "S", "other", ""}, "S"},
		"file":        {BaselineID{"lab", "s", "C", ""}, "C.json"},
	} {
		dir := t.TempDir()
		if _, err := WriteBaselines(dir, map[BaselineID]Baseline{c.existing: b}); err != nil {
			t.Fatal(err)
		}
		before := filesBelow(t, dir)
		paths, err := WriteBaselines(dir, map[BaselineID]Baseline{first: b, target: b})
		if err == nil || !strings.Contains(err.Error(), "only in case") || !strings.Contains(err.Error(), c.want) || len(paths) != 0 {
			t.Errorf("%s: %v %v", name, paths, err)
		}
		if files := filesBelow(t, dir); !slices.Equal(files, before) {
			t.Errorf("%s: files %v, before %v", name, files, before)
		}
	}
}

func TestNoBaselineIsReplacedUnlessAllCanBeWritten(t *testing.T) {
	dir := t.TempDir()
	b := accepted(t, storedRuns(t, 6))
	old := BaselineID{Environment: "a", Suite: "s", Case: "c"}
	if _, err := WriteBaselines(dir, map[BaselineID]Baseline{old: b}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "baselines", "a", "s", "c.json")
	before := readFile(t, path)
	// The directory of the second one cannot be made: there is a file in its place.
	if err := os.WriteFile(filepath.Join(dir, "baselines", "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b.Environment = "changed"
	paths, err := WriteBaselines(dir, map[BaselineID]Baseline{old: b, {Environment: "file", Suite: "s", Case: "c"}: b})
	if err == nil || len(paths) != 0 {
		t.Errorf("%v %v", paths, err)
	}
	if readFile(t, path) != before {
		t.Error("the old baseline was replaced")
	}
	if files := filesBelow(t, dir); !slices.Equal(files, []string{"baselines/a/s/c.json", "baselines/file"}) {
		t.Errorf("files %v", files)
	}
}

func TestAFailedRenameSaysWhatWasReplacedAndLeavesNoTemporary(t *testing.T) {
	dir := t.TempDir()
	b := accepted(t, storedRuns(t, 6))
	ids := map[BaselineID]Baseline{}
	var paths []string
	for _, env := range []string{"a", "b", "c"} {
		ids[BaselineID{Environment: env, Suite: "s", Case: "c"}] = b
		paths = append(paths, filepath.Join(dir, "baselines", env, "s", "c.json"))
	}
	// A file cannot be renamed over a directory that is not empty.
	if err := os.MkdirAll(filepath.Join(paths[1], "in-the-way"), 0o750); err != nil {
		t.Fatal(err)
	}
	written, err := WriteBaselines(dir, ids)
	if err == nil || !slices.Equal(written, paths[:1]) {
		t.Fatalf("%v %v", written, err)
	}
	want := "replaced: " + paths[0] + "; not replaced: " + paths[1] + ", " + paths[2]
	if !strings.Contains(err.Error(), want) {
		t.Errorf("the error lacks %q: %v", want, err)
	}
	if files := filesBelow(t, dir); !slices.Equal(files, []string{"baselines/a/s/c.json"}) {
		t.Errorf("files %v", files)
	}
}
