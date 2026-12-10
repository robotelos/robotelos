// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func fakeCollect(f Facts, err error) func(context.Context, string) (Facts, error) {
	return func(_ context.Context, tag string) (Facts, error) {
		f.Tag = tag
		return f, err
	}
}

func fakeTags(tags []string, err error) func(context.Context) ([]string, error) {
	return func(context.Context) ([]string, error) { return tags, err }
}

func runWith(t *testing.T, collect func(context.Context, string) (Facts, error), args ...string) (int, string, string) {
	t.Helper()
	return runWithTags(t, collect, fakeTags(nil, nil), args...)
}

func runWithTags(t *testing.T, collect func(context.Context, string) (Facts, error), tags func(context.Context) ([]string, error), args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, &out, &errOut, collect, tags)
	return code, out.String(), errOut.String()
}

func TestRunPrintsAllKeysOrOneField(t *testing.T) {
	f := facts("v0.1.0-0-gabc1234", 3)
	code, out, errOut := runWith(t, fakeCollect(f, nil))
	if code != 0 || errOut != "" || !strings.HasPrefix(out, "VERSION=0.1.0\nCOMMIT="+fullSHA+"\nTREE_STATE=clean\nDATE=2026-12-02T13:30:05Z\n") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	code, out, _ = runWith(t, fakeCollect(f, nil), "--field", "IMAGE_TAGS")
	if code != 0 || out != "0.1.0 0.1 latest sha-abc1234\n" {
		t.Fatalf("code %d out %q", code, out)
	}
	code, out, _ = runWith(t, fakeCollect(f, nil), "--format", "make")
	if code != 0 || strings.Count(out, "\n") != 1 || !strings.HasPrefix(out, "VERSION=0.1.0 COMMIT=") {
		t.Fatalf("code %d out %q", code, out)
	}
}

func TestRunRefusesWhatItDoesNotKnow(t *testing.T) {
	f := facts("v0.1.0-0-gabc1234", 3)
	for _, args := range [][]string{{"--field", "NOPE"}, {"--format", "xml"}, {"--nope"}, {"extra"}} {
		code, out, errOut := runWith(t, fakeCollect(f, nil), args...)
		if code == 0 || out != "" || errOut == "" {
			t.Fatalf("%v: code %d out %q err %q", args, code, out, errOut)
		}
	}
	code, out, errOut := runWith(t, fakeCollect(f, nil), "--field", "NOPE")
	if code == 0 || out != "" || !strings.Contains(errOut, "NOPE") {
		t.Fatalf("unknown key: code %d out %q err %q", code, out, errOut)
	}
}

func TestRunReportsErrorsOnStderrOnly(t *testing.T) {
	code, out, errOut := runWith(t, fakeCollect(Facts{}, errors.New("git is missing")))
	if code == 0 || out != "" || !strings.Contains(errOut, "git is missing") {
		t.Fatalf("collect error: code %d out %q err %q", code, out, errOut)
	}
	shallow := facts("v0.1.0-0-gabc1234", 1)
	shallow.Shallow = true
	code, out, errOut = runWith(t, fakeCollect(shallow, nil))
	if code == 0 || out != "" || !strings.Contains(errOut, "fetch-depth: 0") {
		t.Fatalf("shallow: code %d out %q err %q", code, out, errOut)
	}
}

func TestBranchFlagOverridesTheCollectedBranch(t *testing.T) {
	f := facts("v0.1.0-2-gabc1234", 3)
	f.Branch = "feat/x"
	_, out, _ := runWith(t, fakeCollect(f, nil), "--field", "IMAGE_TAGS", "--branch", "main")
	if !strings.HasPrefix(out, "main ") {
		t.Fatalf("with -branch main: %q", out)
	}
	f.Branch = "main"
	_, out, _ = runWith(t, fakeCollect(f, nil), "--field", "IMAGE_TAGS", "--branch", "")
	if strings.HasPrefix(out, "main ") {
		t.Fatalf("with an explicit empty -branch: %q", out)
	}
	_, out, _ = runWith(t, fakeCollect(f, nil), "--field", "IMAGE_TAGS")
	if !strings.HasPrefix(out, "main ") {
		t.Fatalf("collected branch main: %q", out)
	}
}

func TestRunTagFlagComputesTheVersionOfThatTag(t *testing.T) {
	f := facts("v0.1.0-0-gabc1234", 3)
	code, out, errOut := runWith(t, fakeCollect(f, nil), "--tag", "v0.1.0", "--field", "VERSION")
	if code != 0 || out != "0.1.0\n" || errOut != "" {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	// The tag is handed to the collector, and Compute refuses a tag that is not at HEAD.
	f = facts("v0.1.0-4-gabc1234", 3)
	code, out, errOut = runWith(t, fakeCollect(f, nil), "--tag", "v0.1.0")
	if code != 1 || out != "" || !strings.Contains(errOut, "tag v0.1.0 is not on HEAD") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
}

func TestRunNewerThanTags(t *testing.T) {
	collect := fakeCollect(Facts{}, errors.New("must not be called"))
	for _, tt := range []struct {
		name     string
		args     []string
		tags     []string
		tagsErr  error
		wantCode int
		wantErr  string
	}{
		{"newer", []string{"--newer-than-tags", "0.1.0"}, []string{"v0.1.0-rc.1"}, nil, 0, ""},
		{"no tags", []string{"--newer-than-tags", "0.1.0"}, nil, nil, 0, ""},
		{"not newer", []string{"--newer-than-tags", "0.1.0"}, []string{"v0.2.0"}, nil, 3, "is not higher than v0.2.0"},
		{"own tag left out", []string{"--newer-than-tags", "0.1.0-rc.1"}, []string{"v0.1.0-rc.1"}, nil, 0, ""},
		{"equal to another tag", []string{"--newer-than-tags", "0.1.0-rc.1"}, []string{"v0.1.0-rc.1", "v0.1.0"}, nil, 3, "is not higher than v0.1.0"},
		{"version is not semver", []string{"--newer-than-tags", "0.1"}, nil, nil, 1, "Semantic Versioning"},
		{"git failed", []string{"--newer-than-tags", "0.1.0"}, nil, errors.New("git is missing"), 1, "git is missing"},
		{"with -tag", []string{"--newer-than-tags", "0.1.0", "--tag", "v0.1.0"}, nil, nil, 2, "--newer-than-tags"},
		{"with -field", []string{"--newer-than-tags", "0.1.0", "--field", "VERSION"}, nil, nil, 2, "--newer-than-tags"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runWithTags(t, collect, fakeTags(tt.tags, tt.tagsErr), tt.args...)
			if code != tt.wantCode || out != "" || (tt.wantErr == "") != (errOut == "") || !strings.Contains(errOut, tt.wantErr) {
				t.Fatalf("code %d out %q err %q", code, out, errOut)
			}
		})
	}
}

func TestRunExitCodesForUsageAndHelp(t *testing.T) {
	f := facts("v0.1.0-0-gabc1234", 3)
	for _, tt := range []struct {
		args []string
		want int
	}{
		{[]string{"extra"}, 2},
		{[]string{"--format", "xml"}, 2},
		{[]string{"--field", "NOPE"}, 2},
		{[]string{"-field", "VERSION"}, 2},
		{[]string{"--nope"}, 2},
		{[]string{"--tag"}, 2},
	} {
		code, out, errOut := runWith(t, fakeCollect(f, nil), tt.args...)
		if code != tt.want || out != "" || !strings.HasPrefix(errOut, "buildversion: ") || strings.Count(errOut, "buildversion: ") != 1 {
			t.Errorf("%v: code %d out %q err %q", tt.args, code, out, errOut)
		}
	}
	code, out, errOut := runWith(t, fakeCollect(f, nil), "--help")
	if code != 0 || errOut != "" || !strings.Contains(out, "--newer-than-tags string") {
		t.Fatalf("--help: code %d out %q err %q", code, out, errOut)
	}
}
