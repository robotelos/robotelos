// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"fmt"
	"strings"
)

type StakeholderFields struct {
	Role      string   `yaml:"role"`
	Influence string   `yaml:"influence"`
	Interest  string   `yaml:"interest"`
	Provides  []string `yaml:"provides"`
	Receives  []string `yaml:"receives"`
	Nature    string   `yaml:"nature"`
}

type ExternalInterfaceFields struct {
	Partner string          `yaml:"partner"`
	Tier    string          `yaml:"tier"`
	Flows   []InterfaceFlow `yaml:"flows"`
}

type InterfaceFlow struct {
	Data      string `yaml:"data"`
	Direction string `yaml:"direction"`
	Format    string `yaml:"format"`
	Trigger   string `yaml:"trigger"`
	Label     string `yaml:"label"`
}

func renderScopeIndex(files map[string][]byte, model *Model) {
	var body strings.Builder
	for _, entity := range sortedEntities(model, "context") {
		if entity.legacyPublicRoute != "" {
			fmt.Fprintf(&body, "## [%s — %s](%s)\n\n", entity.ID, backlogText(entity.Title), entity.legacyPublicRoute)
			if scope := labeledParagraph(rewriteWikiLinks(entity, model), "In scope"); scope != "" {
				fmt.Fprint(&body, string(escapeMarkdownPlaceholders([]byte(scope))), "\n\n")
			}
		}
	}
	wroteInterfaces := false
	for _, entity := range sortedEntities(model, "external-interface") {
		if entity.legacyPublicRoute == "" {
			continue
		}
		if !wroteInterfaces {
			body.WriteString("\n## External interfaces\n\n")
			wroteInterfaces = true
		}
		fmt.Fprintf(&body, "### [%s — %s](%s)\n\n", entity.ID, backlogText(entity.Title), entity.legacyPublicRoute)
		if entity.ExternalInterface != nil {
			if entity.ExternalInterface.Tier != "" {
				fmt.Fprintf(&body, "**Tier:** %s\n\n", backlogText(entity.ExternalInterface.Tier))
			}
			writeInterfaceFlows(&body, entity.ExternalInterface.Flows)
		}
	}
	if body.Len() == 0 {
		return
	}
	if len(files["stakeholders/_index.md"]) != 0 {
		body.WriteString("\n[Stakeholder roles and data exchanges](/stakeholders/).\n")
	}
	files["req42/scope/_index.md"] = frontmatter(map[string]any{"title": "Scope and context"}, body.String())
}

func renderCommonsIndex(files map[string][]byte) {
	sections := []struct {
		id, title, route, file, summary string
	}{
		{"C1", "Scope & Context", "/req42/scope/", "req42/scope/_index.md", "System boundaries and external interfaces."},
		{"C2", "Quality Requirements", "/req42/quality/", "req42/quality/_index.md", "Quality requirements and their scenarios."},
		{"C3", "Constraints", "/req42/constraints/", "req42/constraints/_index.md", "Constraints that shape the solution."},
		{"C4", "Stakeholders", "/stakeholders/", "stakeholders/_index.md", "Stakeholder roles and their data exchanges."},
		{"C5", "Domain Terms", "/domain-terms/", "domain-terms/_index.md", "Reviewed domain terms, definitions and relationships."},
		{"C6", "Decisions", "/decisions/", "decisions/_index.md", "Decision records and their current status."},
		{"C7", "Risks & Assumptions", "/issues/", "issues/_index.md", "Imported historical questions are listed separately; this route does not claim to be a complete risk register."},
	}
	var body strings.Builder
	body.WriteString("Shared sections of the req42 and arc42 views. Sections link to current projections when those routes are included in the reviewed public inventory.\n\n")
	for _, section := range sections {
		if len(files[section.file]) != 0 {
			fmt.Fprintf(&body, "## %s: [%s](%s) {#tile-%s}\n\n%s\n\n", section.id, section.title, section.route, strings.ToLower(section.id), section.summary)
			continue
		}
		fmt.Fprintf(&body, "## %s: %s {#tile-%s}\n\n%s The projection is not published in the reviewed route set.\n\n", section.id, section.title, strings.ToLower(section.id), section.summary)
	}
	files["commons/_index.md"] = frontmatter(map[string]any{"title": "Commons", "url": "/commons/"}, body.String())
}

func writeStakeholderIndex(output *strings.Builder, entities []*Entity, model *Model) {
	for _, entity := range entities {
		writeLegacyIndexItem(output, entity)
		if stakeholder := entity.Stakeholder; stakeholder != nil {
			if stakeholder.Role != "" {
				fmt.Fprintf(output, " Role: %s.", backlogText(stakeholder.Role))
			}
			if stakeholder.Influence != "" {
				fmt.Fprintf(output, " Influence: %s.", backlogText(stakeholder.Influence))
			}
			if stakeholder.Interest != "" {
				fmt.Fprintf(output, " Interest: %s.", backlogText(stakeholder.Interest))
			}
		}
		if snapshot := labeledParagraph(rewriteWikiLinks(entity, model), "Snapshot"); snapshot != "" {
			fmt.Fprintf(output, " Snapshot: %s", escapeMarkdownPlaceholders([]byte(snapshot)))
		}
		output.WriteByte('\n')
	}
}

func writeStakeholderDetails(output *strings.Builder, stakeholder *StakeholderFields) {
	for _, field := range []struct{ label, value string }{
		{"Role", stakeholder.Role},
		{"Type", stakeholder.Nature},
		{"Influence", stakeholder.Influence},
		{"Interest", stakeholder.Interest},
		{"Provides", strings.Join(stakeholder.Provides, ", ")},
		{"Receives", strings.Join(stakeholder.Receives, ", ")},
	} {
		if field.value != "" {
			fmt.Fprintf(output, "**%s:** %s\n\n", field.label, backlogText(field.value))
		}
	}
}

func writeInterfaceDetails(output *strings.Builder, external *ExternalInterfaceFields) {
	if external.Partner != "" {
		fmt.Fprintf(output, "**Partner:** %s\n\n", backlogText(external.Partner))
	}
	if external.Tier != "" {
		fmt.Fprintf(output, "**Tier:** %s\n\n", backlogText(external.Tier))
	}
	if len(external.Flows) != 0 {
		output.WriteString("## Data flows\n\n")
		writeInterfaceFlows(output, external.Flows)
	}
}

func writeInterfaceFlows(output *strings.Builder, flows []InterfaceFlow) {
	for _, flow := range flows {
		fmt.Fprintf(output, "- %s — %s", backlogText(flow.Direction), backlogText(flow.Data))
		if flow.Label != "" {
			fmt.Fprintf(output, ". Label: %s", backlogText(flow.Label))
		}
		if flow.Format != "" {
			fmt.Fprintf(output, ". Format: %s", backlogText(flow.Format))
		}
		if flow.Trigger != "" {
			fmt.Fprintf(output, ". Trigger: %s", backlogText(flow.Trigger))
		}
		output.WriteByte('\n')
	}
	output.WriteByte('\n')
}
