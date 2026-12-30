// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestGenerateDraftPreviewsTemplateWithStableIDAndValidatedLinks(t *testing.T) {
	root, history := authoringFixture(t)
	draft, err := GenerateDraft(root, history, DraftInput{
		Kind: "functional-requirement", Title: "Retain work safely", Date: "2026-12-19",
		Links: map[string][]string{"goal": {"GOAL-001"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if draft.ID != "FR-002" {
		t.Fatalf("draft ID = %q, want FR-002 (FR-001 is retired)", draft.ID)
	}
	if draft.Path != "wiki/functional-requirements/FR-002-retain-work-safely.md" {
		t.Fatalf("draft path = %q", draft.Path)
	}
	content := string(draft.Content)
	for _, want := range []string{"id: FR-002", "type: functional-requirement", "status: draft", "local-authoring: true", `goal: ["[[GOAL-001]]"]`, "# Retain work safely"} {
		if !strings.Contains(content, want) {
			t.Errorf("draft omitted %q:\n%s", want, content)
		}
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(draft.Path))); !os.IsNotExist(err) {
		t.Fatalf("preview wrote output file: stat error = %v", err)
	}
}

func TestGenerateDraftFallsBackToEnglishWhenLanguageTemplateIsMissing(t *testing.T) {
	root, history := authoringFixture(t)
	writeModelFixture(t, root, "_system/wiki.yaml", "language: de\n")
	draft, err := GenerateDraft(root, history, DraftInput{Kind: "goal", Stereotype: "objective", Title: "Fallback goal", Date: "2026-12-19"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(draft.Content), "type: goal") {
		t.Fatalf("English fallback template was not used: %s", draft.Content)
	}
}

func TestGenerateDraftRejectsMalformedAndUnresolvedInputWithoutWriting(t *testing.T) {
	root, history := authoringFixture(t)
	for _, input := range []DraftInput{
		{Kind: "goal", Stereotype: "objective", Title: "Bad\nTitle", Date: "2026-12-19"},
		{Kind: "goal", Stereotype: "objective", Title: `Shortcode {{< private >}}`, Date: "2026-12-19"},
		{Kind: "functional-requirement", Title: "Unlinked", Date: "2026-12-19", Links: map[string][]string{"goal": {"GOAL-999"}}},
		{Kind: "functional-requirement", Title: "Wrong target type", Date: "2026-12-19", Links: map[string][]string{"goal": {"CON-001"}}},
		{Kind: "goal", Stereotype: "objective", Title: "Wrong field", Date: "2026-12-19", Links: map[string][]string{"goal": {"GOAL-001"}}},
	} {
		if _, err := GenerateDraft(root, history, input); err == nil {
			t.Errorf("GenerateDraft(%+v) succeeded", input)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, "wiki", "functional-requirements"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid inputs left partial files: %v", entries)
	}
}

func TestGenerateDraftPreservesDeliveryPolicyWhenValidatingTemplate(t *testing.T) {
	root, history := authoringFixture(t)
	templatePath := filepath.Join(root, "_system", "templates", "en", "template.functional-requirement.md")
	template, err := os.ReadFile(templatePath)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(template), "delivery:\n", "delivery: partial\n", 1)
	updated = strings.Replace(updated, "delivery-checked:\n", "delivery-checked: 2026-10-28T10:00:00Z\n", 1)
	if updated == string(template) {
		t.Fatal("fixture did not populate both delivery fields")
	}
	if err := os.WriteFile(templatePath, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateDraft(root, history, DraftInput{Kind: "functional-requirement", Level: "story", Title: "Invalid delivery template", Date: "2026-12-19"}); err == nil || !strings.Contains(err.Error(), "delivery partial is not allowed in stereotype agile") {
		t.Fatalf("GenerateDraft error = %v, want stereotype-specific delivery rejection", err)
	}
}

func TestGenerateDraftRejectsOpenStoryUnderImplementedUseCase(t *testing.T) {
	root, history := authoringFixture(t)
	writeModelFixture(t, root, "wiki/stakeholders/STK-001.md", "---\nid: STK-001\ntype: stakeholder\ntitle: Actor\n---\n")
	writeModelFixture(t, root, "wiki/building-blocks/BB-001.md", "---\nid: BB-001\ntype: building-block\ntitle: Scope\n---\n")
	writeModelFixture(t, root, "wiki/functional-requirements/UC-001.md", "---\nid: UC-001\ntype: functional-requirement\ntitle: Done use case\nstereotype: use-case\nlevel: sea\nprimary-actor: '[[STK-001]]'\nscope-building-block: '[[BB-001]]'\ndelivery: implemented\ndelivery-checked: 2026-10-28T10:00:00Z\n---\n")
	_, err := GenerateDraft(root, history, DraftInput{
		Kind: "functional-requirement", Level: "story", Title: "New open story", Date: "2026-12-19",
		Links: map[string][]string{"parent": {"UC-001"}},
	})
	if err == nil || !strings.Contains(err.Error(), "UC-001: delivery implemented, but refining story FR-002 is without delivery") {
		t.Fatalf("GenerateDraft error = %v, want implemented use-case refinement rejection", err)
	}
}

func TestGenerateDraftSupportsEveryArchitecturePageType(t *testing.T) {
	root, history := authoringFixture(t)
	pages, closePages, err := openMetamodel(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closePages()
	for _, kind := range pages.TypeNames() {
		input := DraftInput{Kind: kind, Title: "Outcome: #1", Date: "2026-12-19"}
		if kind == "goal" {
			input.Stereotype = "vision"
		}
		draft, err := GenerateDraft(root, history, input)
		if err != nil {
			t.Errorf("GenerateDraft(%s): %v", kind, err)
			continue
		}
		entity, _, _, err := parseModelPage(draft.Path, draft.Content)
		if err != nil {
			t.Errorf("parse %s draft: %v", kind, err)
			continue
		}
		if entity.Type != kind || entity.Status != pages.InitialStatus(kind) || !entity.LocalAuthoring {
			t.Errorf("%s draft metadata = %+v", kind, entity)
		}
		if !strings.Contains(string(draft.Content), `title: "Outcome: #1"`) {
			t.Errorf("%s title was not encoded safely in YAML: %s", kind, draft.Content)
		}
		if strings.Contains(string(draft.Content), "{{") || strings.Contains(string(draft.Content), "# Outcome: #1") {
			t.Errorf("%s title was not escaped in its Markdown heading: %s", kind, draft.Content)
		}
		if _, err := WriteDraft(root, history, draft); err != nil {
			t.Errorf("WriteDraft(%s): %v", kind, err)
		}
	}
	if err := VerifyHistoricalIDs(root, history); err != nil {
		t.Errorf("written drafts are not accepted as local drafts: %v", err)
	}
}

func TestGenerateDraftRendersLinksInTheDeclaredForm(t *testing.T) {
	root, history := authoringFixture(t)
	writeModelFixture(t, root, "wiki/stakeholders/STK-001.md", "---\nid: STK-001\ntype: stakeholder\ntitle: Owner\nstatus: draft\n---\n")
	writeModelFixture(t, root, "wiki/building-blocks/BB-001.md", "---\nid: BB-001\ntype: building-block\ntitle: System\nstatus: draft\n---\n")
	useCase := DraftInput{Kind: "functional-requirement", Stereotype: "use-case", Level: "sea", Title: "Größe & Maß prüfen", Date: "2026-12-19"}
	if _, err := GenerateDraft(root, history, useCase); err == nil || !strings.Contains(err.Error(), "required field primary-actor") {
		t.Fatalf("use case without its actor: %v", err)
	}
	useCase.Links = map[string][]string{"primary-actor": {"STK-001"}, "scope-building-block": {"BB-001"}, "goal": {"GOAL-001"}}
	draft, err := GenerateDraft(root, history, useCase)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Path != "wiki/functional-requirements/FR-002-grosse-mass-prufen.md" {
		t.Errorf("draft path = %q", draft.Path)
	}
	roadmap, err := GenerateDraft(root, history, DraftInput{Kind: "roadmap-entry", Title: "First release", Date: "2026-12-19", Links: map[string][]string{"targets": {"BB-001"}, "responsible": {"STK-001"}}})
	if err != nil {
		t.Fatal(err)
	}
	for content, wanted := range map[string][]string{
		string(draft.Content):   {"\nprimary-actor: \"[[STK-001]]\"\n", "\nscope-building-block: \"[[BB-001]]\"\n", "\ngoal: [\"[[GOAL-001]]\"]\n", "\nlevel: sea\n"},
		string(roadmap.Content): {"\ntargets: [{to: \"[[BB-001]]\"}]\n", "\nresponsible: \"[[STK-001]]\"\n"},
	} {
		for _, want := range wanted {
			if !strings.Contains(content, want) {
				t.Errorf("draft omitted %q:\n%s", want, content)
			}
		}
	}
	useCase.Links["primary-actor"] = []string{"STK-001", "BB-001"}
	if _, err := GenerateDraft(root, history, useCase); err == nil || !strings.Contains(err.Error(), "takes one target") {
		t.Fatalf("two primary actors: %v", err)
	}
}

func TestGenerateDraftRejectsUnsafeLanguageAndSymlinkedTemplates(t *testing.T) {
	root, history := authoringFixture(t)
	writeModelFixture(t, root, "_system/wiki.yaml", "language: ../../raw/sources\n")
	if _, err := GenerateDraft(root, history, DraftInput{Kind: "goal", Stereotype: "objective", Title: "Traversal", Date: "2026-12-19"}); err == nil {
		t.Fatal("language path traversal selected a template outside the template directory")
	}
	writeModelFixture(t, root, "_system/wiki.yaml", "language: en\n")
	templatePath := filepath.Join(root, "_system", "templates", "en", "template.goal.md")
	if err := os.Remove(templatePath); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(t.TempDir(), "template.goal.md")
	if err := os.WriteFile(external, []byte("---\nid: {{id}}\ntype: goal\ntitle: {{title}}\nstatus: draft\n---\n# {{title}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, templatePath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := GenerateDraft(root, history, DraftInput{Kind: "goal", Stereotype: "objective", Title: "Symlink", Date: "2026-12-19"}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlinked template accepted: %v", err)
	}
}

func TestGenerateDraftRejectsSymlinkedHistoricalIndex(t *testing.T) {
	root, history := authoringFixture(t)
	linked := filepath.Join(t.TempDir(), "history-link.tsv")
	if err := os.Symlink(history, linked); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := GenerateDraft(root, linked, DraftInput{Kind: "goal", Stereotype: "objective", Title: "No substituted registry", Date: "2026-12-19"}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlinked history index accepted: %v", err)
	}
}

func TestWriteDraftCreatesOnceWithoutReplacingExistingPage(t *testing.T) {
	root, history := authoringFixture(t)
	draft, err := GenerateDraft(root, history, DraftInput{Kind: "goal", Stereotype: "objective", Title: "New outcome", Date: "2026-12-19"})
	if err != nil {
		t.Fatal(err)
	}
	path, err := WriteDraft(root, history, draft)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator))), draft.Path; got != want {
		t.Fatalf("written path = %q, want %q", got, want)
	}
	if _, err := WriteDraft(root, history, draft); err == nil {
		t.Fatal("second write replaced an existing draft")
	}
	traversal := draft
	traversal.Path = "../outside.md"
	if _, err := WriteDraft(root, history, traversal); err == nil {
		t.Fatal("path traversal draft was written")
	}
	content, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(content, draft.Content) {
		t.Fatalf("written page mismatch: err=%v", err)
	}
}

func TestWriteDraftSerializesConcurrentDistinctTitles(t *testing.T) {
	root, history := authoringFixture(t)
	const writers = 16
	drafts := make([]Draft, writers)
	for i := range drafts {
		draft, err := GenerateDraft(root, history, DraftInput{Kind: "goal", Stereotype: "objective", Title: "Concurrent outcome " + strconv.Itoa(i), Date: "2026-12-19"})
		if err != nil {
			t.Fatal(err)
		}
		drafts[i] = draft
	}
	start := make(chan struct{})
	var wait sync.WaitGroup
	var resultLock sync.Mutex
	successes := 0
	for _, draft := range drafts {
		wait.Add(1)
		go func(draft Draft) {
			defer wait.Done()
			<-start
			if _, err := WriteDraft(root, history, draft); err == nil {
				resultLock.Lock()
				successes++
				resultLock.Unlock()
			}
		}(draft)
	}
	close(start)
	wait.Wait()
	if successes != 1 {
		t.Fatalf("concurrent writes succeeded %d times, want exactly one", successes)
	}
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entity := range model.Entities {
		if entity.ID == drafts[0].ID && entity.LocalAuthoring {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("created %d pages with GOAL-001, want exactly one", count)
	}
}

// authoringFixture adds the shipped metamodel and templates, which decide the
// page types, fields and defaults of a draft.
func authoringFixture(t *testing.T) (string, string) {
	t.Helper()
	root, history := draftFixture(t)
	useShippedMetamodel(t, root)
	return root, history
}

func useShippedMetamodel(t *testing.T, root string) {
	t.Helper()
	shipped := filepath.Join("..", "..", "architecture", "arc")
	for _, name := range []string{"metamodel", "templates"} {
		if err := os.RemoveAll(filepath.Join(root, "_system", name)); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(filepath.Join(root, "_system", name), os.DirFS(filepath.Join(shipped, "_system", name))); err != nil {
			t.Fatal(err)
		}
	}
	folders, err := os.ReadDir(filepath.Join(shipped, "wiki"))
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		if err := os.MkdirAll(filepath.Join(root, "wiki", folder.Name()), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func draftFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	for _, directory := range []string{
		"wiki/goals", "wiki/functional-requirements", "raw/sources", "_system/metamodel/relations",
	} {
		if err := os.MkdirAll(filepath.Join(root, directory), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeModelFixture(t, root, "wiki/goals/GOAL-001-purpose.md", "---\nid: GOAL-001\ntype: goal\ntitle: Purpose\nstatus: draft\nstereotype: vision\n---\n")
	writeModelFixture(t, root, "wiki/constraints/CON-001-limit.md", "---\nid: CON-001\ntype: constraint\ntitle: Limit\nstatus: draft\n---\n")
	writeModelFixture(t, root, "_system/wiki.yaml", "language: en\n")
	history := filepath.Join(t.TempDir(), "history.tsv")
	contents := historyHeader +
		"GOAL-001\tactive\twiki/goals/GOAL-001-purpose.md\t0123456789012345678901234567890123456789\twiki/goals/GOAL-001-purpose.md\t<none>\n" +
		"CON-001\tactive\twiki/constraints/CON-001-limit.md\t0123456789012345678901234567890123456789\twiki/constraints/CON-001-limit.md\t<none>\n" +
		"FR-001\tretired\twiki/functional-requirements/FR-001-old.md\t0123456789012345678901234567890123456789\t<none>\tabcdefabcdefabcdefabcdefabcdefabcdefabcd\n"
	if err := os.WriteFile(history, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, history
}
