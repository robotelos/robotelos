// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

type planBodyStore interface {
	readIssue(context.Context, string, int) (backlogIssue, error)
	patchIssueBody(context.Context, string, int, string) error
}

// planStores reaches the plan comment and the body of the same issue.
type planStores struct {
	plan plan.Store
	body planBodyStore
}

func newLivePlanStores() planStores {
	return planStores{plan: plan.NewGHStore(), body: newGHBacklogIssueStore()}
}

type planTarget struct {
	repository string
	issue      int
}

func (target *planTarget) addFlags(command *cobra.Command) {
	command.Flags().StringVar(&target.repository, "repo", "", "explicit GitHub repository in owner/name form")
	command.Flags().IntVar(&target.issue, "issue", 0, "issue or sub-issue that holds the plan")
}

type planPublishResult struct {
	URL      string `json:"url"`
	Revision int    `json:"revision"`
	Status   string `json:"status"`
	Body     string `json:"body,omitempty"`
}

type planTaskResult struct {
	Task            string `json:"task"`
	State           string `json:"state"`
	Revision        int    `json:"revision"`
	CommentURL      string `json:"commentUrl"`
	StatusPublished bool   `json:"statusPublished"`
}

func newPlanTaskCommand(newStores func() planStores, clock func() time.Time) *cobra.Command {
	command := &cobra.Command{
		Use:   "task",
		Short: "Start, finish, block or add a task of an issue plan",
		Long:  "Change one task in the plan of an issue or sub-issue. The command reads the current plan, writes one revision-checked change, and refreshes the status block in the issue body if the issue has one.",
	}
	stateCommand := func(use, short, state, noteFlag, noteUsage string) *cobra.Command {
		var target planTarget
		var taskID, note string
		child := &cobra.Command{Use: use, Short: short, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			if taskID == "" || (noteFlag != "" && strings.TrimSpace(note) == "") {
				return errors.New("--task" + map[bool]string{true: " and --" + noteFlag + " are", false: " is"}[noteFlag != ""] + " required")
			}
			return runPlanTask(cmd, newStores(), target, clock, use, func(plan.Payload) (plan.Mutation, error) {
				return plan.Mutation{Kind: "task.state", TargetID: taskID, State: state, Value: note}, nil
			})
		}}
		target.addFlags(child)
		child.Flags().StringVar(&taskID, "task", "", "task ID in the plan, such as T-003")
		if noteFlag != "" {
			child.Flags().StringVar(&note, noteFlag, "", noteUsage)
		}
		return child
	}
	command.AddCommand(stateCommand("start", "Mark a task as in progress", plan.TaskInProgress, "", ""))
	command.AddCommand(stateCommand("done", "Mark a task as done with its proof", plan.TaskDone, "proof", "what shows that the task is done, such as a commit and its tests"))
	command.AddCommand(stateCommand("block", "Mark a task as blocked", plan.TaskBlocked, "reason", "what blocks the task"))
	command.AddCommand(newPlanTaskAddCommand(newStores, clock))
	command.AddCommand(newPlanTaskDescribeCommand(newStores, clock))
	return command
}

func newPlanTaskAddCommand(newStores func() planStores, clock func() time.Time) *cobra.Command {
	var target planTarget
	var task plan.Task
	var descriptionFile string
	command := &cobra.Command{Use: "add", Short: "Add a pending task to the plan", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if strings.TrimSpace(task.Title) == "" || len(task.AcceptanceIDs) == 0 {
			return errors.New("--title and at least one --acceptance are required")
		}
		if descriptionFile != "" {
			if task.Description != "" {
				return errors.New("use either --description or --description-file")
			}
			description, err := readDescription(descriptionFile, cmd.InOrStdin())
			if err != nil {
				return err
			}
			task.Description = description
		}
		task.Description = plan.NormalizeDescription(task.Description)
		return runPlanTask(cmd, newStores(), target, clock, "add", func(payload plan.Payload) (plan.Mutation, error) {
			added := task
			if added.ID == "" {
				// A retry after an unclear write must not add the task twice.
				for _, existing := range payload.Tasks {
					if existing.Title == added.Title && existing.State != plan.TaskCancelled {
						return plan.Mutation{}, fmt.Errorf("%s already has this title, perhaps from an earlier try; use --task with a new ID to add another one", existing.ID)
					}
				}
				added.ID = nextTaskID(payload)
			}
			return plan.Mutation{Kind: "task.add", TargetID: added.ID, Task: &added}, nil
		})
	}}
	target.addFlags(command)
	command.Flags().StringVar(&task.ID, "task", "", "task ID; the next free T-NNN when omitted")
	command.Flags().StringVar(&task.Title, "title", "", "short task title")
	command.Flags().StringVar(&task.Description, "description", "", "approach, affected files and interfaces, tests")
	command.Flags().StringVar(&descriptionFile, "description-file", "", "Markdown file with the description, or - for stdin")
	command.Flags().StringSliceVar(&task.AcceptanceIDs, "acceptance", nil, "acceptance criterion that the task contributes to (repeatable)")
	command.Flags().StringSliceVar(&task.DependsOn, "depends-on", nil, "task that must be done first (repeatable)")
	return command
}

func newPlanTaskDescribeCommand(newStores func() planStores, clock func() time.Time) *cobra.Command {
	var target planTarget
	var taskID, file string
	command := &cobra.Command{
		Use:   "describe",
		Short: "Replace the implementation detail of a task",
		Long:  "Replace the description of an open task with the Markdown from --file: approach, affected files and interfaces, tests. Keep it outside the repository. The plan comment of one issue holds at most 63 KiB.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if taskID == "" || file == "" {
				return errors.New("--task and --file are required")
			}
			description, err := readDescription(file, cmd.InOrStdin())
			if err != nil {
				return err
			}
			return runPlanTask(cmd, newStores(), target, clock, "describe", func(plan.Payload) (plan.Mutation, error) {
				return plan.Mutation{Kind: "task.describe", TargetID: taskID, Value: description}, nil
			})
		},
	}
	target.addFlags(command)
	command.Flags().StringVar(&taskID, "task", "", "task ID in the plan, such as T-003")
	command.Flags().StringVar(&file, "file", "", "Markdown file with the description, or - for stdin")
	return command
}

func readDescription(path string, stdin io.Reader) (description string, retErr error) {
	input := stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("open description: %w", err)
		}
		defer func() {
			if err := file.Close(); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("close description: %w", err))
			}
		}()
		input = file
	}
	data, err := io.ReadAll(io.LimitReader(input, plan.MaxCommentBytes+1))
	if err != nil {
		return "", fmt.Errorf("read description: %w", err)
	}
	if len(data) > plan.MaxCommentBytes {
		return "", fmt.Errorf("description is larger than the plan comment can hold (%d bytes)", plan.MaxCommentBytes)
	}
	return plan.NormalizeDescription(string(data)), nil
}

func nextTaskID(payload plan.Payload) string {
	highest := 0
	for _, task := range payload.Tasks {
		if digits, found := strings.CutPrefix(task.ID, "T-"); found {
			if number, err := strconv.Atoi(digits); err == nil {
				highest = max(highest, number)
			}
		}
	}
	return fmt.Sprintf("T-%03d", highest+1)
}

func runPlanTask(cmd *cobra.Command, stores planStores, target planTarget, clock func() time.Time, verb string, build func(plan.Payload) (plan.Mutation, error)) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Minute)
	defer cancel()
	payload, _, err := readCurrentPlan(ctx, stores.plan, target)
	if err != nil {
		return err
	}
	digest, err := plan.PayloadDigest(payload)
	if err != nil {
		return err
	}
	mutation, err := build(payload)
	if err != nil {
		return err
	}
	mutation.OperationID = fmt.Sprintf("%s-%s-r%d", verb, mutation.TargetID, payload.Revision)
	mutation.ReceiptEpoch = &payload.ReceiptEpoch
	updated, err := plan.UpdateCanonical(ctx, stores.plan, target.repository, target.issue, payload.Revision, digest, mutation, clock().UTC())
	if err != nil {
		return err
	}
	result := planTaskResult{Task: mutation.TargetID, Revision: updated.Payload.Revision, CommentURL: updated.Comment.URL}
	for _, task := range updated.Payload.Tasks {
		if task.ID == mutation.TargetID {
			result.State = task.State
		}
	}
	issue, publishErr := stores.body.readIssue(ctx, target.repository, target.issue)
	if publishErr == nil && plan.HasStatus(issue.Body) {
		_, publishErr = publishPlanStatus(ctx, stores, target, nil, false)
		result.StatusPublished = publishErr == nil
	}
	if err := writeJSON(cmd.OutOrStdout(), result); err != nil {
		return err
	}
	if publishErr != nil {
		cmd.SilenceUsage = true
		return fmt.Errorf("the plan is saved, but the status in the issue body is not refreshed; run plan publish: %w", publishErr)
	}
	return nil
}

func newPlanPublishCommand(newStores func() planStores) *cobra.Command {
	var target planTarget
	var done []string
	var dryRun bool
	command := &cobra.Command{
		Use:   "publish",
		Short: "Show the plan status with check marks at the top of the issue",
		Long:  "Write a generated status block with all acceptance criteria and tasks to the start of the issue body. Use --done to tick a check list item that the issue text already has. The scope of the issue stays unchanged.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Minute)
			defer cancel()
			result, err := publishPlanStatus(ctx, newStores(), target, done, dryRun)
			if err != nil {
				return err
			}
			return writeJSON(cmd.OutOrStdout(), result)
		},
	}
	target.addFlags(command)
	command.Flags().StringArrayVar(&done, "done", nil, "start of the text of a check list item to tick (repeatable)")
	command.Flags().BoolVar(&dryRun, "dry-run", false, "show the new issue body without writing")
	return command
}

func readCurrentPlan(ctx context.Context, store plan.Store, target planTarget) (plan.Payload, plan.GitHubComment, error) {
	if !validBacklogRepository(target.repository) || target.issue < 1 {
		return plan.Payload{}, plan.GitHubComment{}, errors.New("--repo and a positive --issue are required")
	}
	comments, err := store.ListIssueComments(ctx, target.repository, target.issue)
	if err != nil {
		return plan.Payload{}, plan.GitHubComment{}, err
	}
	comment, err := plan.FindCanonical(comments)
	if err != nil {
		return plan.Payload{}, plan.GitHubComment{}, err
	}
	if comment == nil {
		return plan.Payload{}, plan.GitHubComment{}, errors.New("the issue has no managed plan; create one with plan init")
	}
	payload, err := plan.ParseComment(comment.Body)
	if err != nil {
		return plan.Payload{}, plan.GitHubComment{}, err
	}
	if !strings.EqualFold(payload.Repository, target.repository) || payload.IssueNumber != target.issue {
		return plan.Payload{}, plan.GitHubComment{}, errors.New("managed plan belongs to a different repository or issue")
	}
	return payload, *comment, nil
}

func publishPlanStatus(ctx context.Context, stores planStores, target planTarget, done []string, dryRun bool) (planPublishResult, error) {
	payload, comment, err := readCurrentPlan(ctx, stores.plan, target)
	if err != nil {
		return planPublishResult{}, err
	}
	// Anyone can comment on a public issue, so publish only a plan of this user.
	user, err := stores.plan.AuthenticatedUser(ctx)
	if err != nil {
		return planPublishResult{}, err
	}
	if comment.Author != user {
		return planPublishResult{}, fmt.Errorf("the plan comment belongs to %q, not to the authenticated user %q", comment.Author, user)
	}
	// GitHub has no conditional issue update, so read the body last before the write.
	before, err := stores.body.readIssue(ctx, target.repository, target.issue)
	if err != nil {
		return planPublishResult{}, err
	}
	if !matchesIssueIdentity(before, target.repository, target.issue) {
		return planPublishResult{}, errors.New("GitHub response did not identify the requested issue")
	}
	body, err := plan.PublishStatus(before.Body, payload, comment.URL, done)
	if err != nil {
		return planPublishResult{}, err
	}
	result := planPublishResult{URL: before.URL, Revision: payload.Revision, Status: "unchanged"}
	if dryRun {
		result.Status, result.Body = "preview", body
		return result, nil
	}
	if body == before.Body {
		return result, nil
	}
	patchErr := stores.body.patchIssueBody(ctx, target.repository, target.issue, body)
	after, readErr := stores.body.readIssue(ctx, target.repository, target.issue)
	if readErr != nil || after.ID != before.ID || after.Body != body {
		return planPublishResult{}, errors.Join(errors.New("status update was not verified; preview the issue before retrying"), patchErr, readErr)
	}
	result.Status = "published"
	return result, nil
}
