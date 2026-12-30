// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"fmt"
	"io"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// `robotelos get agent NAME -o yaml` writes the current draft of an agent as the Agent file `apply -f` reads, so that the
// printed file applies as unchanged. The spec has exactly the keys parseAgent reads. Model, prompt, personality and skills
// are printed as the version ids the draft stores, sub-agents as the release ids and servers[].version as the server
// version id with servers[].server as the server id, so a re-apply never moves the agent to a newer version (owner decision of 2026-12-06 on issue 226). An unset
// value is left out: the server tells an unset temperature from a set 0, so a written 0 would change the agent. Stored
// guardrails have no key in the file, so get refuses such an agent instead of printing a file that would hide them.

// agentDoc is the Agent file get writes.
type agentDoc struct {
	APIVersion string         `yaml:"apiVersion"`
	Kind       string         `yaml:"kind"`
	Metadata   agentDocMeta   `yaml:"metadata"`
	Spec       agentDocSpec   `yaml:"spec"`
	Status     agentDocStatus `yaml:"status"`
}

type agentDocMeta struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description,omitempty"`
	Category    string `yaml:"category,omitempty"`
	Scope       string `yaml:"scope,omitempty"`
}

// agentDocSpec holds the keys of agentFile.Spec, each left out when the draft does not set it.
type agentDocSpec struct {
	Model           string            `yaml:"model"`
	Prompt          string            `yaml:"prompt,omitempty"`
	Personality     string            `yaml:"personality,omitempty"`
	Skills          []string          `yaml:"skills,omitempty"`
	SubAgents       []string          `yaml:"subAgents,omitempty"`
	Servers         []agentDocServer  `yaml:"servers,omitempty"`
	Capabilities    []agentCapability `yaml:"capabilities,omitempty"`
	Temperature     *float64          `yaml:"temperature,omitempty"`
	MaxSteps        *int32            `yaml:"maxSteps,omitempty"`
	MaxOutputTokens *int32            `yaml:"maxOutputTokens,omitempty"`
	ExecutionType   string            `yaml:"executionType,omitempty"`
	Strategy        string            `yaml:"strategy,omitempty"`
	InterruptOn     map[string]any    `yaml:"interruptOn,omitempty"`
	RuntimeBehavior map[string]any    `yaml:"runtimeBehavior,omitempty"`
	VoiceSettings   map[string]any    `yaml:"voiceSettings,omitempty"`
}

// agentDocServer is one pin. A server a skill added is printed like any other: applied again, it stays pinned even when
// the skill is later removed.
type agentDocServer struct {
	Server  string   `yaml:"server"`
	Version string   `yaml:"version,omitempty"`
	Tools   []string `yaml:"tools,omitempty"`
}

// agentDocStatus is what the server stores about the draft, for people to read. Apply ignores it.
type agentDocStatus struct {
	Revision            int64  `yaml:"revision"`
	CurrentRelease      string `yaml:"currentRelease,omitempty"`
	ChangedSinceRelease bool   `yaml:"changedSinceRelease"`
}

// agentDocument builds the file of an agent from its record and its draft.
func agentDocument(a *controlplanev1.Agent, d *controlplanev1.AgentDraft) (agentDoc, error) {
	s := d.GetSpec()
	for _, g := range []struct {
		field string
		n     int
	}{{"guardrails_input", len(s.GetGuardrailsInput())}, {"guardrails_output", len(s.GetGuardrailsOutput())}} {
		if g.n > 0 {
			return agentDoc{}, fmt.Errorf("agent %q has stored guardrails (%s), which an Agent file has no key for; nothing was written", a.GetName(), g.field)
		}
	}
	spec := agentDocSpec{
		Model: s.GetModelVersionId(), Prompt: s.GetPromptVersionId(), Personality: s.GetPersonalityVersionId(),
		Skills: s.GetSkillVersionIds(), SubAgents: s.GetSubAgentReleaseIds(),
		Temperature: s.Temperature, MaxSteps: s.MaxSteps, MaxOutputTokens: s.MaxOutputTokens, ExecutionType: s.GetExecutionType(),
		InterruptOn: structMap(s.GetInterruptOn()), RuntimeBehavior: structMap(s.GetRuntimeBehavior()), VoiceSettings: structMap(s.GetVoiceSettings()),
	}
	switch s.GetStrategy() {
	case controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK:
		spec.Strategy = "goal_task"
	case controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT:
		spec.Strategy = "react"
	case controlplanev1.AgentStrategy_AGENT_STRATEGY_UNSPECIFIED:
	default:
		return agentDoc{}, fmt.Errorf("agent %q has the strategy %s, which an Agent file has no value for; nothing was written", a.GetName(), s.GetStrategy())
	}
	// The server is printed by id like every other reference: apply passes an id unchanged, so a pin to a server archived
	// later still applies, while a name resolves among the active servers only.
	for _, p := range s.GetMcpServers() {
		spec.Servers = append(spec.Servers, agentDocServer{Server: p.GetServerId(), Version: p.GetServerVersionId(), Tools: p.GetTools()})
	}
	for _, c := range s.GetCapabilities() {
		spec.Capabilities = append(spec.Capabilities, agentCapability{
			Capability: c.GetCapability(), Server: c.GetServerId(), Tool: c.GetTool(), Access: c.GetAccess(), Input: c.GetInput(), Output: c.GetOutput(),
		})
	}
	return agentDoc{
		APIVersion: apiVersion, Kind: "Agent",
		Metadata: agentDocMeta{Name: a.GetName(), Description: a.GetDescription(), Category: a.GetCategory(), Scope: a.GetScope()},
		Spec:     spec,
		Status:   agentDocStatus{Revision: d.GetRevision(), CurrentRelease: a.GetCurrentReleaseId(), ChangedSinceRelease: d.GetChangedSinceVersion()},
	}, nil
}

// writeAgentDocs reads the draft of every agent and writes one document each. Nothing is written when one of them fails.
func writeAgentDocs(ctx context.Context, c platformClients, acct string, stdout io.Writer, agents []*controlplanev1.Agent) error {
	docs, names := make([]any, 0, len(agents)), make([]string, 0, len(agents))
	for _, a := range agents {
		d, err := c.Agents.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: acct, AgentId: a.GetId()})
		if err != nil {
			return fmt.Errorf("read the draft of agent %q: %w", a.GetName(), err)
		}
		doc, err := agentDocument(a, d)
		if err != nil {
			return err
		}
		docs, names = append(docs, doc), append(names, a.GetName())
	}
	return writeYAMLDocs(stdout, names, docs)
}

// writeAgentNames writes agent/NAME for every agent.
func writeAgentNames(stdout io.Writer, agents []*controlplanev1.Agent) error {
	for _, a := range agents {
		if _, err := fmt.Fprintf(stdout, "agent/%s\n", a.GetName()); err != nil {
			return err
		}
	}
	return nil
}
