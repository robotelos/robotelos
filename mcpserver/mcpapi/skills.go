// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"errors"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/client/skillpatch"
)

type listSkillsInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	Query     string `json:"query,omitempty" jsonschema:"matches the name or the description, ignoring case"`
	Scope     string `json:"scope,omitempty" jsonschema:"team or personal"`
	PageSize  int32  `json:"page_size,omitempty" jsonschema:"rows per page: 50 when empty, 100 at most (a larger number is 100)"`
	PageToken string `json:"page_token,omitempty" jsonschema:"next_page_token of the previous page; leave empty for the first page"`
	OrderBy   string `json:"order_by,omitempty" jsonschema:"fields name, updated_at, created_at, scope; each with asc or desc, comma separated; name when empty"`
}

type listSkillVersionsInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	SkillID   string `json:"skill_id" jsonschema:"the skill ID"`
	PageSize  int32  `json:"page_size,omitempty" jsonschema:"rows per page: 50 when empty, 100 at most (a larger number is 100)"`
	PageToken string `json:"page_token,omitempty" jsonschema:"next_page_token of the previous page; leave empty for the first page"`
	OrderBy   string `json:"order_by,omitempty" jsonschema:"the field version with asc or desc; version desc, the newest first, when empty"`
}

type getSkillInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	SkillID   string `json:"skill_id" jsonschema:"the skill ID"`
	Version   int32  `json:"version,omitempty" jsonschema:"a version number; the current version when empty"`
}

type skillRefInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	SkillID   string `json:"skill_id" jsonschema:"the skill ID"`
}

// skillDeleteInput names a skill and the version the delete was decided on, or force. Without either, the tool reads the
// skill first and builds the delete on that version.
type skillDeleteInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	SkillID         string `json:"skill_id" jsonschema:"the skill ID"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"the version of the skill the delete was decided on (its version field); a skill that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force           bool   `json:"force,omitempty" jsonschema:"delete although the skill has moved on; only after a VERSION_CONFLICT was seen and the user chose to"`
}

type createSkillInput struct {
	AccountID    string         `json:"account_id" jsonschema:"the account ID"`
	Name         string         `json:"name" jsonschema:"lower case letters, digits and single hyphens, 1 to 64 characters; not shaped like an id (8-4-4-4-12 hex digits)"`
	Instructions string         `json:"instructions" jsonschema:"what the skill tells the agent to do"`
	Description  string         `json:"description,omitempty" jsonschema:"what the skill is for"`
	Scope        string         `json:"scope,omitempty" jsonschema:"team or personal; a personal skill is seen by its owner only"`
	Modality     string         `json:"modality,omitempty" jsonschema:"text, voice or both; text when empty"`
	Channels     []string       `json:"channels,omitempty" jsonschema:"the channels the skill is meant for; web when empty"`
	Examples     []string       `json:"examples,omitempty" jsonschema:"example requests the skill handles"`
	Features     map[string]any `json:"features,omitempty" jsonschema:"context dependency, labels and files for the sandbox"`
	ToolIDs      []string       `json:"tool_ids,omitempty" jsonschema:"the MCP tools the skill may use, by tool id (see list_mcp_tools); each must be offered by a server that is not archived"`
}

// updateSkillInput names only what changes. A field that is left out keeps its stored value; the REST body is a full
// spec, so the tool reads the skill first and sends the merged result.
type updateSkillInput struct {
	AccountID       string         `json:"account_id" jsonschema:"the account ID"`
	SkillID         string         `json:"skill_id" jsonschema:"the skill ID"`
	ExpectedVersion *int32         `json:"expected_version,omitempty" jsonschema:"the version of the skill the change was built on (its version field); a skill that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force           bool           `json:"force,omitempty" jsonschema:"store on top of the current version although the skill has moved on; only after a VERSION_CONFLICT was seen and the user chose to overwrite"`
	Name            *string        `json:"name,omitempty" jsonschema:"a new name"`
	Instructions    *string        `json:"instructions,omitempty" jsonschema:"new instructions"`
	Description     *string        `json:"description,omitempty" jsonschema:"a new description; an empty string clears it"`
	Scope           *string        `json:"scope,omitempty" jsonschema:"team or personal"`
	Modality        *string        `json:"modality,omitempty" jsonschema:"text, voice or both"`
	Channels        []string       `json:"channels,omitempty" jsonschema:"replaces the channels"`
	Examples        []string       `json:"examples,omitempty" jsonschema:"replaces the examples; an empty list clears them"`
	Features        map[string]any `json:"features,omitempty" jsonschema:"replaces the features; an empty object clears them"`
	ToolIDs         []string       `json:"tool_ids,omitempty" jsonschema:"replaces the MCP tools the skill may use, by tool id; an empty list allows none, and leaving it out keeps the stored ones"`
}

func (in createSkillInput) spec() (*controlplanev1.SkillSpec, error) {
	// A new skill starts from nothing.
	return skillRefusal(skillpatch.Merge(&controlplanev1.Skill{}, skillpatch.Patch{
		Name: &in.Name, Instructions: &in.Instructions, Description: &in.Description, Scope: &in.Scope, Modality: &in.Modality,
		Channels: in.Channels, Examples: in.Examples, Features: in.Features, ToolIDs: in.ToolIDs,
	}))
}

func (in updateSkillInput) patch() skillpatch.Patch {
	return skillpatch.Patch{
		Name: in.Name, Instructions: in.Instructions, Description: in.Description, Scope: in.Scope, Modality: in.Modality,
		Channels: in.Channels, Examples: in.Examples, Features: in.Features, ToolIDs: in.ToolIDs,
	}
}

// skillRefusal makes what an update would leave behind a status the model can read.
func skillRefusal(spec *controlplanev1.SkillSpec, err error) (*controlplanev1.SkillSpec, error) {
	if errors.Is(err, skillpatch.ErrPatch) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return spec, err
}

func addSkillTools(server *mcp.Server, client controlplanev1.SkillsClient, logger *slog.Logger) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true
	add(server, client, logger, AuthoringToolForMethod["Skills/ListSkills"], "List the skills of an account that the signed-in user can see, a page at a time (next_page_token continues, total_size counts them all), with their current version. A personal skill is listed for its owner only.", readOnly,
		func(ctx context.Context, c controlplanev1.SkillsClient, in listSkillsInput) (*controlplanev1.ListSkillsResponse, error) {
			return c.ListSkills(ctx, &controlplanev1.ListSkillsRequest{AccountId: in.AccountID, Query: in.Query, Scope: in.Scope, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
		})
	add(server, client, logger, AuthoringToolForMethod["Skills/GetSkill"], "Show one skill with its current version, or with the version asked for.", readOnly,
		func(ctx context.Context, c controlplanev1.SkillsClient, in getSkillInput) (*controlplanev1.Skill, error) {
			return c.GetSkill(ctx, &controlplanev1.GetSkillRequest{AccountId: in.AccountID, SkillId: in.SkillID, Version: in.Version})
		})
	add(server, client, logger, AuthoringToolForMethod["Skills/ListSkillVersions"], "List the versions of a skill a page at a time, the newest first.", readOnly,
		func(ctx context.Context, c controlplanev1.SkillsClient, in listSkillVersionsInput) (*controlplanev1.ListSkillVersionsResponse, error) {
			return c.ListSkillVersions(ctx, &controlplanev1.ListSkillVersionsRequest{AccountId: in.AccountID, SkillId: in.SkillID, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
		})
	add(server, client, logger, AuthoringToolForMethod["Skills/CreateSkill"], "Create a skill: instructions an agent can use, with the modality and channels it is meant for and examples of requests it handles.", nil,
		func(ctx context.Context, c controlplanev1.SkillsClient, in createSkillInput) (*controlplanev1.Skill, error) {
			spec, err := in.spec()
			if err != nil {
				return nil, err
			}
			return c.CreateSkill(ctx, &controlplanev1.CreateSkillRequest{AccountId: in.AccountID, Spec: spec})
		})
	add(server, client, logger, AuthoringToolForMethod["Skills/UpdateSkill"], "Change a skill. Name only the fields that change; the others keep their stored values. A change of the instructions, the modality, the channels, the examples or the features stores a new version; a change of the name, the description or the scope alone, or no change, stores none.", nil,
		func(ctx context.Context, c controlplanev1.SkillsClient, in updateSkillInput) (*controlplanev1.Skill, error) {
			stored, err := c.GetSkill(ctx, &controlplanev1.GetSkillRequest{AccountId: in.AccountID, SkillId: in.SkillID})
			if err != nil {
				return nil, err
			}
			spec, err := skillRefusal(skillpatch.Merge(stored, in.patch()))
			if err != nil {
				return nil, err
			}
			expected := in.ExpectedVersion
			if expected == nil && !in.Force {
				version := stored.GetVersion()
				expected = &version
			}
			return c.UpdateSkill(ctx, &controlplanev1.UpdateSkillRequest{AccountId: in.AccountID, SkillId: in.SkillID, Spec: spec, ExpectedVersion: expected, Force: in.Force})
		})
	add(server, client, logger, AuthoringToolForMethod["Skills/DuplicateSkill"], "Copy a skill, whole, under the next free name.", nil,
		func(ctx context.Context, c controlplanev1.SkillsClient, in skillRefInput) (*controlplanev1.Skill, error) {
			return c.DuplicateSkill(ctx, &controlplanev1.DuplicateSkillRequest{AccountId: in.AccountID, SkillId: in.SkillID})
		})
	add(server, client, logger, AuthoringToolForMethod["Skills/DeleteSkill"], "Delete a skill and all its versions. This cannot be undone, and it is refused while an agent release uses the skill. The delete names the version it was decided on (the one just read unless expected_version is given); a skill that has moved on is refused with VERSION_CONFLICT.", &mcp.ToolAnnotations{DestructiveHint: &destructive},
		func(ctx context.Context, c controlplanev1.SkillsClient, in skillDeleteInput) (*emptypb.Empty, error) {
			expected := in.ExpectedVersion
			if expected == nil && !in.Force {
				stored, err := c.GetSkill(ctx, &controlplanev1.GetSkillRequest{AccountId: in.AccountID, SkillId: in.SkillID})
				if err != nil {
					return nil, err
				}
				version := stored.GetVersion()
				expected = &version
			}
			return c.DeleteSkill(ctx, &controlplanev1.DeleteSkillRequest{AccountId: in.AccountID, SkillId: in.SkillID, ExpectedVersion: expected, Force: in.Force})
		})
}
