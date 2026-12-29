// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"strings"
	"testing"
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
