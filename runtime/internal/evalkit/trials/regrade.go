// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

const (
	regradeFormat = "robotelos.regrade/1"
	regradesDir   = "regrades"
	// regradeTmp starts the name of a regrade that is being written. It is no number, so it is never
	// taken for a regrade, and what a killed runner left is removed by the next one.
	regradeTmp = ".tmp-"
)

// RegradeConfig is what Regrade needs. It has no target: a regrade contacts nothing.
type RegradeConfig struct {
	Dir string
	// Specs are the current specs, read again from the source job.json names.
	Specs []evals.Spec
	// Lock is the lock of Dir when the caller already holds it; nil: Regrade takes it and lets it go.
	Lock *DirLock
	// Now is the wall clock; nil: time.Now.
	Now func() time.Time
}

// NotRegraded is a trial whose stored scores were kept as they are, and why.
type NotRegraded struct {
	Trial  string `json:"trial"`
	Reason string `json:"reason"`
}

// RegradeMeta is meta.json of a regrade: the digests of the specs that graded it (in the order of the
// job) and the trials that were not graded again.
type RegradeMeta struct {
	Format      string            `json:"format"`
	CreatedAt   time.Time         `json:"created_at"`
	ToolVersion string            `json:"tool_version"`
	Specs       []SpecDigest      `json:"specs"`
	Driving     map[string]string `json:"driving_digests"`
	NotRegraded []NotRegraded     `json:"not_regraded"`
}

// Regraded is a finished regrade: DIR/regrades/N.
type Regraded struct {
	Dir         string
	N           int
	Report      e2e.Report
	NotRegraded []NotRegraded
}

// regradedTrial is what a regrade writes for one trial: the run, and the stored scores when they are
// kept byte for byte.
type regradedTrial struct {
	id, spec string
	persona  string // of a persona matrix
	run      e2e.RunResult
	verbatim []byte
	reason   string // why the trial was not graded again
}

// Regrade grades the stored conversations of the job in c.Dir again with the current specs and writes
// the outcome to a new directory DIR/regrades/N. The files of the job are not changed. Only the last
// attempt of a trial is graded; a trial with an UNKNOWN attempt stays UNKNOWN; a trial that never ran
// is left out. An attempt without evidence, or one that was never graded, keeps its stored scores. If
// any trial cannot be trusted (a spec that is gone, duplicated or drives another conversation, a file
// that was changed) nothing is written at all.
func Regrade(ctx context.Context, c RegradeConfig) (Regraded, error) {
	// The lock comes first: what another runner is writing is not to be judged.
	if c.Lock == nil {
		l, err := LockExisting(c.Dir)
		if err != nil {
			return Regraded{}, err
		}
		defer func() { _ = l.Release() }()
	}
	job, err := ReadJob(c.Dir)
	if err != nil {
		return Regraded{}, err
	}
	plan, err := ReadPlan(c.Dir)
	if err != nil {
		return Regraded{}, err
	}
	if !slices.Equal(buildPlan(job).Trials, plan.Trials) {
		return Regraded{}, refuse("plan.json does not follow from job.json")
	}
	planned := map[string]bool{}
	for _, s := range job.Specs {
		if planned[s.ID] {
			return Regraded{}, refuse("job.json holds the spec %q twice", s.ID)
		}
		planned[s.ID] = true
	}
	current := map[string][]evals.Spec{}
	for _, s := range c.Specs {
		current[s.ID] = append(current[s.ID], s)
	}

	var trials []regradedTrial
	var refused []string
	for _, t := range plan.Trials {
		if err := ctx.Err(); err != nil {
			return Regraded{}, err
		}
		tr, ran, err := regradeTrial(c.Dir, job, t, current[t.SpecID])
		switch {
		case err != nil:
			refused = append(refused, fmt.Sprintf("trial %s (spec %s): %v", t.ID, t.SpecID, err))
		case ran:
			trials = append(trials, tr)
		}
	}
	if len(refused) > 0 {
		return Regraded{}, refuse("nothing was written, because these trials cannot be graded again:\n  %s", strings.Join(refused, "\n  "))
	}
	return writeRegrade(ctx, c, job, trials)
}

// regradeTrial is the new result of one trial; ran is false for a trial that never ran. An error
// refuses the trial.
func regradeTrial(dir string, job Job, t PlanTrial, specs []evals.Spec) (out regradedTrial, ran bool, err error) {
	switch {
	case len(specs) == 0:
		return out, false, errors.New("the spec is gone")
	case len(specs) > 1:
		return out, false, errors.New("more than one spec has this id")
	}
	spec := specs[0]
	if job.Driving == nil {
		// A job without driving digests: only the very same spec is known to drive the same conversation.
		if digestsOf(specs)[0].Digest != t.SpecDigest {
			return out, false, errors.New("the spec changed, and the job holds no driving digests to tell what changed")
		}
	} else if job.Driving[t.SpecID] != e2e.DrivingDigest(spec) {
		return out, false, errors.New("what drives the conversation changed: the stored conversation is not one of this spec")
	}
	st, err := readTrial(dir, t)
	if err != nil {
		return out, false, err
	}
	run, ran, err := (&runner{}).resultOf(dir, t)
	if err != nil || !ran {
		return out, false, err
	}
	if run.Verdict == evals.VerdictUnknown {
		run.Persona = job.ref(t.Persona, t.SpecID)
	}
	job.withVersion(&run, t.Persona, t.SpecID)
	run.Judge = nil // a regrade asks no model, and the answer given to the live run is not one about this grading
	out = regradedTrial{id: t.ID, spec: t.SpecID, persona: t.Persona, run: run}
	if len(st.unknown()) > 0 {
		return out, true, nil // it stays UNKNOWN, whatever a later attempt holds
	}
	last := st.last()
	keep := func(reason string) (regradedTrial, bool, error) {
		raw, err := os.ReadFile(filepath.Join(last.Dir, "scores.json"))
		if err != nil {
			return out, false, fmt.Errorf("read the stored scores: %w", err)
		}
		out.verbatim, out.reason = raw, reason
		return out, true, nil
	}
	if last.Record.Files[evidenceFile] == "" {
		return keep("the attempt has no evidence.json")
	}
	raw, err := os.ReadFile(filepath.Join(last.Dir, evidenceFile))
	if err != nil {
		return out, false, fmt.Errorf("read %s: %w", evidenceFile, err)
	}
	var flag struct {
		Graded *bool `json:"graded"`
	}
	if err := json.Unmarshal(raw, &flag); err != nil {
		return out, false, fmt.Errorf("%s is corrupt: %w", evidenceFile, err)
	}
	switch {
	case flag.Graded == nil:
		return keep("evidence.json does not say whether the run was graded")
	case !*flag.Graded:
		return keep("the run was never graded (graded:false)")
	}
	var rec e2e.Record
	if err := json.Unmarshal(raw, &rec); err != nil {
		return out, false, fmt.Errorf("%s is corrupt: %w", evidenceFile, err)
	}
	if rec.Format != e2e.RecordFormat || rec.Input == nil {
		return out, false, fmt.Errorf("%s is corrupt: a graded run has the format %s and an input", evidenceFile, e2e.RecordFormat)
	}
	in := *rec.Input
	in.Transcript = run.Transcript
	g := e2e.Grade(spec, in)
	out.run.Verdict, out.run.Pass, out.run.Error = g.Verdict, g.Verdict.Passed(), g.Error
	out.run.Findings, out.run.Skipped, out.run.NotApplicable, out.run.Attribution = g.Findings, g.Skipped, g.NotApplicable, g.Attribution
	return out, true, nil
}

// writeRegrade writes the regrade into a temporary directory and renames it to its number when it is
// complete.
func writeRegrade(ctx context.Context, c RegradeConfig, job Job, trials []regradedTrial) (Regraded, error) {
	byID := map[string]evals.Spec{}
	for _, s := range c.Specs {
		byID[s.ID] = s
	}
	graded := make([]evals.Spec, len(job.Specs))
	for i, s := range job.Specs {
		graded[i] = byID[s.ID]
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	meta := RegradeMeta{
		Format: regradeFormat, CreatedAt: now().UTC(), ToolVersion: version.Get().Version,
		Specs: digestsOf(graded), Driving: drivingDigests(graded), NotRegraded: []NotRegraded{},
	}
	runs := map[cell][]e2e.RunResult{}
	for _, t := range trials {
		key := cell{t.spec, t.persona}
		runs[key] = append(runs[key], t.run)
		if t.reason != "" {
			meta.NotRegraded = append(meta.NotRegraded, NotRegraded{Trial: t.id, Reason: t.reason})
		}
	}
	report := e2e.BuildReport(
		e2e.Target{Transport: job.Target.Transport, URL: job.Target.URL, Agent: job.Target.Agent},
		e2e.Options{K: job.K, Profile: job.Profile, Environment: job.Statement.Environment, Evidence: evals.Evidence(job.Evidence)},
		job.resultsByCell(runs))
	encoded, err := e2e.EncodeReport(report)
	if err != nil {
		return Regraded{}, fmt.Errorf("encode the result: %w", err)
	}

	root := filepath.Join(c.Dir, regradesDir)
	if err := mkdirDurable(root, c.Dir); err != nil {
		return Regraded{}, err
	}
	latest, leftovers, err := listRegrades(c.Dir)
	if err != nil {
		return Regraded{}, err
	}
	for _, l := range leftovers {
		if err := os.RemoveAll(l); err != nil {
			return Regraded{}, fmt.Errorf("remove the leftover %s: %w", l, err)
		}
	}
	tmp, err := os.MkdirTemp(root, regradeTmp+"*")
	if err != nil {
		return Regraded{}, fmt.Errorf("make a temporary directory in %s: %w", root, err)
	}
	defer func() { _ = os.RemoveAll(tmp) }() // after the rename there is nothing left under this name
	for _, t := range trials {
		dir := filepath.Join(tmp, "trials", t.id)
		if err := mkdirDurable(dir, c.Dir); err != nil {
			return Regraded{}, err
		}
		path := filepath.Join(dir, "scores.json")
		if t.verbatim != nil {
			err = WriteFileAtomic(path, t.verbatim)
		} else {
			_, scores := splitRun(t.run)
			err = writeJSON(path, scores)
		}
		if err != nil {
			return Regraded{}, err
		}
	}
	if err := writeJSON(filepath.Join(tmp, "meta.json"), meta); err != nil {
		return Regraded{}, err
	}
	if err := WriteFileAtomic(filepath.Join(tmp, "result.json"), encoded); err != nil {
		return Regraded{}, err
	}
	if err := ctx.Err(); err != nil {
		return Regraded{}, err
	}
	n := latest + 1
	final := filepath.Join(root, strconv.Itoa(n))
	if err := renameDir(tmp, final); err != nil {
		return Regraded{}, fmt.Errorf("rename %s to %s: %w", tmp, final, err)
	}
	if err := syncDirectory(root); err != nil {
		return Regraded{}, fmt.Errorf("flush %s: %w", root, err)
	}
	return Regraded{Dir: final, N: n, Report: report, NotRegraded: meta.NotRegraded}, nil
}

// listRegrades is the highest number of a finished regrade of dir (0: none) and what is left of
// regrades that were never finished.
func listRegrades(dir string) (latest int, leftovers []string, err error) {
	root := filepath.Join(dir, regradesDir)
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, fmt.Errorf("list %s: %w", root, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), regradeTmp) {
			leftovers = append(leftovers, filepath.Join(root, e.Name()))
			continue
		}
		if n, convErr := strconv.Atoi(e.Name()); convErr == nil && n > latest && e.IsDir() {
			latest = n
		}
	}
	return latest, leftovers, nil
}
