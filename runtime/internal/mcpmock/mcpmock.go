// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcpmock is a small, real MCP server with deterministic tools. The end to end stack points MCP server
// rows at it, and the tests of the client in package mcpclient call it, so what they exercise is the protocol and
// not a double of it. It is the Go home of the mock server of the prototype (apps/mcp-mock-server). Next to its six
// default tools it serves declared fixture tools (NewServerWith, FixtureHandler, HandlerWith, CountingHandlerWith)
// whose answers come from a Fixtures table; MemoryFixtures keeps that table in memory. FixtureHandlerTools declares
// such tools with a description and an input schema (ToolSpec), and a Fixture may delay its answer (Delay). The
// released server runtime/app/mcpmock serves this package behind authentication, with fixtures from a file.
//
// A LostAnswer fixture applies a call once and loses its first answer: on /mcp of FixtureHandler the connection of
// that request is aborted after the call was applied, so the client sees a transport error and no result. A repeat
// under the same idempotency key (the _meta field IdempotencyKeyMeta), tool and input gets the stored first answer
// without a second effect; Counts tells calls from effects. The state of the keys lives in each handler, in memory.
// Package mcpclient classifies such a transport break after the call was sent as ErrOutcomeUnknown, which the
// capability layer maps to UNKNOWN (robotelos/robotelos#405).
//
// EventFixtures decorates a Fixtures with events: after a number of applied calls of one tool (or when a test calls
// Advance), a second tool answers with the event's fixture instead of its base answer, while the first tool keeps
// its answers. The event state lives in the instance, which serves one handler.
//
// The seams are pluggable: a Fixtures may also be an AnswerStore (it then keeps the lost answers per idempotency key
// and decides whether a repeat is the same request), an EffectObserver (it sees every call before it is counted as
// an effect, and its error fails the call) and a ToolValidator (it checks the declared tools). Without its own
// AnswerStore a handler keeps the keys in memory. EventFixtures forwards all three to its base. Each store or
// observer serves one account.
//
// Package pgfixtures implements all four seams over the control database for one account (fixtures, events and lost
// answers in tables, compared as jsonb, so 1 and 1.0 are one input there; a replay waits for the owner or a lease).
// The binary runtime/cmd/mcpmock serves it when MCP_MOCK_DATABASE_URL and MCP_MOCK_ACCOUNT are both set, and reads
// the tools once at start; seeding is SQL only for now.
//
// The parts that belong to later slices of issue #296 (the shared dinner run on top of the database store) and others
// (the fake OAuth and OIDC providers) are added here when those slices arrive.
package mcpmock

import (
	"context"
	"net/http"
	"strings"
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
// transport) and /health. Both MCP paths are session-based (the SDK's default options): a client connects with
// initialize and then calls within its session.
func Handler() http.Handler {
	return handlerFor(NewServer(), nil)
}

// CountingHandler is Handler with a count, per tool name, of the tools/call requests that reached the server.
// The count function is safe for concurrent use.
func CountingHandler() (http.Handler, func(tool string) int) {
	server := NewServer()
	counts := &Counts{}
	countCalls(server, counts)
	return handlerFor(server, nil), counts.Calls
}

// countCalls counts every tools/call the server receives in counts.Calls.
func countCalls(server *mcp.Server, counts *Counts) {
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok {
				counts.addCall(params.Name)
			}
			return next(ctx, method, req)
		}
	})
}

// handlerFor serves the server. With d, the /mcp path can lose an answer. The drop token header is removed from
// every request first, so only the /mcp wrapper of d can set it.
func handlerFor(server *mcp.Server, d *drops) http.Handler {
	var streamable http.Handler = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	if d != nil {
		streamable = d.wrap(streamable)
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", streamable)
	mux.Handle("/sse", mcp.NewSSEHandler(func(*http.Request) *mcp.Server { return server }, nil))
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(dropTokenHeader) != "" {
			r = r.Clone(r.Context())
			r.Header.Del(dropTokenHeader)
		}
		mux.ServeHTTP(w, r)
	})
}
