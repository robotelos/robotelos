// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

// Accepting a baseline from stored runs (docs/architecture/stress-test-plan.md, ST15b 3a).
// Every decision is taken from the fields of a record, never from the text of a reason.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// StoredRun is a run record with the file it was read from.
type StoredRun struct {
	Path   string
	Record RunRecord
}

// BaselineID names one baseline file. An empty Agent is the mock, as "mock" is; AcceptBaselines
// names it.
type BaselineID struct{ Environment, Suite, Case, Agent string }

// segments are the parts of the path of the baseline below <dir>/baselines: the agent is a
// directory of its own when it is not the mock, so that the files of the mock keep their place.
func (id BaselineID) segments() []string {
	if agent := AgentOrMock(id.Agent); agent != MockAgent {
		return []string{id.Environment, id.Suite, agent, id.Case + ".json"}
	}
	return []string{id.Environment, id.Suite, id.Case + ".json"}
}

// name is the path of the baseline below <dir>/baselines without its extension, for a message.
func (id BaselineID) name() string {
	return strings.TrimSuffix(strings.Join(id.segments(), "/"), ".json")
}

// ReadRecord reads a run.json. The schema is checked before anything else is read.
func ReadRecord(path string) (StoredRun, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return StoredRun{}, fmt.Errorf("read run record: %w", err)
	}
	var head struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return StoredRun{}, fmt.Errorf("%s: %w", path, err)
	}
	if head.Schema != RunSchema {
		return StoredRun{}, fmt.Errorf("%s: schema %q, want %q", path, head.Schema, RunSchema)
	}
	run := StoredRun{Path: path}
	if err := json.Unmarshal(data, &run.Record); err != nil {
		return StoredRun{}, fmt.Errorf("%s: %w", path, err)
	}
	return run, nil
}

// AcceptBaselines makes one baseline per environment, suite and case of the runs. The runs of
// one must be at least six, of one load, commit and query set, and each without anything that
// speaks against it. When one run or group is refused there is no baseline at all, and the
// error names every refusal with the file of the run.
func AcceptBaselines(runs []StoredRun, set QuerySet) (map[BaselineID]Baseline, error) {
	if len(runs) == 0 {
		return nil, errors.New("accept: there is no run")
	}
	runs = slices.SortedStableFunc(slices.Values(runs), func(a, b StoredRun) int { return strings.Compare(a.Path, b.Path) })
	var refused []error
	refuse := func(path, format string, args ...any) {
		refused = append(refused, fmt.Errorf("%s: "+format, append([]any{path}, args...)...))
	}
	groups := map[BaselineID][]StoredRun{}
	runIDs := map[string]string{} // the path that had it first
	for _, run := range runs {
		r := run.Record
		if first, ok := runIDs[r.RunID]; ok {
			refuse(run.Path, "the run id %q is that of %s too", r.RunID, first)
		}
		runIDs[r.RunID] = run.Path
		env, ok := BaselineKey(r.Target)
		// The agent is part of the id: runs of two agents are two groups, and the baseline of one
		// is never filed over that of the other.
		id := BaselineID{Environment: env, Suite: r.Suite, Case: r.BaselineCase(), Agent: agentOf(r.Load)}
		switch {
		case !ok:
			refuse(run.Path, "no environment to file the baseline under (expected %q, stated %q)", r.Target.ExpectedEnvironment, r.Target.StatedEnvironment)
		case !ValidEnvironmentName(id.Suite):
			refuse(run.Path, "the suite %q cannot be a path segment", id.Suite)
		case !ValidEnvironmentName(id.Case):
			refuse(run.Path, "the case %q cannot be a path segment", id.Case)
		case !ValidAgentName(id.Agent):
			refuse(run.Path, "the agent %q cannot be a path segment", id.Agent)
		default:
			groups[id] = append(groups[id], run)
		}
		for _, why := range against(r, set) {
			refuse(run.Path, "%s", why)
		}
	}
	out := map[BaselineID]Baseline{}
	for _, id := range sortedIDs(groups) {
		group := groups[id]
		first := group[0]
		if len(group) < minBaselineRuns {
			var paths []string
			for _, run := range group {
				paths = append(paths, run.Path)
			}
			refused = append(refused, fmt.Errorf("%s has %d runs, %d are needed: %s",
				id.name(), len(group), minBaselineRuns, strings.Join(paths, ", ")))
		}
		for _, run := range group[1:] {
			if !sameLoad(run.Record.Load, first.Record.Load) {
				refuse(run.Path, "its load differs from that of %s", first.Path)
			}
			if run.Record.Git.Commit != first.Record.Git.Commit {
				refuse(run.Path, "its commit %q differs from %q of %s", run.Record.Git.Commit, first.Record.Git.Commit, first.Path)
			}
			if !slices.Equal(labelSets(run.Record, set), labelSets(first.Record, set)) {
				refuse(run.Path, "the label sets of its queries differ from those of %s", first.Path)
			}
		}
		out[id] = baselineOf(id.Environment, group, set)
	}
	if len(refused) > 0 {
		return nil, fmt.Errorf("no baseline was accepted:\n%w", errors.Join(refused...))
	}
	return out, nil
}

// against is why a single run cannot be part of a baseline. A query that was NOT_JUDGED does
// not speak against it: without a baseline to compare with, that is what a good run says.
func against(r RunRecord, set QuerySet) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if r.Git.Commit == "" {
		add("it records no commit: run robotelos-load with commit information (`go run -buildvcs=true` or `go build`)")
	}
	if r.Git.Dirty {
		add("it was made from a dirty working tree")
	}
	if r.Load == nil {
		add("it states no load")
	}
	if r.Window == nil {
		add("it has no window: it was not judged")
	}
	if len(r.Queries) == 0 {
		add("it has no queries: it was not judged")
	}
	for _, q := range set.Queries {
		if !q.applies(r) {
			continue
		}
		found := false
		for _, res := range r.Queries {
			if res.Query != q.Name || res.Status == StatusNotApplicable {
				continue
			}
			found = true
			if res.Hash != q.Hash() {
				add("query %s: its hash %q is not that of the query in queries.json", q.Name, res.Hash)
				break
			}
		}
		if !found {
			add("query %s applies and has no result", q.Name)
		}
	}
	for _, res := range r.Queries {
		if res.Status == StatusNotApplicable {
			continue
		}
		name := res.Query + "{" + res.Series + "}"
		switch {
		case res.Error != "":
			add("query %s has the error %q", name, res.Error)
		case res.Unreachable:
			add("query %s: the backend could not be reached", name)
		case res.Status == StatusFail:
			add("query %s failed; to accept new numbers after an intended regression, delete the old baseline file and run again", name)
		case res.Confirmation != nil && res.Status != StatusPass:
			// Its value is still that of the first run, which nothing has confirmed or ruled out.
			add("query %s was above its limit and was not confirmed (status %s)", name, res.Status)
		case res.Value == nil:
			add("query %s has no value", name)
		}
	}
	// The rest of the record is held to what a verdict holds it to, without the queries.
	r.Queries = nil
	failed, technical, incomplete, _ := r.assess()
	return slices.Concat(out, failed, technical, incomplete)
}

// labelSets names every series of the applicable queries of a run, in order.
func labelSets(r RunRecord, set QuerySet) []string {
	var out []string
	for _, q := range set.Queries {
		if !q.applies(r) {
			continue
		}
		for _, res := range r.Queries {
			if res.Query == q.Name && res.Status != StatusNotApplicable {
				out = append(out, q.Name+"{"+res.Series+"}")
			}
		}
	}
	slices.Sort(out)
	return out
}

// baselineOf summarizes the runs of one group. It means something only when nothing of the
// group is refused.
func baselineOf(env string, group []StoredRun, set QuerySet) Baseline {
	first := group[0].Record
	b := Baseline{Environment: env, Load: first.Load, Queries: map[string]QueryBaseline{}}
	for _, q := range set.Queries {
		if !q.applies(first) {
			continue
		}
		values := map[string][]float64{}
		for _, run := range group {
			for _, res := range run.Record.Queries {
				if res.Query == q.Name && res.Value != nil {
					values[res.Series] = append(values[res.Series], *res.Value)
				}
			}
		}
		entry := QueryBaseline{Hash: q.Hash(), Commit: first.Git.Commit, Series: map[string]BaselineStats{}}
		for series, v := range values {
			slices.Sort(v)
			n := len(v)
			entry.Series[series] = BaselineStats{Median: v[(n-1)/2]/2 + v[n/2]/2, Min: v[0], Max: v[n-1], N: n}
		}
		b.Queries[q.Name] = entry
	}
	return b
}

// baselinePath is <dir>/baselines/<env>/<suite>/<case>.json for the mock and
// <dir>/baselines/<env>/<suite>/<agent>/<case>.json for another agent.
func baselinePath(dir string, id BaselineID) (string, error) {
	for _, part := range []string{id.Environment, id.Suite, id.Case} {
		if !ValidEnvironmentName(part) {
			return "", errors.New("the environment, suite and case must each be one path segment")
		}
	}
	if !ValidAgentName(AgentOrMock(id.Agent)) {
		return "", fmt.Errorf("the agent %q cannot be a path segment", id.Agent)
	}
	return filepath.Join(append([]string{dir, "baselines"}, id.segments()...)...), nil
}

// WriteBaselines writes the baselines below dir, over those there may be, and returns the
// paths it wrote. The same baseline gives the same bytes. Every file is first written beside
// its target and renamed only when all are written. The renames are one by one, not atomic
// together: when one fails, the error says which were replaced and which were not.
func WriteBaselines(dir string, baselines map[BaselineID]Baseline) ([]string, error) {
	ids := sortedIDs(baselines)
	var paths []string
	for _, id := range ids {
		path, err := baselinePath(dir, id)
		if err != nil {
			return nil, fmt.Errorf("write baseline: %w", err)
		}
		// The mock named and the mock left out are one file.
		if slices.Contains(paths, path) {
			return nil, fmt.Errorf("write baseline: two baselines are for %s", path)
		}
		paths = append(paths, path)
	}
	if err := checkCase(dir, ids); err != nil {
		return nil, fmt.Errorf("write baseline: %w", err)
	}
	var temps []string
	renamed := 0
	defer func() {
		for _, temp := range temps[renamed:] {
			_ = os.Remove(temp) // the error that led here is the one to report
		}
	}()
	for i, id := range ids {
		temp, err := writeTemp(paths[i], baselines[id])
		if err != nil {
			return nil, fmt.Errorf("write baseline %s: %w", paths[i], err)
		}
		temps = append(temps, temp)
	}
	for i, temp := range temps {
		if err := os.Rename(temp, paths[i]); err != nil {
			replaced := "none"
			if i > 0 {
				replaced = strings.Join(paths[:i], ", ")
			}
			return paths[:i], fmt.Errorf("write baseline (replaced: %s; not replaced: %s): %w",
				replaced, strings.Join(paths[i:], ", "), err)
		}
		renamed++
	}
	return paths, nil
}

// checkCase refuses a baseline whose path, or a directory of it, differs only in case from
// that of another one or from what is on disk: some file systems take the two for one. The
// names are ASCII (ValidEnvironmentName).
func checkCase(dir string, ids []BaselineID) error {
	named := map[string]string{} // the path in lower case to the path as named
	for _, id := range ids {
		path := filepath.Join(dir, "baselines")
		for _, part := range id.segments() {
			parent := path
			path = filepath.Join(parent, part)
			folded := strings.ToLower(path)
			if other, ok := named[folded]; ok && other != path {
				return fmt.Errorf("%s and %s differ only in case", other, path)
			}
			named[folded] = path
			entries, err := os.ReadDir(parent)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("look for names that differ in case: %w", err)
			}
			for _, e := range entries {
				if e.Name() != part && strings.EqualFold(e.Name(), part) {
					return fmt.Errorf("%s differs only in case from the existing %s", path, filepath.Join(parent, e.Name()))
				}
			}
			// There is nothing below a file; making its directory reports it.
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				break
			}
		}
	}
	return nil
}

// writeTemp writes a baseline to a new file in the directory of path and returns its name.
// It leaves no file behind when it fails.
func writeTemp(path string, b Baseline) (string, error) {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return "", fmt.Errorf("make its directory: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return "", fmt.Errorf("create a temporary file: %w", err)
	}
	_, err = f.Write(append(data, '\n'))
	// A temporary file is private; a baseline is a file to commit.
	if err = errors.Join(err, f.Close(), os.Chmod(f.Name(), 0o644)); err != nil {
		_ = os.Remove(f.Name()) // the error above is the one to report
		return "", fmt.Errorf("write a temporary file: %w", err)
	}
	return f.Name(), nil
}

func sortedIDs[V any](m map[BaselineID]V) []BaselineID {
	return slices.SortedFunc(maps.Keys(m), func(a, b BaselineID) int {
		return cmp.Or(strings.Compare(a.Environment, b.Environment), strings.Compare(a.Suite, b.Suite),
			strings.Compare(a.Case, b.Case), strings.Compare(a.Agent, b.Agent))
	})
}
