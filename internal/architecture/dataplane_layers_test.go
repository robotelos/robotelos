// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// dataplaneLayers are the layers of the goal path inside runtime/dataplane, which components.yaml holds as one component
// (robotelos/robotelos#883): each layer with the other packages of the data plane, and of the protocol, that its own files may import.
// A layer is a directory with its sub-directories; the most specific one counts. Tests may import what they need.
//
// The direction: the interpreter and the narrator know no engine; the Goal Manager's rules know nothing; the task planner knows the
// rules of a goal; the behavior tree knows the plan; the engine knows all of these, and no capability, no conversation and no channel;
// capabilities and the goal agent know the engine.
var dataplaneLayers = map[string][]string{
	"interaction":                {"planning/taskplanner", "prompts"},
	"foreign":                    {},
	"narrator":                   {"foreign", "prompts"},
	"internal/goals":             {},
	"planning/inputschema":       {},
	"planning/taskplanner":       {"internal/goals", "planning/inputschema", "prompts", "terms", protocolLayer}, // protocol: ValidSurfaceID, see below
	"internal/planning/behavior": {"planning/taskplanner"},
	"react":                      {"steps"},
	"steps":                      {},
	"prompts":                    {},
	"terms":                      {}, // what the types of things mean (ADR 0062)
	"widgets":                    {"foreign", "planning/taskplanner", protocolLayer},
	"engine": {
		"foreign", "internal/goals", "internal/planning/behavior", "planning/inputschema", "planning/taskplanner", "prompts", "react", "steps",
		"terms",   // the question what a new thing is for can carry them (ADR 0062)
		"widgets", // the report of a run carries the widgets made from its results (ADR 0054, decision 3)
		protocolLayer,
	},
	"capabilities": {
		"engine", "internal/goals", "planning/inputschema", "planning/taskplanner", protocolLayer,
		"terms",   // CheckTerms compares them with what the capabilities declare
		"foreign", // a draft names no way to reach somebody that the person did not give (ADR 0057 decision 5)
	},
	"goalagent": {"engine", "interaction", "narrator", "planning/taskplanner", protocolLayer},
	"notify":    {protocolLayer},
}

// protocolLayer is the wire protocol. The task planner may import it for one check: a capability whose widget would get an id that the
// protocol refuses is refused when the registry is built, not when the first person asks.
const protocolLayer = "protocol"

const dataplaneDir = "runtime/dataplane/"

// layerOf is the layer of a directory below runtime/dataplane, the most specific one, or "" for none.
func layerOf(dir string, layers map[string][]string) string {
	best := ""
	for layer := range layers {
		if (dir == layer || strings.HasPrefix(dir, layer+"/")) && len(layer) > len(best) {
			best = layer
		}
	}
	return best
}

// layerViolations lists every import by which a layer reaches a package of the data plane, or the protocol, that it may not know, and
// returns the edges that were used ("layer imported").
func layerViolations(imports []goFileImport, layers map[string][]string) ([]string, map[string]bool) {
	var out []string
	used := map[string]bool{}
	for _, imp := range imports {
		dir, ok := strings.CutPrefix(path.Dir(imp.file), strings.TrimSuffix(dataplaneDir, "/")+"/")
		if !ok || strings.HasSuffix(imp.file, "_test.go") {
			continue
		}
		layer := layerOf(dir, layers)
		if layer == "" {
			continue
		}
		target, ok := strings.CutPrefix(imp.path, modulePath)
		if !ok {
			continue
		}
		if rest, inside := strings.CutPrefix(target, dataplaneDir); inside {
			target = rest
			if l := layerOf(rest, layers); l != "" {
				target = l
			}
		} else if target == protocolLayer || strings.HasPrefix(target, protocolLayer+"/") {
			target = protocolLayer
		} else {
			continue // components.yaml holds the borders of the data plane
		}
		if target == layer {
			continue
		}
		if !slices.Contains(layers[layer], target) {
			out = append(out, fmt.Sprintf("%s imports %s: the layer %s may import only [%s] (dataplaneLayers)", imp.file, imp.path, layer, strings.Join(layers[layer], ", ")))
			continue
		}
		used[layer+" "+target] = true
	}
	slices.Sort(out)
	return out, used
}

func TestTheLayersOfTheDataPlaneKeepTheirDirection(t *testing.T) {
	root := repoRoot(t)
	imports, files, err := scanGoImports(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	if files < minScannedGoFiles {
		t.Fatalf("scanned %d Go files, want at least %d: the walk is broken", files, minScannedGoFiles)
	}
	violations, used := layerViolations(imports, dataplaneLayers)
	for _, v := range violations {
		t.Error(v)
	}
	for layer, allowed := range dataplaneLayers {
		if st, err := os.Stat(root + "/" + dataplaneDir + layer); err != nil || !st.IsDir() {
			t.Errorf("%s%s is not a directory; update dataplaneLayers", dataplaneDir, layer)
		}
		for _, target := range allowed {
			if !used[layer+" "+target] {
				t.Errorf("dataplaneLayers lets %s import %s, but no file there does; remove the entry", layer, target)
			}
		}
	}
}

// The check names the file and the rule, reads files whatever their build constraints, and leaves tests and packages of no layer alone.
func TestALayerThatReachesTooFarIsNamed(t *testing.T) {
	file := func(pkg string, imports ...string) *fstest.MapFile {
		var src strings.Builder
		fmt.Fprintf(&src, "//go:build never\n\npackage %s\n", pkg)
		for _, i := range imports {
			fmt.Fprintf(&src, "\nimport _ %q\n", modulePath+i)
		}
		return &fstest.MapFile{Data: []byte(src.String())}
	}
	fsys := fstest.MapFS{
		"runtime/dataplane/planning/taskplanner/bad.go":        file("taskplanner", "runtime/dataplane/engine"),
		"runtime/dataplane/engine/bad.go":                      file("engine", "runtime/dataplane/capabilities/research"),
		"runtime/dataplane/internal/goals/bad.go":              file("goals", "protocol/server"),
		"runtime/dataplane/engine/unknown.go":                  file("engine", "runtime/dataplane/models"),
		"runtime/dataplane/engine/good.go":                     file("engine", "runtime/dataplane/internal/goals", "protocol", "runtime/internal/obs"),
		"runtime/dataplane/capabilities/research/good.go":      file("research", "runtime/dataplane/engine", "runtime/dataplane/capabilities"),
		"runtime/dataplane/planning/taskplanner/plan_test.go":  file("taskplanner", "runtime/dataplane/engine"),
		"runtime/dataplane/gateway/gateway.go":                 file("gateway", "runtime/dataplane/capabilities"),
		"runtime/dataplane/enginelike/not_the_engine_layer.go": file("enginelike", "runtime/dataplane/capabilities"),
	}
	imports, _, err := scanGoImports(fsys)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := layerViolations(imports, dataplaneLayers)
	want := []string{
		"runtime/dataplane/engine/bad.go imports " + modulePath + "runtime/dataplane/capabilities/research: the layer engine may",
		"runtime/dataplane/engine/unknown.go imports " + modulePath + "runtime/dataplane/models: the layer engine may",
		"runtime/dataplane/internal/goals/bad.go imports " + modulePath + "protocol/server: the layer internal/goals may",
		"runtime/dataplane/planning/taskplanner/bad.go imports " + modulePath + "runtime/dataplane/engine: the layer planning/taskplanner may",
	}
	if len(got) != len(want) {
		t.Fatalf("violations %v, want %d", got, len(want))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("violation %d = %q, want prefix %q", i, got[i], want[i])
		}
	}
}
