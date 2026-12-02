// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build devtools

package devstack

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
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
