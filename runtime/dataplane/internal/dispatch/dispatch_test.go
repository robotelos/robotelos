// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/execution/hosts"
)

// fakeHost hosts every execution in one fake actor and records calls.
type fakeHost struct {
	ensureErr error
	state     execution.State
	resumed   int
	ensured   int
}

func (f *fakeHost) Ensure(_ context.Context, id execution.ExecutionID) (execution.ActorID, error) {
	f.ensured++
	if f.ensureErr != nil {
		return "", f.ensureErr
	}
	return execution.ActorID("robotelos-" + string(id)), nil
}

func (f *fakeHost) Resume(context.Context, execution.ActorID) error {
	f.resumed++
	return nil
}

func (f *fakeHost) Suspend(context.Context, execution.ActorID) error { return nil }

func (f *fakeHost) Inspect(_ context.Context, id execution.ActorID) (execution.Status, error) {
	return execution.Status{ActorID: id, State: f.state}, nil
}

func (f *fakeHost) Endpoint(_ context.Context, id execution.ActorID) (hosts.Endpoint, error) {
	return hosts.Endpoint{
		Address:  "passthrough:///bufnet",
		Metadata: map[string]string{"ate-target-actor": "team-a/" + string(id)},
	}, nil
}

// harnessServer serves a runtime over bufconn and records the routing header
// that each call carries.
type operationFunc func(map[string]any) (map[string]any, error)

type harnessServer struct {
	harnessv1.UnimplementedHarnessServer
	operations map[string]operationFunc
	receipts   map[string]*harnessv1.Receipt
	dialer     *GRPCDialer

	mu     sync.Mutex
	routed []string
}

func newHarnessServer(t *testing.T, operations map[string]operationFunc) *harnessServer {
	t.Helper()
	s := &harnessServer{operations: operations, receipts: make(map[string]*harnessv1.Receipt)}
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			s.mu.Lock()
			s.routed = append(s.routed, md.Get("ate-target-actor")...)
			s.mu.Unlock()
		}
		return handler(ctx, req)
	}))
	harnessv1.RegisterHarnessServer(server, s)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	s.dialer = NewGRPCDialer(
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	t.Cleanup(func() { _ = s.dialer.Close() })
	return s
}

func (s *harnessServer) Start(_ context.Context, in *harnessv1.Assignment) (*harnessv1.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prior := s.receipts[in.GetDispatchId()]; prior != nil {
		return prior, nil
	}
	operation, ok := s.operations[in.GetOperationId()]
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "unknown operation")
	}
	input := map[string]any(nil)
	if in.GetInput() != nil {
		input = in.GetInput().AsMap()
	}
	result, err := operation(input)
	if err != nil {
		return nil, status.Error(codes.Internal, "operation failed")
	}
	output, err := structpb.NewStruct(result)
	if err != nil {
		return nil, status.Error(codes.Internal, "invalid result")
	}
	receipt := &harnessv1.Receipt{
		ProtocolVersion: in.GetProtocolVersion(),
		ExecutionId:     in.GetExecutionId(),
		AttemptId:       in.GetAttemptId(),
		FencingEpoch:    in.GetFencingEpoch(),
		DispatchId:      in.GetDispatchId(),
		OperationId:     in.GetOperationId(),
		State:           string(execution.StateSucceeded),
		Result:          output,
	}
	s.receipts[in.GetDispatchId()] = receipt
	return receipt, nil
}

func (s *harnessServer) Inspect(_ context.Context, _ *harnessv1.InspectRequest) (*harnessv1.Status, error) {
	return nil, status.Error(codes.NotFound, "execution not found")
}

func (s *harnessServer) routedTo() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.routed...)
}

func assignment() execution.Assignment {
	const dispatch = "dispatch-1"
	return execution.Assignment{
		ProtocolVersion: execution.ProtocolVersion,
		ExecutionID:     "run-1",
		AttemptID:       "attempt-1",
		FencingEpoch:    1,
		DispatchID:      execution.DispatchID(dispatch),
		PlanRef:         "plan-v1",
		OperationID:     "lookup",
		Input:           map[string]any{"query": "Rome"},
	}
}

func TestDispatchRunsOperationOnRoutedActor(t *testing.T) {
	host := &fakeHost{state: execution.StateRunning}
	server := newHarnessServer(t, map[string]operationFunc{"lookup": func(in map[string]any) (map[string]any, error) {
		return map[string]any{"value": in["query"]}, nil
	}})
	d := New(host, server.dialer.Dial)

	receipt, err := d.Dispatch(context.Background(), assignment())
	if err != nil {
		t.Fatal(err)
	}
	if receipt.State != execution.StateSucceeded || receipt.Result["value"] != "Rome" {
		t.Fatalf("receipt = %+v", receipt)
	}
	if got := server.routedTo(); len(got) != 1 || got[0] != "team-a/robotelos-run-1" {
		t.Fatalf("routing header seen by harness = %v, want [team-a/robotelos-run-1]", got)
	}
	if host.resumed != 0 {
		t.Fatalf("running actor was resumed %d times, want 0", host.resumed)
	}
}

func TestDispatchResumesSuspendedActorFirst(t *testing.T) {
	host := &fakeHost{state: execution.StateWaiting}
	server := newHarnessServer(t, map[string]operationFunc{"lookup": func(map[string]any) (map[string]any, error) { return nil, nil }})

	if _, err := New(host, server.dialer.Dial).Dispatch(context.Background(), assignment()); err != nil {
		t.Fatal(err)
	}
	if host.resumed != 1 {
		t.Fatalf("resumed = %d, want 1", host.resumed)
	}
}

func TestRepeatedDispatchAfterLostResponseRunsOnce(t *testing.T) {
	calls := 0
	host := &fakeHost{state: execution.StateRunning}
	server := newHarnessServer(t, map[string]operationFunc{"lookup": func(map[string]any) (map[string]any, error) {
		calls++
		return map[string]any{"value": "Rome"}, nil
	}})
	d := New(host, server.dialer.Dial)
	a := assignment()

	first, err := d.Dispatch(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a lost response: the runtime does not know the outcome, so it
	// dispatches the same assignment again.
	second, err := d.Dispatch(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("operation ran %d times, want 1", calls)
	}
	if first.DispatchID != second.DispatchID || first.State != second.State {
		t.Fatalf("receipts differ: %+v vs %+v", first, second)
	}
}

func TestNoCapacityIsReturnedForPendingPlacement(t *testing.T) {
	host := &fakeHost{ensureErr: execution.ErrNoCapacity}
	d := New(host, func(context.Context, hosts.Endpoint) (execution.Harness, error) {
		t.Fatal("dialer must not be called without a host")
		return nil, nil
	})

	_, err := d.Dispatch(context.Background(), assignment())

	if !errors.Is(err, execution.ErrNoCapacity) {
		t.Fatalf("err = %v, want ErrNoCapacity", err)
	}
}

func TestInvalidAssignmentNeverReachesProvider(t *testing.T) {
	host := &fakeHost{state: execution.StateRunning}
	d := New(host, func(context.Context, hosts.Endpoint) (execution.Harness, error) { return nil, nil })
	bad := assignment()
	bad.DispatchID = ""

	_, err := d.Dispatch(context.Background(), bad)

	if !errors.Is(err, execution.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest", err)
	}
	if host.ensured != 0 {
		t.Fatalf("host was called %d times for an invalid assignment", host.ensured)
	}
}
