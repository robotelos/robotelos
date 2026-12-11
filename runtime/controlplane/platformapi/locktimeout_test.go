// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

func TestALockTimeoutIsUnavailableAndRetryableWithoutDatabaseDetail(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	cause := &pgconn.PgError{Code: "55P03", Message: "canceling statement due to lock timeout", Detail: "relation agents"}
	got := toStatus(context.Background(), log, "update agent", fmt.Errorf("lock: %w", pglock.Classify(cause)))

	if status.Code(got) != codes.Unavailable {
		t.Fatalf("code = %v, want Unavailable", status.Code(got))
	}
	if msg := status.Convert(got).Message(); strings.Contains(msg, "relation") || strings.Contains(msg, "55P03") {
		t.Fatalf("message leaks database detail: %q", msg)
	}
	if !strings.Contains(logs.String(), "55P03") {
		t.Fatalf("the cause must be logged for the operator: %q", logs.String())
	}
	// The REST gateway derives its HTTP status from the gRPC code with this function.
	if h := runtime.HTTPStatusFromCode(status.Code(got)); h != http.StatusServiceUnavailable {
		t.Fatalf("HTTP status = %d, want 503", h)
	}
}
