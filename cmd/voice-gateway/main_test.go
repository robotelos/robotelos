// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The test binary runs main when the variable is set, so the tests below see the real exit status and output.
func TestMain(m *testing.M) {
	if os.Getenv("ROBOTELOS_TEST_RUN_MAIN") == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// runMain runs main in a child process with a minimal environment (no configuration) and a timeout, so a server that
// started by mistake fails the test instead of hanging it.
func runMain(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], args...) //nolint:gosec // the test binary itself
	// A coverage build of the child warns on stderr unless it has a directory for its data (CI runs the tests with coverage).
	cmd.Env = []string{"ROBOTELOS_TEST_RUN_MAIN=1", "GOCOVERDIR=" + t.TempDir()}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("main did not return within the timeout; stderr: %q", errOut.String())
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), out.String(), errOut.String()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, out.String(), errOut.String()
}

func TestAnUnexpectedArgumentIsRefusedBeforeTheServerStarts(t *testing.T) {
	code, stdout, stderr := runMain(t, "--verbose")
	want := `voice-gateway: unexpected argument "--verbose"; voice-gateway takes no arguments, it is configured by environment variables. Run 'voice-gateway --help' for where they are documented.` + "\n"
	if code != 2 || stderr != want || stdout != "" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q; want 2 and only the refusal %q", code, stdout, stderr, want)
	}
}

func TestHelpPointsToTheEnvironmentAndExitsWithZero(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		code, stdout, stderr := runMain(t, arg)
		if code != 0 || stderr != "" ||
			!strings.HasPrefix(stdout, "voice-gateway takes no arguments; it is configured by environment variables.\n") ||
			!strings.Contains(stdout, "voice/app/gatewaycmd") {
			t.Fatalf("%s: code = %d, stdout = %q, stderr = %q", arg, code, stdout, stderr)
		}
	}
}

func TestVersionStillPrintsAndExitsWithZero(t *testing.T) {
	code, stdout, stderr := runMain(t, "--version")
	if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "voice-gateway ") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

// runMainEnv is runMain with extra variables in the child's environment.
func runMainEnv(t *testing.T, vars map[string]string) (code int, stdout, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0]) //nolint:gosec // the test binary itself
	cmd.Env = []string{"ROBOTELOS_TEST_RUN_MAIN=1", "GOCOVERDIR=" + t.TempDir()}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	for k, v := range vars {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("main did not return within the timeout; stderr: %q", errOut.String())
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), out.String(), errOut.String()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, out.String(), errOut.String()
}

// A configuration error exits 2 before the gateway listens (ADR 0045, decision 5): an unrecognised GATEWAY_INSECURE is
// refused even with a token set (ADR 0047, decision 1, issue #482), and so are a missing LIVEKIT_URL and BARGE_IN=maybe.
func TestAConfigurationErrorExitsTwo(t *testing.T) {
	lk := map[string]string{"LIVEKIT_URL": "ws://127.0.0.1:1", "LIVEKIT_API_KEY": "devkey", "LIVEKIT_API_SECRET": "devsecret", "LISTEN": "127.0.0.1:0"}
	with := func(kv ...string) map[string]string {
		m := map[string]string{}
		for k, v := range lk {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	for name, c := range map[string]struct {
		vars map[string]string
		want string
	}{
		"token set, insecure yes": {with("GATEWAY_TOKEN", "tok", "GATEWAY_INSECURE", "yes"), "GATEWAY_INSECURE"},
		"no token, insecure yes":  {with("GATEWAY_INSECURE", "yes"), "GATEWAY_INSECURE"},
		"no token, insecure off":  {with(), "GATEWAY_TOKEN is required"},
		"missing LIVEKIT_URL":     {with("GATEWAY_TOKEN", "tok", "LIVEKIT_URL", ""), "LIVEKIT_URL is required"},
		"barge-in maybe":          {with("GATEWAY_TOKEN", "tok", "BARGE_IN", "maybe"), "BARGE_IN"},
	} {
		code, _, stderr := runMainEnv(t, c.vars)
		if code != 2 || !strings.Contains(stderr, c.want) || strings.Contains(stderr, "listening") {
			t.Errorf("%s: code = %d, stderr = %q; want 2, a message with %q and no listener", name, code, stderr, c.want)
		}
	}
}
