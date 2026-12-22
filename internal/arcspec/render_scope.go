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
