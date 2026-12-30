// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"fmt"
	"slices"
)

// NextTask is actionable plan work with its acceptance checks.
type NextTask struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	State          string   `json:"state"`
	AcceptanceIDs  []string `json:"acceptanceIds,omitempty"`
	ExpectedChecks []string `json:"expectedChecks,omitempty"`
}

type WaitingTask struct {
	ID         string              `json:"id"`
	Title      string              `json:"title"`
	WaitingFor []WaitingDependency `json:"waitingFor"`
}

type WaitingDependency struct {
	TaskID string `json:"taskId"`
	State  string `json:"state"`
}

type AcceptanceWork struct {
	ID                         string   `json:"id"`
	State                      string   `json:"state"`
	OutstandingChecks          []string `json:"outstandingChecks"`
	VerificationMethodMissing  bool     `json:"verificationMethodMissing"`
	WaiverAuthorizationPending bool     `json:"waiverAuthorizationPending"`
	Rationale                  string   `json:"rationale,omitempty"`
}

// NextView is a read-only summary for an agent resuming work from a canonical
// plan. It deliberately keeps task readiness separate from acceptance status.
type NextView struct {
	Repository          string           `json:"repository"`
	IssueNumber         int              `json:"issueNumber"`
	Revision            int              `json:"revision"`
	ReceiptEpoch        int              `json:"receiptEpoch"`
	PayloadDigest       string           `json:"payloadDigest"`
	CommentURL          string           `json:"commentUrl,omitempty"`
	Checkpoint          Checkpoint       `json:"checkpoint"`
	Ready               bool             `json:"ready"`
	ReadyTasks          []NextTask       `json:"readyTasks"`
	WaitingTasks        []WaitingTask    `json:"waitingTasks"`
	RemainingAcceptance []string         `json:"remainingAcceptance"`
	OpenAcceptance      []AcceptanceWork `json:"openAcceptance"`
	UncoveredAcceptance []string         `json:"uncoveredAcceptance"`
	Blockers            []string         `json:"blockers"`
	OpenDecisions       []Decision       `json:"openDecisions"`
}

// BuildNextView validates the canonical plan and returns ready work in a
// stable topological order, along with acceptance gaps and unresolved context.
func BuildNextView(payload Payload) (NextView, error) {
	if err := Validate(payload); err != nil {
		return NextView{}, fmt.Errorf("validate canonical plan: %w", err)
	}
	digest, err := PayloadDigest(payload)
	if err != nil {
		return NextView{}, err
	}
	view := NextView{
		Repository: payload.Repository, IssueNumber: payload.IssueNumber, Revision: payload.Revision, ReceiptEpoch: payload.ReceiptEpoch, PayloadDigest: digest, Checkpoint: payload.Checkpoint,
		ReadyTasks: make([]NextTask, 0), RemainingAcceptance: make([]string, 0),
		WaitingTasks: make([]WaitingTask, 0), OpenAcceptance: make([]AcceptanceWork, 0), UncoveredAcceptance: make([]string, 0), Blockers: append([]string{}, payload.Blockers...),
		OpenDecisions: make([]Decision, 0),
	}
	tasks := make(map[string]Task, len(payload.Tasks))
	for _, task := range payload.Tasks {
		tasks[task.ID] = task
	}
	ordered, err := topologicalTasks(payload.Tasks, tasks)
	if err != nil {
		return NextView{}, err
	}
	acceptanceWork := make(map[string]AcceptanceWork, len(payload.Acceptance))
	for _, criterion := range payload.Acceptance {
		work := buildAcceptanceWork(payload, criterion)
		acceptanceWork[criterion.ID] = work
		if criterion.State != CriterionPassed || len(work.OutstandingChecks) > 0 {
			view.RemainingAcceptance = append(view.RemainingAcceptance, criterion.ID)
			view.OpenAcceptance = append(view.OpenAcceptance, work)
		}
		if len(criterion.TaskIDs) == 0 {
			view.UncoveredAcceptance = append(view.UncoveredAcceptance, criterion.ID)
		}
	}
	for _, task := range ordered {
		if task.State == TaskBlocked || task.State == TaskCancelled {
			for _, blocker := range task.Blockers {
				view.Blockers = append(view.Blockers, task.ID+" ("+task.State+"): "+blocker)
			}
		}
		if task.State != TaskPending && task.State != TaskInProgress {
			continue
		}
		pendingDependencies := make([]WaitingDependency, 0)
		for _, dependencyID := range task.DependsOn {
			if tasks[dependencyID].State != TaskDone {
				pendingDependencies = append(pendingDependencies, WaitingDependency{TaskID: dependencyID, State: tasks[dependencyID].State})
			}
		}
		if len(pendingDependencies) > 0 && task.State == TaskPending {
			view.WaitingTasks = append(view.WaitingTasks, WaitingTask{ID: task.ID, Title: task.Title, WaitingFor: pendingDependencies})
			continue
		}
		checks := make([]string, 0)
		seenChecks := make(map[string]bool)
		for _, acceptanceID := range task.AcceptanceIDs {
			for _, check := range acceptanceWork[acceptanceID].OutstandingChecks {
				if !seenChecks[check] {
					seenChecks[check] = true
					checks = append(checks, check)
				}
			}
		}
		view.ReadyTasks = append(view.ReadyTasks, NextTask{
			ID: task.ID, Title: task.Title, State: task.State,
			AcceptanceIDs: append([]string(nil), task.AcceptanceIDs...), ExpectedChecks: checks,
		})
	}
	for _, decision := range payload.OpenDecisions {
		if decision.State != "decided" {
			view.OpenDecisions = append(view.OpenDecisions, decision)
		}
	}
	view.Ready = len(view.RemainingAcceptance) == 0 && len(view.UncoveredAcceptance) == 0 &&
		len(view.Blockers) == 0 && !slices.ContainsFunc(payload.Tasks, func(task Task) bool {
		return task.State != TaskDone
	})
	return view, nil
}

func buildAcceptanceWork(payload Payload, criterion Criterion) AcceptanceWork {
	work := AcceptanceWork{ID: criterion.ID, State: criterion.State, Rationale: criterion.Rationale}
	if criterion.State == CriterionNotApplicable {
		work.WaiverAuthorizationPending = true
		return work
	}
	passedChecks := make(map[string]bool)
	if isCommitID(payload.Checkpoint.Commit) {
		for _, evidenceID := range criterion.EvidenceIDs {
			for _, item := range payload.Evidence {
				if item.ID == evidenceID && item.Result == "passed" && item.CodeRevision == payload.Checkpoint.Commit && contains(item.AcceptanceIDs, criterion.ID) {
					passedChecks[item.CheckID] = true
				}
			}
		}
	}
	work.OutstandingChecks = make([]string, 0)
	for _, check := range criterion.Checks {
		if !passedChecks[check] {
			work.OutstandingChecks = append(work.OutstandingChecks, check)
		}
	}
	work.VerificationMethodMissing = len(criterion.Checks) == 0
	return work
}

func topologicalTasks(source []Task, tasks map[string]Task) ([]Task, error) {
	state := make(map[string]uint8, len(tasks))
	ordered := make([]Task, 0, len(source))
	var visit func(string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("task dependency cycle includes %s", id)
		case 2:
			return nil
		}
		task, ok := tasks[id]
		if !ok {
			return fmt.Errorf("task dependency references unknown task %s", id)
		}
		state[id] = 1
		for _, dependencyID := range task.DependsOn {
			if err := visit(dependencyID); err != nil {
				return err
			}
		}
		state[id] = 2
		ordered = append(ordered, task)
		return nil
	}
	for _, task := range source {
		if err := visit(task.ID); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}
