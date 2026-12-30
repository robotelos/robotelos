// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/domain/selector"
)

type engineAdmitter struct {
	p           *Provider
	environment string
}

// ForEngine returns the engine's view of the provider for one environment: a run that names an agent acts for the
// release its conversation is pinned to.
func (p *Provider) ForEngine(environment string) engine.AgentAdmitter {
	return engineAdmitter{p: p, environment: environment}
}

// Admit implements engine.AgentAdmitter. It does not yet say that a personal agent's conversation follows the eligible release
// or name its cohort (ADR 0063 decisions 1 and 3): the engine admits no release in production, and when it does, it must pass
// both as the release agent does, and admit again only between two steps.
func (a engineAdmitter) Admit(ctx context.Context, accountID, agentID, conversationID string, origin engine.Origin) (engine.Agent, error) {
	adm, err := a.p.Admit(ctx, accountID, agentID, a.environment, split.Conversation{ID: conversationID, Attributes: split.Attributes{Channel: origin.Channel, CallerClass: origin.CallerClass, Labels: routableLabels(origin.Labels), Principal: origin.Principal}})
	if err != nil {
		return engine.Agent{}, err
	}
	c := adm.Config
	var pins []engine.Pin
	for _, p := range c.Capabilities {
		pins = append(pins, engine.Pin{
			Capability: p.Capability, ContractVersion: p.ContractVersion, ServerID: p.ServerID, Tool: p.Tool,
			Access: p.Access, ReadOnlyHint: p.ReadOnlyHint, Input: p.Input, Output: p.Output,
		})
	}
	agent := engine.Agent{
		Digest: adm.Choice.Release.Digest, Variant: string(adm.Choice.Variant),
		Provider: c.Model.Provider, Model: c.Model.Name, Parameters: c.Model.Parameters, SecretRef: c.Model.SecretRef,
		Instructions: c.Instructions, Personality: c.Personality,
		EffectiveRevision: adm.Choice.Release.EffectiveRevision, QuestionLimit: c.QuestionLimit, Capabilities: pins,
	}
	if c.Strategy != steps.StrategyReact {
		return agent, nil
	}
	// Only a provider built with WithReact admits a react release, so what follows is the engine's own path. The release
	// must be the agent's own and one of the two variants a pin can hold: anything else is a release that was not
	// meant for this run, refused for good.
	if !strings.EqualFold(c.AgentID, agentID) {
		return engine.Agent{}, &refusedError{cause: errReactAgent}
	}
	if adm.Choice.Variant != split.Stable && adm.Choice.Variant != split.Candidate {
		return engine.Agent{}, &refusedError{cause: errReactVariant}
	}
	agent.Strategy = steps.StrategyReact
	agent.React = reactSpec(agentID, adm)
	return agent, nil
}

// The refusals of a run whose release is not the one it is entitled to. They name neither agent nor release.
var (
	errReactAgent   = errors.New("the release belongs to another agent")
	errReactVariant = errors.New("the release is neither the stable nor a candidate release")
)

// reactSpec is what a ReAct run reads from its release: the pins of its tools, the step limit and the timeout of a
// call. It is built per admission and shares no memory with the cached verdict, so that a run cannot change what the
// next one reads. A call needs approval unless the release says it does not; none forwards the user's token (the
// release check refused such a server) and none is known to be read only.
func reactSpec(agentID string, adm Admission) *react.Spec {
	timeout := adm.Config.ToolCallTimeout.Milliseconds()
	spec := &react.Spec{AgentID: agentID, ReleaseDigest: adm.Choice.Release.Digest, MaxSteps: adm.Config.MaxSteps}
	for _, t := range adm.React.Tools {
		needs := t.NeedsApproval
		spec.Tools = append(spec.Tools, react.Tool{
			ServerID: t.ServerID, ServerVersionID: t.ServerVersionID, Server: t.Server,
			Name: t.Name, ToolVersionID: t.VersionID, TimeoutMS: timeout,
			NeedsApproval: &needs, Description: t.Description, InputSchema: bytes.Clone(t.InputSchema),
		})
	}
	return spec
}

// routableLabels keeps the claims a rollout's match can read: a label the selector rules accept, outside the
// names the server owns. A claim that is not (an e-mail address, a value with spaces) is dropped rather than
// failing the conversation: the operator chose which claims to keep, and the user chose none of them.
func routableLabels(claims map[string]string) map[string]string {
	var out map[string]string
	for k, v := range claims {
		if strings.HasPrefix(k, split.Reserved) || selector.ValidateLabels(map[string]string{k: v}) != nil {
			continue
		}
		if out == nil {
			out = make(map[string]string, len(claims))
		}
		out[k] = v
	}
	if len(out) > selector.MaxLabels {
		return nil
	}
	return out
}
