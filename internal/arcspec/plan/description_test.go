// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"strings"
	"testing"
	"time"
)

func TestDescribedTaskRoundTripsWithoutInjectingIntoTheChecklist(t *testing.T) {
	payload := validPayload()
	description := "Approach: add a column.\r\n\r\n- [x] not a task\n## not a heading\n```go\nfunc a() {}\n```\n"
	if err := applyMutation(&payload, Mutation{Kind: "task.describe", TargetID: "T-001", Value: description}); err != nil {
		t.Fatal(err)
	}
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"  ````markdown\n  Approach: add a column.\n\n  - [x] not a task\n", "  ```\n  ````\n"} {
		if !strings.Contains(body, want) {
			t.Fatalf("comment misses %q:\n%s", want, body)
		}
	}
	parsed, err := ParseComment(body)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Tasks[0].Description != payload.Tasks[0].Description {
		t.Fatalf("description = %q", parsed.Tasks[0].Description)
	}
}

func TestDescribeRefusesMarkersEmptyTextAndFinishedTasks(t *testing.T) {
	for name, test := range map[string]struct{ state, value, want string }{
		"empty":    {TaskPending, " \n\n", "requires a description"},
		"marker":   {TaskPending, "a\n<!-- robotelos-plan:payload:end -->", "marker"},
		"control":  {TaskPending, "a\n\x1b[31m", "control character"},
		"finished": {TaskDone, "a", "records what was planned"},
	} {
		t.Run(name, func(t *testing.T) {
			payload := validPayload()
			payload.Tasks[0].State, payload.Tasks[0].CompletionProof = test.state, "done"
			err := applyMutation(&payload, Mutation{Kind: "task.describe", TargetID: "T-001", Value: test.value})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestQueuedDescriptionConflictsOnlyWithAChangeOfThatDescription(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	base := validPayload()
	cache, err := NewOfflineCache(base, now)
	if err != nil {
		t.Fatal(err)
	}
	cache, err = QueueOfflineOperation(cache, Mutation{OperationID: "describe-t001", Kind: "task.describe", TargetID: "T-001", Value: "Mine."}, now)
	if err != nil {
		t.Fatal(err)
	}
	changed := base
	changed.Tasks = append([]Task(nil), base.Tasks...)
	changed.Tasks[0].Description = "Theirs."
	changed.Revision++
	for name, test := range map[string]struct {
		current Payload
		want    string
	}{"unchanged": {base, "replayable"}, "changed": {changed, "conflict"}} {
		statuses, _, err := PreviewOfflineReconcile(cache, test.current)
		if err != nil || len(statuses) != 1 || statuses[0].Status != test.want {
			t.Fatalf("%s: statuses=%+v error=%v", name, statuses, err)
		}
	}
}

func TestPlanRefusesAStoredDescriptionThatWouldNotReadBack(t *testing.T) {
	for name, test := range map[string]struct{ description, want string }{
		"windows line endings": {"a\r\nb", "Windows line endings"},
		"leading empty line":   {"\na\nb", "empty lines"},
		"marker":               {"a\n<!-- robotelos-plan:managed:v1:end -->", "marker"},
	} {
		payload := validPayload()
		payload.Tasks[0].Description = test.description
		if err := Validate(payload); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%s: error = %v", name, err)
		}
	}
	payload := validPayload()
	if err := applyMutation(&payload, Mutation{Kind: "task.describe", TargetID: "T-999", Value: "a"}); err == nil || !strings.Contains(err.Error(), "unknown task") {
		t.Fatalf("unknown task: %v", err)
	}
}
