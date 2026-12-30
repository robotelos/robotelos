// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"fmt"
	"strings"
)

// goalAgentID is the id of the one agent the local stack can make personal: the goal agent, which the gateway serves under the id
// "concierge" (runtime/dataplane/gateway.GoalAgentID). The CLI links no server code, so the id is repeated here; the mock agent is
// never personal.
const goalAgentID = "concierge"

// personalAgentsVar is the gateway setting that names the personal agents (ADR 0063).
const personalAgentsVar = "ROBOTELOS_GATEWAY_PERSONAL_AGENTS"

// requirePersonalAgents refuses a personal agent setting the local stack cannot serve, before anything is started: only the goal
// agent can be personal, under its own id, and only when the stack runs the goal agent. The message names the id.
func requirePersonalAgents() error {
	v := strings.TrimSpace(lookupEnv(personalAgentsVar))
	if v == "" {
		return nil
	}
	for id := range strings.SplitSeq(v, ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("%s: an agent id is empty; only the goal agent (%s) can be personal; nothing was started", personalAgentsVar, goalAgentID)
		}
		if id != goalAgentID {
			return fmt.Errorf("%s names %q; only the goal agent (%s) can be personal; nothing was started", personalAgentsVar, id, goalAgentID)
		}
	}
	if lookupEnv("ROBOTELOS_GATEWAY_AGENT") != "goal" {
		return fmt.Errorf("%s=%s needs ROBOTELOS_GATEWAY_AGENT=goal: only the goal agent can be personal; nothing was started", personalAgentsVar, v)
	}
	return nil
}
