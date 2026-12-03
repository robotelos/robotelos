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

// On the SSE binding the run id comes from the baggage in the envelope. A traceparent header
// still parents the request when the envelope has baggage only, and a baggage header is not read.
func TestRunIDBaggageOverHTTPSSE(t *testing.T) {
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
	post := func(header map[string]string, r protocol.Request) {
		t.Helper()
		body, _ := json.Marshal(r)
		pr, _ := http.NewRequestWithContext(ctx, http.MethodPost, l.SSEURL+"/v1/rpc", strings.NewReader(string(body)))
		pr.Header.Set("Authorization", "Bearer dev")
		pr.Header.Set("Robotelos-Connection", connID)
		for k, v := range header {
			pr.Header.Set(k, v)
		}
		pres, err := http.DefaultClient.Do(pr)
		if err != nil {
			t.Fatal(err)
		}
		_ = pres.Body.Close()
		if pres.StatusCode != http.StatusOK {
			t.Fatalf("%s: %s", r.Op, pres.Status)
		}
	}
	const traceA = "0af7651916cd43dd8448eb211c80319c"
	initBody, _ := json.Marshal(protocol.InitializeRequest{ProtocolVersions: []string{protocol.Version}})
	post(map[string]string{
		"traceparent": "00-" + traceA + "-b7ad6b7169203331-01",
		"baggage":     protocol.RunIDBaggageKey + "=from-header",
	}, protocol.Request{
		ID: "r1", Op: protocol.OpInitialize, Body: initBody,
		Trace: &protocol.Trace{Baggage: protocol.RunIDBaggageKey + "=run-http-1"},
	})

	var span tracetest.SpanStub
	deadline := time.Now().Add(5 * time.Second)
	for {
		for _, s := range tracetest.SpanStubsFromReadOnlySpans(rec.Ended()) {
			if s.Name == "robotelos.request initialize" {
				span = s
			}
		}
		if span.Name != "" || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if span.Name == "" {
		t.Fatal("no request span")
	}
	if span.SpanContext.TraceID().String() != traceA {
		t.Errorf("the header traceparent should parent the request, got trace %s", span.SpanContext.TraceID())
	}
	var got string
	for _, a := range span.Attributes {
		if string(a.Key) == protocol.RunIDBaggageKey {
			got = a.Value.AsString()
		}
	}
	if got != "run-http-1" {
		t.Errorf("run id attribute = %q, want run-http-1 (from the envelope, not the header)", got)
	}
}
