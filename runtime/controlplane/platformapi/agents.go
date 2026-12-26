// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"fmt"
	"log/slog"

	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
)

type agentsServer struct {
	controlplanev1.UnimplementedAgentsServer
	svc   *agents.Service
	pages *page.Codec
	log   *slog.Logger
}

func specFromProto(s *controlplanev1.AgentSpec) agents.Spec {
	if s == nil {
		return agents.Spec{}
	}
	spec := agents.Spec{
		ModelVersionID: s.GetModelVersionId(), PromptVersionID: s.GetPromptVersionId(), PersonalityVersionID: s.GetPersonalityVersionId(),
		Strategy:      nativeStrategyFromProto(s.Strategy),
		ExecutionType: s.GetExecutionType(), InterruptOn: mapOf(s.GetInterruptOn()), RuntimeBehavior: mapOf(s.GetRuntimeBehavior()),
		VoiceSettings: mapOf(s.GetVoiceSettings()), GuardrailsInput: anyValues(s.GetGuardrailsInput()), GuardrailsOutput: anyValues(s.GetGuardrailsOutput()),
		SkillVersionIDs: s.GetSkillVersionIds(), SubAgentReleaseIDs: s.GetSubAgentReleaseIds(),
	}
	for _, p := range s.GetMcpServers() {
		spec.Servers = append(spec.Servers, agents.ServerPin{ServerID: p.GetServerId(), ServerVersionID: p.GetServerVersionId(), Tools: p.GetTools()})
	}
	for _, c := range s.GetCapabilities() {
		spec.Capabilities = append(spec.Capabilities, agents.CapabilityPin{
			Capability: c.GetCapability(), ServerID: c.GetServerId(), Tool: c.GetTool(), Access: c.GetAccess(), Input: c.GetInput(), Output: c.GetOutput(),
		})
	}
	if s.Temperature != nil {
		v := s.GetTemperature()
		spec.Temperature = &v
	}
	if s.MaxSteps != nil {
		v := int(s.GetMaxSteps())
		spec.MaxSteps = &v
	}
	if s.MaxOutputTokens != nil {
		v := int(s.GetMaxOutputTokens())
		spec.MaxOutputTokens = &v
	}
	return spec
}

func specToProto(s agents.Spec) *controlplanev1.AgentSpec {
	out := &controlplanev1.AgentSpec{
		ModelVersionId: s.ModelVersionID, PromptVersionId: s.PromptVersionID, PersonalityVersionId: s.PersonalityVersionID,
		ExecutionType: s.ExecutionType, InterruptOn: structOf(s.InterruptOn), RuntimeBehavior: structOf(s.RuntimeBehavior),
		VoiceSettings: structOf(s.VoiceSettings), GuardrailsInput: valuesOf(s.GuardrailsInput), GuardrailsOutput: valuesOf(s.GuardrailsOutput),
		SkillVersionIds: s.SkillVersionIDs, SubAgentReleaseIds: s.SubAgentReleaseIDs,
	}
	out.Strategy = nativeStrategyToProto(s.Strategy)
	for _, p := range s.Servers {
		out.McpServers = append(out.McpServers, &controlplanev1.McpServerPin{
			ServerId: p.ServerID, ServerVersionId: p.ServerVersionID, Tools: p.Tools, ServerName: p.ServerName, ServerVersion: int32(p.ServerVersion),
		})
	}
	for _, c := range s.Capabilities {
		out.Capabilities = append(out.Capabilities, &controlplanev1.AgentCapability{
			Capability: c.Capability, ServerId: c.ServerID, Tool: c.Tool, Access: c.Access, Input: c.Input, Output: c.Output,
		})
	}
	if s.Temperature != nil {
		out.Temperature = s.Temperature
	}
	if s.MaxSteps != nil {
		v := int32(*s.MaxSteps)
		out.MaxSteps = &v
	}
	if s.MaxOutputTokens != nil {
		v := int32(*s.MaxOutputTokens)
		out.MaxOutputTokens = &v
	}
	return out
}

func nativeStrategyFromProto(strategy *controlplanev1.AgentStrategy) string {
	if strategy == nil {
		return ""
	}
	switch *strategy {
	case controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK:
		return "goal_task"
	case controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT:
		return "react"
	default:
		return fmt.Sprintf("unsupported:%d", *strategy)
	}
}

func nativeStrategyToProto(strategy string) *controlplanev1.AgentStrategy {
	var value controlplanev1.AgentStrategy
	switch strategy {
	case "goal_task":
		value = controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK
	case "react":
		value = controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT
	default:
		return nil
	}
	return &value
}

func agentToProto(a agents.Agent) *controlplanev1.Agent {
	return &controlplanev1.Agent{
		Id: a.ID, Name: a.Name, Description: a.Description, CurrentReleaseId: a.CurrentReleaseID, Category: a.Category,
		Scope: a.Scope, OwnerUserId: a.OwnerUserID, Visibility: a.Visibility,
		Version: int32(a.Version), CreateTime: tpb(a.CreatedAt), UpdateTime: tpb(a.UpdatedAt),
	}
}

func draftToProto(d agents.Draft) *controlplanev1.AgentDraft {
	return &controlplanev1.AgentDraft{AgentId: d.AgentID, Revision: d.Revision, ChangedSinceVersion: d.ChangedSinceVersion, Spec: specToProto(d.Spec)}
}

func releaseToProto(r agents.Release) *controlplanev1.AgentRelease {
	return &controlplanev1.AgentRelease{
		Id: r.ID, AgentId: r.AgentID, Number: int32(r.Number), Status: r.Status,
		Digest: r.Digest, PublishTime: tpb(r.PublishedAt), Artifact: r.Artifact,
	}
}

func (s *agentsServer) CreateAgent(ctx context.Context, r *controlplanev1.CreateAgentRequest) (*controlplanev1.CreateAgentResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	a, d, receipt, err := s.svc.CreateAgentWithReceipt(ctx, actor, agents.CreateAgent{Name: r.GetName(), Description: r.GetDescription(), Category: r.GetCategory(), Scope: r.GetScope(), Spec: specFromProto(r.GetSpec()), CommandID: r.GetCommandId()})
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreateAgent", err)
	}
	response := &controlplanev1.CreateAgentResponse{}
	if a.ID != "" {
		response.Agent = agentToProto(a)
	}
	if d.AgentID != "" {
		response.Draft = draftToProto(d)
	}
	if receipt.CommandID != "" {
		response.Receipt = &controlplanev1.CreateAgentReceipt{CommandId: receipt.CommandID, PayloadDigest: receipt.PayloadDigest, AgentId: receipt.AgentID}
	}
	return response, nil
}

func (s *agentsServer) GetAgent(ctx context.Context, r *controlplanev1.GetAgentRequest) (*controlplanev1.Agent, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	a, err := s.svc.GetAgent(ctx, actor, r.GetAgentId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetAgent", err)
	}
	return agentToProto(a), nil
}

func (s *agentsServer) ListAgents(ctx context.Context, r *controlplanev1.ListAgentsRequest) (*controlplanev1.ListAgentsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, agents.PageSpec, pageRequest("agents", actor,
		[]string{"query=" + r.GetQuery(), "scope=" + r.GetScope(), "category=" + r.GetCategory()}, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListAgents", err)
	}
	list, err := s.svc.ListAgents(ctx, actor, agents.ListParams{Query: r.GetQuery(), Scope: r.GetScope(), Category: r.GetCategory(), Page: q})
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListAgents", err)
	}
	resp := &controlplanev1.ListAgentsResponse{NextPageToken: list.NextPageToken, TotalSize: int32(list.Total)} //nolint:gosec // a count of rows
	for _, a := range list.Agents {
		resp.Agents = append(resp.Agents, agentToProto(a))
	}
	return resp, nil
}

func (s *agentsServer) GetAgentDraft(ctx context.Context, r *controlplanev1.GetAgentDraftRequest) (*controlplanev1.AgentDraft, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	d, err := s.svc.GetDraft(ctx, actor, r.GetAgentId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetAgentDraft", err)
	}
	return draftToProto(d), nil
}

func (s *agentsServer) UpdateAgentDraft(ctx context.Context, r *controlplanev1.UpdateAgentDraftRequest) (*controlplanev1.AgentDraft, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	d, err := s.svc.UpdateDraft(ctx, actor, r.GetAgentId(), r.GetExpectedRevision(), specFromProto(r.GetSpec()), updateOptions(r.GetForce())...)
	if err != nil {
		return nil, toStatus(ctx, s.log, "UpdateAgentDraft", err)
	}
	return draftToProto(d), nil
}

func (s *agentsServer) CreateAgentRelease(ctx context.Context, r *controlplanev1.CreateAgentReleaseRequest) (*controlplanev1.AgentRelease, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	create := s.svc.CreateRelease
	if r.GetPreview() {
		create = s.svc.CreatePreview
	}
	v, err := create(ctx, actor, r.GetAgentId(), r.GetExpectedRevision())
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreateAgentRelease", err)
	}
	return releaseToProto(v), nil
}

func (s *agentsServer) ListAgentReleases(ctx context.Context, r *controlplanev1.ListAgentReleasesRequest) (*controlplanev1.ListAgentReleasesResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, agents.ReleasePageSpec, pageRequest("agent-releases:"+r.GetAgentId(), actor, nil, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListAgentReleases", err)
	}
	list, err := s.svc.ListReleases(ctx, actor, r.GetAgentId(), q)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListAgentReleases", err)
	}
	resp := &controlplanev1.ListAgentReleasesResponse{NextPageToken: list.NextPageToken, TotalSize: int32(list.Total)} //nolint:gosec // a count of rows
	for _, v := range list.Releases {
		resp.Releases = append(resp.Releases, releaseToProto(v))
	}
	return resp, nil
}

func (s *agentsServer) GetAgentRelease(ctx context.Context, r *controlplanev1.GetAgentReleaseRequest) (*controlplanev1.AgentRelease, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	rel, err := s.svc.GetRelease(ctx, actor, r.GetAgentId(), int(r.GetVersion()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetAgentRelease", err)
	}
	return releaseToProto(rel), nil
}

func (s *agentsServer) UpdateAgent(ctx context.Context, r *controlplanev1.UpdateAgentRequest) (*controlplanev1.Agent, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	a, err := s.svc.UpdateAgent(ctx, actor, r.GetAgentId(), agents.Metadata{Name: r.GetName(), Description: r.GetDescription(), Category: r.GetCategory(), Visibility: r.GetVisibility()},
		agentOptions(r.ExpectedVersion, r.GetForce())...)
	if err != nil {
		return nil, toStatus(ctx, s.log, "UpdateAgent", err)
	}
	return agentToProto(a), nil
}

func (s *agentsServer) DuplicateAgent(ctx context.Context, r *controlplanev1.DuplicateAgentRequest) (*controlplanev1.CreateAgentResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	a, d, err := s.svc.Duplicate(ctx, actor, r.GetAgentId(), r.GetPersonal())
	if err != nil {
		return nil, toStatus(ctx, s.log, "DuplicateAgent", err)
	}
	return &controlplanev1.CreateAgentResponse{Agent: agentToProto(a), Draft: draftToProto(d)}, nil
}

func (s *agentsServer) DeleteAgent(ctx context.Context, r *controlplanev1.DeleteAgentRequest) (*emptypb.Empty, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if err := s.svc.Delete(ctx, actor, r.GetAgentId(), agentOptions(r.ExpectedVersion, r.GetForce())...); err != nil {
		return nil, toStatus(ctx, s.log, "DeleteAgent", err)
	}
	return &emptypb.Empty{}, nil
}

// agentOptions turns the lock of a request into the options of the service. The request rules guarantee that a version of
// 1 or more, or force, is there.
func agentOptions(expected *int32, force bool) []agents.Option {
	var opts []agents.Option
	if expected != nil {
		opts = append(opts, agents.ExpectVersion(*expected))
	}
	if force {
		opts = append(opts, agents.Force())
	}
	return opts
}

// updateOptions turns the force flag of an update request into the option of the service.
func updateOptions(force bool) []agents.UpdateOption {
	if force {
		return []agents.UpdateOption{agents.Force()}
	}
	return nil
}
