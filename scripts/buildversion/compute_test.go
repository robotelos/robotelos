// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const fullSHA = "abc1234def5678abc1234def5678abc1234def56"

var commitTime = time.Date(2026, 12, 2, 14, 30, 5, 0, time.FixedZone("CET", 3600))

func facts(describe string, count int) Facts {
	return Facts{Describe: describe, NoTag: describe == "", Count: count, Commit: fullSHA, CommitTime: commitTime}
}

func TestComputeVersionTable(t *testing.T) {
	tests := []struct {
		name       string
		facts      Facts
		version    string
		imageTags  string
		chart      string
		chartOCI   string
		stable     bool
		publishing bool
	}{
		{"release", facts("v0.1.0-0-gabc1234", 40), "0.1.0", "0.1.0 0.1 latest sha-abc1234", "0.1.0", "0.1.0", true, true},
		{"release candidate", facts("v0.2.0-rc.1-0-gabc1234", 40), "0.2.0-rc.1", "0.2.0-rc.1 sha-abc1234", "0.2.0-rc.1", "0.2.0-rc.1", false, true},
		{"snapshot after a release", facts("v0.1.0-12-gabc1234", 52), "0.1.1-dev.12+abc1234", "sha-abc1234 0.1.1-dev.12-abc1234", "0.1.1-dev.12+abc1234", "0.1.1-dev.12_abc1234", false, true},
		{"snapshot after a release candidate", facts("v0.2.0-rc.1-5-gabc1234", 45), "0.2.0-rc.1.dev.5+abc1234", "sha-abc1234 0.2.0-rc.1.dev.5-abc1234", "0.2.0-rc.1.dev.5+abc1234", "0.2.0-rc.1.dev.5_abc1234", false, true},
		{"no tag", facts("", 7), "0.0.0-dev.7+abc1234", "sha-abc1234 0.0.0-dev.7-abc1234", "0.0.0-dev.7+abc1234", "0.0.0-dev.7_abc1234", false, true},
		{"patch rolls over two digits", facts("v1.9.99-3-gabc1234", 9), "1.9.100-dev.3+abc1234", "sha-abc1234 1.9.100-dev.3-abc1234", "1.9.100-dev.3+abc1234", "1.9.100-dev.3_abc1234", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Compute(tt.facts)
			if err != nil {
				t.Fatal(err)
			}
			want := Result{
				Version: tt.version, Commit: fullSHA, TreeState: "clean", Date: "2026-12-02T13:30:05Z",
				ImageTags: tt.imageTags, ChartVersion: tt.chart, ChartOCITag: tt.chartOCI,
				IsStable: tt.stable, IsPublishable: tt.publishing,
			}
			if got != want {
				t.Fatalf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestMainBranchTagOnlyOnACommitThatIsNotATag(t *testing.T) {
	for _, tt := range []struct {
		name, describe, branch, want string
	}{
		{"snapshot on main", "v0.1.0-12-gabc1234", "main", "main sha-abc1234 0.1.1-dev.12-abc1234"},
		{"snapshot on a feature branch", "v0.1.0-12-gabc1234", "feat/x", "sha-abc1234 0.1.1-dev.12-abc1234"},
		{"snapshot on a detached head", "v0.1.0-12-gabc1234", "", "sha-abc1234 0.1.1-dev.12-abc1234"},
		{"no tag on main", "", "main", "main sha-abc1234 0.0.0-dev.3-abc1234"},
		{"release on main", "v0.1.0-0-gabc1234", "main", "0.1.0 0.1 latest sha-abc1234"},
		{"release candidate on main", "v0.1.0-rc.2-0-gabc1234", "main", "0.1.0-rc.2 sha-abc1234"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := facts(tt.describe, 3)
			f.Branch = tt.branch
			got, err := Compute(f)
			if err != nil {
				t.Fatal(err)
			}
			if got.ImageTags != tt.want {
				t.Fatalf("IMAGE_TAGS %q, want %q", got.ImageTags, tt.want)
			}
		})
	}
}

func TestLatestAndMinorOnlyForAStableTag(t *testing.T) {
	for _, describe := range []string{"v1.2.3-0-gabc1234", "v1.2.3-rc.1-0-gabc1234", "v1.2.3-4-gabc1234", ""} {
		got, err := Compute(facts(describe, 4))
		if err != nil {
			t.Fatal(err)
		}
		has := strings.Contains(" "+got.ImageTags+" ", " latest ") || strings.Contains(" "+got.ImageTags+" ", " 1.2 ")
		if has != (describe == "v1.2.3-0-gabc1234") {
			t.Fatalf("%q: IMAGE_TAGS %q", describe, got.ImageTags)
		}
	}
}

func TestDirtyTreeIsNeverPublishable(t *testing.T) {
	for _, tt := range []struct {
		name, describe, version string
		stable                  bool
	}{
		{"on a release", "v0.1.0-0-gabc1234", "0.1.0+dirty", true},
		{"on a release candidate", "v0.1.0-rc.1-0-gabc1234", "0.1.0-rc.1+dirty", false},
		{"on a snapshot", "v0.1.0-2-gabc1234", "0.1.1-dev.2+abc1234.dirty", false},
		{"without a tag", "", "0.0.0-dev.12+abc1234.dirty", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := facts(tt.describe, 12)
			f.Dirty = true
			f.Branch = "main"
			got, err := Compute(f)
			if err != nil {
				t.Fatal(err)
			}
			if got.Version != tt.version || got.TreeState != "dirty" || got.ImageTags != "" || got.ChartVersion != "" ||
				got.ChartOCITag != "" || got.IsPublishable || got.IsStable != tt.stable {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestComputeRefusesWhatItCannotTrust(t *testing.T) {
	shallow := facts("v0.1.0-0-gabc1234", 1)
	shallow.Shallow = true
	badSHA := facts("v0.1.0-0-gabc1234", 1)
	badSHA.Commit = "abc"
	for _, tt := range []struct {
		name  string
		facts Facts
		want  string
	}{
		{"shallow clone", shallow, "fetch-depth: 0"},
		{"tag without a v", facts("0.1.0-0-gabc1234", 1), "Semantic Versioning"},
		{"tag that is not semver", facts("v1.2-0-gabc1234", 1), "Semantic Versioning"},
		{"leading zero", facts("v01.2.3-0-gabc1234", 1), "Semantic Versioning"},
		{"tag with build metadata", facts("v1.2.3+meta-0-gabc1234", 1), "Semantic Versioning"},
		{"describe output of another shape", facts("v1.2.3", 1), "git describe"},
		{"short commit", badSHA, "commit"},
		{"zero commit time", Facts{NoTag: true, Count: 1, Commit: fullSHA}, "commit time"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Compute(tt.facts)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestFormats(t *testing.T) {
	r, err := Compute(facts("v0.1.0-12-gabc1234", 52))
	if err != nil {
		t.Fatal(err)
	}
	f := r.Fields()
	if len(f) != 9 || f[0].Key != "VERSION" || f[8].Key != "IS_PUBLISHABLE" || f[8].Value != "true" {
		t.Fatalf("fields %+v", f)
	}
	if got := r.Lines(); !strings.Contains(got, "\nIMAGE_TAGS=sha-abc1234 0.1.1-dev.12-abc1234\n") || !strings.HasSuffix(got, "IS_PUBLISHABLE=true\n") {
		t.Fatalf("lines %q", got)
	}
	if got := r.MakeWords(); strings.Contains(strings.TrimSuffix(got, "\n"), "\n") || !strings.Contains(got, " IMAGE_TAGS=sha-abc1234,0.1.1-dev.12-abc1234 ") {
		t.Fatalf("make words %q", got)
	}
}

func TestComputeWithARequestedTagNeedsTheTagOnHead(t *testing.T) {
	ok := facts("v0.1.0-0-gabc1234", 3)
	ok.Tag = "v0.1.0"
	r, err := Compute(ok)
	if err != nil || r.Version != "0.1.0" || !r.IsStable {
		t.Fatalf("tag on HEAD: %+v %v", r, err)
	}
	for name, describe := range map[string]string{
		"commits after the tag": "v0.1.0-2-gabc1234",
		"another tag described": "v0.1.0-rc.1-0-gabc1234",
	} {
		f := facts(describe, 3)
		f.Tag = "v0.1.0"
		if _, err := Compute(f); err == nil || !strings.Contains(err.Error(), "tag v0.1.0 is not on HEAD") {
			t.Fatalf("%s: error %v", name, err)
		}
	}
	none := facts("", 3)
	none.Tag = "v0.1.0"
	if _, err := Compute(none); err == nil || !strings.Contains(err.Error(), "tag v0.1.0 is not on HEAD") {
		t.Fatalf("no tag found: error %v", err)
	}
}

func TestComparePrecedence(t *testing.T) {
	// Each row is in ascending order; every pair is checked both ways. The first row is the chain of semver.org, 11.
	chains := [][]string{
		{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0"},
		{"0.1.0-rc.1", "0.1.0-rc.2", "0.1.0-rc.10", "0.1.0", "0.1.1", "0.2.0", "1.0.0", "10.0.0"},
		{"0.1.0-1", "0.1.0-2", "0.1.0-10", "0.1.0-a", "0.1.0-a-b"},
		{"99999999999999999999.0.0", "100000000000000000000.0.0"},
	}
	for _, chain := range chains {
		for i, lo := range chain {
			for j, hi := range chain {
				a, b := mustParse(t, lo), mustParse(t, hi)
				want := 0
				switch {
				case i < j:
					want = -1
				case i > j:
					want = 1
				}
				if got := comparePrecedence(a, b); got != want {
					t.Errorf("compare(%s, %s) = %d, want %d", lo, hi, got, want)
				}
			}
		}
	}
}

func mustParse(t *testing.T, version string) semver {
	t.Helper()
	v, err := parseVersion(version)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestParseVersionRefusesWhatIsNotAPlainVersion(t *testing.T) {
	for _, s := range []string{"", "v0.1.0", "0.1", "01.2.3", "0.1.0+build", "0.1.0-", "x"} {
		if _, err := parseVersion(s); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}

func TestCheckNewerThanTags(t *testing.T) {
	for _, tt := range []struct {
		name    string
		version string
		tags    []string
		want    string // empty: newer
	}{
		{"no tags", "0.1.0", nil, ""},
		{"rc.10 is higher than rc.2", "0.1.0-rc.10", []string{"v0.1.0-rc.2"}, ""},
		{"rc.2 is lower than rc.10", "0.1.0-rc.2", []string{"v0.1.0-rc.10"}, "is not higher than v0.1.0-rc.10"},
		{"final is higher than rc.1", "0.1.0", []string{"v0.1.0-rc.1"}, ""},
		{"rc.1 is lower than final", "0.1.0-rc.1", []string{"v0.1.0"}, "is not higher than v0.1.0"},
		{"numeric is lower than alphanumeric", "0.1.0-1", []string{"v0.1.0-a"}, "is not higher than v0.1.0-a"},
		{"alphanumeric is higher than numeric", "0.1.0-a", []string{"v0.1.0-1"}, ""},
		{"patch is higher", "0.1.1", []string{"v0.1.0", "v0.1.0-rc.1"}, ""},
		{"one higher tag is enough to refuse", "0.1.1", []string{"v0.1.0", "v0.2.0"}, "is not higher than v0.2.0"},
		{"the tag of the version is left out", "0.1.0", []string{"v0.1.0", "v0.0.9"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := checkNewerThanTags(tt.version, tt.tags)
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("error %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("error %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestCheckNewerThanTagsLeavesOutTheRequestedTag(t *testing.T) {
	// The requested tag exists only after a rerun or a half finished release; the only other tag is lower.
	if err := checkNewerThanTags("0.1.0", []string{"v0.1.0-rc.1"}); err != nil {
		t.Fatal(err)
	}
	err := checkNewerThanTags("0.1.0", []string{"v0.2.0"})
	if _, ok := errors.AsType[*notNewerError](err); !ok {
		t.Fatalf("error %v is not a notNewerError", err)
	}
}

func TestCheckNewerThanTagsFailsClosed(t *testing.T) {
	var notNewer *notNewerError
	for _, tt := range []struct {
		version string
		tags    []string
	}{{"1.2", nil}, {"0.1.0", []string{"v1.2"}}, {"0.1.0", []string{"nightly"}}} {
		err := checkNewerThanTags(tt.version, tt.tags)
		if err == nil || errors.As(err, &notNewer) {
			t.Errorf("%+v: error %v, want an error that is not a notNewerError", tt, err)
		}
	}
}

func TestEqualVersionsHaveEqualPrecedence(t *testing.T) {
	for _, v := range []string{"0.1.0", "0.1.0-rc.1"} {
		if c := comparePrecedence(mustParse(t, v), mustParse(t, v)); c != 0 {
			t.Fatalf("%s against itself: %d", v, c)
		}
	}
}
