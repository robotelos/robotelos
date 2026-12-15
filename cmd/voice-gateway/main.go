// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

// Command voice-gateway is the voice gateway: a control API that starts a voice session for
// a Robotelos conversation, joins a LiveKit room as the agent and carries speech between the
// room and the conversation. The configuration (environment variables) is documented in
// voice/app/gatewaycmd. It takes no arguments except --version and --help.
package main

import (
	"log/slog"
	"os"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/voice/app/gatewaycmd"
	"github.com/robotelos/robotelos/voice/envconfig"
)

const envDoc = `The variables are documented in the package doc of voice/app/gatewaycmd.`

func main() {
	os.Exit(version.ServerMain("voice-gateway", envDoc, os.Args[1:], os.Stdout, os.Stderr, run))
}

// run serves the gateway and returns its exit status: 2 for an error in the configuration, found before it listens, and 1
// for a failure after that (ADR 0045, decision 5).
func run() int {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	err := gatewaycmd.Run(log)
	if err != nil {
		log.Error("voice-gateway failed", "error", err)
	}
	return envconfig.ExitStatus(err)
}
