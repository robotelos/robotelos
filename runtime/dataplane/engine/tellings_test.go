// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A thing that tells needs a time to tell at.
func TestAThingThatTellsNeedsAStart(t *testing.T) {
	_, err := taskplanner.NewRegistry(taskplanner.CapabilityDef{
		ID: "note.keep", Version: "1", Description: "Keeps a note.", Kind: taskplanner.KindAction, RetrySafe: true, Approval: taskplanner.AskNever,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		Outputs:     []string{"status", "note_id"}, Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"},
		Makes: &taskplanner.Thing{Type: "note", ID: "note_id", Tells: true},
	})
	if err == nil || !strings.Contains(err.Error(), "needs a start") {
		t.Errorf("a thing that tells without a start is registered: %v", err)
	}
}
