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
	"sync"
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

// A configuration error exits 2 before the gateway listens (ADR 0045, decision 5): an unrecognised
// ROBOTELOS_VOICE_GATEWAY_INSECURE is
// refused even with a token set (ADR 0047, decision 1, issue #482), and so are a missing LIVEKIT_URL and
// ROBOTELOS_VOICE_BARGE_IN=maybe.
func TestAConfigurationErrorExitsTwo(t *testing.T) {
	lk := map[string]string{"LIVEKIT_URL": "ws://127.0.0.1:1", "LIVEKIT_API_KEY": "devkey", "LIVEKIT_API_SECRET": "devsecret", "ROBOTELOS_VOICE_LISTEN": "127.0.0.1:0"}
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
		"token set, insecure yes": {with("ROBOTELOS_VOICE_GATEWAY_TOKEN", "tok", "ROBOTELOS_VOICE_GATEWAY_INSECURE", "yes"), "ROBOTELOS_VOICE_GATEWAY_INSECURE"},
		"no token, insecure yes":  {with("ROBOTELOS_VOICE_GATEWAY_INSECURE", "yes"), "ROBOTELOS_VOICE_GATEWAY_INSECURE"},
		"no token, insecure off":  {with(), "ROBOTELOS_VOICE_GATEWAY_TOKEN is required"},
		"missing LIVEKIT_URL":     {with("ROBOTELOS_VOICE_GATEWAY_TOKEN", "tok", "LIVEKIT_URL", ""), "LIVEKIT_URL is required"},
		"barge-in maybe":          {with("ROBOTELOS_VOICE_GATEWAY_TOKEN", "tok", "ROBOTELOS_VOICE_BARGE_IN", "maybe"), "ROBOTELOS_VOICE_BARGE_IN"},
	} {
		code, _, stderr := runMainEnv(t, c.vars)
		if code != 2 || !strings.Contains(stderr, c.want) || strings.Contains(stderr, "listening") {
			t.Errorf("%s: code = %d, stderr = %q; want 2, a message with %q and no listener", name, code, stderr, c.want)
		}
	}
}

// The gateway's settings renamed by issue #483 (ADR 0047, decision 5). The list is written out here, not taken from
// voice/envconfig, so that a change of the table there fails this test.
var renamed = []struct{ old, new string }{
	{"GATEWAY_TOKEN", "ROBOTELOS_VOICE_GATEWAY_TOKEN"},
	{"GATEWAY_INSECURE", "ROBOTELOS_VOICE_GATEWAY_INSECURE"},
	{"LISTEN", "ROBOTELOS_VOICE_LISTEN"},
	{"QUIET_MS", "ROBOTELOS_VOICE_QUIET_MS"},
	{"BARGE_IN", "ROBOTELOS_VOICE_BARGE_IN"},
	{"VOICE_PROVIDER", "ROBOTELOS_VOICE_PROVIDER"},
	{"STT_MODEL", "ROBOTELOS_VOICE_STT_MODEL"},
	{"STT_LANGUAGE", "ROBOTELOS_VOICE_STT_LANGUAGE"},
	{"TTS_MODEL", "ROBOTELOS_VOICE_TTS_MODEL"},
	{"TTS_VOICE", "ROBOTELOS_VOICE_TTS_VOICE"},
	{"SPEACHES_URL", "ROBOTELOS_VOICE_SPEACHES_URL"},
	{"SPEACHES_API_KEY", "ROBOTELOS_VOICE_SPEACHES_API_KEY"},
	{"LIVEKIT_PUBLIC_URL", "ROBOTELOS_VOICE_LIVEKIT_PUBLIC_URL"},
	{"LIVEKIT_INFERENCE_URL", "ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL"},
}

// sentinel stands for a secret value (GATEWAY_TOKEN, SPEACHES_API_KEY): no refusal may repeat it.
const sentinel = "sentinel-s3cret-not-for-output"

// A valid configuration under the new names, which starts the gateway on a free port.
func validVars(kv ...string) map[string]string {
	m := map[string]string{"LIVEKIT_URL": "ws://127.0.0.1:1", "LIVEKIT_API_KEY": "devkey", "LIVEKIT_API_SECRET": "devsecret",
		"ROBOTELOS_VOICE_GATEWAY_TOKEN": sentinel, "ROBOTELOS_VOICE_LISTEN": "127.0.0.1:0"}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

// An old name still set stops the start with exit status 2 before the gateway listens, alone or with the new name, and
// the message names the full new name (an old name is a substring of its new one) and never the value.
func TestAnOldNameStopsTheStartAndNamesTheNewOne(t *testing.T) {
	for _, r := range renamed {
		for name, vars := range map[string]map[string]string{
			"old alone":    validVars(r.old, sentinel),
			"old and new":  validVars(r.old, sentinel, r.new, sentinel),
			"nothing else": {r.old: sentinel}, // the check runs first, before a missing LIVEKIT_URL or token is found
		} {
			code, stdout, stderr := runMainEnv(t, vars)
			if code != 2 || !strings.Contains(stderr, r.new) || !strings.Contains(stderr, r.old+" was renamed") ||
				strings.Contains(stderr, "listening") || strings.Contains(stderr, "is required") {
				t.Errorf("%s, %s: code = %d, stderr = %q; want 2 and only the refusal that names %s", r.old, name, code, stderr, r.new)
			}
			if strings.Contains(stdout+stderr, sentinel) {
				t.Errorf("%s, %s: the output repeats the value: %q %q", r.old, name, stdout, stderr)
			}
		}
	}
}

// startGateway runs main with vars until it logs that it listens; the gateway is stopped when the test ends.
func startGateway(t *testing.T, vars map[string]string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.Command(os.Args[0]) //nolint:gosec // the test binary itself
	cmd.Env = []string{"ROBOTELOS_TEST_RUN_MAIN=1", "GOCOVERDIR=" + t.TempDir()}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	for k, v := range vars {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var errOut syncBuffer
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for !strings.Contains(errOut.String(), "voice gateway listening") {
		if ctx.Err() != nil {
			t.Fatalf("the gateway did not listen; stderr: %q", errOut.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	return errOut.String()
}

// The new names are read: the gateway starts with them, listens where ROBOTELOS_VOICE_LISTEN says and has barge-in on.
// LIVEKIT_URL, LIVEKIT_API_KEY and LIVEKIT_API_SECRET keep their names and are not refused.
func TestTheNewNamesStartTheGateway(t *testing.T) {
	stderr := startGateway(t, validVars("ROBOTELOS_VOICE_BARGE_IN", "on", "ROBOTELOS_VOICE_QUIET_MS", "700",
		"ROBOTELOS_VOICE_PROVIDER", "speaches", "ROBOTELOS_VOICE_SPEACHES_API_KEY", sentinel,
		"ROBOTELOS_VOICE_LIVEKIT_PUBLIC_URL", "ws://127.0.0.1:2"))
	if !strings.Contains(stderr, "addr=127.0.0.1:0") || !strings.Contains(stderr, "barge_in=true") {
		t.Errorf("stderr = %q; want the address of ROBOTELOS_VOICE_LISTEN and barge-in on", stderr)
	}
	if strings.Contains(stderr, sentinel) {
		t.Errorf("the log repeats a secret: %q", stderr)
	}
}

// syncBuffer is a bytes.Buffer the child's output goroutine writes while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
