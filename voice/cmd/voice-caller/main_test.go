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

// runMain runs main in a child process with only vars set and a timeout, so a caller that started by mistake fails the
// test instead of hanging it.
func runMain(t *testing.T, vars map[string]string) (code int, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0]) //nolint:gosec // the test binary itself
	// A coverage build of the child warns on stderr unless it has a directory for its data (CI runs the tests with coverage).
	cmd.Env = []string{"ROBOTELOS_TEST_RUN_MAIN=1", "GOCOVERDIR=" + t.TempDir()}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	for k, v := range vars {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("main did not return within the timeout; stderr: %q", errOut.String())
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), errOut.String()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, errOut.String()
}

// A configuration error exits 2 before the caller listens (ADR 0045, decision 5): an unrecognised CALLER_INSECURE is
// refused even with a token set (ADR 0047, decision 1, issue #482), and so are missing variables and a bad
// CALLER_RECORDING.
func TestAConfigurationErrorExitsTwo(t *testing.T) {
	with := func(kv ...string) map[string]string {
		m := map[string]string{"LIVEKIT_API_KEY": "devkey", "LIVEKIT_API_SECRET": "devsecret", "GATEWAY_URL": "http://127.0.0.1:1", "LISTEN": "127.0.0.1:0"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	for name, c := range map[string]struct {
		vars map[string]string
		want string
	}{
		"token set, insecure yes":   {with("CALLER_TOKEN", "tok", "CALLER_INSECURE", "yes"), "CALLER_INSECURE"},
		"no token, insecure yes":    {with("CALLER_INSECURE", "yes"), "CALLER_INSECURE"},
		"no token, insecure TRUE1":  {with("CALLER_INSECURE", "TRUE1"), "CALLER_INSECURE"},
		"no token, insecure off":    {with(), "CALLER_TOKEN is required"},
		"missing GATEWAY_URL":       {with("CALLER_TOKEN", "tok", "GATEWAY_URL", ""), "GATEWAY_URL is required"},
		"recording maybe":           {with("CALLER_TOKEN", "tok", "CALLER_RECORDING", "maybe"), "CALLER_RECORDING"},
		"unknown provider":          {with("CALLER_TOKEN", "tok", "ROBOTELOS_VOICE_PROVIDER", "nope"), "ROBOTELOS_VOICE_PROVIDER"},
		"listener after the config": {with("CALLER_TOKEN", "tok", "LISTEN", "not-an-address"), ""},
	} {
		code, stderr := runMain(t, c.vars)
		if c.want == "" {
			// LISTEN is used only when the caller listens: a failure there is a runtime failure, 1.
			if code != 1 {
				t.Errorf("%s: code = %d, stderr = %q; want 1", name, code, stderr)
			}
			continue
		}
		if code != 2 || !strings.Contains(stderr, c.want) || strings.Contains(stderr, "listening") {
			t.Errorf("%s: code = %d, stderr = %q; want 2, a message with %q and no listener", name, code, stderr, c.want)
		}
	}
}

// startCaller runs main with the variables (NAME=value) until it logs that it listens; the caller is stopped when the
// test ends. It returns stderr up to then.
func startCaller(t *testing.T, vars ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.Command(os.Args[0]) //nolint:gosec // the test binary itself
	cmd.Env = append([]string{"ROBOTELOS_TEST_RUN_MAIN=1", "GOCOVERDIR=" + t.TempDir()}, vars...)
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	var errOut syncBuffer
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for !strings.Contains(errOut.String(), "voice caller listening") {
		if ctx.Err() != nil {
			t.Fatalf("the caller did not listen with %q; stderr: %q", vars, errOut.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	return errOut.String()
}

// CALLER_INSECURE=1 lets the caller start without a token (ADR 0047, decision 1): it listens until it is stopped.
func TestInsecureOneStartsWithoutAToken(t *testing.T) {
	startCaller(t, "LIVEKIT_API_KEY=devkey", "LIVEKIT_API_SECRET=devsecret", "GATEWAY_URL=http://127.0.0.1:1",
		"LISTEN=127.0.0.1:0", "CALLER_INSECURE=1")
}

// The speech provider's settings renamed by issue #483 (ADR 0047, decision 5), which the caller reads through package
// provider like the gateway. Written out here, not taken from voice/envconfig, so that a change there fails this test.
var providerRenamed = []struct{ old, new string }{
	{"VOICE_PROVIDER", "ROBOTELOS_VOICE_PROVIDER"},
	{"STT_MODEL", "ROBOTELOS_VOICE_STT_MODEL"},
	{"STT_LANGUAGE", "ROBOTELOS_VOICE_STT_LANGUAGE"},
	{"TTS_MODEL", "ROBOTELOS_VOICE_TTS_MODEL"},
	{"TTS_VOICE", "ROBOTELOS_VOICE_TTS_VOICE"},
	{"SPEACHES_URL", "ROBOTELOS_VOICE_SPEACHES_URL"},
	{"SPEACHES_API_KEY", "ROBOTELOS_VOICE_SPEACHES_API_KEY"},
	{"LIVEKIT_INFERENCE_URL", "ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL"},
}

// sentinel stands for a secret value (SPEACHES_API_KEY, GATEWAY_TOKEN): no refusal may repeat it.
const sentinel = "sentinel-s3cret-not-for-output"

// An old provider name still set stops the caller with exit status 2, alone or with the new name, so that it never falls
// back to LiveKit Inference in the cloud while the person meant the local provider. The message names the full new name
// and never the value; the check runs before the caller's own settings are read.
func TestAnOldProviderNameStopsTheStart(t *testing.T) {
	valid := func(kv ...string) map[string]string {
		m := map[string]string{"LIVEKIT_API_KEY": "devkey", "LIVEKIT_API_SECRET": "devsecret", "GATEWAY_URL": "http://127.0.0.1:1",
			"LISTEN": "127.0.0.1:0", "CALLER_TOKEN": sentinel, "GATEWAY_TOKEN": sentinel}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	for _, r := range providerRenamed {
		for name, vars := range map[string]map[string]string{
			"old alone":    valid(r.old, sentinel),
			"old and new":  valid(r.old, sentinel, r.new, sentinel),
			"nothing else": {r.old: sentinel},
		} {
			code, stderr := runMain(t, vars)
			if code != 2 || !strings.Contains(stderr, r.new) || !strings.Contains(stderr, r.old+" was renamed") ||
				strings.Contains(stderr, "listening") || strings.Contains(stderr, "is required") {
				t.Errorf("%s, %s: code = %d, stderr = %q; want 2 and only the refusal that names %s", r.old, name, code, stderr, r.new)
			}
			if strings.Contains(stderr, sentinel) {
				t.Errorf("%s, %s: the output repeats the value: %q", r.old, name, stderr)
			}
		}
	}
}

// The caller reads the new provider names and keeps its own LISTEN and GATEWAY_TOKEN: with them it starts.
func TestTheCallerKeepsItsOwnNamesAndReadsTheNewProviderNames(t *testing.T) {
	stderr := startCaller(t, "LIVEKIT_API_KEY=devkey", "LIVEKIT_API_SECRET=devsecret", "GATEWAY_URL=http://127.0.0.1:1",
		"LISTEN=127.0.0.1:0", "CALLER_TOKEN="+sentinel, "GATEWAY_TOKEN="+sentinel, "ROBOTELOS_VOICE_PROVIDER=speaches",
		"ROBOTELOS_VOICE_SPEACHES_URL=http://127.0.0.1:1/v1", "ROBOTELOS_VOICE_SPEACHES_API_KEY="+sentinel)
	if !strings.Contains(stderr, "addr=127.0.0.1:0") || strings.Contains(stderr, sentinel) {
		t.Errorf("stderr = %q; want the caller's LISTEN address and no secret", stderr)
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
