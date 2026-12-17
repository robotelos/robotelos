// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"bytes"
	"errors"
	"flag"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
)

var (
	testCommit = strings.Repeat("a", 40)
	passed     = telephony.Result{Outcome: telephony.Pass}
)

type caseResults = map[string]telephony.Result

// goodResult is what a case gets that ended without an error.
func goodResult(id string) telephony.Result {
	if slices.Contains(openCases, id) {
		return telephony.Result{Outcome: telephony.Open, Reason: "recorded and not judged yet"}
	}
	return passed
}

func failedWith(seen observation) telephony.Result {
	return telephony.Result{Outcome: telephony.Fail, Observation: string(seen)}
}

// newResults starts a run with the same invented commits and digests as the example file in scripts/testdata/ims-lab.
func newResults(t *testing.T) *results {
	t.Helper()
	image := t.TempDir()
	for name, text := range map[string]string{"core-commit": strings.Repeat("c", 40), "sources-sha256": strings.Repeat("d", 64)} {
		noError(t, os.WriteFile(filepath.Join(image, name), []byte(text+"\n"), 0o600))
	}
	r, err := openResults(t.TempDir(), testCommit, strings.Repeat("b", 64), image)
	noError(t, err)
	return r
}

func noError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func readRun(t *testing.T, name string) telephony.Run {
	t.Helper()
	file, err := os.Open(name)
	noError(t, err)
	defer func() { _ = file.Close() }()
	run, err := telephony.ReadRun(file)
	noError(t, err)
	return run
}

func wantCases(t *testing.T, r *results, want caseResults) {
	t.Helper()
	if found := readRun(t, r.file).Cases; !maps.Equal(found, want) {
		t.Errorf("cases in the file = %v\nwant %v", found, want)
	}
}

func wantEnd(t *testing.T, r *results, want bool) {
	t.Helper()
	if complete, err := r.end(); complete != want || err != nil {
		t.Errorf("the group %s ended: complete = %v, %v, want %v", r.group.name, complete, err, want)
	}
}

// endStep tells the results how one step of the group ended.
func endStep(t *testing.T, r *results, step string, failure error) {
	t.Helper()
	if slices.Contains(r.group.cases, step) {
		noError(t, r.caseEnded(step, failure))
	} else {
		noError(t, r.controlEnded(step, failure))
	}
}

// playCompleteRun goes through all steps and stops at the first failure. result is asked before each step ends.
func playCompleteRun(t *testing.T, r *results, result func(g group, step string) error) {
	t.Helper()
	for _, g := range allGroups {
		if !playGroup(t, r, g, result) {
			return
		}
	}
}

// playGroup returns false when a step failed.
func playGroup(t *testing.T, r *results, g group, result func(g group, step string) error) bool {
	t.Helper()
	noError(t, r.begin(g))
	for _, step := range g.steps() {
		failure := result(g, step)
		endStep(t, r, step, failure)
		if failure != nil {
			return false
		}
	}
	wantEnd(t, r, true)
	return true
}

func everyStepPasses(group, string) error { return nil }

// The catalog (ims/compat/catalog) tests its grades with the example file. This test writes it: go test ./ims/lab -update
var update = flag.Bool("update", false, "write the example file of a complete run")

func TestACompleteRunWritesTheExampleFile(t *testing.T) {
	r := newResults(t)
	wantCases(t, r, caseResults{}) // the file exists before the first case
	playCompleteRun(t, r, everyStepPasses)

	const example = "../../scripts/testdata/ims-lab/telephony-run.json"
	written, err := os.ReadFile(r.file)
	noError(t, err)
	if *update {
		noError(t, os.WriteFile(example, written, 0o600))
	}
	want, err := os.ReadFile(example)
	noError(t, err)
	if !bytes.Equal(written, bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))) {
		t.Errorf("the run wrote\n%s\nand %s is different. After a change of the cases, write it with -update", written, example)
	}
}

func TestAFailureAtAnyStepNeverLooksLikeACompleteRun(t *testing.T) {
	earlier := make(caseResults)
	for _, g := range allGroups {
		for _, failing := range g.steps() {
			t.Run(g.name+"/"+failing, func(t *testing.T) {
				r := newResults(t)
				playCompleteRun(t, r, func(now group, step string) error {
					if now.name == g.name && step == failing {
						return problem(proofMissing, "text")
					}
					return nil
				})
				want := maps.Clone(earlier)
				if slices.Contains(g.cases, failing) { // the cases before it wait for controls that do not run any more
					want[failing] = failedWith(proofMissing)
				} else { // a control takes back every case of its group
					for _, id := range g.cases {
						want[id] = failedWith(controlFailed)
					}
				}
				wantCases(t, r, want)
			})
		}
		for _, id := range g.cases {
			earlier[id] = goodResult(id)
		}
	}
}

func TestARunThatIsKilledHasNoPassTooEarly(t *testing.T) {
	r := newResults(t)
	playCompleteRun(t, r, func(g group, step string) error {
		for id := range readRun(t, r.file).Cases {
			if slices.Contains(g.cases, id) {
				t.Errorf("%s is in the file before the end of %q", id, step)
			}
		}
		return nil
	})
}

func TestAGroupWithoutAllItsStepsInOrderWritesNoPass(t *testing.T) {
	s := busyCalls.steps()
	for name, steps := range map[string][]string{
		"nothing": nil, "one case alone": s[1:2], "no control": s[:3], "only the control": s[3:],
		"another order": {s[1], s[0], s[2], s[3]}, "a case after the control": {s[0], s[1], s[3], s[2]},
	} {
		t.Run(name, func(t *testing.T) {
			r := newResults(t)
			noError(t, r.begin(busyCalls))
			for _, step := range steps {
				endStep(t, r, step, nil)
			}
			wantEnd(t, r, false)
			wantCases(t, r, caseResults{})
		})
	}
}

func TestAControlThatNeedsTheCallsWaitsForAllOfThem(t *testing.T) {
	r := newResults(t)
	noError(t, r.begin(nextServiceCalls))
	for _, id := range nextServiceCalls.cases {
		if r.everyCasePassed() {
			t.Errorf("every case passed, but %s did not run yet", id)
		}
		noError(t, r.caseEnded(id, nil))
	}
	noError(t, r.controlEnded(serverStops, nil))
	if !r.everyCasePassed() {
		t.Error("not every case passed")
	}
}

func TestACompleteRunNeedsEveryCaseOfTheLayout(t *testing.T) {
	r := newResults(t)
	playCompleteRun(t, r, everyStepPasses)
	if missing := r.missingCases(); len(missing) > 0 {
		t.Errorf("missing = %q, want none", missing)
	}
	r = newResults(t)
	for _, g := range allGroups {
		if g.name != ringingCalls.name {
			playGroup(t, r, g, everyStepPasses)
		}
	}
	if missing := r.missingCases(); !slices.Equal(missing, ringingCalls.cases) {
		t.Errorf("missing = %q, want %q", missing, ringingCalls.cases)
	}
}

func TestNothingPassesInAGroupAfterAFailure(t *testing.T) {
	r := newResults(t)
	noError(t, r.begin(busyCalls))
	for i, step := range busyCalls.steps() {
		var failure error
		if i == 0 || step == serverStops {
			failure = errors.New("phone-not-reached") // only an error with an observation counts as one
		}
		endStep(t, r, step, failure)
	}
	wantEnd(t, r, false)
	wantCases(t, r, caseResults{busyCalls.cases[0]: failedWith(unexpectedError)})
}

func TestACaseRunsOnceAndInItsGroup(t *testing.T) {
	r := newResults(t)
	noError(t, r.begin(busyCalls))
	noError(t, r.caseEnded(busyCalls.cases[0], nil))
	for _, id := range []string{busyCalls.cases[0], ringingCalls.cases[0], "5550101"} {
		if err := r.caseEnded(id, nil); err == nil {
			t.Errorf("%s was accepted", id)
		}
	}
	if err := r.begin(busyCalls); err == nil {
		t.Error("the group started again")
	}
}

func TestAWriteThatFailsLeavesTheEarlierFile(t *testing.T) {
	r := newResults(t)
	noError(t, os.Mkdir(r.file+".new", 0o700))
	noError(t, r.begin(busyCalls))
	if err := r.caseEnded(busyCalls.cases[0], problem(wrongPath, "text")); err == nil {
		t.Error("no error")
	}
	wantCases(t, r, caseResults{})
}

func TestTheTextOfAnErrorDoesNotReachTheFile(t *testing.T) {
	const private = "5550101"
	for _, failure := range []error{problem(wrongPath, private), errors.New(private), problem(private, "text")} {
		r := newResults(t)
		noError(t, r.begin(busyCalls))
		noError(t, r.caseEnded(busyCalls.cases[0], failure))
		text, err := os.ReadFile(r.file)
		noError(t, err)
		if strings.Contains(string(text), private) || !strings.Contains(string(text), `"fail"`) {
			t.Errorf("the file is\n%s", text)
		}
	}
}

func wantNoFile(t *testing.T, directory string) {
	t.Helper()
	files, err := os.ReadDir(directory)
	noError(t, err)
	if len(files) > 0 {
		t.Errorf("files = %v, want none", files)
	}
}

func TestWithoutACommitThereIsNoFile(t *testing.T) {
	directory := t.TempDir()
	r, err := openResults(directory, "", "", "")
	noError(t, err)
	playCompleteRun(t, r, everyStepPasses)
	wantNoFile(t, directory)
	if text := r.describe(); !strings.Contains(text, "ROBOTELOS_COMMIT=$(git rev-parse HEAD)") {
		t.Errorf("text = %q", text)
	}
	if text := r.describe(); !strings.Contains(text, "docker compose exec -e ROBOTELOS_COMMIT=") {
		t.Errorf("no hint for a lab that runs already: %q", text)
	}
}

func TestTheFileIsNamed(t *testing.T) {
	if r := newResults(t); r.file == "" || !strings.Contains(r.describe(), r.file) {
		t.Errorf("text = %q", r.describe())
	}
}

func TestAWrongCommitIsRefusedAndNotRepeated(t *testing.T) {
	for _, commit := range []string{"main", testCommit[:12], strings.ToUpper(testCommit), testCommit + "\n", "sip:5550101@lab"} {
		directory := t.TempDir()
		_, err := openResults(directory, commit, "", "")
		if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_COMMIT") || strings.Contains(err.Error(), commit) {
			t.Errorf("error = %v", err)
		}
		wantNoFile(t, directory)
	}
}

func TestAnImageThatDoesNotKnowItsSourcesIsRefused(t *testing.T) {
	_, err := openResults(t.TempDir(), testCommit, "", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "build it again") {
		t.Errorf("error = %v", err)
	}
}

func TestAnExistingResultFileIsRefused(t *testing.T) {
	r := newResults(t)
	before, err := os.ReadFile(r.file)
	noError(t, err)
	if _, err := openResults(filepath.Dir(r.file), testCommit, strings.Repeat("e", 64), t.TempDir()); err == nil || !strings.Contains(err.Error(), "exists already") {
		t.Errorf("error = %v", err)
	}
	after, err := os.ReadFile(r.file)
	noError(t, err)
	if !bytes.Equal(before, after) {
		t.Errorf("the file became\n%s", after)
	}
}

func TestAFailedLookForAnEarlierResultFileIsNamed(t *testing.T) {
	_, err := openResults("no\x00directory", testCommit, "", "")
	if err == nil || !strings.Contains(err.Error(), "look for an earlier result file") || strings.Contains(err.Error(), "exists already") {
		t.Errorf("error = %v", err)
	}
}
