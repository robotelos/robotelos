// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/robotelos/robotelos/internal/arcspec/plan"
)

func TestPlanDraftExampleIsAcceptedAndMatchesTheSkill(t *testing.T) {
	draft, err := readPlanDraft("-", strings.NewReader(planDraftExample))
	if err != nil {
		t.Fatal(err)
	}
	issue := plan.GitHubIssue{Repository: "robotelos/robotelos", Number: 1, Body: "Exact text that occurs once in the issue body."}
	if _, err := plan.BuildPayload(issue, draft, time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("the documented draft is refused: %v", err)
	}
	skill, err := os.ReadFile("../../internal/agentinit/bundle/robotelos-issue-workflow/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(skill), planDraftExample) {
		t.Fatal("the skill shows another draft than plan init --help")
	}
}

func TestIssueSectionHelpMatchesTheTemplateCatalog(t *testing.T) {
	data, err := os.ReadFile("../../architecture/backlog/v1/template-catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		IssueKinds map[string]struct {
			Required      []string `yaml:"requiredSections"`
			RequiredTrace []string `yaml:"requiredTrace"`
		} `yaml:"issueKinds"`
	}
	if err := yaml.Unmarshal(data, &catalog); err != nil {
		t.Fatal(err)
	}
	documented := map[string]string{}
	for line := range strings.Lines(issueSectionHelp) {
		if kind, rest, ok := strings.Cut(strings.TrimSpace(line), "  "); ok && strings.HasPrefix(line, "  ") {
			documented[kind] = strings.TrimSpace(rest)
		}
	}
	if len(documented) != len(catalog.IssueKinds) || len(documented) == 0 {
		t.Fatalf("help lists %d kinds, catalog has %d", len(documented), len(catalog.IssueKinds))
	}
	for kind, template := range catalog.IssueKinds {
		want := strings.Join(template.Required, ", ")
		if len(template.RequiredTrace) > 0 {
			want += "; trace: " + strings.Join(template.RequiredTrace, ", ")
		}
		if documented[kind] != want {
			t.Errorf("%s: help says %q, catalog says %q", kind, documented[kind], want)
		}
	}
}
