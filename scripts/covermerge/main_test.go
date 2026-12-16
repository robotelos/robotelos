// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCountsOfTheSameBlockAreAddedAndBlocksOfOneProfileAreKept(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.out", "mode: atomic\nm/x/x.go:1.1,2.2 1 3\nm/x/x.go:3.1,4.2 2 0\n")
	// m/untested is a package without tests that only this shard lists: its zero blocks must stay in the merge.
	b := write(t, dir, "b.out", "mode: atomic\nm/x/x.go:1.1,2.2 1 4\nm/untested/u.go:1.1,2.2 5 0\n")
	out := filepath.Join(dir, "cover.out")
	var stderr bytes.Buffer
	if code := run([]string{"--output", out, a, b}, &bytes.Buffer{}, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want := "mode: atomic\nm/x/x.go:1.1,2.2 1 7\nm/x/x.go:3.1,4.2 2 0\nm/untested/u.go:1.1,2.2 5 0\n"
	if string(got) != want {
		t.Fatalf("merged profile:\n%s\nwant:\n%s", got, want)
	}
}

func TestSetModeKeepsABlockCoveredIfAnyProfileCoveredIt(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.out", "mode: set\nm/x/x.go:1.1,2.2 1 1\n")
	b := write(t, dir, "b.out", "mode: set\nm/x/x.go:1.1,2.2 1 0\n")
	out := filepath.Join(dir, "cover.out")
	if code := run([]string{"--output", out, a, b}, &bytes.Buffer{}, &bytes.Buffer{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got, _ := os.ReadFile(out); string(got) != "mode: set\nm/x/x.go:1.1,2.2 1 1\n" {
		t.Fatalf("merged profile:\n%s", got)
	}
}

func TestProfilesThatCannotBeMergedAreRefused(t *testing.T) {
	dir := t.TempDir()
	atomic := write(t, dir, "atomic.out", "mode: atomic\nm/x/x.go:1.1,2.2 1 1\n")
	for name, body := range map[string]string{
		"another mode":   "mode: set\nm/x/x.go:1.1,2.2 1 1\n",
		"no mode line":   "m/x/x.go:1.1,2.2 1 1\n",
		"a broken count": "mode: atomic\nm/x/x.go:1.1,2.2 1 many\n",
		"empty":          "",
	} {
		t.Run(name, func(t *testing.T) {
			bad := write(t, dir, strings.ReplaceAll(name, " ", "-")+".out", body)
			var stderr bytes.Buffer
			if code := run([]string{"--output", filepath.Join(dir, "cover.out"), atomic, bad}, &bytes.Buffer{}, &stderr); code != 1 {
				t.Fatalf("exit %d, want 1 (%s)", code, stderr.String())
			}
		})
	}
	if code := run([]string{atomic}, &bytes.Buffer{}, &bytes.Buffer{}); code != 2 {
		t.Fatalf("without --output: exit %d, want 2", code)
	}
}

func TestFilesThatCannotBeReadOrWrittenFailTheMerge(t *testing.T) {
	dir := t.TempDir()
	good := write(t, dir, "good.out", "mode: atomic\nm/x/x.go:1.1,2.2 1 1\n")
	for name, args := range map[string][]string{
		"a missing profile":     {"--output", filepath.Join(dir, "cover.out"), filepath.Join(dir, "missing.out")},
		"an unwritable output":  {"--output", filepath.Join(dir, "no-such-dir", "cover.out"), good},
		"a line without counts": {"--output", filepath.Join(dir, "cover.out"), write(t, dir, "nocount.out", "mode: atomic\nm/x/x.go:1.1,2.2\n")},
		"a negative count":      {"--output", filepath.Join(dir, "cover.out"), write(t, dir, "negative.out", "mode: atomic\nm/x/x.go:1.1,2.2 1 -1\n")},
	} {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := run(args, &bytes.Buffer{}, &stderr); code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if stderr.Len() == 0 {
				t.Fatal("no reason on stderr")
			}
		})
	}
	if code := run([]string{"--unknown"}, &bytes.Buffer{}, &bytes.Buffer{}); code != 2 {
		t.Fatalf("an unknown flag: exit %d, want 2", code)
	}
}

func TestUsageMistakesExitTwoAndHelpExitsZero(t *testing.T) {
	dir := t.TempDir()
	good := write(t, dir, "good.out", "mode: atomic\nm/x/x.go:1.1,2.2 1 1\n")
	for name, args := range map[string][]string{
		"no profile":        {"--output", filepath.Join(dir, "cover.out")},
		"no --output":       {good},
		"an empty --output": {"--output", "", good},
		"an unknown flag":   {"--out", filepath.Join(dir, "cover.out"), good},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "covermerge: ") {
				t.Fatalf("exit %d, want 2; stdout %q stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
	if _, err := os.Stat(filepath.Join(dir, "cover.out")); !os.IsNotExist(err) {
		t.Fatalf("a usage mistake wrote the output: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--help"}, &stdout, &stderr); code != 0 || stderr.Len() != 0 || !strings.Contains(stdout.String(), "--output") {
		t.Fatalf("--help: exit %d stdout %q stderr %q", code, stdout.String(), stderr.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }

func TestAWriteThatFailsIsReported(t *testing.T) {
	var m merged
	if err := m.add(strings.NewReader("mode: atomic\nm/x/x.go:1.1,2.2 1 1\n")); err != nil {
		t.Fatal(err)
	}
	if err := m.write(failingWriter{}); err == nil {
		t.Fatal("a failed write was not reported")
	}
}

func TestRunRejectsASingleDashLongFlag(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"-output", filepath.Join(t.TempDir(), "x.out"), "a.out"}, &bytes.Buffer{}, &stderr); code != 2 {
		t.Fatalf("exit code = %d, want 2; stderr: %s", code, stderr.String())
	}
}
