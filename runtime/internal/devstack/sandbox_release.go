// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !devtools

// This file is not linted (the lint runs with -tags devtools). It must stay free of the sandbox and of faultkit;
// internal/architecture proves it.

package devstack

import (
	"errors"

	"github.com/robotelos/robotelos/runtime/dataplane/gateway"
)

// requireSandboxBuild refuses the goal agent in a release build, which does not carry the sandbox of the table and the taxi.
// It runs first in Up, before anything is checked or started.
func requireSandboxBuild() error {
	if lookupEnv("ROBOTELOS_GATEWAY_AGENT") == gateway.AgentGoal {
		return errors.New("ROBOTELOS_GATEWAY_AGENT=goal needs the sandbox of the table and the taxi, which a release build does not carry: rebuild with `go build -tags devtools ./runtime/cmd/robotelos`")
	}
	return nil
}

// startSandbox starts nothing in a release build; requireSandboxBuild has refused the goal agent that would need it.
func startSandbox(string) (url string, stop func(), err error) {
	return "", nil, errors.New("the sandbox is not part of a release build: rebuild with `go build -tags devtools ./runtime/cmd/robotelos`")
}
