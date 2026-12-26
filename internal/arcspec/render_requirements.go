// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"fmt"
	"sort"
	"strings"
)

type requirementSection struct {
	anchor, id, title, route, file, entityType, countLabel string
}

var requirementSections = [...]requirementSection{
	{anchor: "tile-r1", id: "R1", title: "Vision & Goals", route: "/goals/", file: "goals/_index.md", entityType: "goal", countLabel: "goals"},
	{anchor: "tile-r2", id: "R2", title: "Functional Requirements", route: "/req42/functional-requirements/", file: "req42/functional-requirements/_index.md", entityType: "functional-requirement", countLabel: "requirements"},
	{anchor: "tile-r3", id: "R3", title: "Supporting Models", route: "/req42/models/", file: "req42/models/_index.md", entityType: "diagram", countLabel: "model pages"},
	{anchor: "tile-r4", id: "R4", title: "Resources & Team(s)", route: "/section/R4/", file: "section/R4/_index.md", entityType: "resource", countLabel: "pages"},
	{anchor: "tile-r5", id: "R5", title: "Roadmap", route: "/section/R5/", file: "section/R5/_index.md", entityType: "roadmap-entry", countLabel: "roadmap entries"},
}

func renderRequirementsIndex(files map[string][]byte, model *Model) {
	if !model.legacyPublicRoutes["/req42/"] {
		return
	}
	var body strings.Builder
	body.WriteString("Requirements views group goals, functional requirements, supporting models, resources, and roadmap entries. Counts and status labels describe only records included in the reviewed public route set.\n\n")
	for index := range requirementSections {
		section := &requirementSections[index]
		fmt.Fprintf(&body, "## %s: ", section.id)
		if model.legacyPublicRoutes[section.route] && len(files[section.file]) != 0 {
			fmt.Fprintf(&body, "[%s](%s)", section.title, section.route)
		} else {
			body.WriteString(section.title)
		}
		fmt.Fprintf(&body, " {#%s}\n\n", section.anchor)

		entities := publicEntitiesOfType(model, section.entityType)
		fmt.Fprintf(&body, "%d %s", len(entities), section.countLabel)
		if len(entities) != 0 {
			if statuses := specificationStatusCounts(entities); statuses != "" {
				fmt.Fprintf(&body, ". Specification status: %s", statuses)
			}
		}
		body.WriteString(".\n\n")
		if len(files[section.file]) == 0 || !model.legacyPublicRoutes[section.route] {
			body.WriteString("No reviewed public projection is available for this section.\n\n")
		} else if len(entities) == 0 {
			body.WriteString("No records are included in the reviewed public route set.\n\n")
		}
	}
	if len(files["req42/story-map-by-release/_index.md"]) != 0 && model.legacyPublicRoutes["/req42/story-map-by-release/"] {
		body.WriteString("[Story Map by Release](/req42/story-map-by-release/)\n\n")
	}
	if len(files["req42/backlog-ranking/_index.md"]) != 0 && model.legacyPublicRoutes["/req42/backlog-ranking/"] {
		body.WriteString("[Backlog Ranking](/req42/backlog-ranking/)\n")
	}
	files["req42/_index.md"] = frontmatter(map[string]any{"title": "Requirements", "url": "/req42/"}, body.String())
}

func publicEntitiesOfType(model *Model, entityType string) []*Entity {
	var entities []*Entity
	for _, entity := range sortedEntities(model, entityType) {
		if entity.LocalAuthoring {
			continue
		}
		if !entity.publicRouteReviewed && model.legacyPublicRoutes == nil {
			entities = append(entities, entity)
			continue
		}
		route := entity.legacyPublicRoute
		if route == "" {
			route = entityURL(entity)
		}
		if route != "" && model.legacyPublicRoutes[route] {
			entities = append(entities, entity)
		}
	}
	return entities
}

func specificationStatusCounts(entities []*Entity) string {
	counts := make(map[string]int)
	for _, entity := range entities {
		counts[specificationStatus(entity)]++
	}
	statuses := make([]string, 0, len(counts))
	for status := range counts {
		statuses = append(statuses, status)
	}
	sort.Strings(statuses)
	parts := make([]string, 0, len(statuses))
	for _, status := range statuses {
		parts = append(parts, fmt.Sprintf("%d %s", counts[status], status))
	}
	return strings.Join(parts, ", ")
}
