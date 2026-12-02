// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"

	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/skills"
)

type skillsServer struct {
	controlplanev1.UnimplementedSkillsServer
	svc   *skills.Service
	pages *page.Codec
	log   *slog.Logger
}

// skillOptions turns the lock of a request into the options of the service. The request rules guarantee that one of
// the two is given; a caller inside the service may give neither.
func skillOptions(expected *int32, force bool) []skills.Option {
	var opts []skills.Option
	if expected != nil {
		opts = append(opts, skills.ExpectVersion(*expected))
	}
	if force {
		opts = append(opts, skills.Force())
	}
	return opts
}

func (s *skillsServer) ListSkills(ctx context.Context, r *controlplanev1.ListSkillsRequest) (*controlplanev1.ListSkillsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, skills.PageSpec, pageRequest("skills", actor,
		[]string{"query=" + r.GetQuery(), "scope=" + r.GetScope()}, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListSkills", err)
	}
	result, err := s.svc.List(ctx, actor, skills.ListParams{Query: r.GetQuery(), Scope: r.GetScope(), Page: q})
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListSkills", err)
	}
	out := &controlplanev1.ListSkillsResponse{
		Skills:        make([]*controlplanev1.Skill, 0, len(result.Skills)),
		NextPageToken: result.NextPageToken, TotalSize: int32(result.Total), //nolint:gosec // a count of rows
	}
	for _, sk := range result.Skills {
		out.Skills = append(out.Skills, skillToProto(sk))
	}
	return out, nil
}

func (s *skillsServer) GetSkill(ctx context.Context, r *controlplanev1.GetSkillRequest) (*controlplanev1.Skill, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	sk, err := s.svc.Get(ctx, actor, r.GetSkillId(), r.GetVersion())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetSkill", err)
	}
	return skillToProto(sk), nil
}

func (s *skillsServer) ListSkillVersions(ctx context.Context, r *controlplanev1.ListSkillVersionsRequest) (*controlplanev1.ListSkillVersionsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, skills.VersionPageSpec, pageRequest("skill-versions:"+r.GetSkillId(), actor, nil, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListSkillVersions", err)
	}
	result, err := s.svc.ListVersions(ctx, actor, r.GetSkillId(), q)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListSkillVersions", err)
	}
	out := &controlplanev1.ListSkillVersionsResponse{
		Versions:      make([]*controlplanev1.SkillVersion, 0, len(result.Versions)),
		NextPageToken: result.NextPageToken, TotalSize: int32(result.Total), //nolint:gosec // a count of rows
	}
	for _, v := range result.Versions {
		out.Versions = append(out.Versions, &controlplanev1.SkillVersion{
			Id: v.ID, SkillId: v.SkillID, Version: v.Version, IsCurrent: v.IsCurrent, Instructions: v.Instructions, Modality: v.Modality,
			Channels: v.Channels, Examples: v.Examples, Features: skillObject(v.Features), ToolIds: v.ToolIDs, CreatedAt: timestamppb.New(v.CreatedAt), CreatedBy: v.CreatedBy,
		})
	}
	return out, nil
}

func (s *skillsServer) CreateSkill(ctx context.Context, r *controlplanev1.CreateSkillRequest) (*controlplanev1.Skill, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	sk, err := s.svc.Create(ctx, actor, skillSpecFromProto(r.GetSpec()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreateSkill", err)
	}
	return skillToProto(sk), nil
}

func (s *skillsServer) UpdateSkill(ctx context.Context, r *controlplanev1.UpdateSkillRequest) (*controlplanev1.Skill, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	sk, err := s.svc.Update(ctx, actor, r.GetSkillId(), skillSpecFromProto(r.GetSpec()), skillOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, toStatus(ctx, s.log, "UpdateSkill", err)
	}
	return skillToProto(sk), nil
}

func (s *skillsServer) DuplicateSkill(ctx context.Context, r *controlplanev1.DuplicateSkillRequest) (*controlplanev1.Skill, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	sk, err := s.svc.Duplicate(ctx, actor, r.GetSkillId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "DuplicateSkill", err)
	}
	return skillToProto(sk), nil
}

func (s *skillsServer) DeleteSkill(ctx context.Context, r *controlplanev1.DeleteSkillRequest) (*emptypb.Empty, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if err := s.svc.Delete(ctx, actor, r.GetSkillId(), skillOptions(r.ExpectedVersion, r.GetForce())...); err != nil {
		return nil, toStatus(ctx, s.log, "DeleteSkill", err)
	}
	return &emptypb.Empty{}, nil
}

func skillSpecFromProto(in *controlplanev1.SkillSpec) skills.Spec {
	return skills.Spec{
		Name: in.GetName(), Description: in.GetDescription(), Scope: in.GetScope(), Instructions: in.GetInstructions(), Modality: in.GetModality(),
		Channels: in.GetChannels(), Examples: in.GetExamples(), Features: in.GetFeatures().AsMap(), ToolIDs: in.GetToolIds(),
	}
}

// skillObject encodes a JSON object. A value from the database holds JSON only, so encoding cannot fail on it; should it
// ever, the field is left out instead of failing the call. Unlike structOf, an empty object stays an object: a page tells
// a skill without features from one that has none stated.
func skillObject(in map[string]any) *structpb.Struct {
	if in == nil {
		return nil
	}
	s, err := structpb.NewStruct(in)
	if err != nil {
		return nil
	}
	return s
}

func skillToProto(s skills.Skill) *controlplanev1.Skill {
	return &controlplanev1.Skill{
		Id: s.ID, Name: s.Name, Description: s.Description, Scope: s.Scope, OwnerUserId: s.OwnerUserID, Version: s.Version, VersionId: s.VersionID,
		VersionCount: s.VersionCount, Instructions: s.Instructions, Modality: s.Modality, Channels: s.Channels, Examples: s.Examples,
		Features: skillObject(s.Features), ToolIds: s.ToolIDs, CreatedAt: timestamppb.New(s.CreatedAt), UpdatedAt: timestamppb.New(s.UpdatedAt),
	}
}
