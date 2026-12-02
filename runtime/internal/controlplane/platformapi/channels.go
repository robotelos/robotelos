// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"fmt"
	"log/slog"

	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/channels"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
)

type channelsServer struct {
	controlplanev1.UnimplementedChannelsServer
	svc   *channels.Service
	pages *page.Codec
	log   *slog.Logger
}

func (s *channelsServer) ListChannels(ctx context.Context, r *controlplanev1.ListChannelsRequest) (*controlplanev1.ListChannelsResponse, error) {
	a, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	filters := []string{"query=" + r.GetQuery()}
	var enabled *bool
	if r.Enabled != nil {
		v := r.GetEnabled()
		enabled = &v
		filters = append(filters, fmt.Sprintf("enabled=%t", v))
	}
	q, err := page.Begin(s.pages, channels.PageSpec, pageRequest("channels", a, filters, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListChannels", err)
	}
	got, err := s.svc.List(ctx, a, channels.ListParams{Query: r.GetQuery(), Enabled: enabled, Page: q})
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListChannels", err)
	}
	out := &controlplanev1.ListChannelsResponse{Channels: make([]*controlplanev1.Channel, 0, len(got.Channels)), NextPageToken: got.NextPageToken, TotalSize: int32(got.Total)}
	for _, c := range got.Channels {
		out.Channels = append(out.Channels, channelProto(c))
	}
	return out, nil
}

func (s *channelsServer) GetChannel(ctx context.Context, r *controlplanev1.GetChannelRequest) (*controlplanev1.Channel, error) {
	a, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	c, err := s.svc.Get(ctx, a, r.GetChannelId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetChannel", err)
	}
	return channelProto(c), nil
}

func (s *channelsServer) CreateChannel(ctx context.Context, r *controlplanev1.CreateChannelRequest) (*controlplanev1.Channel, error) {
	a, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	spec := r.GetSpec()
	c, err := s.svc.Create(ctx, a, channels.Spec{ChannelKey: spec.GetChannelKey(), DisplayName: spec.GetDisplayName(), Description: spec.GetDescription(), SortOrder: spec.GetSortOrder(), Enabled: spec.GetEnabled()})
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreateChannel", err)
	}
	return channelProto(c), nil
}

func (s *channelsServer) UpdateChannel(ctx context.Context, r *controlplanev1.UpdateChannelRequest) (*controlplanev1.Channel, error) {
	a, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	spec := r.GetSpec()
	c, err := s.svc.Update(ctx, a, r.GetChannelId(), channels.Update{DisplayName: spec.GetDisplayName(), Description: spec.GetDescription(), SortOrder: spec.GetSortOrder(), Enabled: spec.GetEnabled()}, channelOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, toStatus(ctx, s.log, "UpdateChannel", err)
	}
	return channelProto(c), nil
}

func (s *channelsServer) DeleteChannel(ctx context.Context, r *controlplanev1.DeleteChannelRequest) (*emptypb.Empty, error) {
	a, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if err = s.svc.Delete(ctx, a, r.GetChannelId(), channelOptions(r.ExpectedVersion, r.GetForce())...); err != nil {
		return nil, toStatus(ctx, s.log, "DeleteChannel", err)
	}
	return &emptypb.Empty{}, nil
}

func channelOptions(expected *int32, force bool) []channels.Option {
	var out []channels.Option
	if expected != nil {
		out = append(out, channels.ExpectVersion(*expected))
	}
	if force {
		out = append(out, channels.Force())
	}
	return out
}

func channelProto(c channels.Channel) *controlplanev1.Channel {
	return &controlplanev1.Channel{
		Id: c.ID, ChannelKey: c.ChannelKey, DisplayName: c.DisplayName, Description: c.Description,
		SortOrder: c.SortOrder, Enabled: c.Enabled, Version: c.Version,
		CreatedAt: timestamppb.New(c.CreatedAt), UpdatedAt: timestamppb.New(c.UpdatedAt),
	}
}
