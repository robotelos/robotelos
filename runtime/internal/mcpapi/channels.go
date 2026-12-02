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

type listChannelsToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	Query     string `json:"query,omitempty" jsonschema:"matches key, display name or description, ignoring case"`
	Enabled   *bool  `json:"enabled,omitempty" jsonschema:"true lists enabled channels only, false disabled ones only; omitted lists both"`
	PageSize  int32  `json:"page_size,omitempty" jsonschema:"rows per page; 50 by default and 100 maximum"`
	PageToken string `json:"page_token,omitempty" jsonschema:"next page token"`
	OrderBy   string `json:"order_by,omitempty" jsonschema:"sort_order, channel_key, display_name, created_at or updated_at"`
}
type channelRefToolInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	ChannelID string `json:"channel_id" jsonschema:"the channel ID"`
}
type createChannelToolInput struct {
	AccountID   string `json:"account_id" jsonschema:"the account ID"`
	ChannelKey  string `json:"channel_key" jsonschema:"lowercase letters, digits and underscores, starting with a letter; unique in the account and never changed"`
	DisplayName string `json:"display_name" jsonschema:"name shown to people"`
	Description string `json:"description,omitempty" jsonschema:"description"`
	SortOrder   int32  `json:"sort_order,omitempty" jsonschema:"position in the list, 0 to 999999"`
	Enabled     bool   `json:"enabled,omitempty" jsonschema:"whether the channel is in use"`
}
type updateChannelToolInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	ChannelID       string `json:"channel_id" jsonschema:"the channel ID"`
	DisplayName     string `json:"display_name" jsonschema:"name shown to people"`
	Description     string `json:"description,omitempty" jsonschema:"description"`
	SortOrder       int32  `json:"sort_order,omitempty" jsonschema:"position in the list, 0 to 999999"`
	Enabled         bool   `json:"enabled,omitempty" jsonschema:"whether the channel is in use"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"version the update was built on; omitted means read the current version first"`
	Force           bool   `json:"force,omitempty" jsonschema:"apply despite a version conflict, only after the user chooses"`
}
type deleteChannelToolInput struct {
	AccountID       string `json:"account_id" jsonschema:"the account ID"`
	ChannelID       string `json:"channel_id" jsonschema:"the channel ID"`
	ExpectedVersion *int32 `json:"expected_version,omitempty" jsonschema:"version the delete was decided on; omitted means read the current version first"`
	Force           bool   `json:"force,omitempty" jsonschema:"delete despite a version conflict, only after the user chooses"`
}

func addChannelTools(server *mcp.Server, client controlplanev1.ChannelsClient, logger *slog.Logger) {
	readonly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true
	currentVersion := func(ctx context.Context, c controlplanev1.ChannelsClient, account, id string, expected *int32, force bool) (*int32, error) {
		if expected != nil || force {
			return expected, nil
		}
		stored, err := c.GetChannel(ctx, &controlplanev1.GetChannelRequest{AccountId: account, ChannelId: id})
		if err != nil {
			return nil, err
		}
		v := stored.GetVersion()
		return &v, nil
	}
	add(server, client, logger, AuthoringToolForMethod["Channels/ListChannels"], "List the workspace channels of an account (app, web, phone, ivr, ...), with search and cursor paging.", readonly, func(ctx context.Context, c controlplanev1.ChannelsClient, in listChannelsToolInput) (*controlplanev1.ListChannelsResponse, error) {
		return c.ListChannels(ctx, &controlplanev1.ListChannelsRequest{AccountId: in.AccountID, Query: in.Query, Enabled: in.Enabled, PageSize: in.PageSize, PageToken: in.PageToken, OrderBy: in.OrderBy})
	})
	add(server, client, logger, AuthoringToolForMethod["Channels/GetChannel"], "Show one workspace channel.", readonly, func(ctx context.Context, c controlplanev1.ChannelsClient, in channelRefToolInput) (*controlplanev1.Channel, error) {
		return c.GetChannel(ctx, &controlplanev1.GetChannelRequest{AccountId: in.AccountID, ChannelId: in.ChannelID})
	})
	add(server, client, logger, AuthoringToolForMethod["Channels/CreateChannel"], "Add a workspace channel. The key cannot be changed later.", nil, func(ctx context.Context, c controlplanev1.ChannelsClient, in createChannelToolInput) (*controlplanev1.Channel, error) {
		return c.CreateChannel(ctx, &controlplanev1.CreateChannelRequest{AccountId: in.AccountID, Spec: &controlplanev1.ChannelSpec{ChannelKey: in.ChannelKey, DisplayName: in.DisplayName, Description: in.Description, SortOrder: in.SortOrder, Enabled: in.Enabled}})
	})
	add(server, client, logger, AuthoringToolForMethod["Channels/UpdateChannel"], "Change the display fields of a workspace channel with an optimistic version check.", nil, func(ctx context.Context, c controlplanev1.ChannelsClient, in updateChannelToolInput) (*controlplanev1.Channel, error) {
		expected, err := currentVersion(ctx, c, in.AccountID, in.ChannelID, in.ExpectedVersion, in.Force)
		if err != nil {
			return nil, err
		}
		return c.UpdateChannel(ctx, &controlplanev1.UpdateChannelRequest{AccountId: in.AccountID, ChannelId: in.ChannelID, Spec: &controlplanev1.ChannelChange{DisplayName: in.DisplayName, Description: in.Description, SortOrder: in.SortOrder, Enabled: in.Enabled}, ExpectedVersion: expected, Force: in.Force})
	})
	add(server, client, logger, AuthoringToolForMethod["Channels/DeleteChannel"], "Delete a workspace channel. This cannot be undone; a version conflict requires a user decision before force.", &mcp.ToolAnnotations{DestructiveHint: &destructive}, func(ctx context.Context, c controlplanev1.ChannelsClient, in deleteChannelToolInput) (*emptypb.Empty, error) {
		expected, err := currentVersion(ctx, c, in.AccountID, in.ChannelID, in.ExpectedVersion, in.Force)
		if err != nil {
			return nil, err
		}
		return c.DeleteChannel(ctx, &controlplanev1.DeleteChannelRequest{AccountId: in.AccountID, ChannelId: in.ChannelID, ExpectedVersion: expected, Force: in.Force})
	})
}
