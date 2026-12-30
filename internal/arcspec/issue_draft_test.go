// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestRenderIssueDraftUsesVersionedSectionsAndTypedTrace(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, IssueDraftInput{
		Kind: "epic", Title: "Improve safe operations",
		Sections: map[string]string{
			"outcome":            "Operators can safely finish work.",
			"scope":              "In: commands. Out: runtime behavior.",
			"acceptanceCriteria": "AC-01: no hidden mutation\nAC-02: validates links",
		},
		TraceJSON: `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# Improve safe operations", "## Outcome", "## Scope", "## Acceptance Criteria", "- **AC-01** no hidden mutation", "- **AC-02** validates links",
		"<!-- robotelos-backlog:v1:begin -->", `"goals":["GOAL-001"]`, "<!-- robotelos-backlog:v1:end -->",
	} {
		if !strings.Contains(draft.Body, want) {
			t.Errorf("issue draft omitted %q:\n%s", want, draft.Body)
		}
	}
	if strings.Index(draft.Body, "## Outcome") > strings.Index(draft.Body, "## Scope") {
		t.Fatalf("issue sections are out of catalog order:\n%s", draft.Body)
	}
}

func TestRenderIssueDraftRejectsMissingSectionsDuplicateCriteriaAndBadTrace(t *testing.T) {
	root, _ := draftFixture(t)
	writeModelFixture(t, root, "wiki/functional-requirements/FR-010-story.md", "---\nid: FR-010\ntype: functional-requirement\ntitle: Story\nstatus: draft\nstereotype: agile\nlevel: story\ngoal: ['[[GOAL-001]]']\nparent: []\n---\n")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	base := IssueDraftInput{Kind: "story", Title: "As an operator", Sections: map[string]string{"userStory": "As an operator I want safe commands.", "acceptanceCriteria": "AC-01: works\nAC-01: works twice"}, TraceJSON: `{"schemaVersion":1,"kind":"story","trace":{"functionalRequirements":["FR-999"]}}`}
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, base); err == nil {
		t.Fatal("draft with duplicate acceptance IDs and unresolved trace was accepted")
	}
	base.Sections["acceptanceCriteria"] = "AC-01: works"
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, base); err == nil || !strings.Contains(err.Error(), "unresolved") {
		t.Fatalf("unresolved trace error = %v", err)
	}
	base.TraceJSON = `{"schemaVersion":1,"kind":"story","trace":{"functionalRequirements":["FR-010"]}}`
	delete(base.Sections, "userStory")
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, base); err == nil || !strings.Contains(err.Error(), "required sections of story are missing: userStory;") {
		t.Fatalf("missing section error = %v", err)
	}
	base.Sections["userStory"] = "As an operator I want safe commands."
	base.Sections["unknownField"] = "Extra"
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, base); err == nil || !strings.Contains(err.Error(), "unknown or managed section") {
		t.Fatalf("unknown section error = %v", err)
	}
}

func TestRenderIssueDraftRejectsUntrustedManagedMarkersAndShortcodes(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	input := IssueDraftInput{Kind: "feature", Title: "{{< hidden >}}", Sections: map[string]string{"outcome": "Result", "scope": "<!-- robotelos-backlog:v1:end -->", "acceptanceCriteria": "AC-01: test"}}
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, input); err == nil {
		t.Fatal("untrusted title/managed marker was accepted")
	}
	input.Title = "Safe title"
	input.Sections["scope"] = "<!-- robotelos-arc:create:v1:story-1 sha256=" + strings.Repeat("a", 64) + " -->"
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, input); err == nil {
		t.Fatal("contributor-authored reserved create marker was accepted")
	}
}

func TestRenderIssueDraftRejectsWrongTypeAndUnrecognizedPermanentDecisionAlias(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	input := IssueDraftInput{Kind: "epic", Title: "Outcome", Sections: map[string]string{
		"outcome": "Result", "scope": "Scope", "acceptanceCriteria": "AC-01: works",
	}, TraceJSON: `{"schemaVersion":1,"kind":"epic","trace":{"goals":["CON-001"]}}`}
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, input); err == nil || !strings.Contains(err.Error(), "does not match schema") {
		t.Fatalf("wrong trace entity type error = %v", err)
	}
	input.TraceJSON = `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"decisionRecords":["ADR-MA-009"]}}`
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, input); err != nil {
		t.Fatalf("permanent ADR-MA-009 alias rejected: %v", err)
	}
	input.TraceJSON = `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"decisionRecords":["ADR-0001"]}}`
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, input); err != nil {
		t.Fatalf("numbered ADR-0001 from docs/adr rejected: %v", err)
	}
	input.TraceJSON = `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"decisionRecords":["ADR-MA-010"]}}`
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, input); err == nil || !strings.Contains(err.Error(), "does not match schema") {
		t.Fatalf("unrecognized ADR-MA alias accepted: %v", err)
	}
	input.TraceJSON = `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"parentIssue":null}}`
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, input); err == nil || !strings.Contains(err.Error(), "does not match schema") {
		t.Fatalf("null parent issue accepted despite integer-only schema: %v", err)
	}
}

func TestAmbiguousHistoricalADRNumbersRequireStableDecisionRecordIDs(t *testing.T) {
	catalogPath := filepath.Join("..", "..", "architecture", "backlog", "v1", "template-catalog.yaml")
	for adrID, drIDs := range ambiguousADRDecisionAliases {
		t.Run(adrID, func(t *testing.T) {
			err := resolveNumberedADR(catalogPath, adrID)
			if err == nil || !strings.Contains(err.Error(), strings.Join(drIDs, ", ")) {
				t.Fatalf("resolution error = %v, want stable choices %v", err, drIDs)
			}
			for _, drID := range drIDs {
				matches, globErr := filepath.Glob(filepath.Join("..", "..", "architecture", "arc", "wiki", "decisions", drID+"-*.md"))
				if globErr != nil || len(matches) != 1 {
					t.Fatalf("stable decision ID %s has %d corpus matches (error %v)", drID, len(matches), globErr)
				}
			}
		})
	}
}

func TestRenderIssueDraftResolvesAcceptanceScenarioAgainstArchitectureCorpus(t *testing.T) {
	root, _ := draftFixture(t)
	writeModelFixture(t, root, "wiki/functional-requirements/FR-136-scenarios.md", "---\nid: FR-136\ntype: functional-requirement\ntitle: Scenarios\nstatus: draft\nstereotype: agile\nlevel: story\ngoal: ['[[GOAL-001]]']\nparent: []\n---\n| [PA-J12: Electricity tariff research](https://github.com/robotelos/robotelos/issues/791) | P0 | Current scenario. | FR-148/149 |\n")
	writeModelFixture(t, root, "wiki/goals/GOAL-001-purpose.md", "---\nid: GOAL-001\ntype: goal\ntitle: Purpose\nstatus: draft\n---\nIncidental mention: PA-J99\n")
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	input := IssueDraftInput{Kind: "epic", Title: "Outcome", Sections: map[string]string{
		"outcome": "Result", "scope": "Scope", "acceptanceCriteria": "AC-01: works",
	}, TraceJSON: `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"acceptanceScenarios":["PA-J12"]}}`}
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, input); err != nil {
		t.Fatalf("current PA-J12 scenario rejected: %v", err)
	}
	input.TraceJSON = `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"acceptanceScenarios":["PA-J99"]}}`
	if _, err := RenderIssueDraft("../../architecture/backlog/v1/template-catalog.yaml", model, input); err == nil || !strings.Contains(err.Error(), "unresolved acceptance scenario") {
		t.Fatalf("unknown scenario ID accepted: %v", err)
	}
}

func TestIssueDraftContractsRejectDuplicateJSONKeysAndExternalSchemaRefs(t *testing.T) {
	if err := rejectDuplicateJSONKeys([]byte(`{"trace":{"goals":["GOAL-001"],"goals":["GOAL-002"]}}`)); err == nil || !strings.Contains(err.Error(), "duplicate object key") {
		t.Fatalf("duplicate JSON key error = %v", err)
	}
	if err := requireLocalSchemaReferences(map[string]any{"$ref": "https://example.test/other.json"}); err == nil || !strings.Contains(err.Error(), "local references") {
		t.Fatalf("external schema reference error = %v", err)
	}
	if err := requireLocalSchemaReferences(map[string]any{"$ref": "#/$defs/idList"}); err != nil {
		t.Fatalf("local schema reference rejected: %v", err)
	}
}

func TestIssueTemplateCatalogRequiresTraceabilityAndRequiredSections(t *testing.T) {
	catalogPath := filepath.Join("..", "..", "architecture", "backlog", "v1", "template-catalog.yaml")
	file, err := os.Open(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	var base issueTemplateCatalog
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&base); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := validateIssueTemplateCatalog(base); err != nil {
		t.Fatalf("current catalog rejected: %v", err)
	}

	mutations := []struct {
		name   string
		mutate func(*issueKindTemplate)
	}{
		{"missing traceability", func(kind *issueKindTemplate) { kind.Order = []string{"outcome", "scope", "acceptanceCriteria"} }},
		{"duplicate traceability", func(kind *issueKindTemplate) { kind.Order = append(kind.Order, "traceability") }},
		{"missing required section", func(kind *issueKindTemplate) { kind.Order = []string{"scope", "traceability"} }},
		{"no required sections", func(kind *issueKindTemplate) { kind.Required = nil }},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			catalog := base
			catalog.IssueKinds = make(map[string]issueKindTemplate, len(base.IssueKinds))
			for name, kind := range base.IssueKinds {
				kind.Order = append([]string(nil), kind.Order...)
				catalog.IssueKinds[name] = kind
			}
			kind := catalog.IssueKinds["epic"]
			mutation.mutate(&kind)
			catalog.IssueKinds["epic"] = kind
			if err := validateIssueTemplateCatalog(catalog); err == nil {
				t.Fatal("malformed catalog was accepted")
			}
		})
	}
}
