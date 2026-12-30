// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

type listPersonasToolInput struct {
	AccountID        string `json:"account_id" jsonschema:"the account ID"`
	Query            string `json:"query,omitempty" jsonschema:"matches name or description, ignoring case"`
	Tone             string `json:"tone,omitempty" jsonschema:"Aggressive, Professional, Polite or Direct"`
	KnowledgeLevel   string `json:"knowledge_level,omitempty" jsonschema:"Beginner, Intermediate or Expert"`
	EmotionalState   string `json:"emotional_state,omitempty" jsonschema:"Frustrated, Neutral, Confused or Impatient"`
	BehaviorModifier string `json:"behavior_modifier,omitempty" jsonschema:"match this behavior modifier"`
	Scope            string `json:"scope,omitempty" jsonschema:"team or personal"`
	PageSize         int32  `json:"page_size,omitempty" jsonschema:"rows per page; 50 by default and 100 maximum"`
	PageToken        string `json:"page_token,omitempty" jsonschema:"next page token"`
	OrderBy          string `json:"order_by,omitempty" jsonschema:"name, tone, scope, created_at or updated_at"`
}
type listMockUsersToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	Query     string `json:"query,omitempty" jsonschema:"matches name, user ID or description, ignoring case"`
	Scope     string `json:"scope,omitempty" jsonschema:"team or personal"`
	PageSize  int32  `json:"page_size,omitempty" jsonschema:"rows per page; 50 by default and 100 maximum"`
	PageToken string `json:"page_token,omitempty" jsonschema:"next page token"`
	OrderBy   string `json:"order_by,omitempty" jsonschema:"name, user_id, scope, created_at or updated_at"`
}
type personaRefToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	PersonaID string `json:"persona_id" jsonschema:"the persona ID"`
}
type mockUserRefToolInput struct {
	AccountID  string `json:"account_id" jsonschema:"the account ID"`
	MockUserID string `json:"mock_user_id" jsonschema:"the mock user ID"`
}
type personaSpecToolInput struct {
	Name              string                  `json:"name" jsonschema:"persona name"`
	Description       string                  `json:"description,omitempty" jsonschema:"description"`
	Scope             string                  `json:"scope,omitempty" jsonschema:"team or personal; empty = team on create. Fixed after create: an update with another scope is refused"`
	Language          string                  `json:"language,omitempty" jsonschema:"English or German; empty = English on create, unchanged on update"`
	Tone              string                  `json:"tone,omitempty" jsonschema:"Aggressive, Professional, Polite or Direct; empty = unspecified"`
	KnowledgeLevel    string                  `json:"knowledge_level,omitempty" jsonschema:"Beginner, Intermediate or Expert; empty = unspecified"`
	EmotionalState    string                  `json:"emotional_state,omitempty" jsonschema:"Frustrated, Neutral, Confused or Impatient; empty = unspecified"`
	BehaviorModifiers []string                `json:"behavior_modifiers,omitempty" jsonschema:"simulated behavior modifiers"`
	TTSVoice          string                  `json:"tts_voice,omitempty" jsonschema:"optional voice ID"`
	SpokenLanguage    string                  `json:"spoken_language,omitempty" jsonschema:"optional BCP-47 spoken language"`
	Traits            []string                `json:"traits,omitempty" jsonschema:"short traits of the person; at most 64 of 200 characters"`
	Speech            *personaSpeechToolInput `json:"speech,omitempty" jsonschema:"how the person speaks; empty = unspecified"`
}
type personaSpeechToolInput struct {
	Style           string   `json:"style,omitempty" jsonschema:"name of the speaking style; at most 64 characters"`
	Fillers         []string `json:"fillers,omitempty" jsonschema:"filler words; at most 64 of 200 characters"`
	SelfCorrections []string `json:"self_corrections,omitempty" jsonschema:"self-correction phrases; at most 64 of 200 characters"`
	PauseMS         int32    `json:"pause_ms,omitempty" jsonschema:"pause in milliseconds, 0 to 10000; 0 = unset"`
	Rate            float64  `json:"rate,omitempty" jsonschema:"0 to 1; 0 = unset"`
}

func (in *personaSpeechToolInput) proto() *controlplanev1.PersonaSpeech {
	if in == nil {
		return nil
	}
	return &controlplanev1.PersonaSpeech{Style: in.Style, Fillers: in.Fillers, SelfCorrections: in.SelfCorrections, PauseMs: in.PauseMS, Rate: in.Rate}
}

type createPersonaToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	personaSpecToolInput
}
type updatePersonaToolInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	PersonaID       string `json:"persona_id" jsonschema:"the persona ID"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"version the update was built on; omitted means read current version first"`
	Force           bool   `json:"force,omitempty" jsonschema:"apply despite a version conflict, only after the user chooses"`
	personaSpecToolInput
}
type deletePersonaToolInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	PersonaID       string `json:"persona_id" jsonschema:"the persona ID"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"version the delete was decided on; omitted means read current version first"`
	Force           bool   `json:"force,omitempty" jsonschema:"delete despite a version conflict, only after the user chooses"`
}
type mockUserSpecToolInput struct {
	Name             string `json:"name" jsonschema:"mock user display name"`
	Description      string `json:"description,omitempty" jsonschema:"description"`
	UserID           string `json:"user_id" jsonschema:"synthetic user ID used by tests"`
	ActorKind        string `json:"actor_kind,omitempty" jsonschema:"account_member or customer; account_member by default"`
	Scope            string `json:"scope,omitempty" jsonschema:"team or personal; defaults to team"`
	LinkedAuthUserID string `json:"linked_auth_user_id,omitempty" jsonschema:"optional account member principal ID"`
}
type createMockUserToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	mockUserSpecToolInput
}
type updateMockUserToolInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	MockUserID      string `json:"mock_user_id" jsonschema:"the mock user ID"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"version the update was built on; omitted means read current version first"`
	Force           bool   `json:"force,omitempty" jsonschema:"apply despite a version conflict, only after the user chooses"`
	mockUserSpecToolInput
}
type deleteMockUserToolInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	MockUserID      string `json:"mock_user_id" jsonschema:"the mock user ID"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"version the delete was decided on; omitted means read current version first"`
	Force           bool   `json:"force,omitempty" jsonschema:"delete despite a version conflict, only after the user chooses"`
}

func (in personaSpecToolInput) spec() *controlplanev1.PersonaSpec {
	return &controlplanev1.PersonaSpec{Name: in.Name, Description: in.Description, Scope: in.Scope, Language: in.Language, Tone: in.Tone, KnowledgeLevel: in.KnowledgeLevel, EmotionalState: in.EmotionalState, BehaviorModifiers: in.BehaviorModifiers, TtsVoice: in.TTSVoice, SpokenLanguage: in.SpokenLanguage, Traits: in.Traits, Speech: in.Speech.proto()}
}

func (in mockUserSpecToolInput) spec() *controlplanev1.MockUserSpec {
	return &controlplanev1.MockUserSpec{Name: in.Name, Description: in.Description, UserId: in.UserID, ActorKind: in.ActorKind, Scope: in.Scope, LinkedAuthUserId: in.LinkedAuthUserID}
}

func addPersonaTools(server *mcp.Server, client controlplanev1.PersonasClient, logger *slog.Logger) {
	readonly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true
	add(server, client, logger, AuthoringToolForMethod["Personas/ListPersonas"], "List account personas used as simulated callers, with filters and cursor paging.", readonly, func(ctx context.Context, c controlplanev1.PersonasClient, in listPersonasToolInput) (*controlplanev1.ListPersonasResponse, error) {
		return c.ListPersonas(ctx, &controlplanev1.ListPersonasRequest{AccountId: in.AccountID, Query: in.Query, Tone: in.Tone, KnowledgeLevel: in.KnowledgeLevel, EmotionalState: in.EmotionalState, BehaviorModifier: in.BehaviorModifier, Scope: in.Scope, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
	})
	add(server, client, logger, AuthoringToolForMethod["Personas/GetPersona"], "Show one persona and its simulation settings.", readonly, func(ctx context.Context, c controlplanev1.PersonasClient, in personaRefToolInput) (*controlplanev1.Persona, error) {
		return c.GetPersona(ctx, &controlplanev1.GetPersonaRequest{AccountId: in.AccountID, PersonaId: in.PersonaID})
	})
	add(server, client, logger, AuthoringToolForMethod["Personas/CreatePersona"], "Create a test persona.", nil, func(ctx context.Context, c controlplanev1.PersonasClient, in createPersonaToolInput) (*controlplanev1.Persona, error) {
		return c.CreatePersona(ctx, &controlplanev1.CreatePersonaRequest{AccountId: in.AccountID, Spec: in.spec()})
	})
	add(server, client, logger, AuthoringToolForMethod["Personas/UpdatePersona"], "Replace a persona with an optimistic version check: an empty field clears the stored value, except scope and language, which are kept. The scope cannot change: an update that names another scope is refused, even with force; to move a persona, delete it and create it again. Saving no change creates no version. Personal personas are visible to their owner only.", nil, func(ctx context.Context, c controlplanev1.PersonasClient, in updatePersonaToolInput) (*controlplanev1.Persona, error) {
		expected := in.ExpectedVersion
		if expected == nil && !in.Force {
			stored, err := c.GetPersona(ctx, &controlplanev1.GetPersonaRequest{AccountId: in.AccountID, PersonaId: in.PersonaID})
			if err != nil {
				return nil, err
			}
			v := stored.GetVersion()
			expected = &v
		}
		return c.UpdatePersona(ctx, &controlplanev1.UpdatePersonaRequest{AccountId: in.AccountID, PersonaId: in.PersonaID, Spec: in.spec(), ExpectedVersion: expected, Force: in.Force})
	})
	add(server, client, logger, AuthoringToolForMethod["Personas/DuplicatePersona"], "Copy a persona under a free name.", nil, func(ctx context.Context, c controlplanev1.PersonasClient, in personaRefToolInput) (*controlplanev1.Persona, error) {
		return c.DuplicatePersona(ctx, &controlplanev1.DuplicatePersonaRequest{AccountId: in.AccountID, PersonaId: in.PersonaID})
	})
	add(server, client, logger, AuthoringToolForMethod["Personas/DeletePersona"], "Delete a persona. This cannot be undone; a version conflict requires a user decision before force.", &mcp.ToolAnnotations{DestructiveHint: &destructive}, func(ctx context.Context, c controlplanev1.PersonasClient, in deletePersonaToolInput) (*emptypb.Empty, error) {
		expected := in.ExpectedVersion
		if expected == nil && !in.Force {
			stored, err := c.GetPersona(ctx, &controlplanev1.GetPersonaRequest{AccountId: in.AccountID, PersonaId: in.PersonaID})
			if err != nil {
				return nil, err
			}
			v := stored.GetVersion()
			expected = &v
		}
		return c.DeletePersona(ctx, &controlplanev1.DeletePersonaRequest{AccountId: in.AccountID, PersonaId: in.PersonaID, ExpectedVersion: expected, Force: in.Force})
	})
}

func addMockUserTools(server *mcp.Server, client controlplanev1.MockUsersClient, logger *slog.Logger) {
	readonly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true
	add(server, client, logger, AuthoringToolForMethod["MockUsers/ListMockUsers"], "List account mock users used by test runs, with filters and cursor paging.", readonly, func(ctx context.Context, c controlplanev1.MockUsersClient, in listMockUsersToolInput) (*controlplanev1.ListMockUsersResponse, error) {
		return c.ListMockUsers(ctx, &controlplanev1.ListMockUsersRequest{AccountId: in.AccountID, Query: in.Query, Scope: in.Scope, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
	})
	add(server, client, logger, AuthoringToolForMethod["MockUsers/GetMockUser"], "Show one test mock user and its synthetic identity.", readonly, func(ctx context.Context, c controlplanev1.MockUsersClient, in mockUserRefToolInput) (*controlplanev1.MockUser, error) {
		return c.GetMockUser(ctx, &controlplanev1.GetMockUserRequest{AccountId: in.AccountID, MockUserId: in.MockUserID})
	})
	add(server, client, logger, AuthoringToolForMethod["MockUsers/CreateMockUser"], "Create a test mock user. A linked principal must be a member of the same account.", nil, func(ctx context.Context, c controlplanev1.MockUsersClient, in createMockUserToolInput) (*controlplanev1.MockUser, error) {
		return c.CreateMockUser(ctx, &controlplanev1.CreateMockUserRequest{AccountId: in.AccountID, Spec: in.spec()})
	})
	add(server, client, logger, AuthoringToolForMethod["MockUsers/UpdateMockUser"], "Update a mock user with an optimistic version check.", nil, func(ctx context.Context, c controlplanev1.MockUsersClient, in updateMockUserToolInput) (*controlplanev1.MockUser, error) {
		expected := in.ExpectedVersion
		if expected == nil && !in.Force {
			stored, err := c.GetMockUser(ctx, &controlplanev1.GetMockUserRequest{AccountId: in.AccountID, MockUserId: in.MockUserID})
			if err != nil {
				return nil, err
			}
			v := stored.GetVersion()
			expected = &v
		}
		return c.UpdateMockUser(ctx, &controlplanev1.UpdateMockUserRequest{AccountId: in.AccountID, MockUserId: in.MockUserID, Spec: in.spec(), ExpectedVersion: expected, Force: in.Force})
	})
	add(server, client, logger, AuthoringToolForMethod["MockUsers/DuplicateMockUser"], "Copy a mock user under a free name and synthetic ID.", nil, func(ctx context.Context, c controlplanev1.MockUsersClient, in mockUserRefToolInput) (*controlplanev1.MockUser, error) {
		return c.DuplicateMockUser(ctx, &controlplanev1.DuplicateMockUserRequest{AccountId: in.AccountID, MockUserId: in.MockUserID})
	})
	add(server, client, logger, AuthoringToolForMethod["MockUsers/DeleteMockUser"], "Delete a mock user. This cannot be undone; a version conflict requires a user decision before force.", &mcp.ToolAnnotations{DestructiveHint: &destructive}, func(ctx context.Context, c controlplanev1.MockUsersClient, in deleteMockUserToolInput) (*emptypb.Empty, error) {
		expected := in.ExpectedVersion
		if expected == nil && !in.Force {
			stored, err := c.GetMockUser(ctx, &controlplanev1.GetMockUserRequest{AccountId: in.AccountID, MockUserId: in.MockUserID})
			if err != nil {
				return nil, err
			}
			v := stored.GetVersion()
			expected = &v
		}
		return c.DeleteMockUser(ctx, &controlplanev1.DeleteMockUserRequest{AccountId: in.AccountID, MockUserId: in.MockUserID, ExpectedVersion: expected, Force: in.Force})
	})
}
