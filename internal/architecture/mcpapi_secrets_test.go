// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"strings"
	"testing"
)

// The MCP secret tools (get_secret, revoke_secret) only call the Secrets API with the caller's token. The package that
// holds them links no secret store, no revocation writer, no grant signer, no control-plane or data-plane package and no
// PostgreSQL driver, so no path through an MCP tool can read a secret value or write one to its result or its logs
// (design-secrets.md, section 5; issue 332).
func TestTheMCPSecretToolsLinkNoSecretStore(t *testing.T) {
	const pkg = modulePath + "mcpserver/mcpapi"
	forbidden := []string{
		modulePath + "runtime/dataplane/fleetsecrets",
		modulePath + "runtime/internal/domain/intakegrant",
		modulePath + "runtime/internal/persistence",
		modulePath + "runtime/internal/testsupport/platformtest",
		modulePath + "runtime/controlplane",
		modulePath + "runtime/dataplane",
		modulePath + "secretrevoke",
		"github.com/jackc/pgx",
	}
	for _, tag := range []string{"", "integration"} {
		deps := goList(t, repoRoot(t), tag, "-mod=readonly", "-deps", pkg)
		if len(deps) < 2 {
			t.Fatalf("go list -deps %s returned %v: the package is missing", pkg, deps)
		}
		for _, dep := range deps {
			for _, f := range forbidden {
				if dep == f || strings.HasPrefix(dep, f+"/") {
					t.Errorf("%s links %s (tags %q): the MCP tools must reach secrets through the Secrets API only", pkg, dep, tag)
				}
			}
		}
	}
}
