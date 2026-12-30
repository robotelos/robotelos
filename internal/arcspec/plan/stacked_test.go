// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"strings"
	"testing"
)

func TestStackedTaskStartsOnAStartedDependencyAndFinishesAfterIt(t *testing.T) {
	payload := validPayload()
	payload.Tasks = append(payload.Tasks, Task{ID: "T-002", Title: "Stacked task", State: TaskPending, DependsOn: []string{"T-001"}, AcceptanceIDs: []string{"AC-01"}})
	payload.Acceptance[0].TaskIDs = []string{"T-001", "T-002"}
	step := func(id, state, note string) error {
		if err := applyMutation(&payload, Mutation{Kind: "task.state", TargetID: id, State: state, Value: note}); err != nil {
			return err
		}
		return Validate(payload) // as Render does before the comment is written
	}
	must := func(id, state, note string) {
		t.Helper()
		if err := step(id, state, note); err != nil {
			t.Fatalf("%s -> %s: %v", id, state, err)
		}
	}
	refuse := func(id, state, note, want string) {
		t.Helper()
		before := payload.Tasks[1].State
		if err := step(id, state, note); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s -> %s: error = %v, want %q", id, state, err, want)
		}
		payload.Tasks[1].State = before
	}

	refuse("T-002", TaskInProgress, "", "in progress or done")
	must("T-001", TaskInProgress, "")
	must("T-002", TaskInProgress, "")
	view, err := BuildNextView(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.ReadyTasks) != 2 || len(view.WaitingTasks) != 0 {
		t.Fatalf("ready=%+v waiting=%+v", view.ReadyTasks, view.WaitingTasks)
	}
	refuse("T-002", TaskDone, "built", "cannot be done before dependency T-001 is done")
	// The task below may get blocked after the stacked work started.
	must("T-001", TaskBlocked, "waiting for review")
	if err := Validate(payload); err != nil {
		t.Fatal(err)
	}
	must("T-001", TaskInProgress, "")
	must("T-001", TaskDone, "merged")
	must("T-002", TaskDone, "merged")
}
