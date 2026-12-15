// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"
	"time"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
)

type rolloutsServer struct {
	controlplanev1.UnimplementedAgentRolloutsServer
	svc *deploy.Service
	log *slog.Logger
}

func rolloutToProto(r deploy.Rollout) *controlplanev1.AgentRollout {
	spec := &controlplanev1.AgentRolloutSpec{}
	if r.Spec.Version != nil {
		v := int32(*r.Spec.Version)
		spec.Version = &v
	}
	spec.Strategy = strategyToProto(r.Spec.Strategy)
	spec.Paused = r.Spec.Paused
	spec.Revoked = r.Spec.Revoked
	for _, c := range r.Spec.Connections {
		spec.Connections = append(spec.Connections, &controlplanev1.RolloutConnection{Server: c.Server, BindingVersion: int32(c.BindingVersion), Scope: c.Scope})
	}
	st := &controlplanev1.AgentRolloutStatus{
		State: r.Status.State, Digest: r.Status.Digest, CurrentVersion: int32(r.Status.CurrentVersion), PreviousVersion: int32(r.Status.PreviousVersion),
		ObservedGeneration: r.Status.ObservedGeneration, Phase: string(r.Status.Phase), Message: r.Status.Message, PendingPromotion: r.Status.PendingPromotion,
		CandidateVersion: int32(r.Status.CandidateVersion), CurrentStep: int32(r.Status.CurrentStep), Paused: r.Status.Paused,
	}
	if !r.Status.NextStepAt.IsZero() {
		st.NextStepAt = tpb(r.Status.NextStepAt)
	}
	if r.Status.Split != nil {
		st.Split = &controlplanev1.Split{Percent: int32(r.Status.Split.Percent), Match: r.Status.Split.Match}
	}
	for _, o := range r.Status.Observations {
		st.Observations = append(st.Observations, &controlplanev1.FleetObservation{FleetId: o.FleetID, Generation: o.Generation, Phase: o.Phase, Digest: o.Digest, Message: o.Message, CandidateDigest: o.CandidateDigest, CandidatePercent: int32(o.CandidatePercent)})
	}
	return &controlplanev1.AgentRollout{AgentId: r.AgentID, Environment: r.Environment, Generation: r.Generation, Spec: spec, Status: st}
}

func strategyToProto(s deploy.Strategy) *controlplanev1.RolloutStrategy {
	out := &controlplanev1.RolloutStrategy{Type: s.Type, Match: s.Match, AutoPromote: s.AutoPromote}
	for _, st := range s.Steps {
		step := &controlplanev1.CanaryStep{Percent: int32(st.Percent), Match: st.Match}
		if st.Pause > 0 {
			step.Pause = st.Pause.String()
		}
		out.Steps = append(out.Steps, step)
	}
	return out
}

func strategyFromProto(p *controlplanev1.RolloutStrategy) (deploy.Strategy, error) {
	s := deploy.Strategy{Type: p.GetType(), Match: p.GetMatch(), AutoPromote: p.GetAutoPromote()}
	for i, st := range p.GetSteps() {
		step := deploy.Step{Percent: int(st.GetPercent()), Match: st.GetMatch()}
		if st.GetPause() != "" {
			d, err := time.ParseDuration(st.GetPause())
			if err != nil {
				return s, core.Errorf(core.ErrInvalid, "step %d: pause %q is not a duration such as 10m", i+1, st.GetPause())
			}
			step.Pause = d
		}
		s.Steps = append(s.Steps, step)
	}
	return s, nil
}

func (s *rolloutsServer) ApplyAgentRollout(ctx context.Context, r *controlplanev1.ApplyAgentRolloutRequest) (*controlplanev1.AgentRollout, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	in := deploy.ApplyRolloutInput{AgentID: r.GetAgentId(), Environment: r.GetEnvironment(), ExpectedGeneration: r.ExpectedGeneration}
	if r.GetSpec().Version != nil {
		v := int(r.GetSpec().GetVersion())
		in.Spec.Version = &v
	}
	strategy, err := strategyFromProto(r.GetSpec().GetStrategy())
	if err != nil {
		return nil, toStatus(ctx, s.log, "ApplyAgentRollout", err)
	}
	in.Spec.Strategy, in.Spec.Paused, in.Spec.Revoked = strategy, r.GetSpec().GetPaused(), r.GetSpec().GetRevoked()
	for _, c := range r.GetSpec().GetConnections() {
		in.Spec.Connections = append(in.Spec.Connections, deploy.RolloutConnection{Server: c.GetServer(), BindingVersion: int(c.GetBindingVersion()), Scope: c.GetScope()})
	}
	out, err := s.svc.ApplyRollout(ctx, actor, in)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ApplyAgentRollout", err)
	}
	return rolloutToProto(out), nil
}

func (s *rolloutsServer) AdvanceAgentRollout(ctx context.Context, r *controlplanev1.AdvanceAgentRolloutRequest) (*controlplanev1.AgentRollout, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	out, err := s.svc.AdvanceRollout(ctx, actor, deploy.AdvanceInput{AgentID: r.GetAgentId(), Environment: r.GetEnvironment(), ExpectedGeneration: r.ExpectedGeneration})
	if err != nil {
		return nil, toStatus(ctx, s.log, "AdvanceAgentRollout", err)
	}
	return rolloutToProto(out), nil
}

func (s *rolloutsServer) GetAgentRollout(ctx context.Context, r *controlplanev1.GetAgentRolloutRequest) (*controlplanev1.AgentRollout, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	out, err := s.svc.GetRollout(ctx, actor, r.GetAgentId(), r.GetEnvironment())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetAgentRollout", err)
	}
	return rolloutToProto(out), nil
}

func (s *rolloutsServer) ListAgentRolloutRevisions(ctx context.Context, r *controlplanev1.ListAgentRolloutRevisionsRequest) (*controlplanev1.ListAgentRolloutRevisionsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	list, err := s.svc.ListRolloutRevisions(ctx, actor, r.GetAgentId(), r.GetEnvironment(), int(r.GetPageSize()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListAgentRolloutRevisions", err)
	}
	resp := &controlplanev1.ListAgentRolloutRevisionsResponse{}
	for _, d := range list {
		resp.Revisions = append(resp.Revisions, deploymentToProto(d))
	}
	return resp, nil
}

func (s *rolloutsServer) RevokeAgentRollout(ctx context.Context, r *controlplanev1.RevokeAgentRolloutRequest) (*controlplanev1.AgentRollout, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	out, err := s.svc.RevokeRollout(ctx, actor, r.GetAgentId(), r.GetEnvironment(), r.ExpectedGeneration)
	if err != nil {
		return nil, toStatus(ctx, s.log, "RevokeAgentRollout", err)
	}
	return rolloutToProto(out), nil
}
