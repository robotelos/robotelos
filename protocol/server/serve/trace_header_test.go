// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package serve_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

// A caller in front of the gateway (a load balancer, an API gateway) continues
// its own trace through the standard traceparent header, on the SSE binding.
func TestTraceparentHeaderContinuesTheCallersTrace(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	srv, err := server.New(server.Config{
		TracerProvider: tp,
		Agents:         []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	l, err := serve.Start(srv, serve.Config{HTTPAddr: "127.0.0.1:0", Tokens: devTokens})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, l.SSEURL+"/v1/stream", http.NoBody)
	req.Header.Set("Authorization", "Bearer dev")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var connID string
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			var c struct {
				ConnectionID string `json:"connection_id"`
			}
			if json.Unmarshal([]byte(data), &c) == nil && c.ConnectionID != "" {
				connID = c.ConnectionID
				break
			}
		}
	}
	if connID == "" {
		t.Fatal("no connection id")
	}

	post := func(traceparent string, r protocol.Request) {
		t.Helper()
		body, _ := json.Marshal(r)
		pr, _ := http.NewRequestWithContext(ctx, http.MethodPost, l.SSEURL+"/v1/rpc", strings.NewReader(string(body)))
		pr.Header.Set("Authorization", "Bearer dev")
		pr.Header.Set("Robotelos-Connection", connID)
		pr.Header.Set("traceparent", traceparent)
		pres, err := http.DefaultClient.Do(pr)
		if err != nil {
			t.Fatal(err)
		}
		_ = pres.Body.Close()
		if pres.StatusCode != http.StatusOK {
			t.Fatalf("%s: %s", r.Op, pres.Status)
		}
	}
	const (
		traceA = "0af7651916cd43dd8448eb211c80319c"
		traceB = "4bf92f3577b34da6a3ce929d0e0e4736"
	)
	initBody, _ := json.Marshal(protocol.InitializeRequest{ProtocolVersions: []string{protocol.Version}})
	post("00-"+traceA+"-b7ad6b7169203331-01", protocol.Request{ID: "r1", Op: protocol.OpInitialize, Body: initBody})
	cmdBody, _ := json.Marshal(protocol.Command{
		CommandID: "c1", Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	})
	post("00-"+traceB+"-00f067aa0ba902b7-01", protocol.Request{ID: "r2", Op: protocol.OpCommand, Body: cmdBody})

	// A request span ends after its response is written, so wait for both.
	traceOf := map[string]string{}
	deadline := time.Now().Add(5 * time.Second)
	for {
		for _, s := range rec.Ended() {
			traceOf[s.Name()] = s.SpanContext().TraceID().String()
		}
		_, a := traceOf["robotelos.request initialize"]
		_, b := traceOf["robotelos.request command"]
		if (a && b) || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if traceOf["robotelos.request initialize"] != traceA {
		t.Errorf("initialize should continue trace A, got %q", traceOf["robotelos.request initialize"])
	}
	if traceOf["robotelos.request command"] != traceB {
		t.Errorf("the command should continue trace B, got %q", traceOf["robotelos.request command"])
	}
}
