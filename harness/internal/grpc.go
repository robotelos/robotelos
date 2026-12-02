// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
)

// NewGRPCServer adapts a Runtime to the harness gRPC service.
func NewGRPCServer(runtime *Runtime) harnessv1.HarnessServer {
	return &grpcServer{runtime: runtime}
}

type grpcServer struct {
	harnessv1.UnimplementedHarnessServer
	runtime *Runtime
}

func (s *grpcServer) Start(ctx context.Context, req *harnessv1.Assignment) (*harnessv1.Receipt, error) {
	assignment, err := assignmentFromProto(req)
	if err != nil {
		return nil, toStatus(err)
	}
	receipt, err := s.runtime.Start(ctx, assignment)
	if err != nil {
		return nil, toStatus(err)
	}
	return receiptToProto(receipt)
}

func (s *grpcServer) Inspect(ctx context.Context, req *harnessv1.InspectRequest) (*harnessv1.Status, error) {
	status, err := s.runtime.Inspect(ctx, execution.ExecutionID(req.GetExecutionId()))
	if err != nil {
		return nil, toStatus(err)
	}
	return statusToProto(status)
}

// toStatus maps Robotelos execution errors to gRPC status codes. Unknown errors
// become Internal without their text, so provider detail does not leak.
func toStatus(err error) error {
	code := codes.Internal
	message := "harness failed"
	switch {
	case errors.Is(err, execution.ErrInvalidRequest):
		code, message = codes.InvalidArgument, err.Error()
	case errors.Is(err, execution.ErrConflict):
		code, message = codes.AlreadyExists, err.Error()
	case errors.Is(err, execution.ErrStaleAttempt):
		code, message = codes.FailedPrecondition, err.Error()
	case errors.Is(err, execution.ErrNotFound):
		code, message = codes.NotFound, err.Error()
	}
	return status.Error(code, message)
}

func assignmentFromProto(in *harnessv1.Assignment) (execution.Assignment, error) {
	if in == nil {
		return execution.Assignment{}, errors.Join(execution.ErrInvalidRequest, errors.New("assignment is required"))
	}
	var input map[string]any
	if in.GetInput() != nil {
		input = in.GetInput().AsMap()
	}
	return execution.Assignment{
		ProtocolVersion: in.GetProtocolVersion(),
		ExecutionID:     execution.ExecutionID(in.GetExecutionId()),
		AttemptID:       execution.AttemptID(in.GetAttemptId()),
		FencingEpoch:    in.GetFencingEpoch(),
		DispatchID:      execution.DispatchID(in.GetDispatchId()),
		PlanRef:         in.GetPlanRef(),
		OperationID:     in.GetOperationId(),
		Input:           input,
		InputSchema:     in.GetInputSchema(),
	}, nil
}

func receiptToProto(r execution.Receipt) (*harnessv1.Receipt, error) {
	result, err := mapToStruct(r.Result)
	if err != nil {
		return nil, err
	}
	return &harnessv1.Receipt{
		ProtocolVersion: r.ProtocolVersion,
		ExecutionId:     string(r.ExecutionID),
		AttemptId:       string(r.AttemptID),
		FencingEpoch:    r.FencingEpoch,
		DispatchId:      string(r.DispatchID),
		OperationId:     r.OperationID,
		State:           string(r.State),
		Result:          result,
		ErrorCode:       r.ErrorCode,
	}, nil
}

func statusToProto(s execution.Status) (*harnessv1.Status, error) {
	var receipt *harnessv1.Receipt
	if s.Receipt != nil {
		var err error
		receipt, err = receiptToProto(*s.Receipt)
		if err != nil {
			return nil, err
		}
	}
	return &harnessv1.Status{
		ExecutionId:  string(s.ExecutionID),
		AttemptId:    string(s.AttemptID),
		FencingEpoch: s.FencingEpoch,
		ActorId:      string(s.ActorID),
		State:        string(s.State),
		Receipt:      receipt,
	}, nil
}

// mapToStruct converts operation results. Values must be JSON-compatible;
// anything else is reported as an internal error because the operation
// produced it, not the caller.
func mapToStruct(m map[string]any) (*structpb.Struct, error) {
	if m == nil {
		return nil, nil
	}
	s, err := structpb.NewStruct(m)
	if err != nil {
		return nil, status.Error(codes.Internal, "operation result is not JSON-compatible")
	}
	return s, nil
}
