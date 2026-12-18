// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package admission

import (
	"bytes"
	"testing"

	"github.com/robotelos/robotelos/api/robotelos/execution"
)

func TestLookupAssignmentPinsBoundedOperationAndCanonicalHash(t *testing.T) {
	first, hash1, err := LookupAssignment(LookupAgentVersion,
		map[string]any{"query": "Robotelos"}, "run-1", "attempt-1", "dispatch-1")
	if err != nil {
		t.Fatal(err)
	}
	second, hash2, err := LookupAssignment(LookupAgentVersion,
		map[string]any{"query": "Robotelos"}, "run-2", "attempt-2", "dispatch-2")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(hash1, hash2) {
		t.Fatal("map key order changed the admitted request hash")
	}
	if first.OperationID != "lookup" || first.Input["query"] != "Robotelos" || len(first.Input) != 1 {
		t.Fatalf("assignment = %+v", first)
	}
	if second.ProtocolVersion != execution.ProtocolVersion {
		t.Fatalf("protocol version = %q", second.ProtocolVersion)
	}
}

func TestLookupAssignmentRejectsUnsupportedInput(t *testing.T) {
	for name, tc := range map[string]struct {
		version string
		input   map[string]any
	}{
		"agent version":    {version: "unreviewed", input: map[string]any{"query": "x"}},
		"missing query":    {version: LookupAgentVersion, input: map[string]any{}},
		"wrong query type": {version: LookupAgentVersion, input: map[string]any{"query": 42}},
		"blank query":      {version: LookupAgentVersion, input: map[string]any{"query": "  "}},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := LookupAssignment(tc.version, tc.input, "run-1", "attempt-1", "dispatch-1")
			if err == nil {
				t.Fatal("LookupAssignment accepted invalid input")
			}
		})
	}
}
