// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"fmt"
	"math"
	"strings"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/client/promptpatch"
)

// defaultPromptScope is the scope a new prompt gets when the file names none. It is the scope the
// Prompts service stores when a request names none.
const defaultPromptScope = "team"

// promptMeta is the metadata block of a Prompt file. Scope is read here only: it is not part of resourceMeta, so
// Environment, AgentRelease and AgentRollout files still refuse it.
type promptMeta struct {
	Name  string `yaml:"name"`
	Scope string `yaml:"scope"`
	// Generation, when set, is the version of the stored prompt the file is based on.
	Generation *int64 `yaml:"generation"`
}

// ---- Prompt --------------------------------------------------------------------------------------------

func buildApplyPrompt(label string, raw []byte) (applier, error) {
	var doc struct {
		APIVersion string     `yaml:"apiVersion"`
		Kind       string     `yaml:"kind"`
		Metadata   promptMeta `yaml:"metadata"`
		Status     any        `yaml:"status"` // written by get, ignored by apply
		Spec       struct {
			Description    string           `yaml:"description"`
			Type           string           `yaml:"type"`
			Content        string           `yaml:"content"`
			Args           []map[string]any `yaml:"args"`
			Messages       []any            `yaml:"messages"`
			Features       map[string]any   `yaml:"features"`
			OutputMode     string           `yaml:"outputMode"`
			OutputSchema   map[string]any   `yaml:"outputSchema"`
			OutputEnum     []string         `yaml:"outputEnum"`
			OutputExamples []any            `yaml:"outputExamples"`
			OutputStrict   *bool            `yaml:"outputStrict"`
		} `yaml:"spec"`
	}
	if err := decodeStrict(label, raw, &doc); err != nil {
		return nil, err
	}
	meta := doc.Metadata
	if meta.Name == "" {
		return nil, fmt.Errorf("%s: metadata.name is required", label)
	}
	if meta.Scope != "" && meta.Scope != "team" && meta.Scope != "personal" {
		return nil, fmt.Errorf("%s: metadata.scope must be team or personal, got %q", label, meta.Scope)
	}
	if g := meta.Generation; g != nil && (*g < 1 || *g > math.MaxInt32) {
		return nil, fmt.Errorf("%s: metadata.generation must be a prompt version between 1 and %d, got %d", label, math.MaxInt32, *g)
	}
	s := doc.Spec
	// The file states the whole prompt. What it leaves out is the default of a new prompt (no contract, text output,
	// strict answers) when the prompt is created. That does not hold for every field on an update: an omitted type
	// is sent empty and the server keeps the stored one, and the scope of a stored prompt is never changed.
	patch := promptpatch.Patch{
		Name: &meta.Name, Description: &s.Description, PromptType: &s.Type, Content: &s.Content,
		Args: s.Args, Messages: s.Messages, Features: s.Features, OutputMode: &s.OutputMode,
		OutputSchema: s.OutputSchema, OutputEnumValues: s.OutputEnum, OutputExamples: s.OutputExamples, OutputStrict: s.OutputStrict,
	}
	spec, err := promptpatch.Merge(&controlplanev1.Prompt{OutputMode: "text", OutputStrict: true}, patch)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	return func(ctx context.Context, c platformClients, acct string) (applyResult, error) {
		return applyStoredPrompt(ctx, c, acct, meta, spec)
	}, nil
}

func applyStoredPrompt(ctx context.Context, c platformClients, acct string, meta promptMeta, spec *controlplanev1.PromptSpec) (applyResult, error) {
	stored, err := findPrompt(ctx, c, acct, meta)
	if err != nil {
		return applyResult{}, err
	}
	if stored == nil {
		if meta.Generation != nil {
			return applyResult{}, fmt.Errorf("metadata.generation is %d, but no prompt %q exists to be at that version; remove the generation to create it", *meta.Generation, meta.Name)
		}
		spec.Scope = meta.Scope
		if spec.Scope == "" {
			spec.Scope = defaultPromptScope
		}
		saved, err := c.Prompts.CreatePrompt(ctx, &controlplanev1.CreatePromptRequest{AccountId: acct, Spec: spec})
		if err != nil {
			return applyResult{}, fmt.Errorf("create prompt %q: %w", meta.Name, err)
		}
		return promptResult(saved, fmt.Sprintf("prompt/%s created version %d", meta.Name, saved.GetPrompt().GetVersion())), nil
	}

	// The version and updated_at are read once; the update is built on that version, and the server decides
	// whether anything changed.
	current, err := c.Prompts.GetPrompt(ctx, &controlplanev1.GetPromptRequest{AccountId: acct, PromptId: stored.GetId()})
	if err != nil {
		return applyResult{}, fmt.Errorf("read prompt %q: %w", meta.Name, err)
	}
	version := current.GetVersion()
	if g := meta.Generation; g != nil && *g != int64(version) {
		return applyResult{}, fmt.Errorf("metadata.generation is %d, but the stored prompt %q (%s) is at version %d; nothing was written", *g, meta.Name, current.GetScope(), version)
	}
	spec.Scope = current.GetScope() // a stored prompt is never moved between scopes
	saved, err := c.Prompts.UpdatePrompt(ctx, &controlplanev1.UpdatePromptRequest{AccountId: acct, PromptId: current.GetId(), Spec: spec, ExpectedVersion: &version})
	if err != nil {
		return applyResult{}, promptConflict(err, meta.Name, version)
	}
	now := saved.GetPrompt()
	line := fmt.Sprintf("prompt/%s unchanged version %d", meta.Name, now.GetVersion())
	if now.GetVersion() != version || !proto.Equal(now.GetUpdatedAt(), current.GetUpdatedAt()) {
		line = fmt.Sprintf("prompt/%s changed: was version %d (updated_at %s), now version %d", meta.Name, version, formatTime(current.GetUpdatedAt()), now.GetVersion())
	}
	return promptResult(saved, line), nil
}

// findPrompt looks the prompt up by its exact name. The list matches by substring, so the match is made here. With
// a scope in the file only that scope counts; without one the prompt must be in exactly one scope or none.
func findPrompt(ctx context.Context, c platformClients, acct string, meta promptMeta) (*controlplanev1.Prompt, error) {
	return findPromptHinted(ctx, c, acct, meta, "metadata.scope")
}

// findPromptHinted is findPrompt, with the name of what the person sets to choose a scope, for the message about a
// name that is in both: "metadata.scope" in a file, "--scope" on the command line.
func findPromptHinted(ctx context.Context, c platformClients, acct string, meta promptMeta, scopeSetting string) (*controlplanev1.Prompt, error) {
	return findPromptTyped(ctx, c, acct, meta, "", "set "+scopeSetting+" to choose one")
}

// findPromptTyped is findPrompt restricted to one prompt type when promptType is set (the match is made here too: the
// server's filter is not relied on), with the whole hint of the message about a name that is in more than one scope.
func findPromptTyped(ctx context.Context, c platformClients, acct string, meta promptMeta, promptType, hint string) (*controlplanev1.Prompt, error) {
	rows, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.Prompt], error) {
		page, err := c.Prompts.ListPrompts(ctx, &controlplanev1.ListPromptsRequest{AccountId: acct, Query: meta.Name, Scope: meta.Scope, PromptType: promptType, PageSize: 100, PageToken: token})
		return pageResult[*controlplanev1.Prompt]{page.GetPrompts(), page.GetNextPageToken(), page.GetTotalSize()}, err
	})
	if err != nil {
		return nil, fmt.Errorf("look up prompt %q: %w", meta.Name, err)
	}
	var found []*controlplanev1.Prompt
	for _, p := range rows {
		if p.GetName() == meta.Name && (meta.Scope == "" || p.GetScope() == meta.Scope) && (promptType == "" || p.GetPromptType() == promptType) {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return nil, nil
	case 1:
		return found[0], nil
	}
	scopes := make([]string, len(found))
	for i, p := range found {
		scopes[i] = p.GetScope()
	}
	return nil, fmt.Errorf("a prompt named %q exists in more than one scope (%s); %s", meta.Name, strings.Join(scopes, " and "), hint)
}

// promptResult prints the line, then the warnings of the contract check.
func promptResult(saved *controlplanev1.SavedPrompt, line string) applyResult {
	var b strings.Builder
	b.WriteString(line)
	for _, w := range saved.GetWarnings() {
		pointer := w.GetPointer()
		if pointer == "" {
			pointer = "(root)"
		}
		fmt.Fprintf(&b, "\nwarning: %s: %s", pointer, w.GetMessage())
	}
	return applyResult{line: b.String(), message: saved}
}

// promptConflict names the stored version when the prompt moved on between the read and the write.
func promptConflict(err error, name string, read int32) error {
	if status.Code(err) != codes.Aborted {
		return fmt.Errorf("update prompt %q: %w", name, err)
	}
	for _, d := range status.Convert(err).Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetReason() == "VERSION_CONFLICT" {
			if current := info.GetMetadata()["current_version"]; current != "" {
				return fmt.Errorf("prompt %q changed while it was applied (read version %d, stored version %s); nothing was written, apply again: %w", name, read, current, err)
			}
		}
	}
	return fmt.Errorf("update prompt %q: %w", name, err)
}
