// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"strings"
	"testing"
)

// The fleet's intake takes a value for a grant and writes it with the intake database role. It links no control-plane package and
// nothing that opens the control database or the application's persistence, and neither does the verifier it uses
// (design-secrets.md, section 4; issue 181).
func TestTheFleetIntakeReachesNoControlPlaneAndNoControlDatabase(t *testing.T) {
	const pkg = modulePath + "runtime/dataplane/internal/intake"
	forbidden := []string{
		modulePath + "runtime/controlplane",
		modulePath + "runtime/internal/testsupport/platformtest",
		modulePath + "runtime/internal/persistence",
		modulePath + "runtime/internal/migrate",
		modulePath + "runtime/controlplane/internal/web",
		modulePath + "runtime/dataplane/gateway",
	}
	for _, tag := range []string{"", "integration"} {
		deps := goList(t, repoRoot(t), tag, "-mod=readonly", "-deps", pkg)
		if len(deps) < 2 {
			t.Fatalf("go list -deps %s returned %v: the package is missing", pkg, deps)
		}
		have := map[string]bool{}
		for _, dep := range deps {
			have[dep] = true
			for _, f := range forbidden {
				if dep == f || strings.HasPrefix(dep, f+"/") {
					t.Errorf("%s links %s, which the fleet intake must not", pkg, dep)
				}
			}
		}
		for _, want := range []string{modulePath + "runtime/internal/domain/intakegrant", modulePath + "runtime/dataplane/fleetsecrets"} {
			if !have[want] {
				t.Errorf("%s does not link %s: the check looks at the wrong package", pkg, want)
			}
		}
	}
}
