//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// mcpWiring is what openEngineMCP built on the data database (engine and data chains, as robotelos_engine), the
// release writer of that database and the MCP mock the targets name.
type mcpWiring struct {
	mcp      *engineMCP
	env      string
	data     *platformtest.DataDB
	writer   *releasestore.Writer
	url      string
	requests atomic.Int64
	calls    func(tool string) int
	// intercept, when set, sees every request first and answers it when it returns true.
	intercept atomic.Pointer[func(http.ResponseWriter, *http.Request) bool]
}

func newMCPWiring(t *testing.T) *mcpWiring {
	t.Helper()
	w := &mcpWiring{data: platformtest.NewSharedDataDB(t)}
	handler, calls := mcpmock.CountingHandler()
	w.calls = calls
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		w.requests.Add(1)
		if f := w.intercept.Load(); f != nil && (*f)(rw, req) {
			return
		}
		handler.ServeHTTP(rw, req)
	}))
	t.Cleanup(server.Close)
	w.url = server.URL + "/mcp"
	cfg, _ := taggedEngineConfig(t, w.data.Login("robotelos_engine"), w.data.AppURL, map[string]string{
		"ROBOTELOS_ENGINE_MCP_TARGETS": server.URL, "ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW": "localhost",
		"ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW_HTTP": "true", "ROBOTELOS_ENGINE_ENVIRONMENT": "dev",
	})
	mcp, err := openEngineMCP(t.Context(), cfg)
	if err != nil {
		t.Fatalf("openEngineMCP: %v", err)
	}
	if mcp == nil {
		t.Fatal("openEngineMCP built nothing although targets are set")
	}
	t.Cleanup(mcp.pool.Close)
	w.mcp, w.env = mcp, cfg.Environment
	if w.writer, err = releasestore.NewWriter(w.data.Writer); err != nil {
		t.Fatal(err)
	}
	return w
}

// serve activates a release of a new agent of acct in dev whose server srv-1 is the mock, and returns it.
func (w *mcpWiring) serve(t *testing.T, acct string) fleet.Item {
	t.Helper()
	artifact := `{"agent":"` + uuid.NewString() + `"}`
	it := fleet.Item{
		AccountID: acct, AgentID: uuid.NewString(), Environment: "dev", Generation: 1, State: "ACTIVE",
		ReleaseID: uuid.NewString(), Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: 1, Artifact: artifact,
		ControlEpoch: uuid.NewString(),
		Connections: []fleet.Connection{{
			ServerID: "srv-1", ServerName: "srv-1", ServerVersionID: "sv-1", BindingVersionID: "bv-1",
			TransportType: mcpclient.TransportStreamableHTTP, AuthType: "none", URL: w.url, Slot: "stable",
		}},
	}
	if err := it.SetEffectiveRevisions(); err != nil {
		t.Fatal(err)
	}
	if err := w.writer.Activate(t.Context(), it, nil); err != nil {
		t.Fatalf("activate: %v", err)
	}
	return it
}

// send is the engine's order at its one send point (engine.sendTool): the release checker first, and only an active
// release reaches the provider. A release that is not active is settled as not sent and nothing is called.
func (w *mcpWiring) send(t *testing.T, it fleet.Item) (sent bool, out json.RawMessage) {
	t.Helper()
	active, err := w.mcp.releases.ReleaseActive(t.Context(), it.AccountID, it.AgentID, w.env, it.Digest)
	if err != nil {
		t.Fatalf("the release checker did not answer: %v", err)
	}
	if !active {
		return false, nil
	}
	noApproval := false
	input, err := json.Marshal(steps.ToolInput{
		Tool:    steps.ToolPin{Kind: steps.ToolKindMCP, ServerID: "srv-1", ServerVersionID: "sv-1", Server: "srv-1", Name: "echo"},
		AgentID: it.AgentID, ReleaseDigest: it.Digest, EffectiveRevision: it.EffectiveRevision,
		Arguments: json.RawMessage(`{"message":"hello"}`), CallID: "call-1", NeedsApproval: &noApproval,
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err = w.mcp.provider.Invoke(t.Context(), engine.Call{
		RunID: uuid.NewString(), AccountID: it.AccountID, OpKey: "op-1", Capability: steps.ToolKindMCP,
		Input: input, IdempotencyKey: uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("the call of an active release failed: %v", err)
	}
	return true, out
}

// With targets, the engine's MCP wiring reaches the server of an ACTIVE serving pointer through the lookup of the data
// database and the egress gate of the targets.
func TestTheEngineMCPWiringCallsTheServerOfAnActiveRelease(t *testing.T) {
	w := newMCPWiring(t)
	it := w.serve(t, uuid.NewString())
	sent, out := w.send(t, it)
	if !sent {
		t.Fatal("the release checker of the wiring says that an ACTIVE pointer is not active")
	}
	if got := w.calls("echo"); got != 1 {
		t.Fatalf("the mock got %d tools/call, want 1", got)
	}
	var result steps.ToolOutput
	if err := json.Unmarshal(out, &result); err != nil || result.IsError {
		t.Fatalf("the output %s is not a result of the tool (%v)", out, err)
	}
}

// A stop during a tools/call that the server does not answer ends the call within the engine's run bound
// (ShutdownRun+ShutdownRelease): the session close waits at most a second. The outcome is unknown, not "not sent", so
// the engine leaves the operation DISPATCHING for reconciliation, and the call is not sent a second time.
func TestAStopDuringAnMCPCallEndsWithinTheBoundAndDoesNotSendAgain(t *testing.T) {
	w := newMCPWiring(t)
	it := w.serve(t, uuid.NewString())
	var toolCalls atomic.Int64
	arrived, release := make(chan struct{}, 1), make(chan struct{})
	t.Cleanup(func() { close(release) })
	hang := func(_ http.ResponseWriter, req *http.Request) bool {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		if !bytes.Contains(body, []byte(`"tools/call"`)) {
			return false
		}
		toolCalls.Add(1)
		select {
		case arrived <- struct{}{}:
		default:
		}
		select { // the server never answers the call
		case <-req.Context().Done():
		case <-release:
		}
		return true
	}
	w.intercept.Store(&hang)
	noApproval := false
	input, err := json.Marshal(steps.ToolInput{
		Tool:    steps.ToolPin{Kind: steps.ToolKindMCP, ServerID: "srv-1", ServerVersionID: "sv-1", Server: "srv-1", Name: "echo"},
		AgentID: it.AgentID, ReleaseDigest: it.Digest, EffectiveRevision: it.EffectiveRevision,
		Arguments: json.RawMessage(`{"message":"hello"}`), CallID: "call-1", NeedsApproval: &noApproval,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan error, 1)
	go func() {
		_, err := w.mcp.provider.Invoke(ctx, engine.Call{
			RunID: uuid.NewString(), AccountID: it.AccountID, OpKey: "op-1", Capability: steps.ToolKindMCP,
			Input: input, IdempotencyKey: uuid.NewString(),
		})
		ended <- err
	}()
	select {
	case <-arrived:
	case err := <-ended:
		t.Fatalf("the call ended before it reached the server: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the tools/call did not reach the server")
	}
	stopped := time.Now()
	stop()
	bound := defaultEngineShutdownRun + defaultEngineShutdownRelease
	select {
	case err := <-ended:
		if d := time.Since(stopped); d > 2*time.Second {
			t.Errorf("the call ended %s after the stop, want at most the session close of a second (bound %s)", d, bound)
		}
		if err == nil || errors.Is(err, engine.ErrNotSent) {
			t.Errorf("the call of a sent tools/call returned %v, want an unknown outcome, not success or not sent", err)
		}
	case <-time.After(bound):
		t.Fatalf("the call did not end within the run bound %s", bound)
	}
	time.Sleep(1500 * time.Millisecond) // a retry of the client would arrive here
	if got := toolCalls.Load(); got != 1 {
		t.Errorf("the server got %d tools/call, want 1", got)
	}
}

// A revoked pointer and a missing one are not active: the call is settled as not sent and the mock gets no request.
func TestTheEngineMCPWiringSendsNothingForARevokedOrMissingRelease(t *testing.T) {
	w := newMCPWiring(t)
	acct := uuid.NewString()
	revoked := w.serve(t, acct)
	if _, err := w.data.Admin.Exec(t.Context(), `UPDATE serving_releases SET state = 'REVOKED' WHERE account_id = $1 AND agent_id = $2`,
		revoked.AccountID, revoked.AgentID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	missing := revoked
	missing.AgentID = uuid.NewString()
	for name, it := range map[string]fleet.Item{"revoked": revoked, "missing": missing} {
		if sent, _ := w.send(t, it); sent {
			t.Errorf("%s: the call was sent", name)
		}
	}
	if got := w.requests.Load(); got != 0 {
		t.Fatalf("the mock got %d requests, want none", got)
	}
}

// The engine's MCP client names itself robotelos-engine at initialize, not the control plane.
func TestTheEngineMCPClientNamesItselfTheEngine(t *testing.T) {
	w := newMCPWiring(t)
	it := w.serve(t, uuid.NewString())
	var name atomic.Value
	record := func(_ http.ResponseWriter, req *http.Request) bool {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		var msg struct {
			Method string `json:"method"`
			Params struct {
				ClientInfo struct {
					Name string `json:"name"`
				} `json:"clientInfo"`
			} `json:"params"`
		}
		if json.Unmarshal(body, &msg) == nil && msg.Method == "initialize" {
			name.Store(msg.Params.ClientInfo.Name)
		}
		return false
	}
	w.intercept.Store(&record)
	if sent, _ := w.send(t, it); !sent {
		t.Fatal("the call was not sent")
	}
	if got, _ := name.Load().(string); got != "robotelos-engine" {
		t.Errorf("the engine's MCP client named itself %q at initialize, want robotelos-engine", got)
	}
}
