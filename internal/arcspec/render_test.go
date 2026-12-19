// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"strings"
	"testing"
)

func TestRenderViewsCreatesLegacyGoalAndRequirementRoutes(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/GOAL-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Purposeful work\nstatus: draft\nparent: []\n---\n# Purpose\nSee [[FR-1-feature|the requirement]].\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1-feature.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Durable work\nstatus: draft\nstereotype: agile\nlevel: story\ngoal: ['[[GOAL-1-purpose]]']\nparent: []\n---\n# Requirement\n")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Validate(); err != nil {
		t.Fatal(err)
	}
	first, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 4 {
		t.Fatalf("generated %d files, want goal index, goal detail, FR detail, traceability", len(first))
	}
	goalPath := "page/goals/GOAL-1-purpose.md"
	goal := string(first[goalPath])
	if !strings.Contains(goal, "/functional-requirements/FR-1-feature/") || !strings.Contains(goal, "the requirement") || !strings.Contains(goal, "url: /page/goals/GOAL-1-purpose/") {
		t.Fatalf("goal page omitted rewritten requirement link: %s", goal)
	}
	fr := string(first["functional-requirements/FR-1-feature.md"])
	if !strings.Contains(fr, "stereotype: agile") || !strings.Contains(fr, "level: story") || !strings.Contains(fr, "Goals served") {
		t.Fatalf("FR page omitted typed fields: %s", fr)
	}
	trace := string(first["req42/functional-requirements/_index.md"])
	if !strings.Contains(trace, "GOAL-1") || !strings.Contains(trace, "FR-1") {
		t.Fatalf("traceability view omitted relation: %s", trace)
	}
	for name, content := range first {
		if !bytes.Equal(content, second[name]) {
			t.Fatalf("generated %s is not deterministic", name)
		}
	}
}

func TestRenderViewsPreservesUnresolvedWikiAndSourceDestinations(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/GOAL-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Purposeful work\nstatus: draft\nparent: []\n---\nSee [[raw/sources/SRC-1-origin|the evidence]], [[CTX-1-context]], and [[QR-1-quality]].\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1-feature.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Durable work\nstatus: draft\ngoal: ['[[GOAL-1-purpose]]']\nparent: []\nsources: ['[[raw/sources/SRC-1-origin]]']\ndelivery: null\ndelivery-checked: null\n---\n")
	writeModelFixture(t, root, "wiki/context/CTX-1-context.md", "---\nid: CTX-1\ntype: context\ntitle: Context\n---\n")
	writeModelFixture(t, root, "_system/metamodel/relations/relation.ingested-pages.md", "---\ntype: metamodel\nconstruct: relation\nname: ingested-pages\nfield: ingested-pages\nedges:\n  - {from: source, to: any, cardinality: \"0..*\"}\n---\n")
	writeModelFixture(t, root, "raw/sources/SRC-1-origin.md", "---\nid: SRC-1\ntype: source\ntitle: Origin\ningested-pages: ['[[GOAL-1-purpose]]']\n---\nPrivate evidence.\n")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	views, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	goal := string(views["page/goals/GOAL-1-purpose.md"])
	for _, want := range []string{"the evidence", "raw/sources/SRC-1-origin", "CTX-1-context", "QR-1-quality"} {
		if !strings.Contains(goal, want) {
			t.Errorf("goal page omitted unresolved wiki-link destination %q: %s", want, goal)
		}
	}
	if strings.Contains(goal, "Origin") || strings.Contains(goal, "/functional-requirements/SRC-1-origin/") {
		t.Fatalf("raw source backlink metadata leaked into a public goal page: %s", goal)
	}
	if strings.Contains(goal, "/functional-requirements/CTX-1-context/") {
		t.Fatalf("unpublished context was linked to a nonexistent FR route: %s", goal)
	}
	fr := string(views["functional-requirements/FR-1-feature.md"])
	if !strings.Contains(fr, "**Sources:** `raw/sources/SRC-1-origin`") {
		t.Errorf("FR page omitted readable source evidence identifier: %s", fr)
	}
	if !strings.Contains(fr, "delivery: null") || !strings.Contains(fr, "delivery-checked: null") {
		t.Errorf("FR page did not preserve explicit null delivery fields: %s", fr)
	}
}

func TestRenderViewsPreservesDeliveryTimestampScalarTag(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/GOAL-1.md", "---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Requirement\ngoal: ['[[GOAL-1]]']\ndelivery: implemented\ndelivery-checked: 2026-12-19T10:00:00Z\n---\n")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	views, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	page := string(views["functional-requirements/FR-1.md"])
	if !strings.Contains(page, "delivery: implemented") || !strings.Contains(page, "delivery-checked: 2026-12-19T10:00:00Z") {
		t.Fatalf("render changed delivery scalar semantics: %s", page)
	}
}
