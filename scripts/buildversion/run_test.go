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

func fakeCollect(f Facts, err error) func(context.Context) (Facts, error) {
	return func(context.Context) (Facts, error) { return f, err }
}

func runWith(t *testing.T, collect func(context.Context) (Facts, error), args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, &out, &errOut, collect)
	return code, out.String(), errOut.String()
}

func TestRunPrintsAllKeysOrOneField(t *testing.T) {
	f := facts("v0.1.0-0-gabc1234", 3)
	code, out, errOut := runWith(t, fakeCollect(f, nil))
	if code != 0 || errOut != "" || !strings.HasPrefix(out, "VERSION=0.1.0\nCOMMIT="+fullSHA+"\nTREE_STATE=clean\nDATE=2026-12-02T13:30:05Z\n") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	code, out, _ = runWith(t, fakeCollect(f, nil), "-field", "IMAGE_TAGS")
	if code != 0 || out != "0.1.0 0.1 latest sha-abc1234\n" {
		t.Fatalf("code %d out %q", code, out)
	}
	code, out, _ = runWith(t, fakeCollect(f, nil), "-format", "make")
	if code != 0 || strings.Count(out, "\n") != 1 || !strings.HasPrefix(out, "VERSION=0.1.0 COMMIT=") {
		t.Fatalf("code %d out %q", code, out)
	}
}

func TestRunRefusesWhatItDoesNotKnow(t *testing.T) {
	f := facts("v0.1.0-0-gabc1234", 3)
	for _, args := range [][]string{{"-field", "NOPE"}, {"-format", "xml"}, {"-nope"}, {"extra"}} {
		code, out, errOut := runWith(t, fakeCollect(f, nil), args...)
		if code == 0 || out != "" || errOut == "" {
			t.Fatalf("%v: code %d out %q err %q", args, code, out, errOut)
		}
	}
	code, out, errOut := runWith(t, fakeCollect(f, nil), "-field", "NOPE")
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
	_, out, _ := runWith(t, fakeCollect(f, nil), "-field", "IMAGE_TAGS", "-branch", "main")
	if !strings.HasPrefix(out, "main ") {
		t.Fatalf("with -branch main: %q", out)
	}
	f.Branch = "main"
	_, out, _ = runWith(t, fakeCollect(f, nil), "-field", "IMAGE_TAGS", "-branch", "")
	if strings.HasPrefix(out, "main ") {
		t.Fatalf("with an explicit empty -branch: %q", out)
	}
	_, out, _ = runWith(t, fakeCollect(f, nil), "-field", "IMAGE_TAGS")
	if !strings.HasPrefix(out, "main ") {
		t.Fatalf("collected branch main: %q", out)
	}
}
