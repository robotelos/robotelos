// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

const (
	resultFile     = "telephony-run.json"
	catalogVersion = 1
)

var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// results holds back the passes of a group until the whole group is done, and then writes them to the result file. A
// failure is written at once. When a run stops in between, its cases are missing in the file and never passed.
type results struct {
	file string // empty when nobody said which commit is tested
	run  telephony.Run
	seen map[string]bool // every case that ended, in all groups

	group  group
	done   []string // the steps of the group that ended without an error
	failed bool
}

// openResults writes the file without a case. image is the directory in which the image of the runner says what it was built from.
func openResults(directory, commit, programSHA256, image string) (*results, error) {
	r := &results{seen: make(map[string]bool)}
	if commit == "" {
		return r, nil
	}
	if !fullCommit.MatchString(commit) {
		return nil, errors.New("ROBOTELOS_COMMIT is not a full commit of 40 hexadecimal digits: use $(git rev-parse HEAD)")
	}
	file := filepath.Join(directory, resultFile)
	if _, err := os.Lstat(file); err == nil {
		return nil, fmt.Errorf("%s exists already, and it belongs to another run", file)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("look for an earlier result file: %w", err)
	}
	core, coreErr := os.ReadFile(filepath.Join(image, "core-commit"))
	sources, sourcesErr := os.ReadFile(filepath.Join(image, "sources-sha256"))
	if err := errors.Join(coreErr, sourcesErr); err != nil {
		return nil, fmt.Errorf("the image of the runner does not say what it was built from, build it again: %w", err)
	}
	r.file = file
	r.run = telephony.NewRun(catalogVersion, telephony.IMSLab, telephony.RunInfo{
		Commit: commit, ProgramSHA256: "sha256:" + programSHA256, Driver: "ims-lab-isc", Fixture: "ims-lab-sipp-scenarios",
	})
	r.run.IMSRun = &telephony.IMSRun{
		Core: "kamailio", CoreCommit: strings.TrimSpace(string(core)),
		LabSourcesSHA256: "sha256:" + strings.TrimSpace(string(sources)),
	}
	if err := r.write(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *results) describe() string {
	if r.file == "" {
		return "No result file: the lab does not know the tested commit, so nobody can grade this run. " +
			"Before 'up', run: export ROBOTELOS_COMMIT=$(git rev-parse HEAD). In a lab that runs already, run: " +
			"docker compose exec -e ROBOTELOS_COMMIT=$(git rev-parse HEAD) runner ims-lab-test isc"
	}
	return "Result file of this run: " + r.file
}

// begin starts a group. What an unfinished group before it held back is gone.
func (r *results) begin(g group) error {
	for _, id := range g.cases {
		if r.seen[id] {
			return fmt.Errorf("the case %s ran already: every run needs a fresh lab", id)
		}
	}
	r.group, r.done, r.failed = g, nil, false
	return nil
}

// caseEnded takes the result of one case. failure is nil when the case passed.
func (r *results) caseEnded(id string, failure error) error {
	if !slices.Contains(r.group.cases, id) || r.seen[id] {
		return fmt.Errorf("the case %q does not belong to the group %q, or it ran already", id, r.group.name)
	}
	r.seen[id] = true
	if failure == nil {
		r.done = append(r.done, id)
		return nil
	}
	r.failed = true
	return r.record(telephony.Result{Outcome: telephony.Fail, Observation: string(observationOf(failure))}, id)
}

// controlEnded takes the result of one control. When it failed, the cases before it have proved nothing, so they fail too.
func (r *results) controlEnded(name string, failure error) error {
	if failure == nil {
		r.done = append(r.done, name)
		return nil
	}
	if r.failed { // a case failed before, and nothing of this group can pass any more
		return nil
	}
	r.failed = true
	held := slices.DeleteFunc(r.done, func(step string) bool { return !slices.Contains(r.group.cases, step) })
	return r.record(telephony.Result{Outcome: telephony.Fail, Observation: string(controlFailed)}, held...)
}

// end writes the passes of the group. They need every case and every control, in the order of the layout. It returns false
// when one is missing, for example because only one case was asked for.
func (r *results) end() (bool, error) {
	if !slices.Equal(r.done, r.group.steps()) {
		return false, nil
	}
	isOpen := func(id string) bool { return slices.Contains(openCases, id) }
	isJudged := func(id string) bool { return !isOpen(id) }
	return true, errors.Join(
		r.record(telephony.Result{Outcome: telephony.Open, Reason: openReason}, slices.DeleteFunc(slices.Clone(r.group.cases), isJudged)...),
		r.record(telephony.Result{Outcome: telephony.Pass}, slices.DeleteFunc(slices.Clone(r.group.cases), isOpen)...),
	)
}

// everyCasePassed says whether every case of the group ended without an error. A control can have failed all the same.
func (r *results) everyCasePassed() bool {
	return !slices.ContainsFunc(r.group.cases, func(id string) bool { return !slices.Contains(r.done, id) })
}

// missingCases returns the cases of the layout that did not run.
func (r *results) missingCases() []string {
	var missing []string
	for _, g := range allGroups {
		for _, id := range g.cases {
			if !r.seen[id] {
				missing = append(missing, id)
			}
		}
	}
	return missing
}

func (r *results) record(result telephony.Result, ids ...string) error {
	if r.file == "" {
		return nil
	}
	for _, id := range ids {
		if err := r.run.Record(id, result); err != nil {
			return fmt.Errorf("record the case %s: %w", id, err)
		}
	}
	return r.write()
}

// write replaces the file in one step, so a run that is killed leaves the earlier file.
func (r *results) write() error {
	text, err := json.MarshalIndent(r.run, "", "  ")
	if err != nil {
		return fmt.Errorf("write the result file: %w", err)
	}
	if _, err := telephony.ReadRun(bytes.NewReader(text)); err != nil {
		return fmt.Errorf("check the result file: %w", err)
	}
	if err := os.WriteFile(r.file+".new", append(text, '\n'), 0o644); err != nil {
		return fmt.Errorf("write the result file: %w", err)
	}
	if err := os.Rename(r.file+".new", r.file); err != nil {
		return fmt.Errorf("replace the result file: %w", err)
	}
	return nil
}
