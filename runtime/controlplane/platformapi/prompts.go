// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/protoadapt"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/promptcontract"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/prompts"
)

type promptsServer struct {
	controlplanev1.UnimplementedPromptsServer
	svc   *prompts.Service
	pages *page.Codec
	log   *slog.Logger
}

// promptOptions turns the lock of a request into the options of the service. The request rules guarantee that one of
// the two is given; a caller inside the service may give neither.
func promptOptions(expected *int32, force bool) []prompts.Option {
	var opts []prompts.Option
	if expected != nil {
		opts = append(opts, prompts.ExpectVersion(*expected))
	}
	if force {
		opts = append(opts, prompts.Force())
	}
	return opts
}

// promptStatus maps an error of the prompts service. A refused output contract names its nodes in the details; every
// other error is of the vocabulary of the control plane.
func (s *promptsServer) promptStatus(ctx context.Context, op string, err error) error {
	if contract, ok := errors.AsType[*prompts.ContractError](err); ok {
		st := status.New(codes.InvalidArgument, contract.Error())
		with, werr := st.WithDetails(protoadapt.MessageV1Of(contractViolations(contract.Problems)))
		if werr != nil {
			return st.Err()
		}
		return with.Err()
	}
	return toStatus(ctx, s.log, op, err)
}

func contractViolations(problems []promptcontract.Problem) *errdetails.BadRequest {
	out := &errdetails.BadRequest{}
	for _, p := range problems {
		out.FieldViolations = append(out.FieldViolations, &errdetails.BadRequest_FieldViolation{
			Field: "spec.output_schema" + p.Pointer, Description: p.Message,
		})
	}
	return out
}

func (s *promptsServer) ListPrompts(ctx context.Context, r *controlplanev1.ListPromptsRequest) (*controlplanev1.ListPromptsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, prompts.PageSpec, pageRequest("prompts", actor,
		[]string{"query=" + r.GetQuery(), "scope=" + r.GetScope(), "type=" + r.GetPromptType()}, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListPrompts", err)
	}
	result, err := s.svc.List(ctx, actor, prompts.ListParams{Query: r.GetQuery(), Scope: r.GetScope(), PromptType: r.GetPromptType(), Page: q})
	if err != nil {
		return nil, s.promptStatus(ctx, "ListPrompts", err)
	}
	out := &controlplanev1.ListPromptsResponse{
		Prompts:       make([]*controlplanev1.Prompt, 0, len(result.Prompts)),
		NextPageToken: result.NextPageToken, TotalSize: int32(result.Total), //nolint:gosec // a count of rows
	}
	for _, p := range result.Prompts {
		out.Prompts = append(out.Prompts, promptToProto(p))
	}
	return out, nil
}

func (s *promptsServer) GetPrompt(ctx context.Context, r *controlplanev1.GetPromptRequest) (*controlplanev1.Prompt, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	p, err := s.svc.Get(ctx, actor, r.GetPromptId(), r.GetVersion())
	if err != nil {
		return nil, s.promptStatus(ctx, "GetPrompt", err)
	}
	return promptToProto(p), nil
}

func (s *promptsServer) ListPromptVersions(ctx context.Context, r *controlplanev1.ListPromptVersionsRequest) (*controlplanev1.ListPromptVersionsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, prompts.VersionPageSpec, pageRequest("prompt-versions:"+r.GetPromptId(), actor, nil, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListPromptVersions", err)
	}
	result, err := s.svc.ListVersions(ctx, actor, r.GetPromptId(), q)
	if err != nil {
		return nil, s.promptStatus(ctx, "ListPromptVersions", err)
	}
	out := &controlplanev1.ListPromptVersionsResponse{
		Versions:      make([]*controlplanev1.PromptVersion, 0, len(result.Versions)),
		NextPageToken: result.NextPageToken, TotalSize: int32(result.Total), //nolint:gosec // a count of rows
	}
	for _, v := range result.Versions {
		out.Versions = append(out.Versions, &controlplanev1.PromptVersion{
			Id: v.ID, PromptId: v.PromptID, Version: v.Version, IsCurrent: v.IsCurrent, Content: v.Content, Args: promptStructs(v.Args),
			Messages: promptList(v.Messages), OutputMode: v.Mode, CreatedAt: timestamppb.New(v.CreatedAt), CreatedBy: v.CreatedBy,
			OutputSchema: promptObject(v.OutputSchema), OutputEnumValues: v.OutputEnumValues, OutputExamples: promptList(v.OutputExamples), OutputStrict: v.OutputStrict,
		})
	}
	return out, nil
}

func (s *promptsServer) CreatePrompt(ctx context.Context, r *controlplanev1.CreatePromptRequest) (*controlplanev1.SavedPrompt, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	saved, err := s.svc.Create(ctx, actor, promptSpecFromProto(r.GetSpec()))
	if err != nil {
		return nil, s.promptStatus(ctx, "CreatePrompt", err)
	}
	return savedToProto(saved), nil
}

func (s *promptsServer) UpdatePrompt(ctx context.Context, r *controlplanev1.UpdatePromptRequest) (*controlplanev1.SavedPrompt, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	saved, err := s.svc.Update(ctx, actor, r.GetPromptId(), promptSpecFromProto(r.GetSpec()), promptOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, s.promptStatus(ctx, "UpdatePrompt", err)
	}
	return savedToProto(saved), nil
}

func (s *promptsServer) DuplicatePrompt(ctx context.Context, r *controlplanev1.DuplicatePromptRequest) (*controlplanev1.Prompt, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	p, err := s.svc.Duplicate(ctx, actor, r.GetPromptId())
	if err != nil {
		return nil, s.promptStatus(ctx, "DuplicatePrompt", err)
	}
	return promptToProto(p), nil
}

func (s *promptsServer) DeletePrompt(ctx context.Context, r *controlplanev1.DeletePromptRequest) (*emptypb.Empty, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if err := s.svc.Delete(ctx, actor, r.GetPromptId(), promptOptions(r.ExpectedVersion, r.GetForce())...); err != nil {
		return nil, s.promptStatus(ctx, "DeletePrompt", err)
	}
	return &emptypb.Empty{}, nil
}

func promptSpecFromProto(in *controlplanev1.PromptSpec) prompts.Spec {
	spec := prompts.Spec{
		Name: in.GetName(), Description: in.GetDescription(), PromptType: in.GetPromptType(), Scope: in.GetScope(), Content: in.GetContent(),
		Features: in.GetFeatures().AsMap(), OutputMode: in.GetOutputMode(), OutputEnumValues: in.GetOutputEnumValues(),
		OutputStrict: in.OutputStrict,
	}
	for _, a := range in.GetArgs() {
		spec.Args = append(spec.Args, a.AsMap())
	}
	if in.GetMessages() != nil {
		spec.Messages = in.GetMessages().AsSlice()
	}
	if in.GetOutputSchema() != nil {
		spec.OutputSchema = in.GetOutputSchema().AsMap()
	}
	if in.GetOutputExamples() != nil {
		spec.OutputExamples = in.GetOutputExamples().AsSlice()
	}
	return spec
}

// promptStructs, promptList and promptObject encode JSON values. A value from the database holds JSON only, so
// encoding cannot fail on it; should it ever, the field is left out instead of failing the call. Unlike structOf, an
// empty object stays an object: a page tells a prompt without features from one that has none stated.
func promptStructs(in []map[string]any) []*structpb.Struct {
	out := make([]*structpb.Struct, 0, len(in))
	for _, m := range in {
		if s, err := structpb.NewStruct(m); err == nil {
			out = append(out, s)
		}
	}
	return out
}

func promptList(in []any) *structpb.ListValue {
	if in == nil {
		return nil
	}
	l, err := structpb.NewList(in)
	if err != nil {
		return nil
	}
	return l
}

func promptObject(in map[string]any) *structpb.Struct {
	if in == nil {
		return nil
	}
	s, err := structpb.NewStruct(in)
	if err != nil {
		return nil
	}
	return s
}

func promptToProto(p prompts.Prompt) *controlplanev1.Prompt {
	return &controlplanev1.Prompt{
		Id: p.ID, Name: p.Name, Description: p.Description, PromptType: p.PromptType, Scope: p.Scope, OwnerUserId: p.OwnerUserID,
		Features: promptObject(p.Features), Version: p.Version, VersionId: p.VersionID, VersionCount: p.VersionCount, Content: p.Content,
		Args: promptStructs(p.Args), Messages: promptList(p.Messages), OutputMode: p.OutputMode, OutputSchema: promptObject(p.OutputSchema),
		OutputEnumValues: p.OutputEnumValues, OutputExamples: promptList(p.OutputExamples), OutputStrict: p.OutputStrict,
		CreatedAt: timestamppb.New(p.CreatedAt), UpdatedAt: timestamppb.New(p.UpdatedAt),
	}
}

func savedToProto(saved prompts.Saved) *controlplanev1.SavedPrompt {
	out := &controlplanev1.SavedPrompt{Prompt: promptToProto(saved.Prompt)}
	for _, w := range saved.Warnings {
		out.Warnings = append(out.Warnings, &controlplanev1.ContractProblem{Pointer: w.Pointer, Message: w.Message})
	}
	return out
}
