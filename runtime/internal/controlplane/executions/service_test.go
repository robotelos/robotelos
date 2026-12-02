// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package executions

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	runtimev1 "github.com/robotelos/robotelos/api/robotelos/runtime/v1"
	"github.com/robotelos/robotelos/runtime/internal/persistence"
)

type fakeStore struct {
	input       persistence.NewExecution
	view        persistence.Execution
	claim       persistence.DispatchClaim
	completed   execution.Receipt
	unknown     string
	released    string
	claimErr    error
	completeErr error
}

func (f *fakeStore) Admit(_ context.Context, in persistence.NewExecution) (persistence.Execution, error) {
	f.input = in
	f.view = persistence.Execution{
		TenantID: in.TenantID, ExecutionID: in.ExecutionID, CommandID: in.CommandID,
		AgentVersionRef: in.AgentVersionRef, State: execution.StateAccepted, OutcomeCertainty: "KNOWN",
	}
	return f.view, nil
}

func (f *fakeStore) Claim(context.Context, time.Duration) (persistence.DispatchClaim, error) {
	if f.claimErr != nil {
		return persistence.DispatchClaim{}, f.claimErr
	}
	return f.claim, nil
}

func (f *fakeStore) Complete(_ context.Context, _ persistence.DispatchClaim, receipt execution.Receipt) error {
	f.completed = receipt
	f.view.State, f.view.Result = receipt.State, receipt.Result
	return f.completeErr
}

func (f *fakeStore) MarkUnknown(_ context.Context, _ persistence.DispatchClaim, reason string) error {
	f.unknown = reason
	f.view.State, f.view.OutcomeCertainty = execution.StateUnknown, "UNKNOWN"
	return nil
}

func (f *fakeStore) Release(_ context.Context, _ persistence.DispatchClaim, reason string) error {
	f.released = reason
	return nil
}

func (f *fakeStore) Get(context.Context, string, execution.ExecutionID) (persistence.Execution, error) {
	return f.view, nil
}

type fakeDispatcher struct {
	receipt execution.Receipt
	err     error
	got     execution.Assignment
}

func (f *fakeDispatcher) Dispatch(_ context.Context, a execution.Assignment) (execution.Receipt, error) {
	f.got = a
	return f.receipt, f.err
}

func TestStartExecutionPersistsAcceptedCommandAndDispatchIdentity(t *testing.T) {
	store := &fakeStore{}
	service, err := New(store, &fakeDispatcher{}, "tenant-local", slog.New(slog.NewTextHandler(discardWriter{}, nil)))
	if err != nil {
		t.Fatal(err)
	}
	input, err := structpb.NewStruct(map[string]any{"query": "Robotelos"})
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.StartExecution(context.Background(), &runtimev1.StartExecutionRequest{
		CommandId: "command-1", AgentVersionRef: "builtin.lookup.v1", Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.State != string(execution.StateAccepted) || response.CommandId != "command-1" {
		t.Fatalf("response = %+v", response)
	}
	if store.input.TenantID != "tenant-local" || store.input.Assignment.OperationID != "lookup" || store.input.Assignment.DispatchID == "" {
		t.Fatalf("admitted command = %+v", store.input)
	}
}

func TestDispatchOneValidatesAndProjectsReceipt(t *testing.T) {
	a := execution.Assignment{
		ProtocolVersion: execution.ProtocolVersion, ExecutionID: "run-1", AttemptID: "attempt-1",
		FencingEpoch: 1, DispatchID: "dispatch-1", OperationID: "lookup", Input: map[string]any{"query": "Robotelos"},
	}
	receipt := execution.Receipt{
		ProtocolVersion: a.ProtocolVersion, ExecutionID: a.ExecutionID, AttemptID: a.AttemptID,
		FencingEpoch: a.FencingEpoch, DispatchID: a.DispatchID, OperationID: a.OperationID,
		State: execution.StateSucceeded, Result: map[string]any{"value": "Robotelos"},
	}
	store := &fakeStore{claim: persistence.DispatchClaim{Assignment: a}}
	dispatcher := &fakeDispatcher{receipt: receipt}
	service, err := New(store, dispatcher, "tenant-local", nil)
	if err != nil {
		t.Fatal(err)
	}
	didWork, err := service.DispatchOne(context.Background())
	if err != nil || !didWork {
		t.Fatalf("DispatchOne = %v, %v", didWork, err)
	}
	if store.completed.DispatchID != receipt.DispatchID || store.view.State != execution.StateSucceeded || store.view.Result["value"] != "Robotelos" {
		t.Fatalf("projected execution = %+v receipt=%+v", store.view, store.completed)
	}
}

func TestDispatchOneMarksMismatchedReceiptUnknown(t *testing.T) {
	a := execution.Assignment{
		ProtocolVersion: execution.ProtocolVersion, ExecutionID: "run-1", AttemptID: "attempt-1",
		FencingEpoch: 1, DispatchID: "dispatch-1", OperationID: "lookup", Input: map[string]any{"query": "Robotelos"},
	}
	bad := execution.Receipt{
		ProtocolVersion: a.ProtocolVersion, ExecutionID: "other-run", AttemptID: a.AttemptID,
		FencingEpoch: a.FencingEpoch, DispatchID: a.DispatchID, OperationID: a.OperationID,
		State: execution.StateSucceeded, Result: map[string]any{"value": "Robotelos"},
	}
	store := &fakeStore{claim: persistence.DispatchClaim{Assignment: a}}
	service, err := New(store, &fakeDispatcher{receipt: bad}, "tenant-local", nil)
	if err != nil {
		t.Fatal(err)
	}
	if didWork, err := service.DispatchOne(context.Background()); err != nil || !didWork {
		t.Fatalf("DispatchOne = %v, %v", didWork, err)
	}
	if store.unknown == "" || store.view.State != execution.StateUnknown {
		t.Fatalf("invalid receipt was not marked UNKNOWN: %+v reason=%q", store.view, store.unknown)
	}
}

func TestDispatchOneReleasesAmbiguousOperationForStableRetry(t *testing.T) {
	a := execution.Assignment{
		ProtocolVersion: execution.ProtocolVersion, ExecutionID: "run-1", AttemptID: "attempt-1",
		FencingEpoch: 1, DispatchID: "dispatch-1", OperationID: "lookup", Input: map[string]any{"query": "Robotelos"},
	}
	store := &fakeStore{claim: persistence.DispatchClaim{Assignment: a}}
	service, err := New(store, &fakeDispatcher{err: errors.New("connection lost after start")}, "tenant-local", nil)
	if err != nil {
		t.Fatal(err)
	}
	if didWork, err := service.DispatchOne(context.Background()); err != nil || !didWork {
		t.Fatalf("DispatchOne = %v, %v", didWork, err)
	}
	if store.released == "" {
		t.Fatal("ambiguous dispatch was not released for retry")
	}
}

func TestStartExecutionRejectsInvalidAgentInput(t *testing.T) {
	store := &fakeStore{}
	service, err := New(store, &fakeDispatcher{}, "tenant-local", nil)
	if err != nil {
		t.Fatal(err)
	}
	input, _ := structpb.NewStruct(map[string]any{"query": ""})
	_, err = service.StartExecution(context.Background(), &runtimev1.StartExecutionRequest{
		CommandId: "command-1", AgentVersionRef: "builtin.lookup.v1", Input: input,
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("error = %v, want InvalidArgument", err)
	}
	if store.input.CommandID != "" {
		t.Fatal("invalid command reached persistence")
	}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }
