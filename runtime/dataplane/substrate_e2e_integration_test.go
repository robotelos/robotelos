//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	runtimev1 "github.com/robotelos/robotelos/api/robotelos/runtime/v1"
	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/dispatch"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/execution/hosts/substrate"
	"github.com/robotelos/robotelos/runtime/internal/domain/executions"
	"github.com/robotelos/robotelos/runtime/internal/persistence"
	"github.com/robotelos/robotelos/runtime/internal/persistence/postgres"
	"github.com/robotelos/robotelos/runtime/internal/platform/config"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// TestSubstrateExecutionEndToEnd submits a Runtime command, persists its
// outbox intent in PostgreSQL, starts the Harness in a real Substrate actor,
// validates the returned receipt, and reads the committed Runtime projection.
//
// It is opt-in: run with -tags=integration and configure the ROBOTELOS_SUBSTRATE_*
// variables documented in features/local-development.md. Without a database
// URL it starts an isolated PostgreSQL Testcontainer.
func TestSubstrateExecutionEndToEnd(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Substrate.Enabled() {
		t.Skip("ROBOTELOS_SUBSTRATE_ADDRESS is not set; skipping live Substrate execution test")
	}
	sub := cfg.Substrate
	if sub.IngressAddress == "" || sub.IngressClientCredentialsFile == "" {
		t.Fatal("ROBOTELOS_SUBSTRATE_INGRESS_ADDRESS and ROBOTELOS_SUBSTRATE_INGRESS_CLIENT_CREDENTIALS_FILE are required for live Harness routing")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	store, err := postgres.Open(ctx, pgtest.BaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close PostgreSQL store: %v", err)
		}
	})
	if err := store.Migrate(ctx, repo.Path(t, "db", "migrations")); err != nil {
		t.Fatal(err)
	}

	control, err := substrate.Dial(substrate.DialConfig{
		Address:               sub.Address,
		ServerName:            sub.ServerName,
		CAFile:                sub.CAFile,
		ClientCredentialsFile: sub.ClientCredentialsFile,
		TokenFile:             sub.TokenFile,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close() })

	host, err := substrate.New(control.Control, substrate.Config{
		Atespace:         sub.Atespace,
		TemplateAtespace: sub.TemplateAtespace,
		TemplateName:     sub.TemplateName,
		IngressAddress:   sub.IngressAddress,
		HarnessPort:      sub.HarnessPort,
	})
	if err != nil {
		t.Fatal(err)
	}
	ingress, err := dispatch.NewTLSGRPCDialer(sub.CAFile, sub.IngressServerName, sub.IngressClientCredentialsFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := ingress.Close(); err != nil {
			t.Errorf("close Harness ingress connections: %v", err)
		}
	})

	suffix := e2eID(t)
	service, err := executions.New(store, dispatch.New(host, ingress.Dial), "e2e-"+suffix,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	query := "robotelos-substrate-e2e-" + suffix
	input, err := structpb.NewStruct(map[string]any{"query": query})
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := service.StartExecution(ctx, &runtimev1.StartExecutionRequest{
		CommandId: "cmd-" + suffix, AgentVersionRef: "builtin.lookup.v1", Input: input,
	})
	if err != nil {
		t.Fatalf("start Runtime execution: %v", err)
	}

	actorID, err := host.Ensure(ctx, execution.ExecutionID(accepted.GetExecutionId()))
	if err != nil {
		t.Fatalf("ensure actor for cleanup: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if err := host.Suspend(cleanupCtx, actorID); err != nil {
			t.Logf("suspend Substrate actor %q during cleanup: %v", actorID, err)
		}
		_, err := control.Control.DeleteActor(cleanupCtx, &ateapi.DeleteActorRequest{
			Actor: &ateapi.ObjectRef{Atespace: sub.Atespace, Name: string(actorID)},
		})
		if err != nil {
			t.Errorf("delete Substrate actor %q during cleanup: %v", actorID, err)
		}
	})

	var result persistence.Execution
	for {
		if _, err := service.DispatchOne(ctx); err != nil {
			t.Fatalf("dispatch Runtime outbox intent: %v", err)
		}
		result, err = store.Get(ctx, "e2e-"+suffix, execution.ExecutionID(accepted.GetExecutionId()))
		if err != nil {
			t.Fatalf("read Runtime execution projection: %v", err)
		}
		if result.State == execution.StateSucceeded {
			break
		}
		if result.State == execution.StateUnknown || result.State == execution.StateFailed {
			t.Fatalf("execution ended in %s (certainty %s)", result.State, result.OutcomeCertainty)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("execution did not succeed before deadline; last state %s", result.State)
		case <-time.After(500 * time.Millisecond):
		}
	}
	if got := result.Result["value"]; got != query {
		t.Fatalf("Harness result value = %v, want %q", got, query)
	}
	t.Logf("Substrate execution succeeded: execution_id=%s actor_id=%s result.value=%q",
		result.ExecutionID, actorID, query)
}

func e2eID(t *testing.T) string {
	t.Helper()
	var value [8]byte
	if _, err := rand.Read(value[:]); err != nil {
		t.Fatal(fmt.Errorf("generate e2e identity: %w", err))
	}
	return hex.EncodeToString(value[:])
}
