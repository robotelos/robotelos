// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"strings"
	"testing"
)

// The intake grant is signed by the control plane and verified by the fleet's intake. The package both sides share must be
// neutral: it links no control-plane, data-plane, gateway or persistence package and no PostgreSQL driver, so the fleet
// intake that imports it cannot reach the control database (design-secrets.md, section 4; issue 124).
func TestTheIntakeGrantPackageIsNeutral(t *testing.T) {
	const pkg = modulePath + "runtime/internal/domain/intakegrant"
	forbidden := []string{
		modulePath + "runtime/internal/testsupport/platformtest",
		modulePath + "runtime/controlplane",
		modulePath + "runtime/dataplane",
		modulePath + "runtime/internal/persistence",
		"github.com/jackc/pgx",
	}
	deps := goList(t, repoRoot(t), "", "-mod=readonly", "-deps", pkg)
	if len(deps) < 2 {
		t.Fatalf("go list -deps %s returned %v: the package is missing", pkg, deps)
	}
	for _, dep := range deps {
		for _, f := range forbidden {
			if dep == f || strings.HasPrefix(dep, f+"/") {
				t.Errorf("%s links %s, which a neutral grant package must not", pkg, dep)
			}
		}
	}
	// Under the integration tag too: a test-only seam must not pull the database into the package.
	for _, dep := range goList(t, repoRoot(t), "integration", "-mod=readonly", "-deps", pkg) {
		for _, f := range forbidden {
			if dep == f || strings.HasPrefix(dep, f+"/") {
				t.Errorf("%s links %s under the integration tag", pkg, dep)
			}
		}
	}
}
