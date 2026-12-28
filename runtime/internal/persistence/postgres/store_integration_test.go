//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/persistence"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func TestPostgresDispatchOutboxLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	databaseURL := pgtest.BaseURL(t)
	store, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	if err := store.Migrate(ctx, repo.Path(t, "db", "migrations")); err != nil {
		t.Fatal(err)
	}
	unique := randomTestID(t)
	assignment := execution.Assignment{
		ProtocolVersion: execution.ProtocolVersion,
		ExecutionID:     execution.ExecutionID("run-" + unique[:24]),
		AttemptID:       execution.AttemptID("attempt-" + unique),
		FencingEpoch:    1,
		DispatchID:      execution.DispatchID("dispatch-" + unique),
		PlanRef:         "lookup-plan-v1",
		OperationID:     "lookup",
		Input:           map[string]any{"query": "Robotelos"},
	}
	command := persistence.NewExecution{
		TenantID: "test-" + unique, ExecutionID: assignment.ExecutionID,
		CommandID: "command-" + unique, RequestHash: []byte("same-request"),
		AgentVersionRef: "builtin.lookup.v1", Assignment: assignment,
	}

	accepted, err := store.Admit(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.State != execution.StateAccepted {
		t.Fatalf("accepted state = %q", accepted.State)
	}

	// Retrying the same command returns the original execution and does not
	// create a second outbox intent.
	retry := command
	retry.ExecutionID = "run-ignored"
	retry.Assignment.ExecutionID = "run-ignored"
	retry.Assignment.DispatchID = "dispatch-ignored"
	replayed, err := store.Admit(ctx, retry)
	if err != nil {
		t.Fatal(err)
	}
	if replayed.ExecutionID != accepted.ExecutionID {
		t.Fatalf("idempotent execution ID = %q, want %q", replayed.ExecutionID, accepted.ExecutionID)
	}
	if _, err := store.Admit(ctx, persistence.NewExecution{
		TenantID: command.TenantID, ExecutionID: "other", CommandID: command.CommandID,
		RequestHash: []byte("different-request"), AgentVersionRef: command.AgentVersionRef,
		Assignment: assignment,
	}); !errors.Is(err, persistence.ErrCommandReuse) {
		t.Fatalf("reusing a command ID with a different request: %v", err)
	}

	claim, err := store.Claim(ctx, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if claim.Assignment.DispatchID != assignment.DispatchID {
		t.Fatalf("claimed dispatch ID = %q", claim.Assignment.DispatchID)
	}
	if _, err := store.Claim(ctx, time.Second); !errors.Is(err, persistence.ErrNoDispatch) {
		t.Fatalf("claimed a leased intent twice: %v", err)
	}
	if err := store.Release(ctx, claim, "simulated process loss"); err != nil {
		t.Fatal(err)
	}
	claim, err = store.Claim(ctx, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if claim.Assignment.DispatchID != assignment.DispatchID || claim.Assignment.AttemptID != assignment.AttemptID {
		t.Fatalf("retry changed stable dispatch identity: %+v", claim.Assignment)
	}
	receipt := execution.Receipt{
		ProtocolVersion: assignment.ProtocolVersion,
		ExecutionID:     assignment.ExecutionID,
		AttemptID:       assignment.AttemptID,
		FencingEpoch:    assignment.FencingEpoch,
		DispatchID:      assignment.DispatchID,
		OperationID:     assignment.OperationID,
		State:           execution.StateSucceeded,
		Result:          map[string]any{"value": "Robotelos"},
	}
	if err := store.Complete(ctx, claim, receipt); err != nil {
		t.Fatal(err)
	}
	view, err := store.Get(ctx, command.TenantID, command.ExecutionID)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != execution.StateSucceeded || view.OutcomeCertainty != "KNOWN" || view.Result["value"] != "Robotelos" {
		t.Fatalf("execution projection = %+v", view)
	}

	var eventCount int
	if err := store.db.QueryRowContext(ctx, `
		SELECT count(*) FROM robotelos_execution_events WHERE tenant_id = $1 AND execution_id = $2`,
		command.TenantID, command.ExecutionID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 3 {
		t.Fatalf("event count = %d, want accepted, dispatch requested, succeeded", eventCount)
	}
}

func randomTestID(t *testing.T) string {
	t.Helper()
	var bytes [12]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(bytes[:])
}
