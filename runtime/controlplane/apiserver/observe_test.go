// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package apiserver

import (
	"context"
	"io"
	"log/slog"
	"net"
	"testing"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/obstest"
)

func attr(attrs []attribute.KeyValue, key string) string {
	for _, a := range attrs {
		if string(a.Key) == key {
			return a.Value.String()
		}
	}
	return ""
}

func TestEveryCallToTheControlAPIIsATraceThatContinuesTheCallersTrace(t *testing.T) {
	rec := obstest.Install(t)
	server := New(authenticateAsTestUser(), testAccounts{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	listener := bufconn.Listen(1 << 20)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///test",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler())) // the caller propagates its trace, as the CLI and fleets do
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	ctx, root := otel.Tracer("test").Start(metadata.AppendToOutgoingContext(context.Background(), "x-test-user", "user-1"), "caller")
	if _, err := controlplanev1.NewAccountsClient(conn).ListAccounts(ctx, &controlplanev1.ListAccountsRequest{}); err != nil {
		t.Fatal(err)
	}
	root.End()

	server1, ok := rec.WaitServerSpan("robotelos.controlplane.v1.Accounts/ListAccounts")
	if !ok {
		t.Fatalf("no server span for the call; spans: %v", rec.Spans())
	}
	if server1.SpanContext.TraceID() != root.SpanContext().TraceID() {
		t.Fatalf("the server span is in trace %s, not the caller's %s: the trace is not propagated", server1.SpanContext.TraceID(), root.SpanContext().TraceID())
	}
	if attr(server1.Attributes, "rpc.method") != "robotelos.controlplane.v1.Accounts/ListAccounts" || attr(server1.Attributes, "rpc.system.name") != "grpc" {
		t.Fatalf("attributes = %v", server1.Attributes)
	}
}

func TestACallThatFailsAuthenticationStillShowsAsASpanWithItsStatus(t *testing.T) {
	rec := obstest.Install(t)
	client := dial(t, authenticateAsTestUser(), testAccounts{})
	if _, err := client.ListAccounts(context.Background(), &controlplanev1.ListAccountsRequest{}); err == nil {
		t.Fatal("an unauthenticated call succeeded")
	}
	span, ok := rec.WaitServerSpan("robotelos.controlplane.v1.Accounts/ListAccounts")
	if !ok {
		t.Fatalf("a refused call left no span; spans: %v", rec.Spans())
	}
	// otelgrpc renamed the attribute between releases; accept both spellings.
	got := attr(span.Attributes, "rpc.response.status_code")
	if got == "" {
		got = attr(span.Attributes, "rpc.status_code")
	}
	if got != "UNAUTHENTICATED" {
		t.Fatalf("status attribute = %q, want UNAUTHENTICATED; attributes %v", got, span.Attributes)
	}
}
