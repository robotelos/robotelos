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
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

type deploymentsServer struct {
	controlplanev1.UnimplementedDeploymentsServer
	svc *deploy.Service
	log *slog.Logger
}

func deploymentToProto(d deploy.Deployment) *controlplanev1.Deployment {
	return &controlplanev1.Deployment{
		Id: d.ID, AgentId: d.AgentID, Environment: d.EnvironmentName, Kind: d.Kind, Status: d.Status, Version: int32(d.VersionNumber),
		ReleaseId: d.ReleaseID, Digest: d.Digest, Generation: d.Generation, PromotionId: d.PromotionID, StartTime: tpb(d.StartedAt),
	}
}

func (s *deploymentsServer) ListEnvironments(ctx context.Context, r *controlplanev1.ListEnvironmentsRequest) (*controlplanev1.ListEnvironmentsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	envs, err := s.svc.ListEnvironments(ctx, actor)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListEnvironments", err)
	}
	resp := &controlplanev1.ListEnvironmentsResponse{}
	for _, e := range envs {
		resp.Environments = append(resp.Environments, environmentToProto(e))
	}
	return resp, nil
}

func environmentToProto(e deploy.Environment) *controlplanev1.Environment {
	return &controlplanev1.Environment{
		Id: e.ID, Name: e.Name, Type: e.Type, Label: e.Label, Enabled: e.Enabled,
		PromotionRequiresEvaluation: e.PromotionRequiresEvaluation, PromotionRequiresApproval: e.PromotionRequiresApproval,
		PromotionApproverRoles: e.PromotionApproverRoles, PromotionMinApprovals: int32(e.PromotionMinApprovals),
		ProgressDeadlineSeconds: int32(e.ProgressDeadline / time.Second), Version: int32(e.Version),
	}
}

func (s *deploymentsServer) environment(ctx context.Context, method string, actor core.Actor, name string) (*controlplanev1.Environment, error) {
	envs, err := s.svc.ListEnvironments(ctx, actor)
	if err != nil {
		return nil, toStatus(ctx, s.log, method, err)
	}
	for _, e := range envs {
		if e.Name == name {
			return environmentToProto(e), nil
		}
	}
	return &controlplanev1.Environment{Name: name}, nil
}

func (s *deploymentsServer) SetEnvironmentEnabled(ctx context.Context, r *controlplanev1.SetEnvironmentEnabledRequest) (*controlplanev1.Environment, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	opts, err := environmentOptions(r.ExpectedVersion, r.GetForce())
	if err != nil {
		return nil, err
	}
	if err := s.svc.SetEnvironmentEnabled(ctx, actor, r.GetEnvironment(), r.GetEnabled(), opts...); err != nil {
		return nil, toStatus(ctx, s.log, "SetEnvironmentEnabled", err)
	}
	return s.environment(ctx, "SetEnvironmentEnabled", actor, r.GetEnvironment())
}

func (s *deploymentsServer) SetPromotionPolicy(ctx context.Context, r *controlplanev1.SetPromotionPolicyRequest) (*controlplanev1.Environment, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	opts, err := environmentOptions(r.ExpectedVersion, r.GetForce())
	if err != nil {
		return nil, err
	}
	p := r.GetPolicy()
	if err := s.svc.SetPromotionPolicy(ctx, actor, r.GetEnvironment(), deploy.PromotionPolicy{
		RequireEvaluation: p.GetRequireEvaluation(), RequireApproval: p.GetRequireApproval(), ApproverRoles: p.GetApproverRoles(), MinApprovals: int(p.GetMinApprovals()),
		ProgressDeadline: time.Duration(p.GetProgressDeadlineSeconds()) * time.Second,
	}, opts...); err != nil {
		return nil, toStatus(ctx, s.log, "SetPromotionPolicy", err)
	}
	return s.environment(ctx, "SetPromotionPolicy", actor, r.GetEnvironment())
}

func (s *deploymentsServer) DeployAgentRelease(ctx context.Context, r *controlplanev1.DeployAgentReleaseRequest) (*controlplanev1.Deployment, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	d, err := s.svc.Deploy(ctx, actor, deploy.DeployInput{AgentID: r.GetAgentId(), VersionNumber: int(r.GetVersion()), Environment: r.GetEnvironment(), ExpectedGeneration: r.GetExpectedGeneration()})
	if err != nil {
		return nil, toStatus(ctx, s.log, "DeployAgentRelease", err)
	}
	return deploymentToProto(d), nil
}

func (s *deploymentsServer) RollbackDeployment(ctx context.Context, r *controlplanev1.RollbackDeploymentRequest) (*controlplanev1.Deployment, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	d, err := s.svc.Rollback(ctx, actor, deploy.RollbackInput{AgentID: r.GetAgentId(), Environment: r.GetEnvironment(), ExpectedGeneration: r.GetExpectedGeneration()})
	if err != nil {
		return nil, toStatus(ctx, s.log, "RollbackDeployment", err)
	}
	return deploymentToProto(d), nil
}

func (s *deploymentsServer) RevokeDeployment(ctx context.Context, r *controlplanev1.RevokeDeploymentRequest) (*controlplanev1.Deployment, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	d, err := s.svc.Revoke(ctx, actor, r.GetAgentId(), r.GetEnvironment(), r.GetExpectedGeneration())
	if err != nil {
		return nil, toStatus(ctx, s.log, "RevokeDeployment", err)
	}
	return deploymentToProto(d), nil
}

func (s *deploymentsServer) GetDeploymentStatus(ctx context.Context, r *controlplanev1.GetDeploymentStatusRequest) (*controlplanev1.DeploymentStatus, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	st, err := s.svc.Status(ctx, actor, r.GetAgentId(), r.GetEnvironment())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetDeploymentStatus", err)
	}
	out := &controlplanev1.DeploymentStatus{
		AgentId: st.Desired.AgentID, Environment: st.Desired.Environment, Version: int32(st.Desired.VersionNumber),
		Digest: st.Desired.Digest, DesiredGeneration: st.DesiredGeneration, DesiredState: st.Desired.State, Phase: string(st.Phase), Message: st.Message,
	}
	for _, o := range st.Observations {
		out.Observations = append(out.Observations, &controlplanev1.FleetObservation{FleetId: o.FleetID, Generation: o.Generation, Phase: o.Phase, Digest: o.Digest, Message: o.Message, CandidateDigest: o.CandidateDigest, CandidatePercent: int32(o.CandidatePercent)})
	}
	return out, nil
}

func (s *deploymentsServer) ListDeployments(ctx context.Context, r *controlplanev1.ListDeploymentsRequest) (*controlplanev1.ListDeploymentsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	list, err := s.svc.History(ctx, actor, r.GetAgentId(), r.GetEnvironment(), int(r.GetPageSize()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListDeployments", err)
	}
	resp := &controlplanev1.ListDeploymentsResponse{}
	for _, d := range list {
		resp.Deployments = append(resp.Deployments, deploymentToProto(d))
	}
	return resp, nil
}

func (s *deploymentsServer) RecordEvaluation(ctx context.Context, r *controlplanev1.RecordEvaluationRequest) (*controlplanev1.Evaluation, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	var evidence map[string]any
	if r.GetEvidence() != nil {
		evidence = r.GetEvidence().AsMap()
	}
	e, err := s.svc.RecordEvaluation(ctx, actor, deploy.EvaluationInput{
		AgentID: r.GetAgentId(), VersionNumber: int(r.GetVersion()), Environment: r.GetEnvironment(),
		Name: r.GetName(), Passed: r.GetPassed(), Evidence: evidence,
	})
	if err != nil {
		return nil, toStatus(ctx, s.log, "RecordEvaluation", err)
	}
	return &controlplanev1.Evaluation{Id: e.ID}, nil
}

// environmentOptions turns the lock fields of a change of an environment into options of the service. Every change
// names the version it was built on or forces: a change that does neither could overwrite what another user just did.
func environmentOptions(expected *int32, force bool) ([]deploy.EnvOption, error) {
	if expected == nil && !force {
		return nil, status.Error(codes.InvalidArgument, "name the version of the environment the change was built on (expected_version), or set force")
	}
	var opts []deploy.EnvOption
	if expected != nil {
		opts = append(opts, deploy.ExpectVersion(int(*expected)))
	}
	if force {
		opts = append(opts, deploy.ForceUpdate())
	}
	return opts, nil
}
