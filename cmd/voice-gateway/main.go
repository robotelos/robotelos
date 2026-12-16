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
)

const envDoc = `The variables are documented in the package doc of voice/app/gatewaycmd.`

func main() {
	os.Exit(version.ServerMain("voice-gateway", envDoc, os.Args[1:], os.Stdout, os.Stderr, run))
}

func run() int {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := gatewaycmd.Run(log); err != nil {
		log.Error("voice-gateway failed", "error", err)
		return 1
	}
	return 0
}
