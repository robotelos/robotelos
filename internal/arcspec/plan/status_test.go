// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildNextViewOrdersReadyTasksAndReportsAcceptanceWork(t *testing.T) {
	payload := validPayload()
	payload.Tasks = []Task{
		{ID: "T-003", Title: "Publish", State: TaskPending, DependsOn: []string{"T-002"}, AcceptanceIDs: []string{"AC-01"}},
		{ID: "T-002", Title: "Generate", State: TaskPending, DependsOn: []string{"T-001"}, AcceptanceIDs: []string{"AC-01"}},
		{ID: "T-001", Title: "Import", State: TaskDone, CompletionProof: "manifest checked", AcceptanceIDs: []string{"AC-01"}},
		{ID: "T-004", Title: "Blocked", State: TaskBlocked, Blockers: []string{"waiting for review"}, AcceptanceIDs: []string{"AC-01"}},
		{ID: "T-005", Title: "Cancelled", State: TaskCancelled, Blockers: []string{"owner deferred this task"}, AcceptanceIDs: []string{"AC-01"}},
		{ID: "T-006", Title: "Needs replanning", State: TaskPending, DependsOn: []string{"T-005"}, AcceptanceIDs: []string{"AC-01"}},
	}
	payload.Acceptance = []Criterion{
		{ID: "AC-01", Text: "Preserve the complete source.", IssueText: "Preserve the complete source.", State: CriterionNotVerified, TaskIDs: []string{"T-001", "T-002", "T-003", "T-004", "T-005", "T-006"}, Checks: []string{"verify-import", "site-build"}},
		{ID: "AC-02", Text: "Keep the legacy route.", IssueText: "Keep the legacy route.", State: CriterionFailed},
	}
	payload.Blockers = []string{"upstream fixture unavailable"}

	view, err := BuildNextView(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.ReadyTasks) != 1 || view.ReadyTasks[0].ID != "T-002" {
		t.Fatalf("ready tasks include work with unfinished dependencies: %+v", view.ReadyTasks)
	}
	if len(view.WaitingTasks) != 2 || view.WaitingTasks[0].ID != "T-003" || view.WaitingTasks[0].WaitingFor[0].TaskID != "T-002" || view.WaitingTasks[0].WaitingFor[0].State != TaskPending || view.WaitingTasks[1].ID != "T-006" || view.WaitingTasks[1].WaitingFor[0].State != TaskCancelled {
		t.Fatalf("waiting dependency was not reported: %+v", view.WaitingTasks)
	}
	if len(view.ReadyTasks[0].ExpectedChecks) != 2 || view.ReadyTasks[0].ExpectedChecks[0] != "verify-import" || view.ReadyTasks[0].ExpectedChecks[1] != "site-build" {
		t.Fatalf("expected checks = %v", view.ReadyTasks[0].ExpectedChecks)
	}
	if len(view.RemainingAcceptance) != 2 || view.RemainingAcceptance[0] != "AC-01" || view.RemainingAcceptance[1] != "AC-02" {
		t.Fatalf("remaining acceptance criteria = %v", view.RemainingAcceptance)
	}
	if len(view.OpenAcceptance) != 2 || len(view.OpenAcceptance[0].OutstandingChecks) != 2 || !view.OpenAcceptance[1].VerificationMethodMissing {
		t.Fatalf("open acceptance verification work = %+v", view.OpenAcceptance)
	}
	if len(view.UncoveredAcceptance) != 1 || view.UncoveredAcceptance[0] != "AC-02" {
		t.Fatalf("uncovered acceptance criteria = %v", view.UncoveredAcceptance)
	}
	if len(view.Blockers) != 3 || view.Blockers[0] != "upstream fixture unavailable" || view.Blockers[1] != "T-004 (blocked): waiting for review" || view.Blockers[2] != "T-005 (cancelled): owner deferred this task" {
		t.Fatalf("blockers = %v", view.Blockers)
	}
}

func TestBuildNextViewReportsChecksMissingAfterTaskCompletion(t *testing.T) {
	payload := validPayload()
	payload.Acceptance[0].Checks = []string{"verify-import", "site-build"}
	payload.Acceptance[0].State = CriterionNotVerified
	payload.Acceptance[0].EvidenceIDs = []string{"E-01"}
	payload.Checkpoint.Commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	payload.Checkpoint.ObservedAt = "2026-12-19T12:00:00Z"
	payload.Evidence = []Evidence{{ID: "E-01", Kind: "test", Reference: "CI run", Result: "passed", CheckID: "verify-import", AcceptanceIDs: []string{"AC-01"}, CodeRevision: payload.Checkpoint.Commit, ObservedAt: "2026-12-19T12:00:00Z"}}
	view, err := BuildNextView(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.RemainingAcceptance) != 1 || view.RemainingAcceptance[0] != "AC-01" || len(view.OpenAcceptance) != 1 || len(view.OpenAcceptance[0].OutstandingChecks) != 1 || view.OpenAcceptance[0].OutstandingChecks[0] != "site-build" {
		t.Fatalf("missing required check was hidden: %+v", view)
	}
	if len(view.ReadyTasks) != 1 || len(view.ReadyTasks[0].ExpectedChecks) != 1 || view.ReadyTasks[0].ExpectedChecks[0] != "site-build" {
		t.Fatalf("expected check is missing from actionable task: %+v", view.ReadyTasks)
	}
}

func TestBuildNextViewDoesNotCreditPassingEvidenceWithoutCodeRevision(t *testing.T) {
	payload := validPayload()
	payload.Evidence = []Evidence{{ID: "E-01", Kind: "test", Reference: "local run", Result: "passed", CheckID: "verify-import", AcceptanceIDs: []string{"AC-01"}, ObservedAt: "2026-12-19T12:00:00Z"}}
	payload.Acceptance[0].EvidenceIDs = []string{"E-01"}
	view, err := BuildNextView(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.OpenAcceptance) != 1 || len(view.OpenAcceptance[0].OutstandingChecks) != 1 || view.OpenAcceptance[0].OutstandingChecks[0] != "verify-import" {
		t.Fatalf("unbound evidence satisfied check without a code checkpoint: %+v", view.OpenAcceptance)
	}
}

func TestBuildNextViewKeepsNotApplicableWaiverOpen(t *testing.T) {
	payload := validPayload()
	payload.Acceptance[0].State = CriterionNotApplicable
	payload.Acceptance[0].Rationale = "This criterion is owned externally."
	view, err := BuildNextView(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.RemainingAcceptance) != 1 || view.RemainingAcceptance[0] != "AC-01" || len(view.OpenAcceptance) != 1 || !view.OpenAcceptance[0].WaiverAuthorizationPending || view.OpenAcceptance[0].Rationale == "" {
		t.Fatalf("not-applicable waiver was treated as closed: %+v", view)
	}
}

func TestBuildNextViewRejectsInvalidPlan(t *testing.T) {
	payload := validPayload()
	payload.Tasks[0].DependsOn = []string{"missing"}
	if _, err := BuildNextView(payload); err == nil {
		t.Fatal("invalid dependency was accepted")
	}
}

func TestBuildNextViewEmitsEmptyCollectionsAsArrays(t *testing.T) {
	view, err := BuildNextView(validPayload())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"blockers":[]`, `"openDecisions":[]`, `"waitingTasks":[]`} {
		if !strings.Contains(string(encoded), field) {
			t.Fatalf("JSON omitted empty array %s: %s", field, encoded)
		}
	}
}
