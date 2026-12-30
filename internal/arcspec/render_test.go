// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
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

func TestOldPagesNeedAReviewedRouteAndNewPagesAreAlwaysPublished(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/GOAL-001-public.md", "---\nid: GOAL-001\ntype: goal\ntitle: Public goal\nstatus: draft\nparent: []\n---\nReferences [[FR-002-hidden|a hidden requirement]].\n")
	writeModelFixture(t, root, "wiki/goals/GOAL-002-hidden.md", "---\nid: GOAL-002\ntype: goal\ntitle: Hidden parent secret title\nstatus: accepted\nparent: []\n---\n")
	writeModelFixture(t, root, "wiki/goals/GOAL-003-local.md", "---\nid: GOAL-003\ntype: goal\ntitle: Local goal secret title\nstatus: draft\nlocal-authoring: true\nparent: []\n---\n")
	writeModelFixture(t, root, "wiki/goals/GOAL-004-child.md", "---\nid: GOAL-004\ntype: goal\ntitle: Public child\nstatus: draft\nparent: ['[[GOAL-002-hidden]]']\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-001-public.md", "---\nid: FR-001\ntype: functional-requirement\ntitle: Public requirement\nstatus: draft\nstereotype: agile\nlevel: story\ngoal: ['[[GOAL-001-public]]']\nparent: []\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-002-hidden.md", "---\nid: FR-002\ntype: functional-requirement\ntitle: Hidden requirement secret title\nstatus: accepted\ngoal: []\nparent: []\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-003-local.md", "---\nid: FR-003\ntype: functional-requirement\ntitle: Local requirement secret title\nstatus: draft\nlocal-authoring: true\ngoal: []\nparent: []\n---\n")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	inventory := "public_route_custom_domain\tartifact_path\n/goals/\tgoals/index.html\n/req42/\treq42/index.html\n/req42/functional-requirements/\treq42/functional-requirements/index.html\n/page/goals/GOAL-001-public/\tpage/goals/GOAL-001-public/index.html\n/page/goals/GOAL-004-child/\tpage/goals/GOAL-004-child/index.html\n/functional-requirements/FR-001-public/\tfunctional-requirements/FR-001-public/index.html\n"
	if err := model.UseLegacyPublicRoutes(strings.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	views, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"page/goals/GOAL-001-public.md", "page/goals/GOAL-004-child.md", "functional-requirements/FR-001-public.md", "page/goals/GOAL-003-local.md", "functional-requirements/FR-003-local.md"} {
		if _, ok := views[route]; !ok {
			t.Errorf("reviewed public route was not rendered: %s", route)
		}
	}
	for _, route := range []string{"page/goals/GOAL-002-hidden.md", "functional-requirements/FR-002-hidden.md"} {
		if _, ok := views[route]; ok {
			t.Errorf("unreviewed route was rendered: %s", route)
		}
	}
	for name, view := range views {
		text := string(view)
		for _, forbidden := range []string{"GOAL-002", "FR-002", "Hidden parent secret title", "Hidden requirement secret title"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("%s exposed unpublished record marker %q: %s", name, forbidden, text)
			}
		}
	}
	goalIndex := string(views["goals/_index.md"])
	if !strings.Contains(goalIndex, "GOAL-004") || !strings.Contains(goalIndex, "Public child") {
		t.Fatalf("public child with unpublished parent was dropped: %s", goalIndex)
	}
	if !strings.Contains(goalIndex, "parent relationship is omitted because the parent is not published") {
		t.Fatalf("public child did not identify its omitted parent relationship: %s", goalIndex)
	}
}

func TestGoalIndexKeepsOnlyReviewedLegacyFragments(t *testing.T) {
	goals := []*Entity{
		{ID: "GOAL-001", Title: "By ID", Path: "wiki/goals/GOAL-001-by-id.md"},
		{ID: "GOAL-002", Title: "By slug", Path: "wiki/goals/GOAL-002-by-slug.md"},
		{ID: "GOAL-003", Title: "New", Path: "wiki/goals/GOAL-003-new.md"},
	}
	index := string(renderGoalIndex(goals, &Model{legacyGoalFragments: map[string]bool{"GOAL-001": true, "GOAL-002-by-slug": true, "menu": true}}))
	for _, expected := range []string{
		"## {{< anchor \"GOAL-001\" >}}[GOAL-001](",
		"## {{< anchor \"GOAL-002-by-slug\" >}}[GOAL-002](",
		"## [GOAL-003](",
	} {
		if !strings.Contains(index, expected) {
			t.Errorf("goal index lacks %q: %s", expected, index)
		}
	}
	if count := strings.Count(index, "{{< anchor"); count != 2 {
		t.Errorf("goal index has %d anchors, want 2: %s", count, index)
	}
}

func TestStoryMapAndBacklogRankingRequireReviewedRequirementRoutes(t *testing.T) {
	model := &Model{Entities: map[string]*Entity{}, aliases: map[string]string{}, implementableLevels: map[string][]string{"agile": {"epic", "feature", "story"}}}
	for _, entity := range []*Entity{
		{ID: "FR-EPIC", Type: "functional-requirement", Title: "Public epic", Stereotype: "agile", Level: "epic", legacyPublicRoute: "/functional-requirements/FR-EPIC/", publicRouteReviewed: true},
		{ID: "FR-HIDDEN", Type: "functional-requirement", Title: "Secret feature title", Stereotype: "agile", Level: "feature", publicRouteReviewed: true},
		{ID: "FR-PUBLIC", Type: "functional-requirement", Title: "Public story", Stereotype: "agile", Level: "story", PlanningPriority: "Must", Parents: []string{"FR-HIDDEN"}, legacyPublicRoute: "/functional-requirements/FR-PUBLIC/", publicRouteReviewed: true},
		{ID: "FR-LOCAL", Type: "functional-requirement", Title: "Local story secret", Stereotype: "agile", Level: "story", LocalAuthoring: true, PlanningPriority: "Must"},
	} {
		model.Entities[entity.ID] = entity
		model.aliases[entity.ID] = entity.ID
	}
	entries := []*Entity{{ID: "RDM-1", Title: "Release", Roadmap: &RoadmapFields{Kind: "release", Targets: []RoadmapTarget{{To: "[[FR-HIDDEN]]"}, {To: "[[FR-PUBLIC]]"}}}}}
	for name, rendered := range map[string]string{
		"story map":       string(renderStoryMap(entries, model)),
		"backlog ranking": string(renderBacklogRanking(entries, model)),
	} {
		if !strings.Contains(rendered, "FR-PUBLIC") {
			t.Errorf("%s omitted public story: %s", name, rendered)
		}
		for _, forbidden := range []string{"FR-HIDDEN", "FR-LOCAL", "Secret feature title", "Local story secret"} {
			if strings.Contains(rendered, forbidden) {
				t.Errorf("%s exposed unpublished requirement %q: %s", name, forbidden, rendered)
			}
		}
	}
}

func TestBacklogTraceRedactsUnpublishedTargets(t *testing.T) {
	model := &Model{Entities: map[string]*Entity{
		"FR-HIDDEN": {ID: "FR-HIDDEN", Type: "functional-requirement", Title: "Secret trace target", publicRouteReviewed: true},
		"FR-PUBLIC": {ID: "FR-PUBLIC", Type: "functional-requirement", Title: "Public trace target", publicRouteReviewed: true, legacyPublicRoute: "/functional-requirements/FR-PUBLIC/"},
	}}
	snapshot := IssueSnapshot{Repository: "robotelos/robotelos", RetrievedAt: "2026-01-01T00:00:00Z", Issues: []SnapshotIssue{{
		Number: 794, Title: "Migration", State: "OPEN", URL: "https://github.com/robotelos/robotelos/issues/794", TraceSource: "managed_block",
		Trace: &IssueTracePayload{Kind: "epic", Trace: IssueTraceFields{FunctionalRequirements: []string{"FR-HIDDEN", "FR-PUBLIC"}}},
	}}}
	page := string(RenderBacklogView(model, snapshot, false))
	if strings.Contains(page, "FR-HIDDEN") || strings.Contains(page, "Secret trace target") || !strings.Contains(page, "Belongs to: unpublished target, ") || !strings.Contains(page, "[FR-PUBLIC](/functional-requirements/FR-PUBLIC/)") {
		t.Fatalf("backlog trace did not redact only unpublished targets: %s", page)
	}
}

func TestPublicRelationMetadataDoesNotTurnRedactionIntoExplicitEmpty(t *testing.T) {
	model := &Model{Entities: map[string]*Entity{
		"FR-HIDDEN": {ID: "FR-HIDDEN", LocalAuthoring: true},
		"FR-PUBLIC": {ID: "FR-PUBLIC", publicRouteReviewed: true, legacyPublicRoute: "/functional-requirements/FR-PUBLIC/"},
	}}
	metadata := map[string]any{}
	if !setPublicRelationMetadata(metadata, "goal", RelationLinked, []string{"FR-HIDDEN"}, model) {
		t.Fatal("hidden-only relation was not marked as redacted")
	}
	if _, exists := metadata["goal"]; exists {
		t.Fatalf("hidden-only relation was serialized as a value: %#v", metadata)
	}
	if !setPublicRelationMetadata(metadata, "goal", RelationLinked, []string{"FR-HIDDEN", "FR-PUBLIC"}, model) {
		t.Fatal("mixed relation was not marked as redacted")
	}
	if got := metadata["goal"]; fmt.Sprint(got) != "[FR-PUBLIC]" {
		t.Fatalf("visible targets = %v, want [FR-PUBLIC]", got)
	}
	emptyMetadata := map[string]any{}
	if setPublicRelationMetadata(emptyMetadata, "goal", RelationEmpty, nil, model) {
		t.Fatal("explicit empty relation was marked redacted")
	}
	if got := emptyMetadata["goal"]; fmt.Sprint(got) != "[]" {
		t.Fatalf("explicit empty relation = %v, want []", got)
	}
	entity := &Entity{ID: "FR-VISIBLE", Type: "functional-requirement", Title: "Visible", GoalState: RelationLinked, Goals: []string{"FR-HIDDEN"}, publicRouteReviewed: true, legacyPublicRoute: "/functional-requirements/FR-VISIBLE/"}
	page := string(renderEntity(entity, model))
	if strings.Contains(page, "goal: []") || !strings.Contains(page, "publication-redactions:") || !strings.Contains(page, "- goal") {
		t.Fatalf("rendered page represented redaction as an explicit empty relation: %s", page)
	}
}

func TestEntityProjectionPreservesRawProvenanceAndHidesPrivateSourcesAndADRMirrors(t *testing.T) {
	adr := adrReference{number: "0007", file: "0007-example.md", status: "accepted"}
	model := &Model{
		Entities: map[string]*Entity{
			"FR-VISIBLE":    {ID: "FR-VISIBLE", Type: "functional-requirement", Title: "Visible", Body: "See [[DR-PRIVATE]] and [[SRC-LOCAL-RAW|private raw evidence]].", Links: ParseWikiLinks([]byte("See [[DR-PRIVATE]] and [[SRC-LOCAL-RAW|private raw evidence]].")), SourcesState: RelationLinked, Sources: []string{"SRC-PRIVATE", "SRC-RAW", "SRC-LOCAL-RAW"}, publicRouteReviewed: true, legacyPublicRoute: "/functional-requirements/FR-VISIBLE/"},
			"DR-PRIVATE":    {ID: "DR-PRIVATE", Type: "decision-record", Title: "Private decision", LocalAuthoring: true},
			"SRC-PRIVATE":   {ID: "SRC-PRIVATE", Type: "source", Title: "Private source", LocalAuthoring: true, Path: "wiki/sources/SRC-PRIVATE.md"},
			"SRC-RAW":       {ID: "SRC-RAW", Type: "source", Title: "Raw provenance", Path: "raw/sources/SRC-RAW-origin.md"},
			"SRC-LOCAL-RAW": {ID: "SRC-LOCAL-RAW", Type: "source", Title: "Local raw evidence", LocalAuthoring: true, Path: "raw/sources/SRC-LOCAL-RAW-private.md"},
		},
		aliases:       map[string]string{"DR-PRIVATE": "DR-PRIVATE", "SRC-LOCAL-RAW": "SRC-LOCAL-RAW"},
		adrReferences: map[string]adrReference{"DR-PRIVATE": adr},
	}
	page := string(renderEntity(model.Entities["FR-VISIBLE"], model))
	for _, forbidden := range []string{"SRC-PRIVATE", "Private source", "DR-PRIVATE", "Private decision", "SRC-LOCAL-RAW", "SRC-LOCAL-RAW-private", "private raw evidence"} {
		if strings.Contains(page, forbidden) {
			t.Fatalf("entity projection exposed private source or ADR mirror: %s", page)
		}
	}
	if !strings.Contains(page, "raw/sources/SRC-RAW-origin") || !strings.Contains(page, "ADR 0007") || !strings.Contains(page, "publication-redactions:") {
		t.Fatalf("entity projection lost approved provenance or safe redaction: %s", page)
	}
}

func TestMetamodelReferencePreservesPinnedConstructsAndPublicAnchors(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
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
	page, exists := first["metamodel/_index.md"]
	if !exists {
		t.Fatal("reviewed /metamodel/ route did not render")
	}
	text := string(page)
	if !strings.Contains(string(first["arc42/_index.md"]), "[Systems42 metamodel](/metamodel/)") {
		t.Fatal("architecture index does not link to the metamodel reference")
	}
	for _, want := range []string{
		"version **0.7**", "19 content types", "26 relations", "13 projections", "9 stereotypes", "6 rules", "3 frameworks", "87 construct anchors",
		"#rel-drivers", "drivers", "solution-strategy", "functional-requirement", "0..*",
		"CC BY-SA 4.0", "Systems42", "Adapted for Robotelos", "interactive dashboard",
		"Language of the metamodel", "Universal fields apply", "draft, review, accepted, deprecated", "Applies to:",
		"stereotype: agile", "level: \\[epic, feature\\]",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("metamodel page omitted %q", want)
		}
	}
	var expectedAnchors []string
	for row := range strings.SplitSeq(string(inventory), "\n") {
		columns := strings.Split(row, "\t")
		if len(columns) < 7 || columns[0] != "/metamodel/" {
			continue
		}
		for anchor := range strings.SplitSeq(columns[6], ";") {
			if strings.HasPrefix(anchor, "anchor-") || strings.HasPrefix(anchor, "fw-") || strings.HasPrefix(anchor, "type-") || strings.HasPrefix(anchor, "rel-") || strings.HasPrefix(anchor, "proj-") || strings.HasPrefix(anchor, "stereotype-") || strings.HasPrefix(anchor, "rule-") {
				expectedAnchors = append(expectedAnchors, anchor)
			}
		}
	}
	if len(expectedAnchors) != 87 {
		t.Fatalf("pinned metamodel has %d construct anchors, want 87", len(expectedAnchors))
	}
	for _, anchor := range expectedAnchors {
		if !strings.Contains(text, "{#"+anchor+"}") {
			t.Errorf("metamodel page omitted pinned public anchor %q", anchor)
		}
	}
	for _, forbidden := range []string{"raw/sources/", "derived-from", "mm-cy", "mm-graph-data"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("metamodel page exposed non-public implementation detail %q", forbidden)
		}
	}
	if !bytes.Equal(page, second["metamodel/_index.md"]) {
		t.Fatal("metamodel projection is not deterministic")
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

func TestRenderedQualityRequirementsMatchLegacyPublicRoutes(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]bool{"req42/quality/_index.md": true}
	for row := range strings.SplitSeq(string(inventory), "\n") {
		route, _, _ := strings.Cut(row, "\t")
		if strings.HasPrefix(route, "/page/quality-requirements/") {
			expected[strings.Trim(route, "/")+".md"] = true
		}
	}
	for name := range expected {
		if _, ok := files[name]; !ok {
			t.Errorf("missing legacy quality route for %s", name)
		}
	}
	for name := range files {
		if strings.HasPrefix(name, "page/quality-requirements/") && !expected[name] && !writtenHere(t, name) {
			t.Errorf("unreviewed quality route: %s", name)
		}
	}
	qr := string(files["page/quality-requirements/QR-001-accepted-work-survives-restarts-and-lost-clients.md"])
	for _, field := range []string{"status: draft", "dimensions:", "priority: must", "testable: false", "labels:\n        - draft\n", "Scenario (Q42 quality scenario)", "/functional-requirements/FR-004-execute-work-durably-with-safe-effects/", "raw/sources/SRC-001-robotelos-prd-2026-12-02"} {
		if !strings.Contains(qr, field) {
			t.Errorf("quality route omitted %q", field)
		}
	}
	related := string(files["page/quality-requirements/QR-049-handover-is-confirmed-and-recoverable.md"])
	if !strings.Contains(related, "**Related specifications:**") || !strings.Contains(related, "/page/quality-requirements/QR-001-accepted-work-survives-restarts-and-lost-clients/") {
		t.Fatal("typed quality relationship was not projected")
	}
}

func TestNewQualityPageIsPublishedAndAnUnreviewedOldOneIsNot(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/quality-requirements/QR-999-local.md", "---\nid: QR-999\nlocal-authoring: true\ntype: quality-requirement\ntitle: Local draft\nstatus: draft\n---\n")
	writeModelFixture(t, root, "wiki/quality-requirements/QR-998-unreviewed.md", "---\nid: QR-998\ntype: quality-requirement\ntitle: Unreviewed draft\nstatus: draft\n---\n")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	inventory := "public_route_custom_domain\tartifact_path\n/req42/quality/\treq42/quality/index.html\n"
	if err := model.UseLegacyPublicRoutes(strings.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := files["page/quality-requirements/QR-999-local.md"]; !exists {
		t.Fatal("a page written here was not published")
	}
	if _, exists := files["page/quality-requirements/QR-998-unreviewed.md"]; exists {
		t.Fatal("an unreviewed page of the former site was published")
	}
}

func TestRenderedConstraintsAndStrategiesMatchLegacyRoutes(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	if err := model.UseCanonicalADRReferences(filepath.Join(root, "..", "docs", "adr")); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	for row := range strings.SplitSeq(string(inventory), "\n") {
		route, _, _ := strings.Cut(row, "\t")
		if strings.HasPrefix(route, "/page/constraints/") || strings.HasPrefix(route, "/page/solution-strategy/") {
			name := strings.Trim(route, "/") + ".md"
			if _, ok := files[name]; !ok {
				t.Errorf("missing legacy page %s", name)
			}
		}
	}
	for _, name := range []string{"req42/constraints/_index.md", "arc42/strategy/_index.md"} {
		if _, ok := files[name]; !ok {
			t.Errorf("missing legacy index %s", name)
		}
	}
	strategy := string(files["page/solution-strategy/SOL-013-workload-specific-isolation-and-trusted-capability-enforcement.md"])
	for _, field := range []string{
		"labels:\n        - draft\n        - target\n", "state: target", "**Drivers:**", "FR-107", "QR-025", "**Decisions:**",
		"- [DR-002](/page/decisions/DR-002-engine-owned-progression-and-a-single-operation-ledger/) Engine-owned progression",
		"- [DR-039](/page/decisions/DR-039-fine-grained-authorization-extend-the-native-model-no-relati/) Fine-grained authorization",
	} {
		if !strings.Contains(strategy, field) {
			t.Errorf("strategy omitted %q", field)
		}
	}
	constraint := string(files["page/constraints/CON-002-open-source-under-apache-2-0.md"])
	if !strings.Contains(constraint, "**Category:** legal") {
		t.Fatal("constraint classification disappeared from the public content")
	}
}

func TestADRStatusPreservesQualifiedAndMixedDecisions(t *testing.T) {
	for _, status := range []string{"Accepted as direction", "Accepted for model access", "V3b Accepted; V3c Proposed"} {
		document := "# ADR fixture\r\n\r\n- **Status:** " + status + "\r\n  with this qualification.\r\n- **Date:** 2026-12-19  \r\n"
		if got, want := readADRStatus(document), status+" with this qualification."; got != want {
			t.Errorf("ADR status = %q, want %q", got, want)
		}
	}
}

func TestRenderedBuildingBlocksAndConceptsRetainLegacyRoutes(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	for route, slug := range map[string]string{
		"/page/building-blocks/":       "arc42/building-blocks/_index.md",
		"/page/crosscutting-concepts/": "arc42/concepts/_index.md",
	} {
		if len(files[slug]) == 0 {
			t.Errorf("missing legacy index %s", slug)
		}
		for row := range strings.SplitSeq(string(inventory), "\n") {
			name, _, _ := strings.Cut(row, "\t")
			if strings.HasPrefix(name, route) && len(files[strings.Trim(name, "/")+".md"]) == 0 {
				t.Errorf("missing reviewed route %s", name)
			}
		}
	}
	for path, values := range map[string][]string{
		"arc42/_index.md":                              {"{#tile-a1}", "{#tile-a2}", "{#tile-a5}"},
		"arc42/building-blocks/_index.md":              {"\n  - [BB-010]", "Uses: [BB-003]"},
		"arc42/concepts/_index.md":                     {"## Safety and security", "Applies to: whole system."},
		"page/building-blocks/BB-001-control-plane.md": {"**Child building blocks:**", "[BB-010]"},
		"page/building-blocks/BB-010-resource-management.md": {
			"status: draft", "state: current", "**Implementation location:**", "runtime/controlplane",
			"/page/building-blocks/BB-001-control-plane/", "raw/sources/SRC-005",
		},
		"page/crosscutting-concepts/CC-001-tenant-isolation-with-row-level-security.md": {
			"status: draft", "state: current", "category: safety-security", "**Applies to:**",
			"/page/building-blocks/BB-001-control-plane/", "/page/quality-requirements/QR-003-tenant-isolation/",
		},
		"page/crosscutting-concepts/CC-004-observability-without-payloads.md": {
			"**Applies to:** Whole system.",
		},
	} {
		for _, expected := range values {
			if !strings.Contains(string(files[path]), expected) {
				t.Errorf("%s: missing %q", path, expected)
			}
		}
	}
}

func TestRenderedRuntimeAndDeploymentPreserveStructuredRelations(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	for route, index := range map[string]string{
		"/page/deployment-nodes/":  "arc42/deployment/_index.md",
		"/page/runtime-scenarios/": "arc42/runtime/_index.md",
	} {
		if len(files[index]) == 0 {
			t.Errorf("missing legacy index %s", index)
		}
		for row := range strings.SplitSeq(string(inventory), "\n") {
			name, _, _ := strings.Cut(row, "\t")
			if strings.HasPrefix(name, route) && len(files[strings.Trim(name, "/")+".md"]) == 0 {
				t.Errorf("missing reviewed route %s", name)
			}
		}
	}
	scenario := string(files["page/runtime-scenarios/RS-001-publish-and-roll-out-a-release.md"])
	steps := []string{"publish an agent version", "compile the release", "create an AgentRollout", "desired state of the fleet", "manifest and release by digest"}
	previous := -1
	for _, step := range steps {
		index := strings.Index(scenario, step)
		if index <= previous {
			t.Errorf("runtime step %q omitted or rearranged", step)
		}
		previous = index
	}
	for path, values := range map[string][]string{
		"arc42/_index.md":            {"{#tile-a3}", "{#tile-a4}"},
		"arc42/runtime/_index.md":    {"/) | 7 | [FR-012](/functional-requirements/"},
		"arc42/deployment/_index.md": {`{{< arc-chip "container" >}} | [BB-006](/page/building-blocks/BB-006-web-ui/) | [DN-006](/page/deployment-nodes/DN-006-control-plane-pod/) — HTTPS`},
		"page/runtime-scenarios/RS-001-publish-and-roll-out-a-release.md": {
			"## Runtime steps", "state: current", "[STK-004](/page/stakeholders/STK-004-tenant-administrator/) → [BB-010]", "**Realizes:**",
		},
		"page/deployment-nodes/DN-007-web-ui-pod.md": {
			"## Connections", "state: current", "technology: robotelos-ui image", "HTTPS",
			"/page/deployment-nodes/DN-006-control-plane-pod/", "**Hosts:**",
			"/page/building-blocks/BB-006-web-ui/", "/page/deployment-nodes/DN-001-kubernetes-cluster/",
		},
	} {
		for _, expected := range values {
			if !strings.Contains(string(files[path]), expected) {
				t.Errorf("%s: missing %q", path, expected)
			}
		}
	}
}

func TestArchitectureInteractionsPreserveEndpointAnnotations(t *testing.T) {
	model := &Model{
		Entities: map[string]*Entity{"BB-001": {ID: "BB-001", legacyPublicRoute: "/page/building-blocks/BB-001/"}},
		aliases:  map[string]string{"BB-001": "BB-001"},
	}
	endpoint := "    [[BB-001#gateway|Gateway]]"
	var output strings.Builder
	writeArchitectureInteractions(&output, &Entity{
		RuntimeSteps: []RuntimeStep{{From: endpoint, To: "[[BB-001]]", Message: "Begin", Note: "step note"}},
		Deployment:   &DeploymentFields{Connections: []DeploymentConnection{{To: endpoint, Protocol: "HTTP", Note: "channel note"}}},
	}, model)
	for _, want := range []string{
		"[Gateway](/page/building-blocks/BB-001/#gateway) → [BB-001]",
		"Begin (step note)",
		"[Gateway](/page/building-blocks/BB-001/#gateway) — HTTP (channel note)",
	} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("missing %q in %s", want, output.String())
		}
	}
}

func TestDecisionViewsKeepHistoricalRoutesAndCanonicalADRIdentity(t *testing.T) {
	root := filepath.Join("..", "..")
	model, err := LoadModel(filepath.Join(root, "architecture", "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "architecture", "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	if err := model.UseCanonicalADRReferences(filepath.Join(root, "docs", "adr")); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	index := string(files["decisions/_index.md"])
	for row := range strings.SplitSeq(string(inventory), "\n") {
		route, _, _ := strings.Cut(row, "\t")
		if !strings.HasPrefix(route, "/page/decisions/") {
			continue
		}
		page := string(files[strings.Trim(route, "/")+".md"])
		if !strings.Contains(index, "]("+route+")") || !strings.Contains(page, canonicalADRURL) {
			t.Errorf("missing legacy decision route or authoritative ADR for %s", route)
		}
	}
	for name, adr := range map[string]string{
		"DR-035-monorepo-application-and-module-boundaries":      "0033-monorepo-application-boundaries.md",
		"DR-036-the-robotelos-assistant-starts-as-a-react-agent": "0033-robotelos-assistant-starts-as-a-react-agent.md",
	} {
		page := string(files["page/decisions/"+name+".md"])
		if !strings.Contains(index, "[ADR 0033]("+canonicalADRURL+adr+")") ||
			!strings.Contains(page, "[ADR 0033]("+canonicalADRURL+adr+")") || !strings.Contains(page, "**Canonical ADR status:**") ||
			!strings.Contains(page, "## In short") {
			t.Errorf("page for %s did not resolve to its authoritative ADR: %s", name, page)
		}
	}
}

func TestDecisionWithoutAuthoritativeADRDoesNotRenderHistoricalMirror(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/decisions/DR-001-decision.md", "---\nid: DR-001\ntype: decision-record\ntitle: First decision\nstatus: draft\n---\n> follows [[MADR]]. Mirrors robotelos [ADR 0001](https://github.com/robotelos/robotelos/blob/main/docs/adr/0001-missing.md); the ADR is the authority\n\nHistorical mirror content.\n")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	inventory := "public_route_custom_domain\tartifact_path\n/page/decisions/DR-001-decision/\tpage/decisions/DR-001-decision/index.html\n"
	if err := model.UseLegacyPublicRoutes(strings.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	adrRoot := t.TempDir()
	if err := model.UseCanonicalADRReferences(adrRoot); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	page := string(files["page/decisions/DR-001-decision.md"])
	if !strings.Contains(page, "Canonical ADR reference unavailable.") ||
		!strings.Contains(page, "**ADR reference:** ADR 0001") || strings.Contains(page, canonicalADRURL) ||
		strings.Contains(page, "Historical mirror content.") {
		t.Fatalf("missing ADR should preserve only the reviewed reference: %s", page)
	}
	if err := os.WriteFile(filepath.Join(adrRoot, "0001-missing.md"), []byte("# ADR 0001\n\n## Decision\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := model.UseCanonicalADRReferences(adrRoot); err != nil {
		t.Fatal(err)
	}
	files, err = RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	page = string(files["page/decisions/DR-001-decision.md"])
	if !strings.Contains(page, "Canonical ADR status unspecified.") || !strings.Contains(page, canonicalADRURL+"0001-missing.md") {
		t.Fatalf("status should be reported as unspecified at the canonical ADR: %s", page)
	}
}

func TestDecisionReferenceRejectsSymlinkedADR(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(target, []byte("- **Status:** outside checkout\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "0001-linked.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	model := &Model{Entities: map[string]*Entity{"DR-001": {
		ID: "DR-001", Type: "decision-record",
		Body: "> follows [[MADR]]. Mirrors robotelos [ADR 0001](https://github.com/robotelos/robotelos/blob/main/docs/adr/0001-linked.md); the ADR is the authority",
	}}}
	if err := model.UseCanonicalADRReferences(root); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("symlinked ADR should be rejected: %v", err)
	}
}

func TestDomainGlossaryRetainsReviewedDefinitionsAndTermNetwork(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	var terms int
	for row := range strings.SplitSeq(string(inventory), "\n") {
		route, _, _ := strings.Cut(row, "\t")
		if strings.HasPrefix(route, "/page/domain-terms/") {
			terms++
			if len(files[strings.Trim(route, "/")+".md"]) == 0 {
				t.Errorf("missing legacy detail %s", route)
			}
			if !bytes.Contains(files["graph/domain-terms/_index.md"], []byte("]("+route+")")) {
				t.Errorf("missing term network node %s", route)
			}
		}
	}
	if terms != 33 {
		t.Fatalf("checked %d legacy domain term routes, want 33", terms)
	}
	for path, values := range map[string][]string{
		"domain-terms/_index.md": {
			"{#glossary-body}", "AgentExecution", "One execution of an agent on behalf of a goal",
			"/page/domain-terms/DT-001-run/", "/graph/domain-terms/",
		},
		"page/domain-terms/DT-001-run.md": {
			"**Aliases:** AgentExecution", "**Bounded context:** Data plane engine", "**Agreed terminology:** Yes",
			"**Related specifications:**", "/page/domain-terms/DT-003-task/",
		},
		"page/domain-terms/DT-003-task.md": {"**Agreed terminology:** No"},
		"graph/domain-terms/_index.md": {
			"/page/domain-terms/DT-001-run/", "/page/domain-terms/DT-003-task/", "/page/building-blocks/BB-003-harness/", "Related terms",
		},
	} {
		for _, expected := range values {
			if !strings.Contains(string(files[path]), expected) {
				t.Errorf("%s: missing %q", path, expected)
			}
		}
	}
}

func TestLabeledParagraphUsesLegacyDefinitionBoundaries(t *testing.T) {
	for _, separator := range []string{"\n  \n", "\n", "\n## Next section\n"} {
		input := "# Term\n\n**Definition.** First line and\ncontinuation" + separator + "**In context.** Separate field."
		if got := labeledParagraph(input, "Definition"); got != "First line and continuation" {
			t.Errorf("separator %q: definition = %q", separator, got)
		}
	}
}

func TestDomainTermNetworkShowsOnlyPublishedEndpointsAndKeepsRelationshipKinds(t *testing.T) {
	term := &Entity{
		ID: "DT-001", Type: "domain-term", Title: "One", legacyPublicRoute: "/page/domain-terms/DT-001/",
		TypedEdges: []TypedEdge{
			{Relation: "related", TargetID: "DT-002"},
			{Relation: "relationships", TargetID: "DT-002", Kind: "composition"},
			{Relation: "related", TargetID: "DT-999"},
		},
	}
	other := &Entity{ID: "DT-002", Type: "domain-term", Title: "Two", legacyPublicRoute: "/page/domain-terms/DT-002/"}
	model := &Model{Entities: map[string]*Entity{
		term.ID: term, other.ID: other,
		"DT-999": {ID: "DT-999", LocalAuthoring: true, Type: "domain-term"},
	}}
	page := string(renderDomainTermNetwork([]*Entity{term, other}, model))
	if strings.Contains(page, "DT-999") || !strings.Contains(page, "related: [DT-002](/page/domain-terms/DT-002/) Two") ||
		!strings.Contains(page, "composition: [DT-002](/page/domain-terms/DT-002/) Two") {
		t.Fatalf("unexpected domain network: %s", page)
	}
}

func TestScopeAndStakeholdersRetainReviewedRoutesAndInterfaceFlows(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	for row := range strings.SplitSeq(string(inventory), "\n") {
		route, _, _ := strings.Cut(row, "\t")
		for _, prefix := range []string{"/page/context/", "/page/external-interfaces/", "/page/stakeholders/"} {
			if strings.HasPrefix(route, prefix) && len(files[strings.Trim(route, "/")+".md"]) == 0 {
				t.Errorf("missing legacy detail %s", route)
			}
		}
	}
	for path, values := range map[string][]string{
		"req42/scope/_index.md": {
			"/page/context/CTX-001-robotelos-platform-scope/", "/page/external-interfaces/EIF-001-model-provider/", "/stakeholders/",
			`{{< arc-chip "supply" >}} | outbound`, "Model request", "inbound", "Model response",
		},
		"stakeholders/_index.md": {
			"/page/stakeholders/STK-004-tenant-administrator/", "| Influence | Interest | Status |", `{{< arc-chip "medium" >}} | {{< arc-chip "high" >}}`,
			"| Founder and core maintainer of Robotelos |", "| A user role named in the PRD",
		},
		"page/external-interfaces/EIF-001-model-provider.md": {
			"**Partner:** Ollama or Azure OpenAI", "## Data flows", "Engine, one model step at a time", "Reply to each request",
		},
		"page/stakeholders/STK-004-tenant-administrator.md": {
			"**Role:** Tenant administrator", "**Influence:** medium", "**Interest:** high",
		},
	} {
		for _, expected := range values {
			if !strings.Contains(string(files[path]), expected) {
				t.Errorf("%s: missing %q", path, expected)
			}
		}
	}
}

func TestRoadmapKeepsLegacyRoutesAndSeparatesDeliveryAssignments(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	for row := range strings.SplitSeq(string(inventory), "\n") {
		route, _, _ := strings.Cut(row, "\t")
		if strings.HasPrefix(route, "/page/roadmap/") && len(files[strings.Trim(route, "/")+".md"]) == 0 {
			t.Errorf("missing legacy detail %s", route)
		}
	}
	for path, values := range map[string][]string{
		"section/R5/_index.md": {"url: /section/R5/", "/page/roadmap/RDM-001-abandon-of-paused-goal-work/", `{{< arc-chip "deliverable" >}} | Open |`, "/req42/story-map-by-release/", "/req42/backlog-ranking/"},
		"page/roadmap/RDM-001-abandon-of-paused-goal-work.md": {
			"**Kind:** deliverable", "status: draft", "**Targets:**",
			"/functional-requirements/FR-100-cancel-work-that-stopped/", "/page/stakeholders/STK-001-core-maintainer/",
		},
		"req42/story-map-by-release/_index.md": {"No release assignments are recorded.", "## Unplanned", "/functional-requirements/FR-100-cancel-work-that-stopped/", `{{< arc-chip "Must" >}}`},
	} {
		for _, expected := range values {
			if !strings.Contains(string(files[path]), expected) {
				t.Errorf("%s: missing %q", path, expected)
			}
		}
	}
}

func TestRoadmapReleaseViewRetainsSliceAndDatePrecision(t *testing.T) {
	requirement := &Entity{ID: "FR-001", Type: "functional-requirement", Path: "wiki/functional-requirements/FR-001-test.md"}
	other := &Entity{ID: "FR-002", Type: "functional-requirement", Path: "wiki/functional-requirements/FR-002-other.md"}
	model := &Model{
		Entities: map[string]*Entity{requirement.ID: requirement, other.ID: other, "BB-001": {ID: "BB-001", Type: "building-block", legacyPublicRoute: "/page/building-blocks/BB-001/"}, "FR-999": {ID: "FR-999", Type: "functional-requirement", LocalAuthoring: true}},
		aliases:  map[string]string{requirement.ID: requirement.ID, other.ID: other.ID, "BB-001": "BB-001", "FR-999": "FR-999"},
	}
	entries := []*Entity{
		{ID: "RDM-003", Title: "December", Roadmap: &RoadmapFields{Kind: "release", ReleaseKey: "late", TargetDate: "2027-12", Targets: []RoadmapTarget{{To: "[[FR-002]]"}}}},
		{ID: "RDM-002", Title: "A deliverable", Roadmap: &RoadmapFields{Kind: "deliverable"}},
		{ID: "RDM-001", Title: "Quarter release", Roadmap: &RoadmapFields{Kind: "release", ReleaseKey: "early", TargetDate: "2027-Q3", Targets: []RoadmapTarget{{To: "[[FR-001]]", Slice: "main"}, {To: "[[BB-001]]"}, {To: "[[FR-999]]"}}}},
	}
	view := string(renderStoryMap(entries, model))
	if strings.Contains(view, "BB-001") || strings.Contains(view, "FR-999") || strings.Contains(view, "A deliverable") || !strings.Contains(view, "Release key: early") ||
		!strings.Contains(view, "2027-Q3") || !strings.Contains(view, "FR-001-test/") || !strings.Contains(view, "slice main") ||
		strings.Index(view, "Quarter release") >= strings.Index(view, "December") {
		t.Fatalf("unexpected release view: %s", view)
	}
}

func TestHistoricalQuestionsKeepStableRoutesAndGitHubAuthority(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	index := string(files["issues/_index.md"])
	for row := range strings.SplitSeq(string(inventory), "\n") {
		route, _, _ := strings.Cut(row, "\t")
		if !strings.HasPrefix(route, "/page/issues/") {
			continue
		}
		page := string(files[strings.Trim(route, "/")+".md"])
		if !strings.Contains(index, "]("+route+")") || !strings.Contains(page, "Imported status:") ||
			!strings.Contains(page, "https://github.com/robotelos/robotelos/issues/450") {
			t.Errorf("missing historical issue, provenance or tracker for %s", route)
		}
	}
	if !strings.Contains(index, "https://github.com/robotelos/robotelos/issues") ||
		!strings.Contains(index, `{{< arc-chip "open" >}} |`) || !strings.Contains(index, "{#issues-table}") {
		t.Fatalf("historical index does not identify GitHub authority and imported status: %s", index)
	}
}

func TestBacklogRankingUsesImplementableRequirementLevels(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	ranking := string(files["req42/backlog-ranking/_index.md"])
	if !strings.Contains(ranking, "## Unplanned") || !strings.Contains(ranking, "https://github.com/robotelos/robotelos/issues") ||
		strings.Count(ranking, "](/functional-requirements/FR-") != 119 {
		t.Fatalf("ranking did not preserve the 119 implementable story links")
	}
	firstMust := strings.Index(ranking, `{{< arc-chip "Must" >}}`)
	firstShould := strings.Index(ranking, `{{< arc-chip "Should" >}}`)
	firstCould := strings.Index(ranking, `{{< arc-chip "Could" >}}`)
	if firstMust < 0 || firstMust >= firstShould || firstShould >= firstCould {
		t.Fatalf("backlog priority ordering differs from the declared scheme")
	}
}

func TestBacklogRankingOrdersReleaseAssignmentsByPriorityAndPlanningOrder(t *testing.T) {
	model := &Model{
		Entities: make(map[string]*Entity), aliases: make(map[string]string),
		implementableLevels: map[string][]string{"agile": {"story"}},
	}
	for index, requirement := range []struct {
		id, priority string
		order        int
	}{{"FR-001", "Should", 1}, {"FR-002", "Must", 2}, {"FR-003", "Must", 1}} {
		model.Entities[requirement.id] = &Entity{
			ID: requirement.id, Type: "functional-requirement", Stereotype: "agile", Level: "story",
			Path: fmt.Sprintf("wiki/functional-requirements/%s-test-%d.md", requirement.id, index), PlanningPriority: requirement.priority, PlanningOrder: requirement.order,
		}
		model.aliases[requirement.id] = requirement.id
	}
	entries := []*Entity{{ID: "RDM-001", Title: "Release", Roadmap: &RoadmapFields{
		Kind: "release", Targets: []RoadmapTarget{{To: "[[FR-001]]"}, {To: "[[FR-002]]", Slice: "main"}, {To: "[[FR-003]]"}},
	}}}
	page := string(renderBacklogRanking(entries, model))
	early, middle, late := strings.Index(page, "[FR-003]"), strings.Index(page, "[FR-002]"), strings.Index(page, "[FR-001]")
	if early < 0 || early >= middle || middle >= late || !strings.Contains(page, "(slice main)") {
		t.Fatalf("release targets did not retain slices in the correct priority order: %s", page)
	}
}

func TestCommonsRoutePreservesLegacySectionAnchorsAndLinks(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	page := string(files["commons/_index.md"])
	if !strings.Contains(page, "url: /commons/") {
		t.Fatal("commons page does not retain its legacy public route")
	}
	for _, section := range []struct{ anchor, route string }{
		{"tile-c1", "/req42/scope/"},
		{"tile-c2", "/req42/quality/"},
		{"tile-c3", "/req42/constraints/"},
		{"tile-c4", "/stakeholders/"},
		{"tile-c5", "/domain-terms/"},
		{"tile-c6", "/decisions/"},
		{"tile-c7", "/issues/"},
	} {
		if !strings.Contains(page, "{#"+section.anchor+"}") || !strings.Contains(page, "]("+section.route+")") {
			t.Errorf("commons section %s does not link to %s", section.anchor, section.route)
		}
	}
}

func TestCommonsRouteRequiresReviewedLegacyInventory(t *testing.T) {
	root := filepath.Join("..", "..", "architecture", "arc")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := files["commons/_index.md"]; exists {
		t.Fatal("commons route was published without an explicit legacy inventory entry")
	}
}

func TestCommonsRouteDoesNotLinkToUnpublishedSections(t *testing.T) {
	root := filepath.Join("..", "..", "architecture", "arc")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(strings.NewReader("public_route_custom_domain\tartifact_path\n/commons/\tcommons/index.html\n")); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	page := string(files["commons/_index.md"])
	for _, route := range []string{"/req42/scope/", "/req42/quality/", "/req42/constraints/", "/stakeholders/", "/domain-terms/", "/decisions/", "/issues/"} {
		if strings.Contains(page, "]("+route+")") {
			t.Errorf("commons linked to unpublished route %s", route)
		}
	}
}

func TestResourcesRoutePreservesEmptyLegacySectionTruthfully(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	page := string(files["section/R4/_index.md"])
	if !strings.Contains(page, "url: /section/R4/") || !strings.Contains(page, "No resource entries are included in the reviewed public route set.") {
		t.Fatalf("empty resource route was omitted or implied content: %q", page)
	}
}

func TestSupportingModelsAndEntityDiagramRoutesReflectImportedModelState(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	models := string(files["req42/models/_index.md"])
	if !strings.Contains(models, "url: /req42/models/") || !strings.Contains(models, "No diagram pages are included in the reviewed public route set.") || !strings.Contains(models, "](/entity-diagram/)") {
		t.Fatalf("supporting models route omitted inventory-gated empty state or entity diagram link: %q", models)
	}
	entityDiagram := string(files["entity-diagram/_index.md"])
	if !strings.Contains(entityDiagram, "url: /entity-diagram/") || !strings.Contains(entityDiagram, "No domain terms currently qualify as entity classes") || !strings.Contains(entityDiagram, "](/graph/domain-terms/)") {
		t.Fatalf("entity diagram route does not state the imported projection state: %q", entityDiagram)
	}
}

func TestSupportingModelsRoutesRequireReviewedLegacyInventory(t *testing.T) {
	model, err := LoadModel(filepath.Join("..", "..", "architecture", "arc"))
	if err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"req42/models/_index.md", "entity-diagram/_index.md"} {
		if _, exists := files[route]; exists {
			t.Errorf("route %s was published without an explicit legacy inventory entry", route)
		}
	}
}

func TestEntityDiagramDoesNotExposeUnreviewedTermsOrMissingGraphRoute(t *testing.T) {
	model := &Model{
		legacyPublicRoutes: map[string]bool{"/entity-diagram/": true},
		Entities: map[string]*Entity{
			"DT-LOCAL":   {ID: "DT-LOCAL", Type: "domain-term", Stereotype: "entity", LocalAuthoring: true},
			"DT-PRIVATE": {ID: "DT-PRIVATE", Type: "domain-term", Stereotype: "sum-type"},
		},
	}
	files := map[string][]byte{}
	renderSupportingModels(files, model)
	page := string(files["entity-diagram/_index.md"])
	if !strings.Contains(page, "No domain terms currently qualify as entity classes") || strings.Contains(page, "/graph/domain-terms/") {
		t.Fatalf("entity diagram leaked unreviewed terms or linked to an unavailable graph route: %s", page)
	}
}

func TestRequirementsLandingPreservesReviewedSectionAnchorsCountsAndLinks(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	model, err := LoadModel(filepath.Join(root, "arc"))
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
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
	page := string(first["req42/_index.md"])
	for _, want := range []string{
		"url: /req42/",
		"## R1: [Vision & Goals](/goals/) {#tile-r1}\n\n{{< arc-count 25 \"goals\"",
		"## R2: [Functional Requirements](/req42/functional-requirements/) {#tile-r2}\n\n{{< arc-count 155 \"requirements\"",
		"## R3: [Supporting Models](/req42/models/) {#tile-r3}\n\n{{< arc-count 0 \"model pages\"",
		"## R4: [Resources & Team(s)](/section/R4/) {#tile-r4}\n\n{{< arc-count 0 \"pages\"",
		"## R5: [Roadmap](/section/R5/) {#tile-r5}\n\n{{< arc-count 6 \"roadmap entries\"",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("requirements landing page omitted %q: %s", want, page)
		}
	}
	// Only the open issues of the specification count, and only where they link to a page of the section.
	if strings.Count(page, "[1 open issue](/issues/)") != 2 || strings.Count(page, "open issue") != 2 || strings.Contains(page, "issues/?section=") {
		t.Fatalf("requirements landing page does not count the open issues of its sections: %s", page)
	}
	for name, content := range first {
		if !bytes.Equal(content, second[name]) {
			t.Fatalf("generated %s is not deterministic", name)
		}
	}
}

func TestRequirementsLandingCountsOnlyExactReviewedRecordRoutes(t *testing.T) {
	model := &Model{
		legacyPublicRoutes: map[string]bool{"/req42/": true, "/goals/": true, "/req42/functional-requirements/": true, "/page/goals/GOAL-1-public/": true, "/page/goals/GOAL-3-local/": true, "/functional-requirements/FR-1-public/": true},
		Entities: map[string]*Entity{
			"GOAL-1": {ID: "GOAL-1", Type: "goal", Path: "wiki/goals/GOAL-1-public.md", Status: "draft"},
			"GOAL-2": {ID: "GOAL-2", Type: "goal", Path: "wiki/goals/GOAL-2-unlisted.md", Status: "accepted"},
			"GOAL-3": {ID: "GOAL-3", Type: "goal", Path: "wiki/goals/GOAL-3-local.md", Status: "draft", LocalAuthoring: true},
			"FR-1":   {ID: "FR-1", Type: "functional-requirement", Path: "wiki/functional-requirements/FR-1-public.md", Status: "draft"},
			"FR-2":   {ID: "FR-2", Type: "functional-requirement", Path: "wiki/functional-requirements/FR-2-unlisted.md", Status: "accepted"},
		},
	}
	files := map[string][]byte{"goals/_index.md": []byte("goals"), "req42/functional-requirements/_index.md": []byte("requirements")}
	renderRequirementsIndex(files, model)
	page := string(files["req42/_index.md"])
	if !strings.Contains(page, `{{< arc-count 1 "goals" "1 draft" >}}`) || !strings.Contains(page, `{{< arc-count 1 "requirements" "1 draft" >}}`) {
		t.Fatalf("requirements landing counts include records without exact reviewed detail routes: %s", page)
	}
}

func TestRequirementsLandingDoesNotLinkToUnpublishedChildRoutes(t *testing.T) {
	model := &Model{legacyPublicRoutes: map[string]bool{"/req42/": true, "/goals/": true}}
	files := map[string][]byte{"goals/_index.md": []byte("---\ntitle: Vision & Goals\n---\n")}
	renderRequirementsIndex(files, model)
	page := string(files["req42/_index.md"])
	if !strings.Contains(page, "{#tile-r1}") || !strings.Contains(page, "](/goals/)") {
		t.Fatalf("requirements landing page omitted reviewed, generated child route: %s", page)
	}
	for _, route := range []string{"/req42/functional-requirements/", "/req42/models/", "/section/R4/", "/section/R5/"} {
		if strings.Contains(page, "]("+route+")") {
			t.Errorf("requirements landing page linked to missing or unreviewed route %s", route)
		}
	}
}

func TestRenderViewsPreservesDeliveryTimestampScalarTag(t *testing.T) {
	root := t.TempDir()
	writeDeliveryMetamodelFixture(t, root)
	writeModelFixture(t, root, "wiki/goals/GOAL-1.md", "---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Requirement\nstereotype: agile\nlevel: story\ngoal: ['[[GOAL-1]]']\ndelivery: implemented\ndelivery-checked: 2026-12-19T10:00:00Z\n---\n")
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

// writtenHere reports whether a rendered file belongs to a page that was written after the former site.
func writtenHere(t *testing.T, name string) bool {
	t.Helper()
	page := filepath.Join("..", "..", "architecture", "arc", "wiki", strings.TrimPrefix(name, "page/"))
	data, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(data), "\nlocal-authoring: true\n")
}
