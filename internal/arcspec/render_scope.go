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
			writeContextDiagram(&body, entity, model)
			fmt.Fprintf(&body, "## [%s — %s](%s)\n\n", entity.ID, backlogText(entity.Title), entity.legacyPublicRoute)
			if scope := renderedParagraph(entity, "In scope", model); scope != "" {
				body.WriteString(scope + "\n\n")
			}
		}
	}
	var rows [][]string
	for _, entity := range sortedEntities(model, "external-interface") {
		if entity.legacyPublicRoute == "" {
			continue
		}
		row := []string{idLink(entity), titleLink(entity), "", "", "", "", ""}
		if entity.ExternalInterface == nil || len(entity.ExternalInterface.Flows) == 0 {
			rows = append(rows, row)
			continue
		}
		row[2] = chip(entity.ExternalInterface.Tier)
		for _, flow := range entity.ExternalInterface.Flows {
			rows = append(rows, []string{row[0], row[1], row[2], backlogText(flow.Direction), backlogText(flow.Data), backlogText(flow.Format), backlogText(flow.Trigger)})
			row[1], row[2] = "", ""
		}
	}
	if len(rows) > 0 {
		body.WriteString("## External interfaces\n\n")
		writeTable(&body, []string{"ID", "Neighbour", "Tier", "Direction", "Data", "Format", "Trigger"}, rows)
	}
	if body.Len() == 0 {
		return
	}
	if len(files["stakeholders/_index.md"]) != 0 {
		body.WriteString("\n[Stakeholder roles and data exchanges](/stakeholders/).\n")
	}
	files["req42/scope/_index.md"] = frontmatter(map[string]any{"title": "Scope & Context"}, body.String())
}

func renderCommonsIndex(files map[string][]byte, model *Model) {
	sections := []struct {
		id, title, route, file, summary string
	}{
		{"C1", "Scope & Context", "/req42/scope/", "req42/scope/_index.md", "System boundaries and external interfaces."},
		{"C2", "Quality Requirements", "/req42/quality/", "req42/quality/_index.md", "Quality requirements and their scenarios."},
		{"C3", "Constraints", "/req42/constraints/", "req42/constraints/_index.md", "Constraints that shape the solution."},
		{"C4", "Stakeholders", "/stakeholders/", "stakeholders/_index.md", "Stakeholder roles and their data exchanges."},
		{"C5", "Domain Terms", "/domain-terms/", "domain-terms/_index.md", "Reviewed domain terms, definitions and relationships."},
		{"C6", "Decisions", "/decisions/", "decisions/_index.md", "Decision records and their current status."},
		{"C7", "Risks & Assumptions", "/issues/", "issues/_index.md", "Open questions from the specification. This is not a complete risk register."},
	}
	var body strings.Builder
	for _, section := range sections {
		if len(files[section.file]) != 0 {
			fmt.Fprintf(&body, "## %s: [%s](%s) {#tile-%s}\n\n", section.id, section.title, section.route, strings.ToLower(section.id))
			if index, found := viewSectionBy(func(view viewSection) bool { return view.route == section.route }); found {
				body.WriteString(recordCount(publicEntitiesOfType(model, index.entityType), "pages") + "\n\n")
				if index.entityType != "issue" {
					writeIssueFlag(&body, sectionEntities(index.entityType, model), model)
				}
			}
			body.WriteString(section.summary + "\n\n")
			continue
		}
		fmt.Fprintf(&body, "## %s: %s {#tile-%s}\n\n%s The projection is not published in the reviewed route set.\n\n", section.id, section.title, strings.ToLower(section.id), section.summary)
	}
	files["commons/_index.md"] = frontmatter(map[string]any{"title": "Commons", "url": "/commons/"}, body.String())
}

func writeStakeholderIndex(output *strings.Builder, entities []*Entity, model *Model) {
	field := func(read func(*StakeholderFields) string) func(*Entity) string {
		return func(entity *Entity) string {
			if entity.Stakeholder == nil {
				return ""
			}
			return read(entity.Stakeholder)
		}
	}
	writeEntityTable(output, entities, []tableColumn{
		{"Role", field(func(fields *StakeholderFields) string { return backlogText(fields.Role) })},
		{"Snapshot", func(entity *Entity) string { return renderedParagraph(entity, "Snapshot", model) }},
		{"Influence", field(func(fields *StakeholderFields) string { return chip(fields.Influence) })},
		{"Interest", field(func(fields *StakeholderFields) string { return chip(fields.Interest) })},
	})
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
}

func writeInterfaceFlows(output *strings.Builder, flows []InterfaceFlow) {
	var rows [][]string
	for _, flow := range flows {
		rows = append(rows, []string{backlogText(flow.Direction), backlogText(flow.Data), backlogText(flow.Label), backlogText(flow.Format), backlogText(flow.Trigger)})
	}
	writeTable(output, []string{"Direction", "Data", "Label", "Format", "Trigger"}, rows)
}
