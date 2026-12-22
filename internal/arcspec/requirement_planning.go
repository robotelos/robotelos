// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

func loadImplementableRequirementLevels(root string) (map[string][]string, error) {
	system := filepath.Join(root, "_system")
	metamodel := filepath.Join(system, "metamodel")
	directory := filepath.Join(metamodel, "stereotypes")
	levels := make(map[string][]string)
	for _, component := range []string{system, metamodel, directory} {
		present, err := requireOptionalRealDirectory(component)
		if err != nil {
			return nil, fmt.Errorf("requirement stereotype metamodel: %w", err)
		}
		if !present {
			return levels, nil
		}
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, fmt.Errorf("read requirement stereotype metamodel: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "stereotype.functional-requirement.") || !strings.HasSuffix(name, ".md") {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, fmt.Errorf("requirement stereotype %s is not a regular file", name)
		}
		data, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			return nil, fmt.Errorf("read requirement stereotype %s: %w", name, err)
		}
		frontmatter, _, found := splitFrontmatter(data)
		if !found {
			return nil, fmt.Errorf("requirement stereotype %s has no YAML frontmatter", name)
		}
		var definition struct {
			Name    string   `yaml:"name"`
			Extends string   `yaml:"extends"`
			Levels  []string `yaml:"implementable-levels"`
		}
		if err := yaml.Unmarshal(frontmatter, &definition); err != nil {
			return nil, fmt.Errorf("decode requirement stereotype %s: %w", name, err)
		}
		if definition.Name == "" || definition.Extends != "functional-requirement" {
			return nil, fmt.Errorf("invalid requirement stereotype %s", name)
		}
		if _, exists := levels[definition.Name]; exists {
			return nil, fmt.Errorf("duplicate requirement stereotype %s", definition.Name)
		}
		levels[definition.Name] = definition.Levels
	}
	return levels, nil
}

func renderBacklogRanking(entries []*Entity, model *Model) []byte {
	var output strings.Builder
	output.WriteString("This view shows specification priority and explicit release assignments. [GitHub Issues](https://github.com/robotelos/robotelos/issues) owns the operational backlog.\n\n")
	eligible := func(entity *Entity) bool {
		return isPublicStoryMapRequirement(entity) && slices.Contains(model.implementableLevels[entity.Stereotype], entity.Level)
	}
	assigned := writeRoadmapReleaseAssignments(&output, entries, model, eligible, true)
	var unplanned []*Entity
	for _, entity := range sortedEntities(model, "functional-requirement") {
		if eligible(entity) && !assigned[entity.ID] {
			unplanned = append(unplanned, entity)
		}
	}
	if len(unplanned) > 0 {
		output.WriteString("## Unplanned\n\n")
		slices.SortStableFunc(unplanned, compareRequirementPlanning)
		for _, entity := range unplanned {
			fmt.Fprintf(&output, "- [%s](%s) — %s. Specification status: %s.",
				entity.ID, entityURL(entity), backlogText(entity.Title), specificationStatus(entity))
			writeRequirementPriority(&output, entity)
			output.WriteByte('\n')
		}
	}
	return frontmatter(map[string]any{"title": "Requirement backlog ranking"}, output.String())
}

func compareRequirementPlanning(a, b *Entity) int {
	return cmp.Or(cmp.Compare(planningPriorityRank(a), planningPriorityRank(b)),
		cmp.Compare(a.PlanningOrder, b.PlanningOrder), strings.Compare(a.ID, b.ID))
}

func writeRequirementPriority(output *strings.Builder, entity *Entity) {
	if entity.PlanningPriority != "" {
		fmt.Fprintf(output, " Priority: %s.", backlogText(entity.PlanningPriority))
	}
}
