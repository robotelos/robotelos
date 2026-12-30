// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func BenchmarkLoadModel(b *testing.B) {
	root := filepath.Join("..", "..", "architecture", "arc")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := LoadModel(root); err != nil {
			b.Fatal(err)
		}
	}
}

func TestImportedCorpusPassesWholeModelValidation(t *testing.T) {
	root := filepath.Join("..", "..", "architecture", "arc")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	// Pages written here come and go, so only the imported ones are counted.
	imported := make(map[string]*Entity)
	for id, entity := range model.Entities {
		if !entity.LocalAuthoring {
			imported[id] = entity
		}
	}
	if got, want := len(imported), 437; got != want {
		t.Fatalf("indexed %d imported wiki and source entities, want %d", got, want)
	}
	frCount, nullDeliveryCount, nullDeliveryCheckedCount := 0, 0, 0
	for _, entity := range imported {
		if entity.Type != "functional-requirement" {
			continue
		}
		frCount++
		if entity.DeliveryState == ScalarFieldNull {
			nullDeliveryCount++
		}
		if entity.DeliveryCheckedState == ScalarFieldNull {
			nullDeliveryCheckedCount++
		}
	}
	if frCount != 150 || nullDeliveryCount != frCount || nullDeliveryCheckedCount != frCount {
		t.Fatalf("delivery field coverage: FR=%d, null delivery=%d, null delivery-checked=%d", frCount, nullDeliveryCount, nullDeliveryCheckedCount)
	}
	if err := model.Validate(); err != nil {
		t.Fatalf("validate imported corpus: %v", err)
	}
	if got, want := len(model.relations), 26; got != want {
		t.Fatalf("loaded %d relation definitions, want %d", got, want)
	}
	if got, want := len(model.deliveryValues), 4; got != want {
		t.Fatalf("loaded %d type-level delivery values, want %d", got, want)
	}
	if got := strings.Join(model.deliveryStates["use-case"], ","); got != "partial,implemented,outdated,removed" {
		t.Fatalf("loaded use-case delivery states %q", got)
	}
	if got := strings.Join(model.implementableLevels["agile"], ","); got != "story" {
		t.Fatalf("loaded agile implementable levels %q", got)
	}
	if got := strings.Join(model.requirementLevels["agile"], ","); got != "epic,feature,story" {
		t.Fatalf("loaded agile declared levels %q", got)
	}
	var typedEdgeCount int
	var strategyDriver, sourceIngestedPage bool
	for _, entity := range imported {
		typedEdgeCount += len(entity.TypedEdges)
		for _, edge := range entity.TypedEdges {
			if entity.ID == "SOL-013" && edge.Relation == "drivers" && edge.TargetID == "FR-107" {
				strategyDriver = true
			}
			if entity.ID == "SRC-005" && edge.Relation == "ingested-pages" && edge.TargetID == "BB-010" {
				sourceIngestedPage = true
			}
		}
	}
	if typedEdgeCount != 1496 || !strategyDriver || !sourceIngestedPage {
		t.Fatalf("whole relation graph coverage: typed edges=%d want 1496, strategy driver=%t, source reverse edge=%t", typedEdgeCount, strategyDriver, sourceIngestedPage)
	}
	inventory, err := os.ReadFile(filepath.Join(root, "..", "legacy-public-inventory.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.UseLegacyPublicRoutes(bytes.NewReader(inventory)); err != nil {
		t.Fatal(err)
	}
	views, err := RenderViews(model)
	if err != nil {
		t.Fatalf("render public projections: %v", err)
	}
	if got, want := len(views), 459; got != want {
		t.Fatalf("rendered %d public files, want %d current projections", got, want)
	}
	for name := range views {
		if strings.Contains(name, "SRC-") || strings.Contains(name, "raw/sources") {
			t.Errorf("raw source was promoted to a public page: %s", name)
		}
		switch {
		case name == "architecture/_index.md", name == "goals/_index.md", name == "req42/_index.md", name == "req42/functional-requirements/_index.md", name == "req42/quality/_index.md", name == "req42/constraints/_index.md", name == "arc42/strategy/_index.md", name == "arc42/_index.md", name == "arc42/building-blocks/_index.md", name == "arc42/concepts/_index.md", name == "arc42/deployment/_index.md", name == "arc42/runtime/_index.md", name == "decisions/_index.md", name == "domain-terms/_index.md", name == "graph/domain-terms/_index.md", name == "stakeholders/_index.md", name == "req42/scope/_index.md", name == "section/R4/_index.md", name == "section/R5/_index.md", name == "req42/story-map-by-release/_index.md", name == "issues/_index.md", name == "req42/backlog-ranking/_index.md", name == "commons/_index.md", name == "req42/models/_index.md", name == "entity-diagram/_index.md", name == "metamodel/_index.md":
		case strings.HasPrefix(name, "page/goals/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "functional-requirements/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/quality-requirements/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/constraints/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/solution-strategy/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/building-blocks/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/crosscutting-concepts/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/deployment-nodes/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/runtime-scenarios/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/decisions/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/domain-terms/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/context/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/external-interfaces/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/stakeholders/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/resources/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/roadmap/") && strings.HasSuffix(name, ".md"):
		case strings.HasPrefix(name, "page/issues/") && strings.HasSuffix(name, ".md"):
		default:
			t.Errorf("generated view %q is outside the public architecture allowlist", name)
		}
	}
}

func TestModelRequirementSnapshotUsesValidatedBoundedSourceBytes(t *testing.T) {
	root := modelCorpusDirs(t)
	original := "---\nid: FR-1\ntype: functional-requirement\ntitle: Before\n---\n\nOriginal body.\n"
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", original)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, ok := model.RequirementSnapshot("FR-1")
	if !ok || !bytes.Equal(snapshot, []byte(original)) {
		t.Fatalf("initial source snapshot = %q, present=%t", snapshot, ok)
	}
	snapshot[0] = '!'
	path := filepath.Join(root, "wiki", "functional-requirements", "FR-1.md")
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(original, "Before", "After")), 0o600); err != nil {
		t.Fatal(err)
	}
	second, ok := model.RequirementSnapshot("FR-1")
	if !ok || !bytes.Equal(second, []byte(original)) {
		t.Fatalf("snapshot changed after caller or disk mutation: %q, present=%t", second, ok)
	}
}

func TestLoadModelBoundsAggregateArchitectureSourceBytes(t *testing.T) {
	root := modelCorpusDirs(t)
	pageBytes := maxMetamodelFileBytes - 128
	body := strings.Repeat("x", pageBytes-96)
	for index := 0; index <= int(maxMetamodelTotalBytes)/pageBytes; index++ {
		id := fmt.Sprintf("FR-%03d", index)
		content := fmt.Sprintf("---\nid: %s\ntype: functional-requirement\ntitle: Requirement %s\n---\n\n%s\n", id, id, body)
		writeModelFixture(t, root, "wiki/functional-requirements/"+id+".md", content)
	}
	if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "source files exceed") {
		t.Fatalf("aggregate architecture source limit error = %v, want bounded-source rejection", err)
	}
}

func TestRefiningStoryIDsIncludesActiveDirectAndFeatureStoriesOnce(t *testing.T) {
	model := &Model{Entities: map[string]*Entity{
		"UC-1":   {ID: "UC-1", Type: "functional-requirement", Stereotype: "use-case"},
		"FEAT-1": {ID: "FEAT-1", Type: "functional-requirement", Stereotype: "agile", Level: "feature", Parents: []string{"UC-1", "UC-2"}},
		"FR-1":   {ID: "FR-1", Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"UC-1", "FEAT-1"}},
		"FR-2":   {ID: "FR-2", Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"FEAT-1"}},
		"FR-3":   {ID: "FR-3", Type: "functional-requirement", Stereotype: "agile", Level: "story", Status: "deprecated", Parents: []string{"UC-1"}},
		"FEAT-2": {ID: "FEAT-2", Type: "functional-requirement", Stereotype: "agile", Level: "feature", Status: "deprecated", Parents: []string{"UC-1"}},
		"FR-4":   {ID: "FR-4", Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"FEAT-2"}},
		"FR-5":   {ID: "FR-5", Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"UC-3"}},
		"UC-2":   {ID: "UC-2", Type: "functional-requirement", Stereotype: "use-case"},
		"UC-3":   {ID: "UC-3", Type: "functional-requirement", Stereotype: "use-case"},
	}}
	got, err := model.RefiningStoryIDs("UC-1")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"FR-1", "FR-2"}; !slices.Equal(got, want) {
		t.Fatalf("refining stories = %v, want %v", got, want)
	}
	sharedFeature, err := model.RefiningStoryIDs("UC-2")
	if err != nil || !slices.Equal(sharedFeature, []string{"FR-1", "FR-2"}) {
		t.Fatalf("shared-feature stories = %v, err=%v, want [FR-1 FR-2]", sharedFeature, err)
	}
	unrelated, err := model.RefiningStoryIDs("UC-3")
	if err != nil || !slices.Equal(unrelated, []string{"FR-5"}) {
		t.Fatalf("other use-case stories = %v, err=%v, want [FR-5]", unrelated, err)
	}
	if _, err := model.RefiningStoryIDs("FR-1"); err == nil {
		t.Fatal("non-use-case requirement was accepted")
	}
	for storyID, expected := range map[string]struct {
		ids   []string
		isErr bool
	}{
		"FR-1": {ids: []string{"UC-1", "UC-2"}},
		"FR-2": {ids: []string{"UC-1", "UC-2"}},
		"FR-3": {isErr: true},
		"FR-4": {},
		"FR-5": {ids: []string{"UC-3"}},
	} {
		got, err := model.RefiningUseCaseIDs(storyID)
		if (err != nil) != expected.isErr || !slices.Equal(got, expected.ids) {
			t.Errorf("refined use cases for %s = %v, err=%v, want %v (error=%t)", storyID, got, err, expected.ids, expected.isErr)
		}
	}
}

func TestUseCaseRefinementIndexStoresSharedFeatureStoriesOnce(t *testing.T) {
	const ownerCount = 128
	const storyCount = 128
	model := &Model{Entities: make(map[string]*Entity, ownerCount+storyCount+1)}
	parents := make([]string, 0, ownerCount)
	for index := range ownerCount {
		id := fmt.Sprintf("UC-%03d", index)
		model.Entities[id] = &Entity{ID: id, Type: "functional-requirement", Stereotype: "use-case"}
		parents = append(parents, id)
	}
	model.Entities["FEAT-1"] = &Entity{ID: "FEAT-1", Type: "functional-requirement", Stereotype: "agile", Level: "feature", Parents: parents}
	ids := append([]string(nil), parents...)
	ids = append(ids, "FEAT-1")
	for index := range storyCount {
		id := fmt.Sprintf("FR-%03d", index)
		model.Entities[id] = &Entity{ID: id, Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"FEAT-1"}}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	index := model.buildUseCaseRefinementIndex(ids)
	if got := len(index.featureStories["FEAT-1"]); got != storyCount {
		t.Fatalf("shared feature story index contains %d stories, want %d stored once", got, storyCount)
	}
	if got := len(index.byUseCase); got != ownerCount {
		t.Fatalf("use-case refinement index has %d owners, want %d", got, ownerCount)
	}
	if got := len(index.useCasesByFeature["FEAT-1"]); got != ownerCount {
		t.Fatalf("shared feature owner index contains %d use cases, want %d stored once", got, ownerCount)
	}
	if got := len(index.featuresByStoryID["FR-000"]); got != 1 {
		t.Fatalf("story-to-feature index contains %d features, want 1", got)
	}
	if got := len(index.directStoryUseCases); got != 0 {
		t.Fatalf("shared feature owners were expanded into %d story entries", got)
	}
	if got := len(index.useCaseIDsForStory("FR-000")); got != ownerCount {
		t.Fatalf("reverse refinement lookup returned %d use cases, want %d", got, ownerCount)
	}
	selected := index.storyIDs("UC-000")
	if got := len(selected); got != storyCount {
		t.Fatalf("selected use case has %d refining stories, want %d", got, storyCount)
	}
}

func TestLoadModelPreservesGoalFieldStateAndOrderedParents(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/G-1.md", "---\nid: G-1\ntype: goal\ntitle: Goal\n---\n# Goal\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\ngoal: []\nparent: ['[[FR-2]]', '[[FR-3]]']\n---\n# One\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-2.md", "---\nid: FR-2\ntype: functional-requirement\ntitle: Two\ngoal: null\n---\n# Two\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-3.md", "---\nid: FR-3\ntype: functional-requirement\ntitle: Three\n---\n# Three\n")
	graph, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	fr1 := graph.Entities["FR-1"]
	if got := fr1.GoalState; got != RelationEmpty {
		t.Fatalf("FR-1 goal state = %q, want %q", got, RelationEmpty)
	}
	if got := graph.Entities["FR-2"].GoalState; got != RelationNull {
		t.Fatalf("FR-2 goal state = %q, want %q", got, RelationNull)
	}
	if got := graph.Entities["FR-3"].GoalState; got != RelationAbsent {
		t.Fatalf("FR-3 goal state = %q, want %q", got, RelationAbsent)
	}
	if got := strings.Join(fr1.Parents, ","); got != "FR-2,FR-3" {
		t.Fatalf("FR-1 parent order = %q", got)
	}
}

func TestLoadModelResolvesSlugLinksAndRejectsDuplicateIDs(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/GOAL-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\ngoal: ['[[GOAL-1-purpose|the goal]]']\n---\n")
	graph, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(graph.Entities["FR-1"].Goals, ","); got != "GOAL-1" {
		t.Fatalf("resolved goals = %q", got)
	}
	writeModelFixture(t, root, "wiki/goals/duplicate.md", "---\nid: GOAL-1\ntype: goal\ntitle: Duplicate\n---\n")
	if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "duplicate id GOAL-1") {
		t.Fatalf("duplicate id error = %v", err)
	}
}

func TestLoadModelIndexesAllWikiTypesAndRawSourceTargets(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/GOAL-1.md", "---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Requirement\ngoal: ['[[GOAL-1]]']\nsources: ['[[raw/sources/SRC-1-origin]]']\n---\n")
	writeModelFixture(t, root, "wiki/context/CTX-1.md", "---\nid: CTX-1\ntype: context\ntitle: Context\n---\n")
	writeModelFixture(t, root, "wiki/building-blocks/BB-1.md", "---\nid: BB-1\ntype: building-block\ntitle: Block\nparent: ['[[CTX-1]]']\n---\n")
	writeModelFixture(t, root, "raw/sources/SRC-1-origin.md", "---\nid: SRC-1\ntype: source\ntitle: Origin\n---\nPrivate source body.\n")

	graph, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Entities) != 5 {
		t.Fatalf("loaded %d entities, want all 5 wiki and source entities", len(graph.Entities))
	}
	if graph.Entities["BB-1"] == nil || graph.Entities["CTX-1"] == nil || graph.Entities["SRC-1"] == nil {
		t.Fatalf("model did not index every entity type: %#v", graph.Entities)
	}
	if got := strings.Join(graph.Entities["FR-1"].Sources, ","); got != "SRC-1" {
		t.Fatalf("resolved sources = %q, want SRC-1", got)
	}
	if got := graph.Entities["SRC-1"].Body; got != "" {
		t.Fatalf("raw source body was loaded into the projection model: %q", got)
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("validate full typed graph: %v", err)
	}
}

func TestLoadModelIndexesMarkdownBacklinksOutsideCode(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/G-1-purpose.md", "---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\nSee [[FR-1]] and `[[FR-2]]`.\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1-feature.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Requirement\n---\n")
	graph, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	backlinks := graph.Backlinks["FR-1"]
	if len(backlinks) != 1 || backlinks[0].FromID != "GOAL-1" || backlinks[0].Kind != "body" || backlinks[0].Line != 1 {
		t.Fatalf("FR-1 backlinks = %#v", backlinks)
	}
	if _, ok := graph.Backlinks["FR-2"]; ok {
		t.Fatalf("inline code link created a backlink: %#v", graph.Backlinks["FR-2"])
	}
}

func TestValidateModelRejectsUnresolvedTypedLinksAndCycles(t *testing.T) {
	t.Run("unresolved goal", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\ngoal: ['[[GOAL-MISSING]]']\n---\n")
		graph, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "unresolved goal target GOAL-MISSING") {
			t.Fatalf("validation error = %v", err)
		}
	})
	t.Run("wrong goal target type", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\ngoal: ['[[FR-2]]']\n---\n")
		writeModelFixture(t, root, "wiki/functional-requirements/FR-2.md", "---\nid: FR-2\ntype: functional-requirement\ntitle: Two\n---\n")
		graph, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), `goal target FR-2 has type "functional-requirement"`) {
			t.Fatalf("validation error = %v", err)
		}
	})
	t.Run("malformed relation value", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\ngoal: missing-wiki-link\n---\n")
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "goal relation must be a sequence") {
			t.Fatalf("load error = %v", err)
		}
	})
	t.Run("parent cycle", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\nparent: ['[[FR-2]]']\n---\n")
		writeModelFixture(t, root, "wiki/functional-requirements/FR-2.md", "---\nid: FR-2\ntype: functional-requirement\ntitle: Two\nparent: ['[[FR-1]]']\n---\n")
		graph, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "parent cycle") {
			t.Fatalf("validation error = %v", err)
		}
	})
}

func TestLoadModelRejectsMalformedFrontmatter(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/G-1.md", "---\nid: [unterminated\n---\n")
	if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "G-1.md") {
		t.Fatalf("load error = %v", err)
	}
}

func TestLoadModelRejectsMissingArchitectureFolders(t *testing.T) {
	if _, err := LoadModel(t.TempDir()); err == nil || !strings.Contains(err.Error(), "stat") {
		t.Fatalf("load error = %v", err)
	}
}

func TestLoadModelRejectsSymlinkedCorpusEntries(t *testing.T) {
	t.Run("markdown file", func(t *testing.T) {
		root := modelCorpusDirs(t)
		external := filepath.Join(t.TempDir(), "outside.md")
		if err := os.WriteFile(external, []byte("---\nid: GOAL-1\ntype: goal\ntitle: Outside\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(external, filepath.Join(root, "wiki", "goals", "GOAL-1.md")); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("load error = %v", err)
		}
	})
	t.Run("directory", func(t *testing.T) {
		root := modelCorpusDirs(t)
		external := t.TempDir()
		if err := os.Symlink(external, filepath.Join(root, "wiki", "goals", "linked")); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("load error = %v", err)
		}
	})
	t.Run("ancestor directory", func(t *testing.T) {
		root := t.TempDir()
		external := t.TempDir()
		writeModelFixture(t, external, "wiki/goals/GOAL-1.md", "---\nid: GOAL-1\ntype: goal\ntitle: Outside\n---\n")
		writeModelFixture(t, external, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Outside\n---\n")
		if err := os.Symlink(filepath.Join(external, "wiki"), filepath.Join(root, "wiki")); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("load error = %v", err)
		}
	})
	t.Run("raw source root", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "wiki", "goals"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "wiki", "functional-requirements"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "raw"), 0o755); err != nil {
			t.Fatal(err)
		}
		external := t.TempDir()
		if err := os.Symlink(external, filepath.Join(root, "raw", "sources")); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("load error = %v", err)
		}
	})
	t.Run("relation metamodel symlink ancestor without relations directory", func(t *testing.T) {
		root := modelCorpusDirs(t)
		external := t.TempDir()
		if err := os.Symlink(external, filepath.Join(root, "_system")); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("load error = %v", err)
		}
	})
	t.Run("architecture root symlink ancestor", func(t *testing.T) {
		realParent := t.TempDir()
		root := filepath.Join(realParent, "arc")
		writeModelFixture(t, root, "wiki/goals/GOAL-1.md", "---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n")
		linkParent := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(realParent, linkParent); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadModel(filepath.Join(linkParent, "arc")); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("load error = %v", err)
		}
	})
}

func TestLoadModelRejectsDuplicateFrontmatterKeysAndInvalidRelationShapes(t *testing.T) {
	tests := []struct {
		name, frontmatter, want string
	}{
		{"duplicate id", "id: FR-1\nid: FR-2\ntype: functional-requirement\ntitle: One", "duplicate frontmatter key \"id\""},
		{"duplicate goal", "id: FR-1\ntype: functional-requirement\ntitle: One\ngoal: []\ngoal: []", "duplicate frontmatter key \"goal\""},
		{"scalar relation", "id: FR-1\ntype: functional-requirement\ntitle: One\ngoal: '[[GOAL-1]]'", "goal relation must be a sequence"},
		{"mapping relation", "id: FR-1\ntype: functional-requirement\ntitle: One\ngoal:\n  target: '[[GOAL-1]]'", "goal relation must be a sequence"},
		{"nonlink sequence item", "id: FR-1\ntype: functional-requirement\ntitle: One\ngoal: [GOAL-1]", "goal relation item must be a wiki link"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\n"+test.frontmatter+"\n---\n")
			if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("load error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestLoadModelBoundsRelationMetamodelReads(t *testing.T) {
	root := modelCorpusDirs(t)
	path := filepath.Join(root, "_system", "metamodel", "relations", "relation.too-large.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", maxMetamodelFileBytes+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized relation metamodel was accepted: %v", err)
	}
}

func TestLoadModelRejectsNonscalarDeliveryFields(t *testing.T) {
	for _, field := range []string{"delivery", "delivery-checked"} {
		t.Run(field, func(t *testing.T) {
			root := t.TempDir()
			writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\n"+field+": []\n---\n")
			if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), field+" must be a scalar or null") {
				t.Fatalf("load error = %v", err)
			}
		})
	}
	t.Run("delivery boolean", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\ndelivery: false\n---\n")
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "delivery must be a string or null") {
			t.Fatalf("load error = %v", err)
		}
	})
	t.Run("date without time or timezone", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\ndelivery-checked: 2026-12-19\n---\n")
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "delivery-checked must be an ISO 8601 timestamp with time and timezone") {
			t.Fatalf("load error = %v", err)
		}
	})
}

func TestModelValidateEnforcesDeliveryRecordRules(t *testing.T) {
	loaded, err := LoadModel(filepath.Join("..", "..", "architecture", "arc"))
	if err != nil {
		t.Fatal(err)
	}
	checked := func(state string) *Entity {
		return &Entity{
			ID: "FR-TEST", Type: "functional-requirement", Stereotype: "agile", Level: "story",
			DeliveryState: ScalarFieldValue, DeliveryTag: "!!str", DeliveryRawValue: state,
			DeliveryCheckedState: ScalarFieldValue, DeliveryCheckedTag: "!!timestamp", DeliveryCheckedRawValue: "2026-10-28T10:00:00Z",
		}
	}
	tests := []struct {
		name   string
		entity *Entity
		want   string
	}{
		{name: "absent fields are no delivery record", entity: &Entity{ID: "FR-TEST", Type: "functional-requirement", Stereotype: "agile", Level: "story"}},
		{name: "explicit null fields are no delivery record", entity: &Entity{ID: "FR-TEST", Type: "functional-requirement", Stereotype: "agile", Level: "story", DeliveryState: ScalarFieldNull, DeliveryTag: "!!null", DeliveryCheckedState: ScalarFieldNull, DeliveryCheckedTag: "!!null"}},
		{name: "implemented agile story", entity: checked("implemented")},
		{name: "partial use case", entity: func() *Entity {
			entity := checked("partial")
			entity.Stereotype = "use-case"
			entity.Level = "sea"
			entity.TypedEdges = []TypedEdge{{Relation: "primary-actor", TargetID: "STK-TEST"}, {Relation: "scope-building-block", TargetID: "BB-TEST"}}
			return entity
		}()},
		{name: "unknown state", entity: checked("complete"), want: "invalid delivery state complete"},
		{name: "state disallowed by stereotype", entity: func() *Entity { entity := checked("partial"); return entity }(), want: "delivery partial is not allowed in stereotype agile"},
		{name: "non-implementable level", entity: func() *Entity { entity := checked("implemented"); entity.Level = "epic"; return entity }(), want: "delivery is not allowed at agile level epic"},
		{name: "delivery requires timestamp", entity: func() *Entity {
			entity := checked("implemented")
			entity.DeliveryCheckedState = ScalarFieldAbsent
			entity.DeliveryCheckedTag = ""
			entity.DeliveryCheckedRawValue = ""
			return entity
		}(), want: "delivery requires delivery-checked"},
		{name: "null timestamp does not satisfy delivery pair", entity: func() *Entity {
			entity := checked("implemented")
			entity.DeliveryCheckedState = ScalarFieldNull
			entity.DeliveryCheckedTag = "!!null"
			entity.DeliveryCheckedRawValue = ""
			return entity
		}(), want: "delivery requires delivery-checked"},
		{name: "timestamp requires delivery", entity: func() *Entity {
			entity := checked("implemented")
			entity.DeliveryState = ScalarFieldAbsent
			entity.DeliveryTag = ""
			entity.DeliveryRawValue = ""
			return entity
		}(), want: "delivery-checked without delivery"},
		{name: "missing stereotype", entity: func() *Entity { entity := checked("implemented"); entity.Stereotype = ""; return entity }(), want: "functional requirement needs a stereotype"},
		{name: "unknown stereotype", entity: func() *Entity { entity := checked("implemented"); entity.Stereotype = "unknown"; return entity }(), want: "unknown functional-requirement stereotype unknown"},
		{name: "missing level", entity: func() *Entity { entity := checked("implemented"); entity.Level = ""; return entity }(), want: "functional requirement requires a level for stereotype agile"},
		{name: "delivery on other type", entity: func() *Entity { entity := checked("implemented"); entity.Type = "goal"; return entity }(), want: "delivery fields are only allowed on functional-requirement pages"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			model := *loaded
			if test.entity.GoalState == "" {
				test.entity.GoalState = RelationAbsent
			}
			if test.entity.ParentState == "" {
				test.entity.ParentState = RelationAbsent
			}
			if test.entity.SourcesState == "" {
				test.entity.SourcesState = RelationAbsent
			}
			model.Entities = map[string]*Entity{test.entity.ID: test.entity}
			if test.entity.Stereotype == "use-case" {
				model.Entities["STK-TEST"] = &Entity{ID: "STK-TEST", Type: "stakeholder", GoalState: RelationAbsent, ParentState: RelationAbsent, SourcesState: RelationAbsent}
				model.Entities["BB-TEST"] = &Entity{ID: "BB-TEST", Type: "building-block", GoalState: RelationAbsent, ParentState: RelationAbsent, SourcesState: RelationAbsent}
			}
			err := model.Validate()
			if test.want == "" {
				if err != nil {
					t.Fatalf("valid delivery record: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Validate error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestModelValidateRequiresDeliveryPolicyForPopulatedRecords(t *testing.T) {
	for _, state := range []ScalarFieldState{ScalarFieldAbsent, ScalarFieldNull} {
		model := &Model{Entities: map[string]*Entity{"FR-TEST": {
			ID: "FR-TEST", Type: "functional-requirement", Stereotype: "agile", Level: "story",
			DeliveryState: state, DeliveryCheckedState: state, GoalState: RelationAbsent, ParentState: RelationAbsent, SourcesState: RelationAbsent,
		}}}
		if err := model.Validate(); err != nil {
			t.Errorf("state %s without delivery policy: %v", state, err)
		}
	}
	model := &Model{Entities: map[string]*Entity{"FR-TEST": {
		ID: "FR-TEST", Type: "functional-requirement", Stereotype: "agile", Level: "story",
		DeliveryState: ScalarFieldValue, DeliveryRawValue: "bogus", DeliveryCheckedState: ScalarFieldValue,
		GoalState: RelationAbsent, ParentState: RelationAbsent, SourcesState: RelationAbsent,
	}}}
	if err := model.Validate(); err == nil || !strings.Contains(err.Error(), "delivery metamodel is unavailable") {
		t.Fatalf("populated record without policy error = %v", err)
	}
}

func TestModelValidateChecksImplementedUseCaseRefinementDelivery(t *testing.T) {
	newModel := func(pages ...*Entity) *Model {
		entities := map[string]*Entity{
			"STK-1": {ID: "STK-1", Type: "stakeholder", GoalState: RelationAbsent, ParentState: RelationAbsent, SourcesState: RelationAbsent},
			"BB-1":  {ID: "BB-1", Type: "building-block", GoalState: RelationAbsent, ParentState: RelationAbsent, SourcesState: RelationAbsent},
		}
		for _, page := range pages {
			entities[page.ID] = page
		}
		return &Model{
			Entities: entities,
			relations: map[string]relationDefinition{
				"primary-actor":        {Name: "primary-actor", Edges: []relationRule{{From: "functional-requirement", To: "stakeholder"}}},
				"scope-building-block": {Name: "scope-building-block", Edges: []relationRule{{From: "functional-requirement", To: "building-block"}}},
			},
			deliveryValues:      []string{"partial", "implemented", "outdated", "removed"},
			deliveryStates:      map[string][]string{"use-case": {"partial", "implemented", "outdated", "removed"}, "agile": {"implemented", "outdated", "removed"}},
			requirementLevels:   map[string][]string{"use-case": {"sea"}, "agile": {"feature", "story", "epic"}},
			implementableLevels: map[string][]string{"use-case": {"sea"}, "agile": {"story"}},
		}
	}
	useCase := func(id, state string, parents ...string) *Entity {
		return &Entity{
			ID: id, Type: "functional-requirement", Stereotype: "use-case", Level: "sea", Delivery: state, DeliveryRawValue: state,
			DeliveryState: ScalarFieldValue, DeliveryChecked: "2026-10-28T10:00:00+01:00", DeliveryCheckedState: ScalarFieldValue,
			TypedEdges: []TypedEdge{{Relation: "primary-actor", TargetID: "STK-1"}, {Relation: "scope-building-block", TargetID: "BB-1"}}, Parents: parents,
			GoalState: RelationAbsent, ParentState: RelationLinked, SourcesState: RelationAbsent,
		}
	}
	agile := func(id, level, state, status string, parents ...string) *Entity {
		page := &Entity{
			ID: id, Type: "functional-requirement", Stereotype: "agile", Level: level, Status: status, Parents: parents,
			GoalState: RelationAbsent, ParentState: RelationLinked, SourcesState: RelationAbsent,
		}
		if state != "" {
			page.Delivery = state
			page.DeliveryRawValue = state
			page.DeliveryState = ScalarFieldValue
			page.DeliveryChecked = "2026-10-28T10:00:00+01:00"
			page.DeliveryCheckedState = ScalarFieldValue
		}
		return page
	}

	cases := []struct {
		name    string
		pages   []*Entity
		wantErr string
	}{
		{name: "implemented use-case without refinements", pages: []*Entity{useCase("UC-1", "implemented")}},
		{name: "implemented direct story", pages: []*Entity{useCase("UC-1", "implemented"), agile("FR-1", "story", "implemented", "", "UC-1")}},
		{name: "implemented story via feature", pages: []*Entity{useCase("UC-1", "implemented"), agile("FR-1", "feature", "", "", "UC-1"), agile("FR-2", "story", "implemented", "", "FR-1")}},
		{name: "partial use-case may have open story", pages: []*Entity{useCase("UC-1", "partial"), agile("FR-1", "story", "", "", "UC-1")}},
		{name: "deprecated story is ignored", pages: []*Entity{useCase("UC-1", "implemented"), agile("FR-1", "story", "removed", "deprecated", "UC-1")}},
		{name: "all parent edges are checked", pages: []*Entity{useCase("UC-1", "implemented"), useCase("UC-2", "partial"), agile("FR-1", "story", "implemented", "", "UC-2", "UC-1"), agile("FR-2", "story", "", "", "UC-1")}, wantErr: "UC-1: delivery implemented, but refining story FR-2 is without delivery"},
		{name: "removed active story is not withdrawn", pages: []*Entity{useCase("UC-1", "implemented"), agile("FR-1", "story", "removed", "accepted", "UC-1")}, wantErr: "UC-1: delivery implemented, but refining story FR-1 is removed"},
		{name: "feature with no active stories", pages: []*Entity{useCase("UC-1", "implemented"), agile("FR-1", "feature", "", "", "UC-1"), agile("FR-2", "story", "implemented", "deprecated", "FR-1")}, wantErr: "UC-1: delivery implemented, but refining FR-1 has no stories"},
		{name: "outdated story is not implemented", pages: []*Entity{useCase("UC-1", "implemented"), agile("FR-1", "story", "outdated", "", "UC-1")}, wantErr: "UC-1: delivery implemented, but refining story FR-1 is outdated"},
	}
	badStereotype := agile("FR-1", "story", "", "", "UC-1")
	badStereotype.Stereotype = "aglie"
	cases = append(cases, struct {
		name    string
		pages   []*Entity
		wantErr string
	}{name: "unknown stereotype is rejected without delivery", pages: []*Entity{useCase("UC-1", "implemented"), badStereotype}, wantErr: "FR-1: unknown functional-requirement stereotype aglie"})
	badLevel := agile("FR-1", "fish", "", "", "UC-1")
	cases = append(cases, struct {
		name    string
		pages   []*Entity
		wantErr string
	}{name: "unknown level is rejected without delivery", pages: []*Entity{useCase("UC-1", "implemented"), badLevel}, wantErr: "FR-1: level fish is not in stereotype agile"})
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := newModel(test.pages...).Validate()
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("Validate() error = %v, want substring %q", err, test.wantErr)
			}
		})
	}
}

func TestImplementedUseCaseDeliveryUsesEveryResolvedParentAlias(t *testing.T) {
	root := modelCorpusDirs(t)
	writeDeliveryMetamodelFixture(t, root)
	writeModelFixture(t, root, "_system/metamodel/stereotypes/stereotype.functional-requirement.use-case.md", "---\ntype: metamodel\nconstruct: stereotype\nname: use-case\nextends: functional-requirement\nlevels: [sea]\nimplementable-levels: [sea]\ndelivery-states: [partial, implemented, outdated, removed]\n---\n")
	writeModelFixture(t, root, "_system/metamodel/relations/relation.primary-actor.md", "---\ntype: metamodel\nconstruct: relation\nname: primary-actor\nfield: primary-actor\nedges:\n  - {from: functional-requirement, to: stakeholder, cardinality: \"1\"}\n---\n")
	writeModelFixture(t, root, "_system/metamodel/relations/relation.scope-building-block.md", "---\ntype: metamodel\nconstruct: relation\nname: scope-building-block\nfield: scope-building-block\nedges:\n  - {from: functional-requirement, to: building-block, cardinality: \"0..1\"}\n---\n")
	writeModelFixture(t, root, "wiki/stakeholders/STK-1.md", "---\nid: STK-1\ntype: stakeholder\ntitle: Actor\n---\n")
	writeModelFixture(t, root, "wiki/building-blocks/BB-1.md", "---\nid: BB-1\ntype: building-block\ntitle: Scope\n---\n")
	ucFields := "stereotype: use-case\nlevel: sea\nprimary-actor: '[[STK-1]]'\nscope-building-block: '[[BB-1]]'\n"
	writeModelFixture(t, root, "wiki/functional-requirements/UC-1.md", "---\nid: UC-1\ntype: functional-requirement\ntitle: Use case\n"+ucFields+"delivery: implemented\ndelivery-checked: 2026-10-28T10:00:00Z\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/UC-2.md", "---\nid: UC-2\ntype: functional-requirement\ntitle: Other use case\n"+ucFields+"---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Story\nstereotype: agile\nlevel: story\nparent: ['[[UC-2]]', '[[wiki/functional-requirements/UC-1|second parent]]']\n---\n")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(model.Entities["FR-1"].Parents, ","); got != "UC-2,UC-1" {
		t.Fatalf("resolved parents = %q, want ordered IDs UC-2,UC-1", got)
	}
	if err := model.Validate(); err == nil || !strings.Contains(err.Error(), "UC-1: delivery implemented, but refining story FR-1 is without delivery") {
		t.Fatalf("validation error = %v", err)
	}
}

func TestLoadRequirementDeliveryRulesUsesFallbackAndValidatesLevels(t *testing.T) {
	t.Run("empty custom states inherit type values", func(t *testing.T) {
		root := modelCorpusDirs(t)
		writeDeliveryMetamodelFixture(t, root)
		writeModelFixture(t, root, "custom/stereotypes/stereotype.functional-requirement.custom.md", "---\ntype: metamodel\nconstruct: stereotype\nname: custom\nextends: functional-requirement\nlevels: [requirement]\nimplementable-levels: [requirement]\ndelivery-states: []\n---\n")
		model, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		entity := &Entity{
			ID: "FR-CUSTOM", Type: "functional-requirement", Stereotype: "custom", Level: "requirement",
			DeliveryState: ScalarFieldValue, DeliveryRawValue: "implemented", DeliveryCheckedState: ScalarFieldValue, DeliveryCheckedRawValue: "2026-10-28T10:00:00Z",
			GoalState: RelationAbsent, ParentState: RelationAbsent, SourcesState: RelationAbsent,
		}
		model.Entities = map[string]*Entity{"FR-CUSTOM": entity}
		if err := model.Validate(); err != nil {
			t.Fatalf("custom type-level delivery fallback: %v", err)
		}
	})
	t.Run("implementable level must be declared", func(t *testing.T) {
		root := modelCorpusDirs(t)
		writeDeliveryMetamodelFixture(t, root)
		writeModelFixture(t, root, "_system/metamodel/stereotypes/stereotype.functional-requirement.agile.md", "---\ntype: metamodel\nconstruct: stereotype\nname: agile\nextends: functional-requirement\nlevels: [story]\nimplementable-levels: [epic]\ndelivery-states: [implemented]\n---\n")
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "implementable level epic is not declared") {
			t.Fatalf("invalid stereotype level error = %v", err)
		}
	})
}

func TestLoadRequirementDeliveryRulesBoundsMetamodelReads(t *testing.T) {
	t.Run("file bytes", func(t *testing.T) {
		root := modelCorpusDirs(t)
		writeDeliveryMetamodelFixture(t, root)
		path := filepath.Join(root, "_system", "metamodel", "types", "type.functional-requirement.md")
		if err := os.WriteFile(path, []byte(strings.Repeat("x", maxMetamodelFileBytes+1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("oversized delivery metamodel was accepted: %v", err)
		}
	})
	t.Run("directory entries", func(t *testing.T) {
		root := modelCorpusDirs(t)
		writeDeliveryMetamodelFixture(t, root)
		directory := filepath.Join(root, "_system", "metamodel", "stereotypes")
		for index := 0; index <= maxMetamodelFiles; index++ {
			path := filepath.Join(directory, fmt.Sprintf("unused-%03d.md", index))
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("oversized stereotype directory was accepted: %v", err)
		}
	})
}

func writeDeliveryMetamodelFixture(t *testing.T, root string) {
	t.Helper()
	writeModelFixture(t, root, "_system/metamodel/types/type.functional-requirement.md", "---\ntype: metamodel\nconstruct: type\nname: functional-requirement\nfields:\n  - {name: delivery, kind: enum, values: [partial, implemented, outdated, removed]}\n---\n")
	writeModelFixture(t, root, "_system/metamodel/stereotypes/stereotype.functional-requirement.agile.md", "---\ntype: metamodel\nconstruct: stereotype\nname: agile\nextends: functional-requirement\nlevels: [epic, feature, story]\nimplementable-levels: [story]\ndelivery-states: [implemented, outdated, removed]\n---\n")
}

func TestValidateModelEnforcesRelationSourcesAndCardinality(t *testing.T) {
	t.Run("goal cannot serve a goal", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/goals/GOAL-1.md", "---\nid: GOAL-1\ntype: goal\ntitle: One\ngoal: ['[[GOAL-2]]']\n---\n")
		writeModelFixture(t, root, "wiki/goals/GOAL-2.md", "---\nid: GOAL-2\ntype: goal\ntitle: Two\n---\n")
		graph, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "goal relation is only allowed on functional-requirement pages") {
			t.Fatalf("validation error = %v", err)
		}
	})
	t.Run("goal has at most one parent", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/goals/GOAL-1.md", "---\nid: GOAL-1\ntype: goal\ntitle: One\nparent: ['[[GOAL-2]]', '[[GOAL-3]]']\n---\n")
		writeModelFixture(t, root, "wiki/goals/GOAL-2.md", "---\nid: GOAL-2\ntype: goal\ntitle: Two\n---\n")
		writeModelFixture(t, root, "wiki/goals/GOAL-3.md", "---\nid: GOAL-3\ntype: goal\ntitle: Three\n---\n")
		graph, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "goal parent relation allows at most one target") {
			t.Fatalf("validation error = %v", err)
		}
	})
	t.Run("unresolved source", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\nsources: ['[[SRC-MISSING]]']\n---\n")
		graph, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "unresolved source target SRC-MISSING") {
			t.Fatalf("validation error = %v", err)
		}
	})
	t.Run("source must target source type", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\nsources: ['[[FR-2]]']\n---\n")
		writeModelFixture(t, root, "wiki/functional-requirements/FR-2.md", "---\nid: FR-2\ntype: functional-requirement\ntitle: Two\n---\n")
		graph, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), `source target FR-2 has type "functional-requirement"`) {
			t.Fatalf("validation error = %v", err)
		}
	})
	t.Run("domain term parent must be a sum type", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "wiki/domain-terms/DT-1-variant.md", "---\nid: DT-1\ntype: domain-term\ntitle: Variant\nstereotype: entity\nparent: ['[[DT-2]]']\n---\n")
		writeModelFixture(t, root, "wiki/domain-terms/DT-2-entity.md", "---\nid: DT-2\ntype: domain-term\ntitle: Parent\nstereotype: entity\n---\n")
		graph, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "parent must resolve to another domain term with stereotype sum-type") {
			t.Fatalf("validation error = %v", err)
		}
	})
}

func TestValidateModelUsesWholeRelationMetamodel(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "_system/metamodel/relations/relation.drivers.md", "---\ntype: metamodel\nconstruct: relation\nname: drivers\nfield: drivers\nedges:\n  - {from: decision-record, to: goal, cardinality: \"0..*\"}\n---\n")
	writeModelFixture(t, root, "wiki/decisions/DR-1.md", "---\nid: DR-1\ntype: decision-record\ntitle: Decision\ndrivers: ['[[FR-1]]']\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Requirement\n---\n")
	graph, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(graph.Entities["DR-1"].TypedEdges); got != 1 {
		t.Fatalf("typed relation edges = %d, want 1", got)
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "drivers target FR-1 has type \"functional-requirement\", disallowed by relation metamodel") {
		t.Fatalf("validation error = %v", err)
	}
}

func TestValidateModelEnforcesRequiredUseCaseRelations(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "_system/metamodel/relations/relation.primary-actor.md", "---\ntype: metamodel\nconstruct: relation\nname: primary-actor\nfield: primary-actor\nedges:\n  - {from: functional-requirement, to: stakeholder, cardinality: \"1\"}\n---\n")
	writeModelFixture(t, root, "_system/metamodel/relations/relation.scope-building-block.md", "---\ntype: metamodel\nconstruct: relation\nname: scope-building-block\nfield: scope-building-block\nedges:\n  - {from: functional-requirement, to: building-block, cardinality: \"0..1\"}\n  - {from: functional-requirement, to: context, cardinality: \"0..1\"}\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Use case\nstereotype: use-case\n---\n")
	graph, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "required field primary-actor is missing or empty") {
		t.Fatalf("validation error = %v", err)
	}
}

func TestLoadModelRejectsMalformedStructuredRelationEntries(t *testing.T) {
	tests := []struct {
		name, spec, page, want string
	}{
		{
			name: "steps require both endpoints and a message",
			spec: "name: steps\nfield: steps\nedges:\n  - {from: runtime-scenario, to: building-block, cardinality: \"0..*\"}",
			page: "id: RS-1\ntype: runtime-scenario\ntitle: Scenario\nsteps: [{from: '[[BB-1]]'}]\n",
			want: "steps entry 1 requires non-empty to",
		},
		{
			name: "connects require a target",
			spec: "name: connects\nfield: connects\nedges:\n  - {from: deployment-node, to: external-interface, cardinality: \"0..*\"}",
			page: "id: DN-1\ntype: deployment-node\ntitle: Node\nconnects: [{protocol: https}]\n",
			want: "connects entry 1 requires non-empty to",
		},
		{
			name: "relationships require target and kind",
			spec: "name: relationships\nfield: relationships\nedges:\n  - {from: domain-term, to: domain-term, cardinality: \"0..*\"}",
			page: "id: DT-1\ntype: domain-term\ntitle: Term\nstereotype: entity\nrelationships: [{to: '[[DT-2]]'}]\n",
			want: "relationships entry 1 requires non-empty kind",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			spec := "---\ntype: metamodel\nconstruct: relation\n" + test.spec + "\n---\n"
			field, _, _ := strings.Cut(test.spec, "\n")
			name := strings.TrimPrefix(field, "name: ")
			writeModelFixture(t, root, "_system/metamodel/relations/relation."+name+".md", spec)
			writeModelFixture(t, root, "wiki/test/page.md", "---\n"+test.page+"---\n")
			if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("load error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestValidateModelEnforcesStructuredDomainRelationships(t *testing.T) {
	definition := "---\ntype: metamodel\nconstruct: relation\nname: relationships\nfield: relationships\nedges:\n  - {from: domain-term, to: domain-term, cardinality: \"0..*\"}\n---\n"
	t.Run("target must be structured", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "_system/metamodel/relations/relation.relationships.md", definition)
		writeModelFixture(t, root, "wiki/domain-terms/DT-1-source.md", "---\nid: DT-1\ntype: domain-term\ntitle: Source\nstereotype: entity\nrelationships: [{to: '[[DT-2]]', kind: association}]\n---\n")
		writeModelFixture(t, root, "wiki/domain-terms/DT-2-plain.md", "---\nid: DT-2\ntype: domain-term\ntitle: Plain\n---\n")
		graph, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "relationship target must resolve to a structured domain term") {
			t.Fatalf("validation error = %v", err)
		}
	})
	t.Run("term cannot generalize itself", func(t *testing.T) {
		root := t.TempDir()
		writeModelFixture(t, root, "_system/metamodel/relations/relation.relationships.md", definition)
		writeModelFixture(t, root, "wiki/domain-terms/DT-1-self.md", "---\nid: DT-1\ntype: domain-term\ntitle: Entity\nstereotype: entity\nrelationships: [{to: '[[DT-1]]', kind: generalization}]\n---\n")
		graph, err := LoadModel(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "a term cannot generalize itself") {
			t.Fatalf("validation error = %v", err)
		}
	})
}

func TestLoadModelRejectsAmbiguousFilenameAliases(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/goals/shared.md", "---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/shared.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: Requirement\n---\n")
	if _, err := LoadModel(root); err == nil || !strings.Contains(err.Error(), "ambiguous link alias \"shared\"") {
		t.Fatalf("load error = %v", err)
	}
}

func TestLoadModelReportsRelationErrorsInStableIDOrder(t *testing.T) {
	root := t.TempDir()
	writeModelFixture(t, root, "wiki/functional-requirements/FR-1.md", "---\nid: FR-1\ntype: functional-requirement\ntitle: One\ngoal: invalid\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/FR-2.md", "---\nid: FR-2\ntype: functional-requirement\ntitle: Two\ngoal: invalid\n---\n")
	for range 20 {
		if _, err := LoadModel(root); err == nil || !strings.HasPrefix(err.Error(), "wiki/functional-requirements/FR-1.md:") {
			t.Fatalf("load error = %v, want stable FR-1 error", err)
		}
	}
}

func writeModelFixture(t *testing.T, root, name, content string) {
	t.Helper()
	for _, folder := range []string{"wiki/goals", "wiki/functional-requirements", "raw/sources"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(folder)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func modelCorpusDirs(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, folder := range []string{"wiki/goals", "wiki/functional-requirements", "raw/sources"} {
		if err := os.MkdirAll(filepath.Join(root, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
