// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package admission

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/robotelos/robotelos/api/robotelos/execution"
)

const LookupAgentVersion = "builtin.lookup.v1"

var ErrRejected = errors.New("execution request rejected")

// LookupAssignment validates and pins the first deterministic, side-effect-free
// operation supported by this slice.
func LookupAssignment(agentVersion string, input map[string]any, executionID execution.ExecutionID, attemptID execution.AttemptID, dispatchID execution.DispatchID) (execution.Assignment, []byte, error) {
	if agentVersion != LookupAgentVersion {
		return execution.Assignment{}, nil, fmt.Errorf("%w: unsupported agent version %q", ErrRejected, agentVersion)
	}
	query, ok := input["query"].(string)
	if !ok || strings.TrimSpace(query) == "" {
		return execution.Assignment{}, nil, fmt.Errorf("%w: input.query must be a non-empty string", ErrRejected)
	}
	if len(input) != 1 {
		return execution.Assignment{}, nil, fmt.Errorf("%w: lookup input supports only the query field", ErrRejected)
	}
	canonical, err := json.Marshal(input)
	if err != nil {
		return execution.Assignment{}, nil, fmt.Errorf("%w: encode input: %w", ErrRejected, err)
	}
	versioned := append([]byte(agentVersion+"\x00"), canonical...)
	hash := sha256.Sum256(versioned)
	assignment := execution.Assignment{
		ProtocolVersion: execution.ProtocolVersion,
		ExecutionID:     executionID,
		AttemptID:       attemptID,
		FencingEpoch:    1,
		DispatchID:      dispatchID,
		PlanRef:         "lookup-plan-v1",
		OperationID:     "lookup",
		Input:           map[string]any{"query": query},
	}
	if err := assignment.Validate(); err != nil {
		return execution.Assignment{}, nil, err
	}
	return assignment, hash[:], nil
}
