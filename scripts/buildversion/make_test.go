// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// makeRun runs make in the root of this repository, with git answering for the repository repo
// (GIT_DIR and GIT_WORK_TREE), and with a git wrapper first on PATH that logs the first argument of
// every call. It returns the standard output, the standard error, the error, and the logged calls.
func makeRun(t *testing.T, repo string, args ...string) (stdout, stderr string, calls []string, err error) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs make and go run")
	}
	for _, tool := range []string{"make", "sh", "git", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	realGit, lookErr := exec.LookPath("git")
	if lookErr != nil {
		t.Fatal(lookErr)
	}
	bin, logFile := t.TempDir(), filepath.Join(t.TempDir(), "calls.log")
	if runtime.GOOS == "windows" {
		script := "@echo %1>>\"%GIT_CALL_LOG%\"\r\n@\"%REAL_GIT%\" %*\r\n"
		if err := os.WriteFile(filepath.Join(bin, "git.cmd"), []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
	} else {
		script := "#!/bin/sh\necho \"$1\" >> \"$GIT_CALL_LOG\"\nexec \"$REAL_GIT\" \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil { //nolint:gosec // a test script must be executable
			t.Fatal(err)
		}
	}
	root, absErr := filepath.Abs(filepath.Join("..", ".."))
	if absErr != nil {
		t.Fatal(absErr)
	}
	cmd := exec.CommandContext(t.Context(), "make", append([]string{"--no-print-directory", "-C", root}, args...)...)
	cmd.Env = append(envWithoutMake(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"REAL_GIT="+realGit, "GIT_CALL_LOG="+logFile,
		"GIT_DIR="+filepath.Join(repo, ".git"), "GIT_WORK_TREE="+repo,
	)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &outBuf, &errBuf
	err = cmd.Run()
	if data, readErr := os.ReadFile(logFile); readErr == nil {
		calls = strings.Fields(string(data))
	}
	return outBuf.String(), errBuf.String(), calls, err
}

// envWithoutMake is the environment without the variables an outer make (for example `make coverage`)
// passes to its children, so that its command-line overrides and job server do not leak into the nested make.
func envWithoutMake() []string {
	var env []string
	for _, kv := range os.Environ() {
		switch {
		case strings.HasPrefix(kv, "MAKEFLAGS="), strings.HasPrefix(kv, "MAKELEVEL="), strings.HasPrefix(kv, "MFLAGS="):
		default:
			env = append(env, kv)
		}
	}
	return env
}

func count(calls []string, sub string) int {
	n := 0
	for _, c := range calls {
		if c == sub {
			n++
		}
	}
	return n
}

func TestMakeComputesTheVersionOncePerRun(t *testing.T) {
	repo := newRepo(t, 2)
	git(t, repo, "tag", "v0.1.0")
	sha := git(t, repo, "rev-parse", "HEAD")

	// Two binary targets refer to the version several times each: git describe still runs once.
	out, errOut, calls, err := makeRun(t, repo, "-n", "binary-robotelos", "binary-robotelos-mcp-server")
	if err != nil {
		t.Fatalf("make -n: %v\n%s", err, errOut)
	}
	if n := count(calls, "describe"); n != 1 {
		t.Fatalf("git describe ran %d times, calls %v", n, calls)
	}
	for _, want := range []string{
		"-X github.com/robotelos/robotelos/internal/version.Version=0.1.0",
		"-X github.com/robotelos/robotelos/internal/version.Commit=" + sha,
		"-X github.com/robotelos/robotelos/internal/version.TreeState=clean",
		"-X github.com/robotelos/robotelos/internal/version.Date=",
	} {
		if strings.Count(out, want) != 2 {
			t.Fatalf("output has %q %d times, want 2:\n%s", want, strings.Count(out, want), out)
		}
	}

	// A target that needs no version calls no git.
	_, errOut, calls, err = makeRun(t, repo, "-n", "vet")
	if err != nil || len(calls) != 0 {
		t.Fatalf("make -n vet: %v, git calls %v\n%s", err, calls, errOut)
	}
}

func TestMakeVersionPrintsTheValues(t *testing.T) {
	repo := newRepo(t, 1)
	git(t, repo, "tag", "v0.1.0")
	sha := git(t, repo, "rev-parse", "HEAD")
	out, errOut, calls, err := makeRun(t, repo, "version")
	if err != nil {
		t.Fatalf("make version: %v\n%s", err, errOut)
	}
	if n := count(calls, "describe"); n != 1 {
		t.Fatalf("git describe ran %d times", n)
	}
	for _, want := range []string{
		"VERSION=0.1.0\n", "COMMIT=" + sha + "\n", "TREE_STATE=clean\n",
		"IMAGE_TAGS=0.1.0 0.1 latest sha-" + sha[:7] + "\n", "CHART_VERSION=0.1.0\n", "IS_PUBLISHABLE=true\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("make version printed no %q:\n%s", want, out)
		}
	}
}

func TestMakeStopsOnAShallowClone(t *testing.T) {
	src := newRepo(t, 3)
	git(t, src, "tag", "v0.1.0")
	clone := cloneShallow(t, src)
	dist := t.TempDir()
	_, errOut, _, err := makeRun(t, clone, "binary-robotelos", "DIST_DIR="+dist)
	if err == nil {
		t.Fatal("make succeeded on a shallow clone")
	}
	if !strings.Contains(errOut, "fetch-depth: 0") || !strings.Contains(errOut, "version computation failed") {
		t.Fatalf("stderr does not explain the failure:\n%s", errOut)
	}
	if entries, _ := os.ReadDir(dist); len(entries) != 0 {
		t.Fatalf("a binary was built: %v", entries)
	}
}
