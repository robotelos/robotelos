// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package executions

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	runtimev1 "github.com/robotelos/robotelos/api/robotelos/runtime/v1"
	"github.com/robotelos/robotelos/runtime/internal/persistence"
)

// missingStore fails every read, so GetExecution's error mapping can be tested.
type missingStore struct {
	*fakeStore
	err error
}

func (m missingStore) Get(context.Context, string, execution.ExecutionID) (persistence.Execution, error) {
	return persistence.Execution{}, m.err
}

func newGetService(t *testing.T, store persistence.Store) *Service {
	t.Helper()
	service, err := New(store, &fakeDispatcher{}, "tenant-local", slog.New(slog.NewTextHandler(discardWriter{}, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestGetExecutionRequiresAnID(t *testing.T) {
	service := newGetService(t, &fakeStore{})

	for _, req := range []*runtimev1.GetExecutionRequest{nil, {}} {
		_, err := service.GetExecution(context.Background(), req)
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("GetExecution(%v) code = %v, want InvalidArgument", req, status.Code(err))
		}
	}
}

func TestGetExecutionReturnsTheStoredSnapshot(t *testing.T) {
	store := &fakeStore{view: persistence.Execution{
		ExecutionID:      "run-1",
		State:            execution.StateSucceeded,
		AgentVersionRef:  "builtin.lookup.v1",
		OutcomeCertainty: "KNOWN",
		Result:           map[string]any{"value": "Rome"},
	}}
	service := newGetService(t, store)

	snapshot, err := service.GetExecution(context.Background(), &runtimev1.GetExecutionRequest{ExecutionId: "run-1"})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.GetExecutionId() != "run-1" || snapshot.GetState() != string(execution.StateSucceeded) ||
		snapshot.GetPinnedAgentVersionRef() != "builtin.lookup.v1" || snapshot.GetOutcomeCertainty() != "KNOWN" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if snapshot.GetResult().AsMap()["value"] != "Rome" {
		t.Fatalf("result = %v", snapshot.GetResult().AsMap())
	}
}

func TestGetExecutionWithoutResultOmitsIt(t *testing.T) {
	service := newGetService(t, &fakeStore{view: persistence.Execution{ExecutionID: "run-2", State: execution.StateAccepted}})

	snapshot, err := service.GetExecution(context.Background(), &runtimev1.GetExecutionRequest{ExecutionId: "run-2"})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.GetResult() != nil {
		t.Fatalf("result = %v, want none", snapshot.GetResult())
	}
}

func TestGetExecutionMapsMissingToNotFound(t *testing.T) {
	store := missingStore{fakeStore: &fakeStore{}, err: persistence.ErrNotFound}
	_, err := newGetService(t, store).GetExecution(context.Background(), &runtimev1.GetExecutionRequest{ExecutionId: "run-x"})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("code = %v, want NotFound", status.Code(err))
	}
}

func TestGetExecutionMapsStoreFailureToInternal(t *testing.T) {
	store := missingStore{fakeStore: &fakeStore{}, err: errors.New("connection reset")}
	_, err := newGetService(t, store).GetExecution(context.Background(), &runtimev1.GetExecutionRequest{ExecutionId: "run-x"})
	if status.Code(err) != codes.Internal {
		t.Fatalf("code = %v, want Internal", status.Code(err))
	}
}
