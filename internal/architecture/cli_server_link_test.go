// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"slices"
	"strings"
	"testing"
)

// cliServerPackages are the server packages that the release CLI (built without tags) may still link. The release CLI links no
// control plane code since R7a PR3 (`rotate-epoch` is a command of robotelos-control-plane). The remaining dataplane entries are the
// `test` command's engine link (evalkit/e2e and evalkit/e2ecli -> dataplane/models -> engine), kept for v0.1.0 by decision, to leave later in its own
// released binary. The list only shrinks: a new server package in the CLI fails this test; removing one from the CLI also fails it
// until the entry is deleted here, so the list cannot go stale.
var cliServerPackages = []string{
	"dataplane/engine",
	"dataplane/foreign", // the engine and the narrator take the ways to reach somebody out of what others wrote with it
	"dataplane/interaction",
	"dataplane/internal/goals",
	"dataplane/internal/planning/behavior",
	"dataplane/models",
	"dataplane/narrator",
	"dataplane/planning/inputschema",
	"dataplane/planning/taskplanner",
	"dataplane/prompts",
	"dataplane/react",
	"dataplane/steps",
	"dataplane/terms",   // the planner's question for an earlier thing can carry them (ADR 0062); it leaves the CLI with the planner
	"dataplane/widgets", // the engine renders a capability's widget with it (ADR 0054); it leaves the CLI with the engine
}

// forbiddenInCLI are the server trees the CLI must end up without. Gateway, dataplane, persistence, migrate and the control plane
// server run as released binaries that dev up supervises. (devstack no longer links any of them: it only starts processes.)
var forbiddenInCLI = []string{"dataplane", "persistence", "controlplane", "migrate", "testsupport/platformtest"} // dataplane covers the gateway and the engine

func TestTheReleaseCLILinksOnlyTheKnownRemainingServerPackages(t *testing.T) {
	root := repoRoot(t)
	prefix := modulePath + "runtime/internal/"
	// The data plane and the control plane trees live outside runtime/internal; they are named "dataplane/..." and "controlplane/..." here.
	trees := map[string]string{modulePath + "runtime/dataplane": "dataplane", modulePath + "runtime/controlplane": "controlplane"}
	var linked []string
	for _, dep := range goList(t, root, "", "-deps", "-f", "{{.ImportPath}}", modulePath+"cmd/robotelos") {
		rest, ok := strings.CutPrefix(dep, prefix)
		if !ok {
			for tree, name := range trees {
				if suffix, isTree := strings.CutPrefix(dep, tree); isTree && (suffix == "" || strings.HasPrefix(suffix, "/")) {
					rest, ok = name+suffix, true
					break
				}
			}
			if !ok {
				continue
			}
		}
		for _, f := range forbiddenInCLI {
			if rest == f || strings.HasPrefix(rest, f+"/") {
				linked = append(linked, rest)
			}
		}
	}
	slices.Sort(linked)
	linked = slices.Compact(linked)
	for _, l := range linked {
		if !slices.Contains(cliServerPackages, l) {
			t.Errorf("the release CLI links the server package %s; the CLI supervises released binaries and links no server code", l)
		}
	}
	for _, a := range cliServerPackages {
		if !slices.Contains(linked, a) {
			t.Errorf("the CLI no longer links %s: delete it from cliServerPackages so the list shrinks", a)
		}
	}
}
