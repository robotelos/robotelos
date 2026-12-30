// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package executions implements the first Runtime command/query slice.
package executions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	runtimev1 "github.com/robotelos/robotelos/api/robotelos/runtime/v1"
	"github.com/robotelos/robotelos/runtime/internal/domain/admission"
	"github.com/robotelos/robotelos/runtime/internal/persistence"
)

type Dispatcher interface {
	Dispatch(context.Context, execution.Assignment) (execution.Receipt, error)
}

type Service struct {
	runtimev1.UnimplementedRuntimeServer
	store      persistence.Store
	dispatcher Dispatcher
	tenantID   string
	lease      time.Duration
	logger     *slog.Logger
}

func New(store persistence.Store, dispatcher Dispatcher, tenantID string, logger *slog.Logger) (*Service, error) {
	if store == nil {
		return nil, errors.New("execution store is required")
	}
	if tenantID == "" {
		return nil, errors.New("trusted tenant ID is required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: store, dispatcher: dispatcher, tenantID: tenantID, lease: 30 * time.Second, logger: logger}, nil
}

func (s *Service) StartExecution(ctx context.Context, req *runtimev1.StartExecutionRequest) (*runtimev1.StartExecutionResponse, error) {
	if req == nil || req.GetCommandId() == "" {
		return nil, invalidArgument("command_id is required")
	}
	if req.GetInput() == nil {
		return nil, invalidArgument("input is required")
	}
	executionID, err := newExecutionID()
	if err != nil {
		return nil, internal("generate execution ID", err)
	}
	attemptID, err := newID("attempt-")
	if err != nil {
		return nil, internal("generate attempt ID", err)
	}
	dispatchID, err := newID("dispatch-")
	if err != nil {
		return nil, internal("generate dispatch ID", err)
	}
	assignment, requestHash, err := admission.LookupAssignment(
		req.GetAgentVersionRef(), req.GetInput().AsMap(), execution.ExecutionID(executionID), execution.AttemptID(attemptID), execution.DispatchID(dispatchID))
	if err != nil {
		return nil, invalidArgument("admit lookup execution", err)
	}
	accepted, err := s.store.Admit(ctx, persistence.NewExecution{
		TenantID:        s.tenantID,
		ExecutionID:     assignment.ExecutionID,
		CommandID:       req.GetCommandId(),
		RequestHash:     requestHash,
		AgentVersionRef: req.GetAgentVersionRef(),
		Assignment:      assignment,
	})
	if err != nil {
		if errors.Is(err, persistence.ErrCommandReuse) {
			return nil, invalidArgument("command_id was already used for a different request", err)
		}
		return nil, internal("persist accepted execution", err)
	}
	return &runtimev1.StartExecutionResponse{
		CommandId:   accepted.CommandID,
		ExecutionId: string(accepted.ExecutionID),
		State:       string(accepted.State),
	}, nil
}

func (s *Service) GetExecution(ctx context.Context, req *runtimev1.GetExecutionRequest) (*runtimev1.ExecutionSnapshot, error) {
	if req == nil || req.GetExecutionId() == "" {
		return nil, invalidArgument("execution_id is required")
	}
	view, err := s.store.Get(ctx, s.tenantID, execution.ExecutionID(req.GetExecutionId()))
	if err != nil {
		if errors.Is(err, persistence.ErrNotFound) {
			return nil, notFound("execution", err)
		}
		return nil, internal("read execution projection", err)
	}
	var result *structpb.Struct
	if view.Result != nil {
		result, err = structpb.NewStruct(view.Result)
		if err != nil {
			return nil, internal("encode execution result", err)
		}
	}
	return &runtimev1.ExecutionSnapshot{
		ExecutionId:           string(view.ExecutionID),
		State:                 string(view.State),
		PinnedAgentVersionRef: view.AgentVersionRef,
		Result:                result,
		OutcomeCertainty:      view.OutcomeCertainty,
	}, nil
}

// DispatchOne leases and dispatches at most one outbox record. Repeated claims
// use the same assignment identity, so the Harness deduplicates lost responses.
func (s *Service) DispatchOne(ctx context.Context) (bool, error) {
	if s.dispatcher == nil {
		return false, errors.New("execution dispatcher is not configured")
	}
	claim, err := s.store.Claim(ctx, s.lease)
	if err != nil {
		if errors.Is(err, persistence.ErrNoDispatch) {
			return false, nil
		}
		return false, fmt.Errorf("claim dispatch: %w", err)
	}
	receipt, err := s.dispatcher.Dispatch(ctx, claim.Assignment)
	if err != nil {
		if releaseErr := s.store.Release(ctx, claim, err.Error()); releaseErr != nil {
			return true, fmt.Errorf("dispatch failed (%w), release lease: %w", err, releaseErr)
		}
		s.logger.WarnContext(ctx, "dispatch attempt failed; intent remains retryable",
			"execution_id", claim.ExecutionID, "dispatch_id", claim.DispatchID, "error", err)
		return true, nil
	}
	if err := validateReceipt(claim.Assignment, receipt); err != nil {
		if markErr := s.store.MarkUnknown(ctx, claim, err.Error()); markErr != nil {
			return true, fmt.Errorf("invalid harness receipt (%w), persist UNKNOWN: %w", err, markErr)
		}
		return true, nil
	}
	if err := s.store.Complete(ctx, claim, receipt); err != nil {
		return true, fmt.Errorf("commit harness receipt for %s: %w", claim.ExecutionID, err)
	}
	return true, nil
}

func validateReceipt(a execution.Assignment, r execution.Receipt) error {
	switch {
	case r.ProtocolVersion != a.ProtocolVersion:
		return errors.New("receipt protocol version does not match assignment")
	case r.ExecutionID != a.ExecutionID:
		return errors.New("receipt execution ID does not match assignment")
	case r.AttemptID != a.AttemptID:
		return errors.New("receipt attempt ID does not match assignment")
	case r.FencingEpoch != a.FencingEpoch:
		return errors.New("receipt fencing epoch does not match assignment")
	case r.DispatchID != a.DispatchID:
		return errors.New("receipt dispatch ID does not match assignment")
	case r.OperationID != a.OperationID:
		return errors.New("receipt operation ID does not match assignment")
	case r.State != execution.StateSucceeded:
		return fmt.Errorf("receipt state %q is not a successful outcome", r.State)
	case r.Result == nil:
		return errors.New("successful receipt has no result")
	case r.Result["value"] != a.Input["query"]:
		return errors.New("lookup receipt result does not match the admitted query")
	default:
		return nil
	}
}

func newID(prefix string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return prefix + hex.EncodeToString(b[:]), nil
}

func newExecutionID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	// Substrate actor names hex-encode the execution ID after a seven-byte
	// prefix; keeping the ID to 28 bytes fits Kubernetes' 63-byte DNS limit.
	return "run-" + hex.EncodeToString(b[:]), nil
}
