// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package execution

import "testing"

func TestAssignmentValidate(t *testing.T) {
	tests := []struct {
		name       string
		assignment Assignment
		wantErr    bool
	}{
		{"valid", Assignment{ProtocolVersion: ProtocolVersion, ExecutionID: "run-1", AttemptID: "attempt-1", DispatchID: "dispatch-1", PlanRef: "plan-v1", OperationID: "lookup", FencingEpoch: 1}, false},
		{"unsupported version", Assignment{ProtocolVersion: "v2", ExecutionID: "run-1", AttemptID: "a", DispatchID: "d", PlanRef: "p", OperationID: "op", FencingEpoch: 1}, true},
		{"missing identity", Assignment{ProtocolVersion: ProtocolVersion, ExecutionID: "run-1"}, true},
		{"zero epoch", Assignment{ProtocolVersion: ProtocolVersion, ExecutionID: "run-1", AttemptID: "a", DispatchID: "d", PlanRef: "p", OperationID: "op"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.assignment.Validate(); (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
