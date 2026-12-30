// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package catalog is the manifest of the acceptance scenarios: S1 to S50 of
// docs/architecture/goal-planner-behavior-plan.md section 7, and the extra scenarios that were
// built beside them. For each it names the mechanism, the status, the tiers it belongs to, the Go
// tests that run it in process and the spec files that drive it from outside (the same files
// robotelos-e2e runs over text, over voice and by widget). The in-process harness and the runner read
// the same manifest, so a scenario is built once and judged everywhere. Verify keeps the manifest
// honest against the files and tests that exist.
package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/evalkit/evals"
)

// Status says how far a scenario is.
type Status string

const (
	// Built: there is a test or a spec that runs it.
	Built Status = "built"
	// Pending: it is in the catalog and nothing runs it yet.
	Pending Status = "pending"
	// InProcessOnly: it needs something a client cannot do (crash injection, a stopped clock), so
	// it runs in the harness only, and Reason says why.
	InProcessOnly Status = "in_process_only"
)

// Tiers a scenario can be in. Smoke is the quick set run on every change, full is everything built.
const (
	TierSmoke = "smoke"
	TierFull  = "full"
)

var mechanisms = []string{
	"walking-skeleton", "goal-lifecycle", "plan-invalidation", "interactions",
	"alternatives", "uncertain-results", "budget-escalation", "relations",
}

// Entry is one scenario.
type Entry struct {
	ID        string   `json:"id"` // S1 to S50, or X-name for a scenario built beside the catalog
	Mechanism string   `json:"mechanism"`
	Title     string   `json:"title,omitempty"`
	Status    Status   `json:"status"`
	Tiers     []string `json:"tiers,omitempty"`
	GoTests   []string `json:"go_tests,omitempty"` // test functions of runtime/internal/suites/scenarios
	Specs     []string `json:"specs,omitempty"`    // spec files, relative to the repository root
	Reason    string   `json:"reason,omitempty"`   // why a scenario is in process only
}

// Catalog is the manifest.
type Catalog struct {
	Entries []Entry `json:"scenarios"`
}

// ScenarioIDs returns S1 to S50.
func ScenarioIDs() []string {
	ids := make([]string, 0, 50)
	for i := 1; i <= 50; i++ {
		ids = append(ids, "S"+strconv.Itoa(i))
	}
	return ids
}

// Encode writes a manifest indented, so that a change diffs in review.
func Encode(c Catalog) ([]byte, error) {
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("catalog: encode: %w", err)
	}
	return append(raw, '\n'), nil
}

// Parse reads a manifest and checks it against the rules that need no files.
func Parse(raw []byte) (Catalog, error) {
	var c Catalog
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Catalog{}, fmt.Errorf("catalog: %w", err)
	}
	var errs []error
	seen := map[string]bool{}
	for _, e := range c.Entries {
		if seen[e.ID] {
			errs = append(errs, fmt.Errorf("duplicate id %s", e.ID))
		}
		seen[e.ID] = true
		errs = append(errs, e.check()...)
	}
	for _, id := range ScenarioIDs() {
		if !seen[id] {
			errs = append(errs, fmt.Errorf("%s is missing", id))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return Catalog{}, fmt.Errorf("catalog: %w", err)
	}
	return c, nil
}

func (e Entry) check() []error {
	var errs []error
	bad := func(format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: "+format, append([]any{e.ID}, a...)...))
	}
	if !strings.HasPrefix(e.ID, "X-") && !slices.Contains(ScenarioIDs(), e.ID) {
		bad("the id is neither S1 to S50 nor X-name")
	}
	if !strings.HasPrefix(e.ID, "X-") && !slices.Contains(mechanisms, e.Mechanism) {
		bad("mechanism %q is not one of %s", e.Mechanism, strings.Join(mechanisms, ", "))
	}
	for _, t := range e.Tiers {
		if t != TierSmoke && t != TierFull {
			bad("tier %q is not smoke or full", t)
		}
	}
	switch e.Status {
	case Built:
		if len(e.GoTests)+len(e.Specs) == 0 {
			bad("it is built, so it needs a go test or a spec")
		}
	case Pending:
		if len(e.GoTests)+len(e.Specs) > 0 {
			bad("it is pending, so it has no tests or specs")
		}
		if len(e.Tiers) > 0 {
			bad("it is pending, so it is in no tier")
		}
	case InProcessOnly:
		if e.Reason == "" {
			bad("it is in process only, so it needs a reason")
		}
		if len(e.Specs) > 0 {
			bad("it is in process only, so it has no spec")
		}
		if len(e.GoTests) == 0 {
			bad("it is in process only, so it needs a go test")
		}
	default:
		bad("status %q is not built, pending or in_process_only", e.Status)
	}
	return errs
}

// Specs returns the spec files of the built scenarios in a tier, sorted, without duplicates. A
// scenario that is in the tier but has only an in-process test contributes none.
func (c Catalog) Specs(tier string) []string {
	set := map[string]bool{}
	for _, e := range c.Entries {
		if e.Status != Built || !slices.Contains(e.Tiers, tier) {
			continue
		}
		for _, s := range e.Specs {
			set[s] = true
		}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

var (
	testFunc   = regexp.MustCompile(`(?m)^func (Test\w+)\(`)
	numberedAs = regexp.MustCompile(`^TestS(\d+)_`)
	specDirs   = []string{"evalkit/e2e/testdata/specs", "evalkit/e2e/testdata/edge", "evalkit/e2e/testdata/portfolio", "runtime/internal/suites/scenarios/testdata/specs"}
)

// Verify checks the manifest against the tree rooted at the repository root: each spec it names exists
// and decodes, each test it names is a function in the scenario package, each test named for a
// scenario (TestS<n>_...) is listed under that scenario, and every spec file is named by some entry.
func (c Catalog) Verify(root fs.FS) []error {
	var errs []error
	tests := map[string]bool{}
	files, _ := fs.Glob(root, "runtime/internal/suites/scenarios/*_test.go")
	for _, f := range files {
		raw, err := fs.ReadFile(root, f)
		if err != nil {
			errs = append(errs, fmt.Errorf("read %s: %w", f, err))
			continue
		}
		for _, m := range testFunc.FindAllSubmatch(raw, -1) {
			tests[string(m[1])] = true
		}
	}
	named := map[string]bool{}
	for _, e := range c.Entries {
		for _, t := range e.GoTests {
			if !tests[t] {
				errs = append(errs, fmt.Errorf("%s: %s is not a test of the scenario package", e.ID, t))
			}
			named[t] = true
		}
		for _, s := range e.Specs {
			raw, err := fs.ReadFile(root, s)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: spec %s: %w", e.ID, s, err))
				continue
			}
			if _, err := evals.Decode(raw); err != nil {
				errs = append(errs, fmt.Errorf("%s: spec %s does not decode: %w", e.ID, s, err))
			}
		}
	}
	for t := range tests {
		m := numberedAs.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		id := "S" + m[1]
		owner := false
		for _, e := range c.Entries {
			if e.ID == id && slices.Contains(e.GoTests, t) {
				owner = true
			}
		}
		if !owner {
			errs = append(errs, fmt.Errorf("%s is not in the catalog under %s", t, id))
		}
	}
	for _, dir := range specDirs {
		files, _ := fs.Glob(root, path.Join(dir, "*.json"))
		for _, f := range files {
			ok := false
			for _, e := range c.Entries {
				ok = ok || slices.Contains(e.Specs, f)
			}
			if !ok {
				errs = append(errs, fmt.Errorf("%s is not in the catalog", f))
			}
		}
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Error() < errs[j].Error() })
	return errs
}
