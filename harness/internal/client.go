// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
)

// Client is the runtime-side implementation of execution.Harness over gRPC.
// The connection is owned by the caller, who decides transport credentials.
type Client struct {
	rpc harnessv1.HarnessClient
}

var _ execution.Harness = (*Client)(nil)

// NewClient returns a Client that calls the harness service on conn.
func NewClient(conn grpc.ClientConnInterface) *Client {
	return &Client{rpc: harnessv1.NewHarnessClient(conn)}
}

func (c *Client) Start(ctx context.Context, assignment execution.Assignment) (execution.Receipt, error) {
	input, err := mapToStruct(assignment.Input)
	if err != nil {
		return execution.Receipt{}, err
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
		return execution.Receipt{}, fromStatus(err)
	}
	return receiptFromProto(resp), nil
}

func (c *Client) Inspect(ctx context.Context, id execution.ExecutionID) (execution.Status, error) {
	resp, err := c.rpc.Inspect(ctx, &harnessv1.InspectRequest{ExecutionId: string(id)})
	if err != nil {
		return execution.Status{}, fromStatus(err)
	}
	status := execution.Status{
		ExecutionID:  execution.ExecutionID(resp.GetExecutionId()),
		AttemptID:    execution.AttemptID(resp.GetAttemptId()),
		FencingEpoch: resp.GetFencingEpoch(),
		ActorID:      execution.ActorID(resp.GetActorId()),
		State:        execution.State(resp.GetState()),
	}
	if resp.GetReceipt() != nil {
		receipt := receiptFromProto(resp.GetReceipt())
		status.Receipt = &receipt
	}
	return status, nil
}

// fromStatus maps gRPC status codes back to the Robotelos sentinel errors so
// callers can use errors.Is regardless of transport.
func fromStatus(err error) error {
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

// NewClientFromRPC returns a Client over any implementation of the generated
// HarnessClient interface: a gRPC connection, or another transport such as the
// WASI stdio host. Errors from the implementation should be gRPC status errors
// so they map to the same execution sentinel errors on every transport.
func NewClientFromRPC(rpc harnessv1.HarnessClient) *Client {
	return &Client{rpc: rpc}
}
