// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"regexp"
	"strings"
)

// MockAgent is the agent a load run talks to unless a case names another one. Every run made
// before runs named their agent talked to it.
const MockAgent = "mock"

// AgentOrMock is the agent of a load: the one named, or the mock when none is, as in a record or
// a baseline written before loads named their agent.
func AgentOrMock(agent string) string {
	if agent == "" {
		return MockAgent
	}
	return agent
}

// agentName is one path segment of letters, digits, '_' and '-', with dots only inside.
var agentName = regexp.MustCompile(`^[A-Za-z0-9_-]([A-Za-z0-9._-]{0,62}[A-Za-z0-9_-])?$`)

// reservedAgentName is a name Windows reserves for a device, in any case, with or without an
// extension: CON, PRN, AUX, NUL, COM0 to COM9 and LPT0 to LPT9.
var reservedAgentName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\..*)?$`)

// ValidAgentName reports whether name can name the agent of a load. The baseline of an agent
// other than the mock is filed in a directory of that name beside the files of the mock's
// (stress/baselines/<env>/<suite>/<agent>/<case>.json), so it must be one path segment on every
// operating system and must never be taken for a baseline file: it does not end in ".json".
func ValidAgentName(name string) bool {
	return agentName.MatchString(name) && !reservedAgentName.MatchString(name) && !strings.HasSuffix(strings.ToLower(name), ".json")
}
