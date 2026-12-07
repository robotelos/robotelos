// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
)

type grpcHarness struct{ rpc harnessv1.HarnessClient }

func newGRPCHarness(rpc harnessv1.HarnessClient) *grpcHarness {
	return &grpcHarness{rpc: rpc}
}

var _ execution.Harness = (*grpcHarness)(nil)

func (c *grpcHarness) Start(ctx context.Context, assignment execution.Assignment) (execution.Receipt, error) {
	var input *structpb.Struct
	if assignment.Input != nil {
		var err error
		input, err = structpb.NewStruct(assignment.Input)
		if err != nil {
			return execution.Receipt{}, fmt.Errorf("encode harness input: %w", err)
		}
	}
	resp, err := c.rpc.Start(ctx, &harnessv1.Assignment{
		ProtocolVersion: assignment.ProtocolVersion,
		ExecutionId:     string(assignment.ExecutionID),
		AttemptId:       string(assignment.AttemptID),
		FencingEpoch:    assignment.FencingEpoch,
		DispatchId:      string(assignment.DispatchID),
		PlanRef:         assignment.PlanRef,
		OperationId:     assignment.OperationID,
		Input:           input,
		InputSchema:     assignment.InputSchema,
	})
	if err != nil {
		return execution.Receipt{}, mapHarnessStatus(err)
	}
	return receiptFromProto(resp), nil
}

func (c *grpcHarness) Inspect(ctx context.Context, id execution.ExecutionID) (execution.Status, error) {
	resp, err := c.rpc.Inspect(ctx, &harnessv1.InspectRequest{ExecutionId: string(id)})
	if err != nil {
		return execution.Status{}, mapHarnessStatus(err)
	}
	out := execution.Status{
		ExecutionID:  execution.ExecutionID(resp.GetExecutionId()),
		AttemptID:    execution.AttemptID(resp.GetAttemptId()),
		FencingEpoch: resp.GetFencingEpoch(),
		ActorID:      execution.ActorID(resp.GetActorId()),
		State:        execution.State(resp.GetState()),
	}
	if resp.GetReceipt() != nil {
		receipt := receiptFromProto(resp.GetReceipt())
		out.Receipt = &receipt
	}
	return out, nil
}

func receiptFromProto(in *harnessv1.Receipt) execution.Receipt {
	var result map[string]any
	if in.GetResult() != nil {
		result = in.GetResult().AsMap()
	}
	return execution.Receipt{
		ProtocolVersion: in.GetProtocolVersion(),
		ExecutionID:     execution.ExecutionID(in.GetExecutionId()),
		AttemptID:       execution.AttemptID(in.GetAttemptId()),
		FencingEpoch:    in.GetFencingEpoch(),
		DispatchID:      execution.DispatchID(in.GetDispatchId()),
		OperationID:     in.GetOperationId(),
		State:           execution.State(in.GetState()),
		Result:          result,
		ErrorCode:       in.GetErrorCode(),
	}
}

func mapHarnessStatus(err error) error {
	st, ok := status.FromError(err)
	if !ok {
		return err
	}
	switch st.Code() {
	case codes.InvalidArgument:
		return fmt.Errorf("%w: %s", execution.ErrInvalidRequest, st.Message())
	case codes.AlreadyExists:
		return fmt.Errorf("%w: %s", execution.ErrConflict, st.Message())
	case codes.FailedPrecondition:
		return fmt.Errorf("%w: %s", execution.ErrStaleAttempt, st.Message())
	case codes.NotFound:
		return fmt.Errorf("%w: %s", execution.ErrNotFound, st.Message())
	default:
		return errors.New("harness call failed: " + st.Message())
	}
}
