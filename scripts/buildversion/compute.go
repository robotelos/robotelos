// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// shortSHALen is the length of the commit abbreviation in versions and image tags. It is fixed here and
// does not follow git's own abbreviation, which grows with the repository.
const shortSHALen = 7

// Facts are the raw answers of git that the version is computed from. Nothing here is derived.
type Facts struct {
	Shallow    bool      // git rev-parse --is-shallow-repository
	NoTag      bool      // git describe found no tag that matches v*
	Describe   string    // git describe --tags --match 'v*' --long, when NoTag is false
	Count      int       // git rev-list --count HEAD
	Dirty      bool      // git status --porcelain is not empty
	Commit     string    // full commit SHA (40 hex digits)
	CommitTime time.Time // commit time of HEAD
	Branch     string    // current branch, empty on a detached HEAD
}

// Result is every value that is derived from the Facts.
type Result struct {
	Version       string // without a leading v; carries build metadata after +
	Commit        string
	TreeState     string // clean or dirty
	Date          string // commit time in UTC, RFC 3339
	ImageTags     string // space separated; empty for a dirty tree
	ChartVersion  string // the Semantic Version; empty for a dirty tree
	ChartOCITag   string // the chart version as an OCI tag (+ written as _)
	IsStable      bool   // the commit is a tag without a pre-release part
	IsPublishable bool   // the tree is clean
}

// Field is one KEY=value pair of the output.
type Field struct{ Key, Value string }

var (
	describeRE = regexp.MustCompile(`^(.+)-(\d+)-g[0-9a-f]+$`)
	sha40RE    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// The expression of semver.org, section "Is there a suggested regular expression".
	semverRE = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
		`(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?` +
		`(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)
)

// Compute applies the rules of ADR 0037, decision 14, to the facts.
func Compute(f Facts) (Result, error) {
	if f.Shallow {
		return Result{}, errors.New("the repository is a shallow clone and has no tags to compute a version from; " +
			"fetch the history (git fetch --unshallow --tags, or fetch-depth: 0 in actions/checkout)")
	}
	if !sha40RE.MatchString(f.Commit) {
		return Result{}, fmt.Errorf("commit %q is not a full SHA of 40 hexadecimal digits", f.Commit)
	}
	if f.CommitTime.IsZero() {
		return Result{}, errors.New("commit time is missing")
	}
	short := f.Commit[:shortSHALen]

	var version string
	exact, stable := false, false
	switch {
	case f.NoTag:
		version = fmt.Sprintf("0.0.0-dev.%d+%s", f.Count, short)
	default:
		m := describeRE.FindStringSubmatch(f.Describe)
		if m == nil {
			return Result{}, fmt.Errorf("git describe printed %q, expected <tag>-<count>-g<sha>", f.Describe)
		}
		tag, ahead := m[1], m[2]
		core, pre, err := parseTag(tag)
		if err != nil {
			return Result{}, err
		}
		n, err := strconv.Atoi(ahead)
		if err != nil {
			return Result{}, fmt.Errorf("git describe commit count %q: %w", ahead, err)
		}
		switch {
		case n == 0:
			version, exact, stable = core[0]+"."+core[1]+"."+core[2], true, pre == ""
			if pre != "" {
				version += "-" + pre
			}
		case pre != "":
			version = fmt.Sprintf("%s.%s.%s-%s.dev.%d+%s", core[0], core[1], core[2], pre, n, short)
		default:
			patch, err := strconv.Atoi(core[2])
			if err != nil {
				return Result{}, fmt.Errorf("patch number of tag %q: %w", tag, err)
			}
			version = fmt.Sprintf("%s.%s.%d-dev.%d+%s", core[0], core[1], patch+1, n, short)
		}
	}

	r := Result{
		Commit:        f.Commit,
		TreeState:     "clean",
		Date:          f.CommitTime.UTC().Format(time.RFC3339),
		IsStable:      stable,
		IsPublishable: !f.Dirty,
	}
	if f.Dirty {
		r.TreeState = "dirty"
		if strings.Contains(version, "+") {
			version += ".dirty"
		} else {
			version += "+dirty"
		}
		r.Version = version
		return r, nil
	}
	r.Version = version
	r.ChartVersion = version
	r.ChartOCITag = strings.ReplaceAll(version, "+", "_")

	var tags []string
	if exact {
		tags = append(tags, version)
		if stable {
			parts := strings.SplitN(version, ".", 3)
			tags = append(tags, parts[0]+"."+parts[1], "latest")
		}
		tags = append(tags, "sha-"+short)
	} else {
		if f.Branch == "main" {
			tags = append(tags, "main")
		}
		tags = append(tags, "sha-"+short, strings.ReplaceAll(version, "+", "-"))
	}
	r.ImageTags = strings.Join(tags, " ")
	return r, nil
}

// parseTag checks that tag is v followed by a Semantic Version without build metadata, and returns
// major, minor, patch and the pre-release part.
func parseTag(tag string) (core [3]string, pre string, err error) {
	refuse := func() (c [3]string, p string, e error) {
		return c, p, fmt.Errorf("tag %q is not Semantic Versioning (v<major>.<minor>.<patch>[-<pre-release>]); delete or rename it", tag)
	}
	rest, ok := strings.CutPrefix(tag, "v")
	if !ok {
		return refuse()
	}
	m := semverRE.FindStringSubmatch(rest)
	if len(m) != 6 || m[5] != "" {
		return refuse()
	}
	return [3]string{m[1], m[2], m[3]}, m[4], nil
}

// Fields lists every output value in the order of the output.
func (r Result) Fields() []Field {
	return []Field{
		{"VERSION", r.Version},
		{"COMMIT", r.Commit},
		{"TREE_STATE", r.TreeState},
		{"DATE", r.Date},
		{"IMAGE_TAGS", r.ImageTags},
		{"CHART_VERSION", r.ChartVersion},
		{"CHART_OCI_TAG", r.ChartOCITag},
		{"IS_STABLE", strconv.FormatBool(r.IsStable)},
		{"IS_PUBLISHABLE", strconv.FormatBool(r.IsPublishable)},
	}
}

// Lines is the default output: one KEY=value per line.
func (r Result) Lines() string {
	var b strings.Builder
	for _, f := range r.Fields() {
		b.WriteString(f.Key + "=" + f.Value + "\n")
	}
	return b.String()
}

// MakeWords is the output for Make's $(shell ...), which turns newlines into spaces: one line of
// KEY=value words, with the spaces inside a value written as commas.
func (r Result) MakeWords() string {
	words := make([]string, 0, 9)
	for _, f := range r.Fields() {
		words = append(words, f.Key+"="+strings.ReplaceAll(f.Value, " ", ","))
	}
	return strings.Join(words, " ") + "\n"
}
