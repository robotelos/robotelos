// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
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
