// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

func loadRequirementDeliveryRules(root string) (map[string][]string, map[string][]string, map[string][]string, []string, error) {
	declaredLevels := make(map[string][]string)
	implementableLevels := make(map[string][]string)
	deliveryStates := make(map[string][]string)
	var deliveryValues []string
	rooted, err := openArchitectureRoot(root)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	defer func() { _ = rooted.Close() }()
	for _, directory := range []string{"_system", "_system/metamodel", "_system/metamodel/types", "_system/metamodel/stereotypes"} {
		present, err := rootedDirectory(rooted, directory)
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("requirement delivery metamodel: %w", err)
		}
		if !present {
			return declaredLevels, implementableLevels, deliveryStates, deliveryValues, nil
		}
	}
	totalBytes := int64(0)
	typePath := "_system/metamodel/types/type.functional-requirement.md"
	typeInfo, err := rooted.Lstat(typePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, nil, errors.New("functional-requirement type metamodel is missing")
	}
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("stat functional-requirement metamodel: %w", err)
	}
	if !typeInfo.Mode().IsRegular() {
		return nil, nil, nil, nil, errors.New("functional-requirement metamodel is not a regular file")
	}
	typeData, err := readRootedRegularFile(rooted, typePath, &totalBytes)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("read functional-requirement metamodel: %w", err)
	}
	typeFrontmatter, _, found := splitFrontmatter(typeData)
	if !found {
		return nil, nil, nil, nil, errors.New("functional-requirement metamodel has no YAML frontmatter")
	}
	var typeDefinition struct {
		Fields []struct {
			Name   string   `yaml:"name"`
			Values []string `yaml:"values"`
		} `yaml:"fields"`
	}
	if err := yaml.Unmarshal(typeFrontmatter, &typeDefinition); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("decode functional-requirement metamodel: %w", err)
	}
	for _, field := range typeDefinition.Fields {
		if field.Name == "delivery" {
			deliveryValues = slices.Clone(field.Values)
			break
		}
	}
	if len(deliveryValues) == 0 {
		return nil, nil, nil, nil, errors.New("functional-requirement metamodel has no delivery enum")
	}

	stereotypeDirectories := []string{"_system/metamodel/stereotypes"}
	customPresent, err := rootedDirectory(rooted, "custom")
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("require custom requirement stereotypes: %w", err)
	}
	if customPresent {
		customStereotypesPresent, err := rootedDirectory(rooted, "custom/stereotypes")
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("require custom requirement stereotypes: %w", err)
		}
		if customStereotypesPresent {
			stereotypeDirectories = append(stereotypeDirectories, "custom/stereotypes")
		}
	}
	for _, stereotypeDirectory := range stereotypeDirectories {
		entries, err := rootedDirectoryEntries(rooted, stereotypeDirectory, maxMetamodelFiles)
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("read requirement stereotype metamodel: %w", err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasPrefix(name, "stereotype.functional-requirement.") || !strings.HasSuffix(name, ".md") {
				continue
			}
			relative := filepath.ToSlash(filepath.Join(filepath.FromSlash(stereotypeDirectory), name))
			data, err := readRootedRegularFile(rooted, relative, &totalBytes)
			if err != nil {
				return nil, nil, nil, nil, fmt.Errorf("read requirement stereotype %s: %w", name, err)
			}
			frontmatter, _, found := splitFrontmatter(data)
			if !found {
				return nil, nil, nil, nil, fmt.Errorf("requirement stereotype %s has no YAML frontmatter", name)
			}
			var definition struct {
				Name                  string   `yaml:"name"`
				Extends               string   `yaml:"extends"`
				Levels                []string `yaml:"levels"`
				ImplementableLevels   []string `yaml:"implementable-levels"`
				AllowedDeliveryStates []string `yaml:"delivery-states"`
			}
			if err := yaml.Unmarshal(frontmatter, &definition); err != nil {
				return nil, nil, nil, nil, fmt.Errorf("decode requirement stereotype %s: %w", name, err)
			}
			if definition.Name == "" || definition.Extends != "functional-requirement" {
				return nil, nil, nil, nil, fmt.Errorf("invalid requirement stereotype %s", name)
			}
			if _, exists := declaredLevels[definition.Name]; exists {
				return nil, nil, nil, nil, fmt.Errorf("duplicate requirement stereotype %s", definition.Name)
			}
			for _, level := range definition.ImplementableLevels {
				if !slices.Contains(definition.Levels, level) {
					return nil, nil, nil, nil, fmt.Errorf("%s: implementable level %s is not declared", relative, level)
				}
			}
			declaredLevels[definition.Name] = slices.Clone(definition.Levels)
			implementableLevels[definition.Name] = slices.Clone(definition.ImplementableLevels)
			deliveryStates[definition.Name] = slices.Clone(definition.AllowedDeliveryStates)
		}
	}
	if len(deliveryStates) == 0 {
		return nil, nil, nil, nil, errors.New("functional-requirement stereotype metamodel is empty")
	}
	return declaredLevels, implementableLevels, deliveryStates, deliveryValues, nil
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
		rows := make([][]string, 0, len(unplanned))
		for _, entity := range unplanned {
			rows = append(rows, []string{idLink(entity), backlogText(entity.Title), chip(entity.PlanningPriority), chip(entity.PlanningLane), statusChip(entity)})
		}
		writeTable(&output, []string{"ID", "Title", "Priority", "Lane", "Status"}, rows)
	}
	return frontmatter(map[string]any{"title": "Backlog Ranking"}, output.String())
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
