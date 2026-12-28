// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build devtools

package devstack

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The sandbox listens on the loopback address given and serves the effects; "off" starts nothing.
func TestTheSandboxServesOnTheLoopbackAndCanBeSwitchedOff(t *testing.T) {
	url, stop, err := startSandbox("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatalf("url %q", url)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url+"/v1/effects", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var effects []json.RawMessage
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &effects) != nil || len(effects) != 0 {
		t.Errorf("the sandbox starts without effects: %d %s", resp.StatusCode, b)
	}
	if off, _, err := startSandbox("off"); err != nil || off != "" {
		t.Errorf("off starts nothing: %q %v", off, err)
	}
	if _, _, err := startSandbox("0.0.0.0:0"); err == nil {
		t.Error("a sandbox that is open to the network was started")
	}
}

// A build with the sandbox accepts every agent, the goal agent included.
func TestADevtoolsBuildAcceptsTheGoalAgent(t *testing.T) {
	t.Setenv("ROBOTELOS_GATEWAY_AGENT", "goal")
	if err := requireSandboxBuild(); err != nil {
		t.Fatalf("a build with the sandbox refused the goal agent: %v", err)
	}
}

// With the goal agent, dev up starts the sandbox, gives the data plane its address for the table and the taxi, and dev down stops it again.
// The data plane still gets only the login URLs.
func TestUpWithTheGoalAgentRunsTheSandboxAndTellsTheDataPlane(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	o.SandboxAddr = "127.0.0.1:0"
	t.Cleanup(func() { lookupEnv = os.Getenv })
	lookupEnv = func(k string) string {
		return map[string]string{"ROBOTELOS_GATEWAY_AGENT": "goal", "ROBOTELOS_MODELS_OLLAMA_URL": "http://127.0.0.1:11434", "ROBOTELOS_MODELS_NUM_CTX": "8192"}[k]
	}
	r := startUp(t, o)
	waitStack(t, record)

	conf, err := os.ReadFile(filepath.Join(o.StateDir, "config", "data-plane.env"))
	if err != nil {
		t.Fatal(err)
	}
	env := string(conf)
	if !strings.Contains(env, "ROBOTELOS_MODELS_NUM_CTX=8192\n") {
		t.Errorf("the data plane does not get the context window of the operator:\n%s", env)
	}
	var sandboxURL string
	for l := range strings.SplitSeq(env, "\n") {
		if v, ok := strings.CutPrefix(l, "ROBOTELOS_ENGINE_RESTAURANT_URL="); ok {
			sandboxURL = v
		}
	}
	if !strings.HasPrefix(sandboxURL, "http://127.0.0.1:") || !strings.Contains(env, "ROBOTELOS_ENGINE_TAXI_URL="+sandboxURL) || !strings.Contains(env, "ROBOTELOS_GATEWAY_EFFECTS=sandbox") {
		t.Fatalf("the data plane must know the sandbox for the table and the taxi:\n%s", env)
	}
	if strings.Contains(env, ownerPassword) {
		t.Fatal("the owner URL reached the data plane")
	}
	get := func() error {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, sandboxURL+"/v1/effects", http.NoBody)
		if err != nil {
			return fmt.Errorf("request: %w", err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return fmt.Errorf("get: %w", err)
		}
		return resp.Body.Close()
	}
	if err := get(); err != nil {
		t.Fatalf("the sandbox must answer while the stack runs: %v", err)
	}
	if err := StopProcesses(t.Context(), o, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	if err := get(); err == nil {
		t.Fatal("the sandbox must be stopped after dev down")
	}
}

// Without the goal agent no sandbox starts.
func TestUpWithTheMockAgentStartsNoSandbox(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	r := startUp(t, o)
	waitStack(t, record)
	conf, err := os.ReadFile(filepath.Join(o.StateDir, "config", "data-plane.env"))
	if err != nil || strings.Contains(string(conf), "RESTAURANT_URL") {
		t.Fatalf("the mock agent needs no sandbox: %v\n%s", err, conf)
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
}

// ROBOTELOS_SANDBOX_REFUSE makes the sandbox refuse the bookings it names (a measurement of a refused step); unset, it refuses none, and a
// setting that cannot be read stops dev up before anything listens.
func TestTheSandboxRefusesWhatTheSettingNames(t *testing.T) {
	t.Cleanup(func() { lookupEnv = os.Getenv })
	book := func(url, key, body string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url+"/v1/operations/taxi.book", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	there := `{"date":"2026-11-20","time":"18:30","destination":"Luigi's"}`
	for setting, want := range map[string]int{"": http.StatusCreated, "taxi.book:time=18:30": http.StatusUnprocessableEntity, "taxi.book:time=22:00": http.StatusCreated} {
		lookupEnv = func(k string) string { return map[string]string{"ROBOTELOS_SANDBOX_REFUSE": setting}[k] }
		url, stop, err := startSandbox("127.0.0.1:0")
		if err != nil {
			t.Fatalf("%q: %v", setting, err)
		}
		if got := book(url, "k", there); got != want {
			t.Errorf("setting %q: the taxi at 18:30 got %d, want %d", setting, got, want)
		}
		stop()
	}
	lookupEnv = func(k string) string { return map[string]string{"ROBOTELOS_SANDBOX_REFUSE": "taxi.book:time"}[k] }
	if _, _, err := startSandbox("127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_SANDBOX_REFUSE") {
		t.Errorf("an unreadable setting stops the sandbox: %v", err)
	}
}
