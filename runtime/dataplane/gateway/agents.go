// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"slices"

	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/compose"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// GoalAgentID is the id under which clients address the goal agent.
const GoalAgentID = "concierge"

// agents returns the agents the gateway serves and the models it opened (nil for the mock). The goal agent interprets every turn with a
// model, has the narrator write every reply and submits runs to the engine; it never falls
// back to a script. The mock is served only when the configuration asks for it by name.
func agents(ctx context.Context, cfg Config, conversations store.Store, appDB *sql.DB, logger *slog.Logger) ([]server.AgentSpec, *models.Models, error) {
	if cfg.Agent == AgentMock || cfg.Agent == "" {
		return []server.AgentSpec{{
			ID: "mock", Version: "1", Display: "Mock agent", Agent: mockagent.Agent{Delay: cfg.MockAgentDelay},
		}}, nil, nil
	}
	ms, err := models.Open(ctx, cfg.Models)
	if err != nil {
		return nil, nil, fmt.Errorf("open the models of the goal agent: %w", err)
	}
	agent, _, err := compose.Agent(compose.AgentConfig{
		Conversations: conversations, DB: appDB, AgentID: GoalAgentID, Environment: cfg.Environment, AdmissionsPerMinute: cfg.GoalAdmissionsPerMinute,
		Models:       compose.Models{Interpreter: ms.Interpreter(), Narrator: ms.Narrator(), Chooser: ms.Chooser(), Contacts: ms.Contacts()},
		Capabilities: capabilityIDs(cfg),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("build the goal agent: %w", err)
	}
	return []server.AgentSpec{{ID: GoalAgentID, Version: "1", Display: "Concierge", Agent: guard(agent, logger), Personal: cfg.personal(GoalAgentID)}}, ms, nil
}

// personal reports whether the configuration makes the agent personal (ADR 0063).
func (c Config) personal(agentID string) bool { return slices.Contains(c.PersonalAgents, agentID) }

// guard puts a circuit breaker in front of the goal agent. Its models run on a server that can be down;
// without the breaker every turn waits for that server to fail and adds its call to the load of a server
// that is struggling. Only an outage of the model server counts (models.IsOutage); the turn that meets an
// open breaker goes back to the queue and is tried again after the worker's backoff.
func guard(agent server.Agent, logger *slog.Logger) server.Agent {
	return server.NewCircuitBreaker(agent, server.BreakerConfig{
		IsFailure: models.IsOutage,
		OnChange: func(from, to server.BreakerState) {
			logger.Warn("the circuit breaker of the goal agent changed", "from", from.String(), "to", to.String())
		},
	})
}

// capabilityIDs are the ids the interpreter is shown for orientation until an engine has said what it offers (engine.PublishOffer): the
// product's, and agent.create_draft where the deployment offers it.
func capabilityIDs(cfg Config) []string {
	ids := capabilities.IDs()
	if cfg.AuthoringCapability {
		ids = append(ids, capabilities.AgentCreateDraft)
	}
	return ids
}

// inspectionIDs are the ids the inspection counts operations of.
func inspectionIDs(cfg Config) []string {
	ids := capabilities.IDsWithTest()
	if cfg.AuthoringCapability {
		ids = append(ids, capabilities.AgentCreateDraft)
	}
	return ids
}
