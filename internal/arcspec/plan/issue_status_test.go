// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"strings"
	"testing"
)

const statusScope = "## Work\n- [ ] First: build\n- [ ] Second: test\n  - [ ] Nested\n\nText - [ ] in a line"

func statusPayload() Payload {
	payload := validPayload()
	payload.IssueDigest = IssueBodyDigest(statusScope)
	return payload
}

func TestPublishStatusShowsThePlanAndKeepsTheScopeDigest(t *testing.T) {
	payload := statusPayload()
	first, err := PublishStatus(statusScope, payload, "https://example.test/plan", []string{"Second", "Nested"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"**Acceptance criteria: 0 of 1 met**", "- [ ] **AC-01** ", "_(not verified)_", "(https://example.test/plan)",
		"- [ ] First: build\n- [x] Second: test\n  - [x] Nested\n\nText - [ ] in a line",
	} {
		if !strings.Contains(first, want) {
			t.Errorf("missing %q in:\n%s", want, first)
		}
	}
	if !HasStatus(first) || HasStatus(statusScope) || IssueBodyDigest(first) != payload.IssueDigest {
		t.Error("the status block changed the scope digest or was not recognized")
	}
	payload.Tasks[0].State = TaskDone
	payload.Tasks[0].CompletionProof = "commit"
	second, err := PublishStatus(first, payload, "https://example.test/plan", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(second, statusBegin) != 1 || !strings.Contains(second, "**Tasks: 1 of 1 done**\n\n- [x] **T-001** ") || !strings.Contains(second, "- [x] Second: test") {
		t.Errorf("second publish:\n%s", second)
	}
}

func TestPublishStatusRejectsUnclearItemsChangedScopeAndDamagedBlocks(t *testing.T) {
	payload := statusPayload()
	published, err := PublishStatus(statusScope, payload, "https://example.test/plan", nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		body string
		done []string
		want string
	}{
		"unknown item":  {statusScope, []string{"Third"}, "no check list item"},
		"plain text":    {statusScope, []string{"in a line"}, "no check list item"},
		"empty item":    {statusScope, []string{" "}, "needs a text"},
		"repeated item": {statusScope + "\n- [ ] First: again", []string{"First"}, "more than one"},
		"changed scope": {statusScope + "\nmore", nil, "scope changed"},
		"moved block":   {"intro\n" + published, nil, "damaged"},
		"missing end":   {strings.Replace(published, statusEnd, "", 1), nil, "damaged"},
		"second block":  {published + "\n" + statusBegin, nil, "damaged"},
	} {
		if _, err := PublishStatus(test.body, payload, "u", test.done); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: error = %v, want %q", name, err, test.want)
		}
	}
}

func TestIssueBodyDigestSeesEveryTextOutsideTheLeadingStatusBlock(t *testing.T) {
	block := statusBegin + "\nx\n" + statusEnd + "\n\n"
	if IssueBodyDigest("scope") != IssueBodyDigest(block+"scope") {
		t.Error("the leading status block changes the digest")
	}
	for _, body := range []string{"scope" + block, block + block + "scope", "- [ ] scope", "[x] scope"} {
		if IssueBodyDigest(body) == IssueBodyDigest("scope") {
			t.Errorf("hidden scope change: %q", body)
		}
	}
	if IssueBodyDigest("- [x] a") != IssueBodyDigest("- [ ] a") {
		t.Error("a check mark changes the digest")
	}
}

func TestTaskAddMapsCriteriaAndMakesPassedOnesStale(t *testing.T) {
	payload := validPayload()
	payload.Checkpoint = Checkpoint{Commit: strings.Repeat("d", 40), ObservedAt: "2026-12-19T12:00:00Z"}
	payload.Acceptance[0].Checks = []string{"check"}
	payload.Evidence = []Evidence{{ID: "E-01", Kind: "test", Reference: "run", Result: "passed", CheckID: "check", AcceptanceIDs: []string{"AC-01"}, CodeRevision: payload.Checkpoint.Commit, ObservedAt: "2026-12-19T12:00:00Z"}}
	payload.Acceptance[0].State, payload.Acceptance[0].EvidenceIDs = CriterionPassed, []string{"E-01"}
	added := &Task{ID: "T-002", Title: "More", AcceptanceIDs: []string{"AC-01"}, DependsOn: []string{"T-001"}}
	if err := applyMutation(&payload, Mutation{Kind: "task.add", TargetID: "T-002", Task: added}); err != nil {
		t.Fatal(err)
	}
	if payload.Tasks[1].State != TaskPending || payload.Acceptance[0].State != CriterionStale || strings.Join(payload.Acceptance[0].TaskIDs, " ") != "T-001 T-002" {
		t.Errorf("task %+v, criterion %+v", payload.Tasks[1], payload.Acceptance[0])
	}
	for name, task := range map[string]*Task{
		"no task":           nil,
		"existing ID":       {ID: "T-002", Title: "x", AcceptanceIDs: []string{"AC-01"}},
		"no criterion":      {ID: "T-003", Title: "x"},
		"unknown criterion": {ID: "T-003", Title: "x", AcceptanceIDs: []string{"AC-99"}},
		"already done":      {ID: "T-003", Title: "x", State: TaskDone, CompletionProof: "x", AcceptanceIDs: []string{"AC-01"}},
	} {
		copied, err := clonePayload(payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := applyMutation(&copied, Mutation{Kind: "task.add", Task: task}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestPublishStatusKeepsTextThatAPersonWroteInTheBlock(t *testing.T) {
	payload := statusPayload()
	published, err := PublishStatus(statusScope, payload, "u", nil)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(published, "**Tasks:", "Please wait for legal.\n\n**Tasks:", 1)
	if _, err := PublishStatus(edited, payload, "u", nil); err == nil || !strings.Contains(err.Error(), "someone edited") {
		t.Fatalf("edited block error = %v", err)
	}
	if IssueBodyDigest(edited) != payload.IssueDigest {
		t.Error("a note in the block made the plan stale")
	}
	clicked := strings.Replace(published, "- [ ] **T-001**", "- [x] **T-001**", 1)
	if got, err := PublishStatus(clicked, payload, "u", nil); err != nil || clicked == published || got != published {
		t.Errorf("a clicked check mark was not reset: %v", err)
	}
	seal := published[strings.Index(published, statusSeal):strings.Index(published, statusEnd)]
	if got, err := PublishStatus(strings.Replace(published, seal, "", 1), payload, "u", nil); err != nil || got != published {
		t.Errorf("a block without a digest was not replaced: %v", err)
	}
}
