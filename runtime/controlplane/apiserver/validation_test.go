// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package apiserver

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The interceptor every transport passes (gRPC, and through it REST, the CLI, MCP and the web UI) refuses a name shaped
// like an id with InvalidArgument and the message of the CEL rule name.not_uuid (issue #230); the service is not reached.
func TestTheValidationInterceptorRefusesANameThatLooksLikeAnId(t *testing.T) {
	intercept := validationInterceptor(slog.New(slog.NewTextHandler(io.Discard, nil)))
	reached := false
	handler := func(context.Context, any) (any, error) { reached = true; return nil, nil }
	request := &controlplanev1.CreatePromptRequest{AccountId: "a", Spec: &controlplanev1.PromptSpec{Name: "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b", Content: "c"}}
	_, err := intercept(context.Background(), request, &grpc.UnaryServerInfo{FullMethod: "/x/CreatePrompt"}, handler)
	if status.Code(err) != codes.InvalidArgument || !strings.Contains(status.Convert(err).Message(), "must not look like an id") || reached {
		t.Fatalf("interceptor = %v (handler reached %v), want InvalidArgument with the rule's message", err, reached)
	}
	request.Spec.Name = "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9"
	if _, err := intercept(context.Background(), request, &grpc.UnaryServerInfo{FullMethod: "/x/CreatePrompt"}, handler); err != nil || !reached {
		t.Fatalf("a name near an id = %v (handler reached %v)", err, reached)
	}
}
