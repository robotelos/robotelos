// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"strings"
	"testing"
)

// A signed grant is made by the control plane and verified by another process. The packages both sides share must be
// neutral: they link no control-plane, data-plane, participation or persistence package and no PostgreSQL driver, so a
// verifier that imports them cannot reach the control database (design-secrets.md, section 4; issue 124;
// design-participation-controller.md; issue 532). runtime/participation is matched with its children only, so it does not
// match runtime/internal/domain/participationgrant.
func TestTheGrantPackagesAreNeutral(t *testing.T) {
	forbidden := []string{
		modulePath + "runtime/internal/testsupport/platformtest",
		modulePath + "runtime/controlplane",
		modulePath + "runtime/dataplane",
		modulePath + "runtime/participation",
		modulePath + "runtime/internal/persistence",
		"github.com/jackc/pgx",
	}
	for _, name := range []string{"intakegrant", "jwks", "participationgrant"} {
		pkg := modulePath + "runtime/internal/domain/" + name
		// Under the integration tag too: a test-only seam must not pull the database into the package.
		for _, tag := range []string{"", "integration"} {
			deps := goList(t, repoRoot(t), tag, "-mod=readonly", "-deps", pkg)
			if len(deps) < 2 {
				t.Fatalf("go list -deps %s returned %v: the package is missing", pkg, deps)
			}
			for _, dep := range deps {
				for _, f := range forbidden {
					if dep == f || strings.HasPrefix(dep, f+"/") {
						t.Errorf("%s links %s (tag %q), which a neutral grant package must not", pkg, dep, tag)
					}
				}
			}
		}
	}
}
