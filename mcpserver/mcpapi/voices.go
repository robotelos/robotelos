// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

type listVoicesToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	Language  string `json:"language,omitempty" jsonschema:"only voices that serve this language, a BCP-47 tag; a region matches its base language and a voice with no language serves any"`
}

type curateVoicesToolInput struct {
	VoiceIDs  []string `json:"voice_ids" jsonschema:"the catalog ids of the voices, 1 to 500"`
	IsCurated bool     `json:"is_curated" jsonschema:"true approves the voices, false removes the approval"`
}

type emptyToolInput struct{}

func addVoiceCatalogTools(server *mcp.Server, client controlplanev1.VoiceCatalogClient, logger *slog.Logger) {
	readonly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	add(server, client, logger, AuthoringToolForMethod["VoiceCatalog/ListSelectableVoices"], "List the voices a workspace may pick: approved by the platform and still offered by the provider, optionally for one language.", readonly, func(ctx context.Context, c controlplanev1.VoiceCatalogClient, in listVoicesToolInput) (*controlplanev1.ListVoiceCatalogResponse, error) {
		return c.ListSelectableVoices(ctx, &controlplanev1.ListSelectableVoicesRequest{AccountId: in.AccountID, Language: in.Language})
	})
	add(server, client, logger, AuthoringToolForMethod["VoiceCatalog/ListVoiceCatalog"], "List the whole platform voice catalog, approved or not, with the URL a sync calls. Platform administrators only.", readonly, func(ctx context.Context, c controlplanev1.VoiceCatalogClient, _ emptyToolInput) (*controlplanev1.ListVoiceCatalogResponse, error) {
		return c.ListVoiceCatalog(ctx, &controlplanev1.ListVoiceCatalogRequest{})
	})
	add(server, client, logger, AuthoringToolForMethod["VoiceCatalog/SetVoiceCuration"], "Approve voices for workspaces or remove their approval, in bulk. Platform administrators only. A sync never does this.", nil, func(ctx context.Context, c controlplanev1.VoiceCatalogClient, in curateVoicesToolInput) (*controlplanev1.SetVoiceCurationResponse, error) {
		return c.SetVoiceCuration(ctx, &controlplanev1.SetVoiceCurationRequest{VoiceIds: in.VoiceIDs, IsCurated: in.IsCurated})
	})
	add(server, client, logger, AuthoringToolForMethod["VoiceCatalog/SyncVoiceCatalog"], "Pull the provider's public voice list into the catalog. Voices the provider no longer offers become unavailable, never deleted; approvals are kept. A failed sync changes nothing and says which URL was called and why it failed. Platform administrators only.", nil, func(ctx context.Context, c controlplanev1.VoiceCatalogClient, _ emptyToolInput) (*controlplanev1.SyncVoiceCatalogResponse, error) {
		return c.SyncVoiceCatalog(ctx, &controlplanev1.SyncVoiceCatalogRequest{})
	})
}
