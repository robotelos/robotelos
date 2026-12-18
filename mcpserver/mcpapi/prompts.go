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
	"github.com/robotelos/robotelos/client/promptpatch"
)

type listPromptsInput struct {
	AccountID  string `json:"account_id" jsonschema:"the account ID"`
	Query      string `json:"query,omitempty" jsonschema:"matches the name or the description, ignoring case"`
	Scope      string `json:"scope,omitempty" jsonschema:"team or personal"`
	PromptType string `json:"prompt_type,omitempty" jsonschema:"chat, completion or personality"`
	PageSize   int32  `json:"page_size,omitempty" jsonschema:"rows per page: 50 when empty, 100 at most (a larger number is 100)"`
	PageToken  string `json:"page_token,omitempty" jsonschema:"next_page_token of the previous page; leave empty for the first page"`
	OrderBy    string `json:"order_by,omitempty" jsonschema:"fields name, updated_at, created_at, prompt_type, scope; each with asc or desc, comma separated; name when empty"`
}

type listPromptVersionsInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	PromptID  string `json:"prompt_id" jsonschema:"the prompt ID"`
	PageSize  int32  `json:"page_size,omitempty" jsonschema:"rows per page: 50 when empty, 100 at most (a larger number is 100)"`
	PageToken string `json:"page_token,omitempty" jsonschema:"next_page_token of the previous page; leave empty for the first page"`
	OrderBy   string `json:"order_by,omitempty" jsonschema:"the field version with asc or desc; version desc, the newest first, when empty"`
}

type getPromptInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	PromptID  string `json:"prompt_id" jsonschema:"the prompt ID"`
	Version   int32  `json:"version,omitempty" jsonschema:"a version number; the current version when empty"`
}

type promptRefInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	PromptID  string `json:"prompt_id" jsonschema:"the prompt ID"`
}

// promptDeleteInput names a prompt and the version the delete was decided on, or force. Without either, the tool reads
// the prompt first and builds the delete on that version.
type promptDeleteInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	PromptID        string `json:"prompt_id" jsonschema:"the prompt ID"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"the version of the prompt the delete was decided on (its version field); a prompt that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force           bool   `json:"force,omitempty" jsonschema:"delete although the prompt has moved on; only after a VERSION_CONFLICT was seen and the user chose to"`
}

// promptFields are the fields of a prompt, as the tools name them.
type promptFields struct {
	Description      string           `json:"description,omitempty" jsonschema:"what the prompt is for"`
	PromptType       string           `json:"prompt_type,omitempty" jsonschema:"chat (an agent's instructions), completion (one shot) or personality (voice and tone); a personality keeps its type"`
	Scope            string           `json:"scope,omitempty" jsonschema:"team or personal; a personal prompt is seen by its owner only"`
	Args             []map[string]any `json:"args,omitempty" jsonschema:"the arguments the template uses: name, description, required"`
	Messages         []any            `json:"messages,omitempty" jsonschema:"structured messages, each with a role and content parts"`
	Features         map[string]any   `json:"features,omitempty" jsonschema:"feature flags such as hasRequestContext"`
	OutputMode       string           `json:"output_mode,omitempty" jsonschema:"text, object, array or enum"`
	OutputSchema     map[string]any   `json:"output_schema,omitempty" jsonschema:"the JSON Schema of the answer, for object and array mode"`
	OutputEnumValues []string         `json:"output_enum_values,omitempty" jsonschema:"the allowed answers, for enum mode"`
	OutputExamples   []any            `json:"output_examples,omitempty" jsonschema:"example answers"`
	OutputStrict     *bool            `json:"output_strict,omitempty" jsonschema:"whether answers are held to the schema; true when empty"`
}

type createPromptInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	Name      string `json:"name" jsonschema:"lower case letters, digits and single hyphens, 1 to 64 characters; not shaped like an id (8-4-4-4-12 hex digits)"`
	Content   string `json:"content" jsonschema:"the Handlebars template"`
	promptFields
}

// updatePromptInput names only what changes. A field that is left out keeps its stored value; the REST body
// is a full spec, so the tool reads the prompt first and sends the merged result.
type updatePromptInput struct {
	AccountID       string  `json:"account_id" jsonschema:"the account ID"`
	PromptID        string  `json:"prompt_id" jsonschema:"the prompt ID"`
	ExpectedVersion *int32  `json:"expected_version,omitempty" jsonschema:"the version of the prompt the change was built on (its version field); a prompt that has moved on is refused with VERSION_CONFLICT. Leave out to use the version just read."`
	Force           bool    `json:"force,omitempty" jsonschema:"store on top of the current version although the prompt has moved on; only after a VERSION_CONFLICT was seen and the user chose to overwrite"`
	Name            *string `json:"name,omitempty" jsonschema:"a new name"`
	Content         *string `json:"content,omitempty" jsonschema:"a new template"`
	Description     *string `json:"description,omitempty" jsonschema:"a new description; an empty string clears it"`
	PromptType      *string `json:"prompt_type,omitempty" jsonschema:"chat or completion; a personality keeps its type"`
	Scope           *string `json:"scope,omitempty" jsonschema:"team or personal"`
	promptFieldsPatch
}

// promptFieldsPatch is promptFields where an empty list or object clears and a missing one keeps.
type promptFieldsPatch struct {
	Args             []map[string]any `json:"args,omitempty" jsonschema:"replaces the arguments; an empty list clears them"`
	Messages         []any            `json:"messages,omitempty" jsonschema:"replaces the messages; an empty list clears them"`
	Features         map[string]any   `json:"features,omitempty" jsonschema:"replaces the feature flags; an empty object clears them"`
	OutputMode       *string          `json:"output_mode,omitempty" jsonschema:"text, object, array or enum. Switching between object and array needs a new output_schema; text needs none"`
	OutputSchema     map[string]any   `json:"output_schema,omitempty" jsonschema:"replaces the schema of the answer"`
	OutputEnumValues []string         `json:"output_enum_values,omitempty" jsonschema:"replaces the allowed answers"`
	OutputExamples   []any            `json:"output_examples,omitempty" jsonschema:"replaces the examples; an empty list clears them"`
	OutputStrict     *bool            `json:"output_strict,omitempty" jsonschema:"whether answers are held to the schema"`
}

func (in createPromptInput) spec() (*controlplanev1.PromptSpec, error) {
	patch := promptpatch.Patch{
		Name: &in.Name, Content: &in.Content, Description: &in.Description, PromptType: &in.PromptType, Scope: &in.Scope, OutputMode: &in.OutputMode,
		Args: in.Args, Messages: in.Messages, Features: in.Features, OutputSchema: in.OutputSchema, OutputEnumValues: in.OutputEnumValues,
		OutputExamples: in.OutputExamples, OutputStrict: in.OutputStrict,
	}
	// A new prompt starts from nothing: no stored contract is inherited, and answers are strict unless said.
	return refusal(promptpatch.Merge(&controlplanev1.Prompt{OutputMode: "text", OutputStrict: true}, patch))
}

func (in updatePromptInput) patch() promptpatch.Patch {
	return promptpatch.Patch{
		Name: in.Name, Content: in.Content, Description: in.Description, PromptType: in.PromptType, Scope: in.Scope,
		Args: in.Args, Messages: in.Messages, Features: in.Features, OutputMode: in.OutputMode, OutputSchema: in.OutputSchema,
		OutputEnumValues: in.OutputEnumValues, OutputExamples: in.OutputExamples, OutputStrict: in.OutputStrict,
	}
}

// refusal makes what an update would leave behind a status the model can read.
func refusal(spec *controlplanev1.PromptSpec, err error) (*controlplanev1.PromptSpec, error) {
	if errors.Is(err, promptpatch.ErrPatch) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return spec, err
}

func addPromptTools(server *mcp.Server, client controlplanev1.PromptsClient, logger *slog.Logger) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true
	add(server, client, logger, AuthoringToolForMethod["Prompts/ListPrompts"], "List the prompts of an account that the signed-in user can see, a page at a time (next_page_token continues, total_size counts them all), with their current version. A personal prompt is listed for its owner only.", readOnly,
		func(ctx context.Context, c controlplanev1.PromptsClient, in listPromptsInput) (*controlplanev1.ListPromptsResponse, error) {
			return c.ListPrompts(ctx, &controlplanev1.ListPromptsRequest{AccountId: in.AccountID, Query: in.Query, Scope: in.Scope, PromptType: in.PromptType, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
		})
	add(server, client, logger, AuthoringToolForMethod["Prompts/GetPrompt"], "Show one prompt with its current version, or with the version asked for.", readOnly,
		func(ctx context.Context, c controlplanev1.PromptsClient, in getPromptInput) (*controlplanev1.Prompt, error) {
			return c.GetPrompt(ctx, &controlplanev1.GetPromptRequest{AccountId: in.AccountID, PromptId: in.PromptID, Version: in.Version})
		})
	add(server, client, logger, AuthoringToolForMethod["Prompts/ListPromptVersions"], "List the versions of a prompt a page at a time, the newest first.", readOnly,
		func(ctx context.Context, c controlplanev1.PromptsClient, in listPromptVersionsInput) (*controlplanev1.ListPromptVersionsResponse, error) {
			return c.ListPromptVersions(ctx, &controlplanev1.ListPromptVersionsRequest{AccountId: in.AccountID, PromptId: in.PromptID, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
		})
	add(server, client, logger, AuthoringToolForMethod["Prompts/CreatePrompt"], "Create a prompt. Use prompt_type chat for an agent's instructions, personality for voice and tone, completion for one shot tasks. An output contract that no answer can satisfy is refused with the nodes named; an advisory one with unbuildable parts is saved with warnings.", nil,
		func(ctx context.Context, c controlplanev1.PromptsClient, in createPromptInput) (*controlplanev1.SavedPrompt, error) {
			spec, err := in.spec()
			if err != nil {
				return nil, err
			}
			return c.CreatePrompt(ctx, &controlplanev1.CreatePromptRequest{AccountId: in.AccountID, Spec: spec})
		})
	add(server, client, logger, AuthoringToolForMethod["Prompts/UpdatePrompt"], "Change a prompt. Name only the fields that change; the others, including the output contract, keep their stored values. A change stores a new version; no change stores none. Switching output_mode between object and array needs a new output_schema.", nil,
		func(ctx context.Context, c controlplanev1.PromptsClient, in updatePromptInput) (*controlplanev1.SavedPrompt, error) {
			stored, err := c.GetPrompt(ctx, &controlplanev1.GetPromptRequest{AccountId: in.AccountID, PromptId: in.PromptID})
			if err != nil {
				return nil, err
			}
			spec, err := refusal(promptpatch.Merge(stored, in.patch()))
			if err != nil {
				return nil, err
			}
			expected := in.ExpectedVersion
			if expected == nil && !in.Force {
				version := stored.GetVersion()
				expected = &version
			}
			return c.UpdatePrompt(ctx, &controlplanev1.UpdatePromptRequest{AccountId: in.AccountID, PromptId: in.PromptID, Spec: spec, ExpectedVersion: expected, Force: in.Force})
		})
	add(server, client, logger, AuthoringToolForMethod["Prompts/DuplicatePrompt"], "Copy a prompt, whole, under the next free name.", nil,
		func(ctx context.Context, c controlplanev1.PromptsClient, in promptRefInput) (*controlplanev1.Prompt, error) {
			return c.DuplicatePrompt(ctx, &controlplanev1.DuplicatePromptRequest{AccountId: in.AccountID, PromptId: in.PromptID})
		})
	add(server, client, logger, AuthoringToolForMethod["Prompts/DeletePrompt"], "Delete a prompt and all its versions. This cannot be undone, and it is refused while an agent release uses the prompt. The delete names the version it was decided on (the one just read unless expected_version is given); a prompt that has moved on is refused with VERSION_CONFLICT.", &mcp.ToolAnnotations{DestructiveHint: &destructive},
		func(ctx context.Context, c controlplanev1.PromptsClient, in promptDeleteInput) (*emptypb.Empty, error) {
			expected := in.ExpectedVersion
			if expected == nil && !in.Force {
				stored, err := c.GetPrompt(ctx, &controlplanev1.GetPromptRequest{AccountId: in.AccountID, PromptId: in.PromptID})
				if err != nil {
					return nil, err
				}
				version := stored.GetVersion()
				expected = &version
			}
			return c.DeletePrompt(ctx, &controlplanev1.DeletePromptRequest{AccountId: in.AccountID, PromptId: in.PromptID, ExpectedVersion: expected, Force: in.Force})
		})
}
