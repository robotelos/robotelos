// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package conformance_test

import (
	"testing"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/conformance"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
)

// The in-memory server passes its own suite.
func TestInMemoryServerConforms(t *testing.T) {
	conformance.Run(t, func(t *testing.T) conformance.Target {
		t.Helper()
		env := protocoltest.Start(t, protocoltest.WithFaults())
		return conformance.Target{Faults: env.Faults(), Connect: func(_ testing.TB, p server.Principal) *robotelos.Client {
			return env.Connect(p)
		}}
	})
}
