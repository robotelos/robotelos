// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// DiffConfig names the two job directories to compare.
type DiffConfig struct {
	Base, Dir string
	// Regrade is the number of the regrade to compare on each side that has it. A side that does not
	// have it takes its default, and a number neither side has is refused. 0: the default of each
	// side, which is its latest regrade, or result.json when it has none.
	Regrade   int
	Tolerance e2e.Tolerance
}

// DiffResult says what was compared on each side and how the second is worse than the base.
type DiffResult struct {
	BaseSource, Source string // "result.json" or "regrades/N"
	Regressions        []string
	// Unknown names the UNKNOWN trials of both sides. With any, the comparison is not a pass, whatever
	// Regressions says: e2e.Compare does not count them.
	Unknown []string
	// Personas says, for each persona with a stored version, which version each side played; the versions are shown and never compared.
	Personas []string
}

// side is one job as it takes part in a comparison.
type side struct {
	job     Job
	source  string
	chosen  bool         // the side has the regrade that was asked for
	specs   []SpecDigest // the digests of the specs that graded the report
	driving map[string]string
	report  e2e.Report
}

// Diff compares the results of two job directories with e2e.Compare. Jobs that do not measure the
// same (environment, effects mode, profile, channel, evidence, run count, the specs that graded them, the persona of a spec)
// are refused, and so is a side that lacks a spec or a run of the job (a cancelled or partial job). It
// reads only: it takes no lock and contacts nothing. A job whose result.json says it was cancelled is
// refused, whatever is compared.
func Diff(c DiffConfig) (DiffResult, error) {
	base, err := readSide(c.Base, c.Regrade)
	if err != nil {
		return DiffResult{}, err
	}
	cur, err := readSide(c.Dir, c.Regrade)
	if err != nil {
		return DiffResult{}, err
	}
	if c.Regrade > 0 && !base.chosen && !cur.chosen {
		return DiffResult{}, refuse("neither job has %s/%d", regradesDir, c.Regrade)
	}
	if err := comparableSides(base, cur); err != nil {
		return DiffResult{}, err
	}
	if err := completeSides(c, base, cur); err != nil {
		return DiffResult{}, err
	}
	if len(base.job.Matrix) > 0 {
		cur.report = inOrderOf(base.report, cur.report)
	}
	return DiffResult{
		BaseSource: base.source, Source: cur.source, Regressions: e2e.Compare(base.report, cur.report, c.Tolerance),
		Unknown:  append(unknownTrials("base "+c.Base, base), unknownTrials("compared "+c.Dir, cur)...),
		Personas: personaVersions(base.job, cur.job),
	}, nil
}

// runsOf is the runs of each cell of a report.
func runsOf(r e2e.Report) map[cell][]e2e.RunResult {
	out := make(map[cell][]e2e.RunResult, len(r.Specs))
	for _, s := range r.Specs {
		out[cell{s.ID, s.Persona}] = s.Runs
	}
	return out
}

// inOrderOf is r with its results in the order of base: two matrix jobs are matched by spec and persona, whatever order the personas
// were given in.
func inOrderOf(base, r e2e.Report) e2e.Report {
	runs := runsOf(r)
	specs := make([]e2e.SpecResult, len(base.Specs))
	for i, s := range base.Specs {
		specs[i] = e2e.SpecResult{ID: s.ID, Persona: s.Persona, Runs: runs[cell{s.ID, s.Persona}]}
	}
	r.Specs = specs
	return r
}

// completeSides refuses a side whose report does not hold the job's number of runs of every spec of
// the job, naming the specs. Two sides that lack the same are refused too.
func completeSides(c DiffConfig, base, cur side) error {
	var lacking []string
	for _, s := range []struct {
		name string
		side side
	}{{"base " + c.Base, base}, {"compared " + c.Dir, cur}} {
		runs := runsOf(s.side.report)
		for _, cl := range s.side.job.cells() {
			if n := len(runs[cl]); n != s.side.job.K {
				lacking = append(lacking, fmt.Sprintf("%s (%s): spec %s%s has %d of %d runs", s.name, s.side.source, cl.spec, ofPersona(cl.persona), n, s.side.job.K))
			}
		}
	}
	if len(lacking) > 0 {
		return refuse("the jobs are not comparable: not every trial has a run:\n  %s", strings.Join(lacking, "\n  "))
	}
	return nil
}

// unknownTrials names the UNKNOWN trials of a complete side: the runs of a spec are in the order of
// the plan.
func unknownTrials(name string, s side) []string {
	runs := runsOf(s.report)
	var out []string
	for _, t := range buildPlan(s.job).Trials {
		if runs[cell{t.SpecID, t.Persona}][t.Repeat-1].Verdict == evals.VerdictUnknown {
			out = append(out, fmt.Sprintf("%s (%s): trial %s (spec %s%s)", name, s.source, t.ID, t.SpecID, ofPersona(t.Persona)))
		}
	}
	return out
}

func readSide(dir string, regrade int) (side, error) {
	job, err := ReadJob(dir)
	if err != nil {
		return side{}, err
	}
	if err := RefuseCancelled(dir); err != nil {
		return side{}, err
	}
	s := side{job: job, source: "result.json", specs: job.Specs, driving: job.Driving}
	n, _, err := listRegrades(dir)
	if err != nil {
		return side{}, err
	}
	if regrade > 0 {
		if info, err := os.Stat(filepath.Join(dir, regradesDir, strconv.Itoa(regrade))); err == nil && info.IsDir() {
			n, s.chosen = regrade, true
		}
	}
	from := dir
	if n > 0 {
		s.source = regradesDir + "/" + strconv.Itoa(n)
		from = filepath.Join(dir, regradesDir, strconv.Itoa(n))
		var meta RegradeMeta
		if err := readJSON(filepath.Join(from, "meta.json"), &meta); err != nil {
			return side{}, err
		}
		if meta.Format != regradeFormat {
			return side{}, refuse("meta.json of %s has the layout %q, not %q", from, meta.Format, regradeFormat)
		}
		s.specs, s.driving = meta.Specs, meta.Driving
	}
	raw, err := os.ReadFile(filepath.Join(from, "result.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return side{}, refuse("%s holds no result.json: the job did not finish", from)
	}
	if err != nil {
		return side{}, fmt.Errorf("read the result of %s: %w", from, err)
	}
	if s.report, err = e2e.DecodeReport(raw); err != nil {
		return side{}, refuse("%s: %v", from, err)
	}
	return s, nil
}

// RefuseCancelled refuses, with a *Refusal, a job that was cancelled. It reads the mark of a cancel from
// the job's own result.json: a regrade writes none, and leaves out the trials that never ran. A job without
// a result.json, or one written before the mark was stored, has none.
func RefuseCancelled(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "result.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the result of %s: %w", dir, err)
	}
	var result struct {
		Cancelled bool `json:"cancelled"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return refuse("%s: result.json is corrupt: %v", dir, err)
	}
	if result.Cancelled {
		return refuse("%s: the job was cancelled and is not complete: finish it with robotelos test resume %s", dir, dir)
	}
	return nil
}

// comparableSides refuses, naming the first thing that differs.
func comparableSides(base, cur side) error {
	a, b := base.job, cur.job
	for _, f := range []struct{ name, base, cur string }{
		{"environment", a.Statement.Environment, b.Statement.Environment},
		{"effects mode", a.Statement.Effects, b.Statement.Effects},
		{"profile", a.Profile, b.Profile},
		{"channel", a.Channel, b.Channel},
		{"evidence level", a.Evidence, b.Evidence},
		{"number of runs per spec", strconv.Itoa(a.K), strconv.Itoa(b.K)},
	} {
		if f.base != f.cur {
			return refuse("the jobs are not comparable: the %s differs (%q against %q)", f.name, f.base, f.cur)
		}
	}
	other := b.fields()
	for i, f := range a.fields() {
		if f[1] != other[i][1] {
			return refuse("the jobs are not comparable: the %s differs (%q against %q)", f[0], f[1], other[i][1])
		}
	}
	ids := func(s []SpecDigest) []string {
		out := make([]string, len(s))
		for i, d := range s {
			out[i] = d.ID
		}
		return out
	}
	if !slices.Equal(ids(base.specs), ids(cur.specs)) {
		return refuse("the jobs are not comparable: they hold different specs (%s against %s)", strings.Join(ids(base.specs), ", "), strings.Join(ids(cur.specs), ", "))
	}
	if (len(a.Matrix) > 0) != (len(b.Matrix) > 0) {
		return refuse("the jobs are not comparable: one has a persona matrix and the other has none")
	}
	if x, y := slices.Sorted(slices.Values(a.personaNames())), slices.Sorted(slices.Values(b.personaNames())); !slices.Equal(x, y) {
		return refuse("the jobs are not comparable: they hold different personas (%s against %s)", strings.Join(x, ", "), strings.Join(y, ", "))
	}
	for _, s := range base.specs {
		for _, p := range a.personaNames() {
			if a.personaFiles(p)[s.ID].Digest == b.personaFiles(p)[s.ID].Digest {
				continue
			}
			if p == "" {
				return refuse("the jobs are not comparable: the persona of spec %s differs", s.ID)
			}
			return refuse("the jobs are not comparable: the persona %s of spec %s differs", p, s.ID)
		}
	}
	var changed []string
	for i, s := range base.specs {
		d, e := base.driving[s.ID], cur.driving[s.ID]
		// A job without driving digests is held to the full digest, which covers them.
		if s.Digest != cur.specs[i].Digest || (d != "" && e != "" && d != e) {
			changed = append(changed, s.ID)
		}
	}
	if len(changed) > 0 {
		return refuse("the jobs are not comparable: they were graded by different versions of the specs %s", strings.Join(changed, ", "))
	}
	return nil
}

// recordOf says where the persona of a job record came from, for a line of diff: the version of an account persona (taken from job.json;
// "version not recorded" for a job written before it was), or "file" for a persona file.
func recordOf(p Persona) string {
	switch {
	case p.Source == SourceAccount && p.Version > 0:
		return "account version " + strconv.Itoa(int(p.Version))
	case p.Source == SourceAccount:
		return "account version not recorded"
	default:
		return "file"
	}
}

// personaVersions lists, once for each persona and pair of records, what each side played, when at least one side played an account
// persona. A job without a record for the persona (as-written without a persona file) is left out. It never decides comparability.
func personaVersions(base, cur Job) []string {
	var out []string
	for _, name := range base.personaNames() {
		for _, s := range base.Specs {
			a, okA := base.personaFiles(name)[s.ID]
			b, okB := cur.personaFiles(name)[s.ID]
			if !okA || !okB || (a.Source != SourceAccount && b.Source != SourceAccount) {
				continue
			}
			label := name
			if label == "" {
				label = a.Name
			}
			line := fmt.Sprintf("persona %s: base %s, compared %s", label, recordOf(a), recordOf(b))
			if !slices.Contains(out, line) {
				out = append(out, line)
			}
		}
	}
	return out
}
