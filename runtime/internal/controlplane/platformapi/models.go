// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"
	"strconv"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/models"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/secretintake"
)

// CredentialLinks issues one-time links to the credential intake. secretintake.Intake is one.
type CredentialLinks interface {
	Issue(ctx context.Context, actor core.Actor, ref string) (secretintake.Link, error)
}

type modelsServer struct {
	controlplanev1.UnimplementedModelsServer
	svc   *models.Service
	links CredentialLinks
	pages *page.Codec
	log   *slog.Logger
}

func modelSpecFromProto(s *controlplanev1.ModelSpec) models.Spec {
	if s == nil {
		return models.Spec{}
	}
	return models.Spec{
		Name: s.GetName(), ModelType: s.GetModelType(), Provider: s.GetProvider(), ProviderModelID: s.GetProviderModelId(),
		AuthStrategy: s.GetAuthStrategy(), AuthConfig: mapOf(s.GetAuthConfig()), Labels: s.GetLabels(),
		ContextWindow: s.ContextWindow, MaxOutputTokens: s.MaxOutputTokens, Capabilities: s.GetCapabilities(),
	}
}

func modelToProto(m models.Model) *controlplanev1.Model {
	return &controlplanev1.Model{
		Id: m.ID, Name: m.Name, ModelType: m.ModelType, Provider: m.Provider, ProviderModelId: m.ProviderModelID, AuthStrategy: m.AuthStrategy,
		AuthConfig: structOf(m.AuthConfig), Labels: m.Labels, IsActive: m.IsActive, ContextWindow: m.ContextWindow, MaxOutputTokens: m.MaxOutputTokens,
		Capabilities: m.Capabilities, HasCredential: m.HasCredential, Version: m.Version, VersionId: m.VersionID, SecretRef: m.SecretRef,
		CreatedAt: tpb(m.CreatedAt), UpdatedAt: tpb(m.UpdatedAt),
	}
}

// modelOptions turns the lock of a request into the options of the service. The request rules guarantee that one of
// the two is given; a caller inside the service may give neither.
func modelOptions(expected *int32, force bool) []models.Option {
	var opts []models.Option
	if expected != nil {
		opts = append(opts, models.ExpectVersion(*expected))
	}
	if force {
		opts = append(opts, models.Force())
	}
	return opts
}

func (s *modelsServer) ListModels(ctx context.Context, r *controlplanev1.ListModelsRequest) (*controlplanev1.ListModelsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, models.PageSpec, pageRequest("models", actor,
		[]string{"archived=" + strconv.FormatBool(r.GetIncludeArchived()), "query=" + r.GetQuery()}, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListModels", err)
	}
	list, err := s.svc.List(ctx, actor, models.ListParams{IncludeArchived: r.GetIncludeArchived(), Query: r.GetQuery(), Page: q})
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListModels", err)
	}
	resp := &controlplanev1.ListModelsResponse{NextPageToken: list.NextPageToken, TotalSize: int32(list.Total)} //nolint:gosec // a count of rows
	for _, m := range list.Models {
		resp.Models = append(resp.Models, modelToProto(m))
	}
	return resp, nil
}

func (s *modelsServer) GetModel(ctx context.Context, r *controlplanev1.GetModelRequest) (*controlplanev1.Model, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	m, err := s.svc.Get(ctx, actor, r.GetModelId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetModel", err)
	}
	return modelToProto(m), nil
}

func (s *modelsServer) CreateModel(ctx context.Context, r *controlplanev1.CreateModelRequest) (*controlplanev1.Model, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	m, err := s.svc.Create(ctx, actor, modelSpecFromProto(r.GetSpec()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreateModel", err)
	}
	return modelToProto(m), nil
}

func (s *modelsServer) UpdateModel(ctx context.Context, r *controlplanev1.UpdateModelRequest) (*controlplanev1.Model, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	m, err := s.svc.Update(ctx, actor, r.GetModelId(), modelSpecFromProto(r.GetSpec()), modelOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, toStatus(ctx, s.log, "UpdateModel", err)
	}
	return modelToProto(m), nil
}

func (s *modelsServer) ArchiveModel(ctx context.Context, r *controlplanev1.ArchiveModelRequest) (*controlplanev1.Model, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	m, err := s.svc.Archive(ctx, actor, r.GetModelId(), modelOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ArchiveModel", err)
	}
	return modelToProto(m), nil
}

func (s *modelsServer) UnarchiveModel(ctx context.Context, r *controlplanev1.UnarchiveModelRequest) (*controlplanev1.Model, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	m, err := s.svc.Unarchive(ctx, actor, r.GetModelId(), modelOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, toStatus(ctx, s.log, "UnarchiveModel", err)
	}
	return modelToProto(m), nil
}

func (s *modelsServer) DeleteModel(ctx context.Context, r *controlplanev1.DeleteModelRequest) (*emptypb.Empty, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if err := s.svc.Delete(ctx, actor, r.GetModelId(), modelOptions(r.ExpectedVersion, r.GetForce())...); err != nil {
		return nil, toStatus(ctx, s.log, "DeleteModel", err)
	}
	return &emptypb.Empty{}, nil
}

func (s *modelsServer) CreateModelCredentialLink(ctx context.Context, r *controlplanev1.CreateModelCredentialLinkRequest) (*controlplanev1.ModelCredentialLink, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if s.links == nil {
		return nil, status.Error(codes.FailedPrecondition, "the credential intake is not configured on this server (it needs a secret store)")
	}
	m, err := s.svc.Get(ctx, actor, r.GetModelId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreateModelCredentialLink", err)
	}
	if m.AuthStrategy == models.AuthStrategyNone {
		return nil, status.Error(codes.FailedPrecondition, "this model takes no credential (auth strategy none): there is nothing to type")
	}
	link, err := s.links.Issue(ctx, actor, m.SecretRef)
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreateModelCredentialLink", err)
	}
	return &controlplanev1.ModelCredentialLink{SecretRef: m.SecretRef, Url: link.URL, ExpiresAt: tpb(link.ExpiresAt)}, nil
}
