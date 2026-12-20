// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const qualityDetailPrefix = "/page/quality-requirements/"

// UseLegacyQualityRoutes enables only quality pages in the reviewed public
// inventory. Local authoring drafts remain outside the publication boundary.
func (model *Model) UseLegacyQualityRoutes(input io.Reader) error {
	scanner := bufio.NewScanner(input)
	if !scanner.Scan() || !strings.HasPrefix(scanner.Text(), "public_route_custom_domain\t") {
		return errors.New("invalid legacy public route inventory header")
	}
	routes := make(map[string]bool)
	for scanner.Scan() {
		route, _, _ := strings.Cut(scanner.Text(), "\t")
		if strings.HasPrefix(route, qualityDetailPrefix) {
			routes[route] = true
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read legacy public route inventory: %w", err)
	}
	for _, entity := range model.Entities {
		entity.publicQuality = entity.Type == "quality-requirement" && !entity.LocalAuthoring &&
			strings.HasPrefix(entity.Path, "wiki/quality-requirements/") && routes[qualityDetailPrefix+urlPath(slug(entity))+"/"]
	}
	return nil
}

// RenderViews produces deterministic Hugo Markdown for the supported
// public architecture routes.
func RenderViews(model *Model) (map[string][]byte, error) {
	if model == nil {
		return nil, errors.New("architecture model is required")
	}
	if err := model.Validate(); err != nil {
		return nil, err
	}
	goals, requirements := sortedEntities(model, "goal"), sortedEntities(model, "functional-requirement")
	files := make(map[string][]byte, len(goals)+len(requirements)+2)
	files["goals/_index.md"] = renderGoalIndex(goals)
	files["req42/functional-requirements/_index.md"] = renderTraceability(requirements, model)
	for _, entity := range goals {
		files[path.Join("page/goals", slug(entity)+".md")] = renderEntity(entity, model)
	}
	for _, entity := range requirements {
		files[path.Join("functional-requirements", slug(entity)+".md")] = renderEntity(entity, model)
	}
	renderQualityViews(files, model)
	return files, nil
}

func renderQualityViews(files map[string][]byte, model *Model) {
	var index strings.Builder
	for _, entity := range sortedEntities(model, "quality-requirement") {
		route := entityURL(entity)
		if route == "" {
			continue
		}
		fmt.Fprintf(&index, "- [%s](%s) — %s. Specification status: %s.\n",
			entity.ID, route, backlogText(entity.Title), specificationStatus(entity))
		files[path.Join("page/quality-requirements", slug(entity)+".md")] = renderEntity(entity, model)
	}
	if index.Len() > 0 {
		files["req42/quality/_index.md"] = frontmatter(map[string]any{"title": "Quality Requirements"}, index.String())
	}
}

func WriteViews(output string, files map[string][]byte) error {
	if len(files) == 0 {
		return errors.New("generated architecture views are empty")
	}
	absolute, err := filepath.Abs(output)
	if err != nil {
		return fmt.Errorf("resolve output directory: %w", err)
	}
	if _, err := os.Lstat(absolute); err == nil {
		return fmt.Errorf("output directory %q already exists", output)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect output directory: %w", err)
	}
	parent := filepath.Dir(absolute)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("create output parent: %w", err)
	}
	stage, err := os.MkdirTemp(parent, ".robotelos-arc-views-")
	if err != nil {
		return fmt.Errorf("create output staging directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(stage) }()
	paths := make([]string, 0, len(files))
	for name := range files {
		if !isLocalSlashPath(name) {
			return fmt.Errorf("unsafe generated path %q", name)
		}
		paths = append(paths, name)
	}
	sort.Strings(paths)
	for _, name := range paths {
		filePath := filepath.Join(stage, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
			return fmt.Errorf("create generated content folder for %q: %w", name, err)
		}
		if err := os.WriteFile(filePath, files[name], 0o644); err != nil {
			return fmt.Errorf("write generated view %q: %w", name, err)
		}
	}
	if err := os.Rename(stage, absolute); err != nil {
		return fmt.Errorf("publish staged views: %w", err)
	}
	return nil
}

func sortedEntities(model *Model, entityType string) []*Entity {
	var entities []*Entity
	for _, entity := range model.Entities {
		if entity.Type == entityType {
			entities = append(entities, entity)
		}
	}
	sort.Slice(entities, func(i, j int) bool { return entities[i].ID < entities[j].ID })
	return entities
}

func renderGoalIndex(goals []*Entity) []byte {
	var body strings.Builder
	body.WriteString("# Robotelos goals\n\n")
	children := make(map[string][]*Entity)
	var roots []*Entity
	for _, goal := range goals {
		if len(goal.Parents) == 0 {
			roots = append(roots, goal)
		} else {
			children[goal.Parents[0]] = append(children[goal.Parents[0]], goal)
		}
	}
	var writeTree func(*Entity, int)
	writeTree = func(entity *Entity, depth int) {
		body.WriteString(strings.Repeat("  ", depth))
		body.WriteString("- [")
		body.WriteString(entity.ID)
		body.WriteString("](")
		body.WriteString(entityURL(entity))
		body.WriteString(") — ")
		body.WriteString(entity.Title)
		body.WriteByte('\n')
		for _, child := range children[entity.ID] {
			writeTree(child, depth+1)
		}
	}
	for _, root := range roots {
		writeTree(root, 0)
	}
	return frontmatter(map[string]any{"title": "Vision & goals", "description": "Robotelos goals and their hierarchy."}, body.String())
}

func renderTraceability(requirements []*Entity, model *Model) []byte {
	var body strings.Builder
	body.WriteString("# Functional requirements traceability\n\n")
	body.WriteString("| Requirement | Parent requirements | Goals served | Lifecycle | Delivery |\n")
	body.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, entity := range requirements {
		body.WriteString("| [")
		body.WriteString(entity.ID)
		body.WriteString("](")
		body.WriteString(entityURL(entity))
		body.WriteString(") — ")
		body.WriteString(escapeTable(entity.Title))
		body.WriteString(" | ")
		body.WriteString(renderTargets(entity.Parents, model))
		body.WriteString(" | ")
		body.WriteString(renderRelationState(entity.GoalState, entity.Goals, model))
		body.WriteString(" | ")
		body.WriteString(escapeTable(entity.Status))
		body.WriteString(" | ")
		body.WriteString(escapeTable(entity.Delivery))
		body.WriteString(" |\n")
	}
	return frontmatter(map[string]any{"title": "Functional Requirements", "description": "Functional requirements and their goal traceability."}, body.String())
}

func renderEntity(entity *Entity, model *Model) []byte {
	metadata := map[string]any{
		"id": entity.ID, "type": entity.Type, "title": entity.Title,
		"status": entity.Status, "url": entityURL(entity),
	}
	if entity.Stereotype != "" {
		metadata["stereotype"] = entity.Stereotype
	}
	if entity.Level != "" {
		metadata["level"] = entity.Level
	}
	if quality := entity.Quality; quality != nil {
		if quality.Dimensions != nil {
			metadata["dimensions"] = quality.Dimensions
		}
		if quality.Priority != "" {
			metadata["priority"] = quality.Priority
		}
		if quality.Testable != nil {
			metadata["testable"] = *quality.Testable
		}
	}
	switch entity.DeliveryState {
	case ScalarFieldNull:
		metadata["delivery"] = nil
	case ScalarFieldValue:
		metadata["delivery"] = scalarYAMLNode(entity.DeliveryTag, entity.DeliveryRawValue)
	}
	switch entity.DeliveryCheckedState {
	case ScalarFieldNull:
		metadata["delivery-checked"] = nil
	case ScalarFieldValue:
		metadata["delivery-checked"] = scalarYAMLNode(entity.DeliveryCheckedTag, entity.DeliveryCheckedRawValue)
	}
	setRelationMetadata(metadata, "parent", entity.ParentState, entity.Parents)
	if entity.Type == "functional-requirement" {
		setRelationMetadata(metadata, "goal", entity.GoalState, entity.Goals)
	}
	if entity.SourcesState != RelationAbsent {
		setRelationMetadata(metadata, "sources", entity.SourcesState, entity.Sources)
	}
	body := string(escapeMarkdownPlaceholders([]byte(rewriteWikiLinks(entity, model))))
	body = strings.TrimSpace(body)
	var content strings.Builder
	if entity.Type == "quality-requirement" {
		fmt.Fprintf(&content, "**Specification status:** %s\n\n", specificationStatus(entity))
		if quality := entity.Quality; quality != nil && quality.Testable != nil {
			fmt.Fprintf(&content, "**Marked testable in the specification:** %t\n\n", *quality.Testable)
		}
	}
	if body != "" {
		content.WriteString(body)
		content.WriteString("\n\n")
	}
	content.WriteString("## Relationships\n\n")
	if entity.Type == "functional-requirement" {
		content.WriteString("**Goals served:** ")
		content.WriteString(renderRelationState(entity.GoalState, entity.Goals, model))
		content.WriteString("\n\n")
		content.WriteString("**Delivery:** ")
		if entity.Delivery == "" {
			content.WriteString("No delivery state is recorded.")
		} else {
			content.WriteString(escapeMarkdown(entity.Delivery))
			if entity.DeliveryChecked != "" {
				content.WriteString(" (checked ")
				content.WriteString(escapeMarkdown(entity.DeliveryChecked))
				content.WriteByte(')')
			}
		}
		content.WriteString("\n\n")
	}
	content.WriteString("**Parent:** ")
	content.WriteString(renderTargets(entity.Parents, model))
	content.WriteString("\n\n")
	if entity.Type == "quality-requirement" {
		var related []string
		for _, edge := range entity.TypedEdges {
			if edge.Relation == "related" {
				related = append(related, edge.TargetID)
			}
		}
		if len(related) > 0 {
			content.WriteString("**Related specifications:** ")
			content.WriteString(renderTargets(related, model))
			content.WriteString("\n\n")
		}
	}
	if entity.SourcesState != RelationAbsent {
		content.WriteString("**Sources:** ")
		sources := make([]string, 0, len(entity.Sources))
		for _, source := range entity.Sources {
			label := source
			if target, ok := model.Entities[source]; ok && strings.HasPrefix(target.Path, "raw/sources/") {
				label = strings.TrimSuffix(target.Path, filepath.Ext(target.Path))
			}
			sources = append(sources, inlineCode(label))
		}
		content.WriteString(strings.Join(sources, ", "))
		content.WriteString("\n\n")
	}
	if backlinks := model.Backlinks[entity.ID]; len(backlinks) > 0 {
		content.WriteString("## Referenced by\n\n")
		for _, backlink := range backlinks {
			source, ok := model.Entities[backlink.FromID]
			if !ok {
				continue
			}
			route := entityURL(source)
			if route == "" {
				continue
			}
			content.WriteString("- [")
			content.WriteString(source.ID)
			content.WriteString("](")
			content.WriteString(route)
			content.WriteString(") — ")
			content.WriteString(escapeMarkdown(source.Title))
			content.WriteString(" (")
			content.WriteString(backlink.Kind)
			if backlink.Line > 0 {
				content.WriteString(" line ")
				content.WriteString(strconv.Itoa(backlink.Line))
			}
			content.WriteString(")\n")
		}
	}
	metadata["linkTitle"] = entity.ID
	return frontmatter(metadata, content.String())
}

func rewriteWikiLinks(entity *Entity, model *Model) string {
	source := []byte(entity.Body)
	var output strings.Builder
	position := 0
	for _, link := range entity.Links {
		if link.Start < position || link.End > len(source) {
			continue
		}
		output.Write(source[position:link.Start])
		targetID, ok := model.aliases[link.Target]
		target := model.Entities[targetID]
		label := link.Label
		if label == "" {
			label = link.Target
		}
		switch {
		case ok && target != nil && strings.HasPrefix(target.Path, "raw/sources/"):
			// Raw evidence is deliberately not published as a Hugo page. Keep its
			// canonical repository path visible without creating a public route.
			output.WriteString(escapeMarkdown(label))
			output.WriteString(" (source: ")
			output.WriteString(inlineCode(link.Target))
			output.WriteByte(')')
		case ok && target != nil && entityURL(target) == "":
			output.WriteString(escapeMarkdown(label))
			output.WriteString(" (unpublished target: ")
			output.WriteString(inlineCode(link.Target))
			output.WriteByte(')')
		case !ok || target == nil:
			output.WriteString(escapeMarkdown(label))
			output.WriteString(" (unresolved target: ")
			output.WriteString(inlineCode(link.Target))
			output.WriteByte(')')
		default:
			output.WriteByte('[')
			output.WriteString(escapeMarkdown(label))
			output.WriteString("](")
			output.WriteString(entityURL(target))
			if link.Fragment != "" {
				output.WriteByte('#')
				output.WriteString(url.PathEscape(link.Fragment))
			}
			output.WriteByte(')')
		}
		position = link.End
	}
	output.Write(source[position:])
	return output.String()
}

func inlineCode(value string) string {
	longestTicks := 0
	for index := 0; index < len(value); {
		if value[index] != '`' {
			index++
			continue
		}
		start := index
		for index < len(value) && value[index] == '`' {
			index++
		}
		if index-start > longestTicks {
			longestTicks = index - start
		}
	}
	fence := strings.Repeat("`", longestTicks+1)
	if strings.HasPrefix(value, "`") || strings.HasSuffix(value, "`") {
		value = " " + value + " "
	}
	return fence + value + fence
}

func renderTargets(ids []string, model *Model) string {
	if len(ids) == 0 {
		return "None recorded."
	}
	var rendered []string
	for _, id := range ids {
		if entity, ok := model.Entities[id]; ok && entityURL(entity) != "" {
			rendered = append(rendered, "["+id+"]("+entityURL(entity)+")")
		} else {
			rendered = append(rendered, escapeMarkdown(id))
		}
	}
	return strings.Join(rendered, ", ")
}

func renderRelationState(state RelationState, ids []string, model *Model) string {
	switch state {
	case RelationAbsent:
		return "No goal relation is recorded."
	case RelationNull:
		return "The relation is explicitly null."
	case RelationEmpty:
		return "No goal is assigned (explicit enabler)."
	default:
		return renderTargets(ids, model)
	}
}

func setRelationMetadata(metadata map[string]any, key string, state RelationState, ids []string) {
	switch state {
	case RelationAbsent:
		return
	case RelationNull:
		metadata[key] = nil
	case RelationEmpty:
		metadata[key] = []string{}
	default:
		metadata[key] = ids
	}
}

func frontmatter(metadata map[string]any, body string) []byte {
	encoded, _ := yaml.Marshal(metadata)
	var output bytes.Buffer
	output.WriteString("---\n")
	output.Write(encoded)
	output.WriteString("---\n\n")
	output.WriteString(body)
	return output.Bytes()
}

func scalarYAMLNode(tag, value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
}

func entityURL(entity *Entity) string {
	switch {
	case entity.Type == "goal":
		return "/page/goals/" + urlPath(slug(entity)) + "/"
	case entity.Type == "functional-requirement":
		return "/functional-requirements/" + urlPath(slug(entity)) + "/"
	case entity.publicQuality:
		return qualityDetailPrefix + urlPath(slug(entity)) + "/"
	default:
		return ""
	}
}

func specificationStatus(entity *Entity) string {
	if entity.Status == "" {
		return "unspecified"
	}
	return backlogText(entity.Status)
}

func urlPath(value string) string {
	parts := strings.Split(value, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func slug(entity *Entity) string {
	return strings.TrimSuffix(path.Base(entity.Path), path.Ext(entity.Path))
}

func escapeMarkdown(value string) string {
	return strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "|", `\|`).Replace(value)
}

func escapeTable(value string) string {
	return strings.ReplaceAll(escapeMarkdown(value), "|", `\|`)
}
