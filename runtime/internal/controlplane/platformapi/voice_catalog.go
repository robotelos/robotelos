// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/voicecatalog"
)

type voiceCatalogServer struct {
	controlplanev1.UnimplementedVoiceCatalogServer
	svc *voicecatalog.Service
	log *slog.Logger
}

func voiceCatalogAdmin(ctx context.Context) (voicecatalog.Admin, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return voicecatalog.Admin{}, status.Error(codes.Unauthenticated, "authentication required")
	}
	return voicecatalog.Admin{UserID: p.UserID}, nil
}

func voiceCatalogEntryToProto(v voicecatalog.Voice) *controlplanev1.VoiceCatalogEntry {
	out := &controlplanev1.VoiceCatalogEntry{
		Id: v.ID, Provider: v.Provider, ProviderVoiceId: v.ProviderVoiceID,
		DisplayName: v.DisplayName, Languages: v.Languages, Labels: v.Labels,
		PreviewUrl: v.PreviewURL, IsCurated: v.Curated, IsAvailable: v.Available,
	}
	if v.SyncedAt != nil {
		out.SyncedAt = v.SyncedAt.UTC().Format(time.RFC3339Nano)
	}
	return out
}

func voiceListToProto(voices []voicecatalog.Voice, last *time.Time) *controlplanev1.ListVoiceCatalogResponse {
	response := &controlplanev1.ListVoiceCatalogResponse{}
	for _, voice := range voices {
		response.Voices = append(response.Voices, voiceCatalogEntryToProto(voice))
	}
	if last != nil {
		response.LastSyncedAt = last.UTC().Format(time.RFC3339Nano)
	}
	return response
}

func (s *voiceCatalogServer) ListSelectableVoices(ctx context.Context, r *controlplanev1.ListSelectableVoicesRequest) (*controlplanev1.ListVoiceCatalogResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	voices, err := s.svc.ListSelectable(ctx, actor, r.GetLanguage())
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListSelectableVoices", err)
	}
	return voiceListToProto(voices, nil), nil
}

func (s *voiceCatalogServer) ListVoiceCatalog(ctx context.Context, _ *controlplanev1.ListVoiceCatalogRequest) (*controlplanev1.ListVoiceCatalogResponse, error) {
	admin, err := voiceCatalogAdmin(ctx)
	if err != nil {
		return nil, err
	}
	voices, last, err := s.svc.ListAll(ctx, admin)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListVoiceCatalog", err)
	}
	response := voiceListToProto(voices, last)
	response.SyncEndpoint = s.svc.Endpoint()
	return response, nil
}

func (s *voiceCatalogServer) SetVoiceCuration(ctx context.Context, r *controlplanev1.SetVoiceCurationRequest) (*controlplanev1.SetVoiceCurationResponse, error) {
	admin, err := voiceCatalogAdmin(ctx)
	if err != nil {
		return nil, err
	}
	updated, err := s.svc.SetCurated(ctx, admin, r.GetVoiceIds(), r.GetIsCurated())
	if err != nil {
		return nil, toStatus(ctx, s.log, "SetVoiceCuration", err)
	}
	return &controlplanev1.SetVoiceCurationResponse{Updated: int32(updated)}, nil
}

func (s *voiceCatalogServer) SyncVoiceCatalog(ctx context.Context, _ *controlplanev1.SyncVoiceCatalogRequest) (*controlplanev1.SyncVoiceCatalogResponse, error) {
	admin, err := voiceCatalogAdmin(ctx)
	if err != nil {
		return nil, err
	}
	result, err := s.svc.SyncElevenLabs(ctx, admin)
	if err != nil {
		return nil, toStatus(ctx, s.log, "SyncVoiceCatalog", err)
	}
	return &controlplanev1.SyncVoiceCatalogResponse{Provider: result.Provider, Seen: int32(result.Seen), Upserted: int32(result.Upserted), Withdrawn: int32(result.Withdrawn), ListingCoverage: result.Coverage}, nil
}
