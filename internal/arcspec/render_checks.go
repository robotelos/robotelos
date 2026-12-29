// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"fmt"
	"slices"
	"strings"
)

// openIssues returns the published open issues of the specification that link
// to one of the entities. An issue that links to several counts once.
func openIssues(entities []*Entity, model *Model) []*Entity {
	var issues []*Entity
	for _, entity := range entities {
		for _, backlink := range model.Backlinks[entity.ID] {
			issue := model.Entities[backlink.FromID]
			if published(issue) && issue.Type == "issue" && issue.Status != "resolved" && issue.Status != "wontfix" && !slices.Contains(issues, issue) {
				issues = append(issues, issue)
			}
		}
	}
	slices.SortFunc(issues, func(a, b *Entity) int { return strings.Compare(a.ID, b.ID) })
	return issues
}

// sectionEntities returns the published pages that an index page lists.
func sectionEntities(entityType string, model *Model) []*Entity {
	entities := publicEntitiesOfType(model, entityType)
	if entityType == "external-interface" {
		entities = append(publicEntitiesOfType(model, "context"), entities...)
	}
	return entities
}

// issueFlag links to the open issues of a section, or returns an empty string.
func issueFlag(entities []*Entity, model *Model) string {
	count := len(openIssues(entities, model))
	if count == 0 || !model.legacyPublicRoutes["/issues/"] {
		return ""
	}
	return fmt.Sprintf("[%s](/issues/)", countOf(count, "open issue", "open issues"))
}

func writeIssueFlag(output *strings.Builder, entities []*Entity, model *Model) {
	if flag := issueFlag(entities, model); flag != "" {
		output.WriteString(flag + "\n\n")
	}
}

func countOf(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", count, many)
}

// writePageIssues lists the open issues that link to a page, so that a reader
// sees how firm the page is.
func writePageIssues(output *strings.Builder, entity *Entity, model *Model) {
	issues := openIssues([]*Entity{entity}, model)
	if entity.Type == "issue" || len(issues) == 0 {
		return
	}
	output.WriteString("> [!warning] Open issues that point at this page\n")
	for _, issue := range issues {
		fmt.Fprintf(output, "> - %s %s %s\n", idLink(issue), titleLink(issue), chip(issue.Severity))
	}
	output.WriteByte('\n')
}

// writeRuntimeChecks names the steps of a scenario between two building blocks
// where neither the first block nor a block around it uses the second one or a
// block around that (rule runtime-matches-uses).
func writeRuntimeChecks(output *strings.Builder, entity *Entity, model *Model) {
	var hints []string
	for _, step := range entity.RuntimeSteps {
		from, to := architectureEndpoint(step.From, model), architectureEndpoint(step.To, model)
		if from == to || !published(from) || !published(to) || from.Type != "building-block" || to.Type != "building-block" {
			continue
		}
		around := blockAndParents(to, model)
		uses := slices.ContainsFunc(blockAndParents(from, model), func(id string) bool {
			return slices.ContainsFunc(legacyTargets(model.Entities[id], "uses"), func(target string) bool { return slices.Contains(around, target) })
		})
		hint := fmt.Sprintf("%s → %s: the building blocks declare no such use.", idLink(from), idLink(to))
		if !uses && !slices.Contains(hints, hint) {
			hints = append(hints, hint)
		}
	}
	if len(hints) > 0 {
		output.WriteString("> [!warning] Check against the rest of the specification\n> - " + strings.Join(hints, "\n> - ") + "\n\n")
	}
}

func blockAndParents(block *Entity, model *Model) []string {
	var ids []string
	for id := block.ID; id != "" && !slices.Contains(ids, id); id = architectureParent(model.Entities[id], model) {
		ids = append(ids, id)
	}
	return ids
}

// writeEpicCards shows each epic with the number of its features and stories.
func writeEpicCards(output *strings.Builder, requirements []*Entity, model *Model) {
	children := requirementChildren(model)
	var cards strings.Builder
	for _, epic := range requirements {
		if epic.Level != "epic" || entityURL(epic) == "" {
			continue
		}
		levels := make(map[string]int)
		seen := map[string]bool{epic.ID: true}
		var count func(string)
		count = func(id string) {
			for _, child := range children[id] {
				if !seen[child.ID] {
					seen[child.ID] = true
					levels[child.Level]++
					count(child.ID)
				}
			}
		}
		count(epic.ID)
		summary := "Not broken down yet"
		if len(seen) > 1 {
			summary = fmt.Sprintf("%s · %s — [View breakdown](%s#breakdown)", countOf(levels["feature"], "feature", "features"), countOf(levels["story"], "story", "stories"), entityURL(epic))
		}
		fmt.Fprintf(&cards, "- %s %s %s\\\n  %s\n", idLink(epic), titleLink(epic), chips([]string{epic.PlanningPriority, epic.Status}), summary)
	}
	if cards.Len() > 0 {
		output.WriteString("## Epics\n\n" + cards.String() + "{.arc-cards}\n\n")
	}
}

// requirementChildren returns the published requirements below each parent.
func requirementChildren(model *Model) map[string][]*Entity {
	children := make(map[string][]*Entity)
	for _, requirement := range publicEntitiesOfType(model, "functional-requirement") {
		for _, parent := range requirement.Parents {
			children[parent] = append(children[parent], requirement)
		}
	}
	return children
}
