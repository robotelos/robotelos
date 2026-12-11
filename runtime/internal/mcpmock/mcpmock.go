// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcpmock is a small, real MCP server with deterministic tools. The end to end stack points MCP server
// rows at it, and the tests of the client in package mcpclient call it, so what they exercise is the protocol and
// not a double of it. It is the Go home of the mock server of the prototype (apps/mcp-mock-server). Next to its six
// default tools it serves declared fixture tools (NewServerWith, HandlerWith, CountingHandlerWith) whose answers
// come from a Fixtures table; MemoryFixtures keeps that table in memory. The parts that belong to later slices of
// issue #296 (a lost answer under one idempotency key, an event that flips a second tool, a fixture reader backed by the
// database) and others (the fake OAuth and OIDC providers) are added
// here when those slices arrive.
package mcpmock

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MaxSlow bounds what the slow tool waits, so a test or a stray call cannot hold a connection for long.
const MaxSlow = 30 * time.Second

type echoArgs struct {
	Message string `json:"message" jsonschema:"the text to repeat"`
}

type addArgs struct {
	A float64 `json:"a" jsonschema:"the first number"`
	B float64 `json:"b" jsonschema:"the second number"`
}

type slowArgs struct {
	Milliseconds int `json:"milliseconds" jsonschema:"how long to wait"`
}

type bigArgs struct {
	Bytes int `json:"bytes" jsonschema:"how many bytes of text to answer with, up to 16 MiB"`
}

type sum struct {
	Sum float64 `json:"sum"`
}

// NewServer returns the MCP server with its tools.
func NewServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "robotelos-mcp-mock", Version: "1.0.0"}, nil)
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}

	mcp.AddTool(server, &mcp.Tool{Name: "echo", Title: "Echo", Description: "Repeat the message.", Annotations: readOnly},
		func(_ context.Context, _ *mcp.CallToolRequest, in echoArgs) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: in.Message}}}, nil, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "add", Title: "Add", Description: "Add two numbers.", Annotations: readOnly},
		func(_ context.Context, _ *mcp.CallToolRequest, in addArgs) (*mcp.CallToolResult, sum, error) {
			return nil, sum{Sum: in.A + in.B}, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "list-personas", Title: "List personas", Description: "The personas of the workspace; the workspace is empty.", Annotations: readOnly},
		func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"success":true,"personas":[],"count":0}`}}}, nil, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "fail", Title: "Fail", Description: "Always answers with an error."},
		func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "the tool failed on purpose"}}}, nil, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "slow", Title: "Slow", Description: "Wait, then answer. For timeouts."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in slowArgs) (*mcp.CallToolResult, any, error) {
			wait := min(time.Duration(max(in.Milliseconds, 0))*time.Millisecond, MaxSlow)
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "big", Title: "Big", Description: "Answer with a lot of text. For size limits.", Annotations: readOnly},
		func(_ context.Context, _ *mcp.CallToolRequest, in bigArgs) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", min(max(in.Bytes, 0), 16<<20))}}}, nil, nil
		})
	return server
}

// Handler serves the server on the paths the prototype used: /mcp (Streamable HTTP), /sse (the older SSE
// transport) and /health. The server is stateless, so it can be called without a session.
func Handler() http.Handler {
	return handlerFor(NewServer())
}

// CountingHandler is Handler with a count, per tool name, of the tools/call requests that reached the server.
// The count function is safe for concurrent use.
func CountingHandler() (http.Handler, func(tool string) int) {
	return counting(NewServer())
}

func counting(server *mcp.Server) (http.Handler, func(tool string) int) {
	var mu sync.Mutex
	calls := map[string]int{}
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok {
				mu.Lock()
				calls[params.Name]++
				mu.Unlock()
			}
			return next(ctx, method, req)
		}
	})
	return handlerFor(server), func(tool string) int {
		mu.Lock()
		defer mu.Unlock()
		return calls[tool]
	}
}

func handlerFor(server *mcp.Server) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	mux.Handle("/sse", mcp.NewSSEHandler(func(*http.Request) *mcp.Server { return server }, nil))
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	return mux
}
