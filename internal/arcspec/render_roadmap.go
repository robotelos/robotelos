// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

type RoadmapFields struct {
	Kind        string          `yaml:"kind"`
	ReleaseKey  string          `yaml:"release-key"`
	TargetDate  string          `yaml:"target-date"`
	Responsible string          `yaml:"responsible"`
	Targets     []RoadmapTarget `yaml:"targets"`
}

type RoadmapTarget struct {
	To    string `yaml:"to"`
	Slice string `yaml:"slice"`
}

func renderRoadmapIndex(entries []*Entity, model *Model) []byte {
	var output strings.Builder
	output.WriteString("[View the story map by release](/req42/story-map-by-release/).\n\n")
	output.WriteString("[View the backlog ranking](/req42/backlog-ranking/).\n\n")
	field := func(read func(*RoadmapFields) string) func(*Entity) string {
		return func(entity *Entity) string {
			if entity.Roadmap == nil {
				return ""
			}
			return read(entity.Roadmap)
		}
	}
	writeEntityTable(&output, sortedRoadmapEntries(entries), []tableColumn{
		{"Kind", field(func(entry *RoadmapFields) string { return chip(entry.Kind) })},
		{"Target date", field(func(entry *RoadmapFields) string { return roadmapTiming(entry.TargetDate) })},
		{"Responsible", field(func(entry *RoadmapFields) string {
			if entry.Responsible == "" {
				return "—"
			}
			return renderArchitectureEndpoint(entry.Responsible, model)
		})},
	})
	return frontmatter(map[string]any{"title": "Roadmap", "url": "/section/R5/"}, output.String())
}

func renderStoryMap(entries []*Entity, model *Model) []byte {
	var output strings.Builder
	output.WriteString("[Read the roadmap](/section/R5/).\n\n")
	assigned := writeRoadmapReleaseAssignments(&output, entries, model, isPublicStoryMapRequirement, false)
	writeUnplannedStories(&output, model, assigned)
	return frontmatter(map[string]any{"title": "Story Map by Release"}, output.String())
}

func writeRoadmapReleaseAssignments(output *strings.Builder, entries []*Entity, model *Model, include func(*Entity) bool, ranked bool) map[string]bool {
	var found bool
	assigned := make(map[string]bool)
	for _, entity := range sortedRoadmapEntries(entries) {
		entry := entity.Roadmap
		if entry == nil || entry.Kind != "release" {
			continue
		}
		var targets []RoadmapTarget
		requirements := make(map[string]*Entity)
		for _, target := range entry.Targets {
			links := ParseWikiLinks([]byte(strings.TrimSpace(target.To)))
			if len(links) != 1 {
				continue
			}
			targetID := model.aliases[links[0].Target]
			requirement := model.Entities[targetID]
			if !include(requirement) {
				continue
			}
			targets = append(targets, target)
			requirements[target.To] = requirement
			assigned[targetID] = true
		}
		if len(targets) == 0 {
			continue
		}
		found = true
		fmt.Fprintf(output, "## %s\n\n", backlogText(entity.Title))
		if entry.ReleaseKey != "" {
			fmt.Fprintf(output, "Release key: %s.\n\n", backlogText(entry.ReleaseKey))
		}
		fmt.Fprintf(output, "Timing: %s.\n\n", roadmapTiming(entry.TargetDate))
		if ranked {
			slices.SortStableFunc(targets, func(a, b RoadmapTarget) int {
				return compareRequirementPlanning(requirements[a.To], requirements[b.To])
			})
			for _, target := range targets {
				requirement := requirements[target.To]
				fmt.Fprintf(output, "- %s", renderArchitectureEndpoint(target.To, model))
				if target.Slice != "" {
					fmt.Fprintf(output, " (slice %s)", backlogText(target.Slice))
				}
				writeRequirementPriority(output, requirement)
				output.WriteByte('\n')
			}
			output.WriteByte('\n')
		} else {
			writeRoadmapTargets(output, targets, model)
		}
	}
	if !found {
		output.WriteString("No release assignments are recorded.\n\n")
	}
	return assigned
}

func writeUnplannedStories(output *strings.Builder, model *Model, assigned map[string]bool) {
	requirements := sortedEntities(model, "functional-requirement")
	selected := make(map[string]bool)
	for _, requirement := range requirements {
		if !isPublicStoryMapRequirement(requirement) || assigned[requirement.ID] {
			continue
		}
		// Reviewed user stories provide the work items. Their epic, feature,
		// or refinable use-case ancestors supply the map's context.
		if requirement.Stereotype == "agile" && requirement.Level == "story" {
			for current := requirement; current != nil && !selected[current.ID]; current = storyMapParent(current, model) {
				selected[current.ID] = true
			}
		}
	}
	if len(selected) == 0 {
		return
	}
	output.WriteString("## Unplanned\n\n")
	children := make(map[string][]*Entity)
	for _, requirement := range requirements {
		if !selected[requirement.ID] {
			continue
		}
		parentID := ""
		if parent := storyMapParent(requirement, model); parent != nil && selected[parent.ID] {
			parentID = parent.ID
		}
		children[parentID] = append(children[parentID], requirement)
	}
	var writeChildren func(string, int)
	writeChildren = func(parent string, depth int) {
		entries := children[parent]
		slices.SortStableFunc(entries, func(a, b *Entity) int {
			return cmp.Or(cmp.Compare(storyMapPriority(a), storyMapPriority(b)), cmp.Compare(a.PlanningOrder, b.PlanningOrder), strings.Compare(a.ID, b.ID))
		})
		for _, entry := range entries {
			fmt.Fprintf(output, "%s- %s %s", strings.Repeat("  ", depth), idLink(entry), titleLink(entry))
			if labels := chips([]string{entry.Level, entry.PlanningPriority}); labels != "" {
				output.WriteString(" " + labels)
			}
			output.WriteByte('\n')
			writeChildren(entry.ID, depth+1)
		}
	}
	writeChildren("", 0)
}

func storyMapParent(requirement *Entity, model *Model) *Entity {
	if requirement.Stereotype == "use-case" || len(requirement.Parents) == 0 {
		return nil
	}
	parent := model.Entities[requirement.Parents[0]]
	if !isPublicStoryMapRequirement(parent) {
		return nil
	}
	if parent.Stereotype == "agile" && (parent.Level == "epic" || parent.Level == "feature") ||
		parent.Stereotype == "use-case" && (parent.Level == "sea" || parent.Level == "fish") {
		return parent
	}
	return nil
}

func isPublicStoryMapRequirement(entity *Entity) bool {
	return entity != nil && entity.Type == "functional-requirement" && !entity.LocalAuthoring &&
		entity.Status != "deprecated" && (!entity.publicRouteReviewed || entity.legacyPublicRoute != "")
}

func storyMapPriority(entity *Entity) int {
	if entity.Level != "story" {
		return 0
	}
	return planningPriorityRank(entity)
}

func planningPriorityRank(entity *Entity) int {
	switch strings.ToLower(entity.PlanningPriority) {
	case "must":
		return 1
	case "should":
		return 2
	case "could":
		return 3
	case "won't", "wont":
		return 4
	default:
		return 5
	}
}

func writeRoadmapDetails(output *strings.Builder, entry *RoadmapFields, model *Model) {
	if entry.Kind != "" {
		fmt.Fprintf(output, "**Kind:** %s\n\n", backlogText(entry.Kind))
	}
	if entry.ReleaseKey != "" {
		fmt.Fprintf(output, "**Release key:** %s\n\n", backlogText(entry.ReleaseKey))
	}
	fmt.Fprintf(output, "**Target timing:** %s\n\n", roadmapTiming(entry.TargetDate))
	if entry.Responsible != "" {
		fmt.Fprintf(output, "**Responsible:** %s\n\n", renderArchitectureEndpoint(entry.Responsible, model))
	}
	if len(entry.Targets) != 0 {
		output.WriteString("**Targets:**\n\n")
		writeRoadmapTargets(output, entry.Targets, model)
	}
}

func writeRoadmapTargets(output *strings.Builder, targets []RoadmapTarget, model *Model) {
	for _, target := range targets {
		fmt.Fprintf(output, "- %s", renderArchitectureEndpoint(target.To, model))
		if target.Slice != "" {
			fmt.Fprintf(output, " (slice %s)", backlogText(target.Slice))
		}
		output.WriteByte('\n')
	}
	output.WriteByte('\n')
}

func roadmapTiming(date string) string {
	if date == "" {
		return "Open"
	}
	return backlogText(date)
}

func sortedRoadmapEntries(entries []*Entity) []*Entity {
	sorted := slices.Clone(entries)
	slices.SortStableFunc(sorted, func(a, b *Entity) int {
		return strings.Compare(roadmapSortDate(a), roadmapSortDate(b))
	})
	return sorted
}

func roadmapSortDate(entity *Entity) string {
	if entity.Roadmap == nil || entity.Roadmap.TargetDate == "" {
		return "open"
	}
	date := entity.Roadmap.TargetDate
	year, quarter, isQuarter := strings.Cut(date, "-Q")
	if isQuarter {
		switch quarter {
		case "1":
			return year + "-01-01"
		case "2":
			return year + "-04-01"
		case "3":
			return year + "-07-01"
		case "4":
			return year + "-10-01"
		}
	}
	switch len(date) {
	case 4:
		return date + "-01-01"
	case 7:
		return date + "-01"
	default:
		return date
	}
}
