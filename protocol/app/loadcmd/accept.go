// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

// --accept-baseline: the baselines of stored runs. It reads and writes files and nothing else.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/protocol/loadtest"
)

const acceptFlag = "accept-baseline"

// runAccept accepts the baselines of every run.json below dirs. A bad argument is a usage mistake
// (exit 2); a refusal, or a file that is not readable or writable, is reported and exits 1.
func runAccept(set map[string]bool, stressDir string, dirs []string, stderr io.Writer) error {
	var other []string
	for _, name := range slices.Sorted(maps.Keys(set)) {
		if name != acceptFlag && name != "stress-dir" {
			other = append(other, "--"+name)
		}
	}
	switch {
	case len(other) > 0:
		return clikit.Usagef("--accept-baseline reads stored runs; these flags belong to a run: %s", strings.Join(other, " "))
	case len(dirs) == 0:
		return clikit.Usagef("--accept-baseline needs the directories of the runs after the flags")
	case slices.ContainsFunc(dirs, func(d string) bool { return strings.HasPrefix(d, "-") }):
		return clikit.Usagef("--accept-baseline: give every flag before the first directory")
	}
	if err := accept(stressDir, dirs, stderr); err != nil {
		say(stderr, "%v\n", err)
		return exitStatus(1)
	}
	return nil
}

func accept(stressDir string, dirs []string, stderr io.Writer) error {
	set, err := readQueries(stressDir)
	if err != nil {
		return fmt.Errorf("--accept-baseline: %w", err)
	}
	runs, err := storedRuns(dirs)
	if err != nil {
		return err
	}
	baselines, err := loadtest.AcceptBaselines(runs, set)
	if err != nil {
		return fmt.Errorf("accept: %w", err)
	}
	paths, err := loadtest.WriteBaselines(stressDir, baselines)
	for _, path := range paths {
		say(stderr, "baseline written: %s\n", path)
	}
	if err != nil {
		return fmt.Errorf("accept: %w", err)
	}
	noteSlowOnce(runs, stderr)
	return nil
}

// noteSlowOnce names the accepted records with a timing that was above its limit and not confirmed
// by the repetitions. Their first value is part of the new baseline, which may raise its limit.
func noteSlowOnce(runs []loadtest.StoredRun, stderr io.Writer) {
	for _, run := range runs {
		for _, q := range run.Record.Queries {
			if q.Confirmation != nil {
				say(stderr, "note: %s: query %s{%s} was above its limit once, not confirmed; its first value is in the baseline\n",
					run.Path, q.Query, q.Series)
			}
		}
	}
}

// storedRuns reads every run.json below dirs. One that cannot be read refuses them all.
func storedRuns(dirs []string) ([]loadtest.StoredRun, error) {
	var runs []loadtest.StoredRun
	var refused []error
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Name() != "run.json" {
				return err
			}
			run, err := loadtest.ReadRecord(path)
			if err != nil {
				refused = append(refused, err)
				return nil
			}
			runs = append(runs, run)
			return nil
		})
		if err != nil {
			refused = append(refused, fmt.Errorf("read runs below %s: %w", dir, err))
		}
	}
	switch {
	case len(refused) > 0:
		return nil, fmt.Errorf("no baseline was accepted:\n%w", errors.Join(refused...))
	case len(runs) == 0:
		return nil, fmt.Errorf("no run.json below %s", strings.Join(dirs, ", "))
	}
	return runs, nil
}

// readQueries reads the query file of the stress directory.
func readQueries(stressDir string) (loadtest.QuerySet, error) {
	data, err := os.ReadFile(filepath.Join(stressDir, "queries.json"))
	if err != nil {
		return loadtest.QuerySet{}, fmt.Errorf("needs queries.json in --stress-dir: %w", err)
	}
	set, err := loadtest.LoadQueries(data)
	if err != nil {
		return loadtest.QuerySet{}, fmt.Errorf("queries.json: %w", err)
	}
	return set, nil
}
