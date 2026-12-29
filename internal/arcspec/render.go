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

type legacyProjection struct {
	entityType string
	folder     string
	indexPath  string
	title      string
	anchor     string
}

var legacyProjections = [...]legacyProjection{
	{entityType: "quality-requirement", folder: "quality-requirements", indexPath: "req42/quality/_index.md", title: "Quality Requirements"},
	{entityType: "constraint", folder: "constraints", indexPath: "req42/constraints/_index.md", title: "Constraints"},
	{entityType: "solution-strategy", folder: "solution-strategy", indexPath: "arc42/strategy/_index.md", title: "Solution Strategy", anchor: "tile-a1"},
	{entityType: "building-block", folder: "building-blocks", indexPath: "arc42/building-blocks/_index.md", title: "Building Block View", anchor: "tile-a2"},
	{entityType: "deployment-node", folder: "deployment-nodes", indexPath: "arc42/deployment/_index.md", title: "Deployment View", anchor: "tile-a3"},
	{entityType: "runtime-scenario", folder: "runtime-scenarios", indexPath: "arc42/runtime/_index.md", title: "Runtime View", anchor: "tile-a4"},
	{entityType: "crosscutting-concept", folder: "crosscutting-concepts", indexPath: "arc42/concepts/_index.md", title: "Crosscutting Concepts", anchor: "tile-a5"},
	{entityType: "decision-record", folder: "decisions", indexPath: "decisions/_index.md", title: "Architecture Decisions"},
	{entityType: "domain-term", folder: "domain-terms", indexPath: "domain-terms/_index.md", title: "Domain glossary"},
	{entityType: "context", folder: "context"},
	{entityType: "external-interface", folder: "external-interfaces"},
	{entityType: "stakeholder", folder: "stakeholders", indexPath: "stakeholders/_index.md", title: "Stakeholders"},
	{entityType: "resource", folder: "resources", indexPath: "section/R4/_index.md", title: "Resources & Team(s)"},
	{entityType: "roadmap-entry", folder: "roadmap", indexPath: "section/R5/_index.md", title: "Roadmap"},
	{entityType: "issue", folder: "issues", indexPath: "issues/_index.md", title: "Historical architecture questions"},
}

// UseLegacyPublicRoutes enables only supported detail pages in the reviewed
// public inventory. Local authoring drafts remain outside the boundary.
func (model *Model) UseLegacyPublicRoutes(input io.Reader) error {
	scanner := bufio.NewScanner(input)
	if !scanner.Scan() || !strings.HasPrefix(scanner.Text(), "public_route_custom_domain\t") {
		return errors.New("invalid legacy public route inventory header")
	}
	routes := make(map[string]bool)
	legacyRoutes := make(map[string]bool)
	goalFragments := make(map[string]bool)
	for scanner.Scan() {
		row := scanner.Text()
		route, _, _ := strings.Cut(row, "\t")
		if route == "/goals/" {
			for fragment := range strings.SplitSeq(row[strings.LastIndexByte(row, '\t')+1:], ";") {
				goalFragments[fragment] = true
			}
		}
		if strings.HasPrefix(route, "/") {
			legacyRoutes[route] = true
		}
		if strings.HasPrefix(route, "/page/") {
			routes[route] = true
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read legacy public route inventory: %w", err)
	}
	model.legacyPublicRoutes = legacyRoutes
	model.legacyGoalFragments = goalFragments
	for _, entity := range model.Entities {
		entity.publicRouteReviewed = true
		entity.legacyPublicRoute = ""
		if entity.LocalAuthoring {
			continue
		}
		var route string
		switch entity.Type {
		case "goal":
			route = "/page/goals/" + urlPath(slug(entity)) + "/"
		case "functional-requirement":
			route = "/functional-requirements/" + urlPath(slug(entity)) + "/"
		}
		if legacyRoutes[route] {
			entity.legacyPublicRoute = route
		}
	}
	for _, projection := range &legacyProjections {
		for _, entity := range sortedEntities(model, projection.entityType) {
			if entity.LocalAuthoring || !strings.HasPrefix(entity.Path, "wiki/"+projection.folder+"/") {
				continue
			}
			route := "/page/" + projection.folder + "/" + urlPath(slug(entity)) + "/"
			if routes[route] {
				entity.legacyPublicRoute = route
			}
		}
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
	goals, requirements := publicEntitiesOfType(model, "goal"), publicEntitiesOfType(model, "functional-requirement")
	files := make(map[string][]byte, len(goals)+len(requirements)+2)
	files["goals/_index.md"] = renderGoalIndex(goals, model.legacyGoalFragments)
	files["req42/functional-requirements/_index.md"] = renderTraceability(requirements, model)
	for _, entity := range goals {
		files[path.Join("page/goals", slug(entity)+".md")] = renderEntity(entity, model)
	}
	for _, entity := range requirements {
		files[path.Join("functional-requirements", slug(entity)+".md")] = renderEntity(entity, model)
	}
	for _, projection := range &legacyProjections {
		renderLegacyView(files, model, projection)
	}
	if model.legacyPublicRoutes["/section/R4/"] && len(files["section/R4/_index.md"]) == 0 {
		files["section/R4/_index.md"] = frontmatter(map[string]any{"title": "Resources & Team(s)", "url": "/section/R4/"},
			"No resource entries are included in the reviewed public route set.\n")
	}
	renderScopeIndex(files, model)
	if model.legacyPublicRoutes["/commons/"] {
		renderCommonsIndex(files)
	}
	renderSupportingModels(files, model)
	renderRequirementsIndex(files, model)
	if model.legacyPublicRoutes["/metamodel/"] {
		page, err := renderMetamodelReference(model.root, model.relations)
		if err != nil {
			return nil, err
		}
		files["metamodel/_index.md"] = page
	}
	renderArchitectureIndex(files)
	return files, nil
}

func renderSupportingModels(files map[string][]byte, model *Model) {
	if model.legacyPublicRoutes["/req42/models/"] {
		var body strings.Builder
		body.WriteString("No diagram pages are included in the reviewed public route set.\n\n")
		if model.legacyPublicRoutes["/entity-diagram/"] {
			body.WriteString("The [entity diagram](/entity-diagram/) is a projection of domain terms with an entity or sum-type stereotype and their declared relationships.\n")
		}
		files["req42/models/_index.md"] = frontmatter(map[string]any{"title": "Supporting Models", "url": "/req42/models/"}, body.String())
	}
	if model.legacyPublicRoutes["/entity-diagram/"] {
		classes := 0
		for _, term := range sortedEntities(model, "domain-term") {
			if term.legacyPublicRoute != "" && (term.Stereotype == "entity" || term.Stereotype == "sum-type") {
				classes++
			}
		}
		body := "No domain terms currently qualify as entity classes: the imported terms have no entity or sum-type stereotype.\n"
		if classes > 0 {
			body = fmt.Sprintf("The reviewed public model contains %d domain terms with an entity or sum-type stereotype. The projection of their structured attributes and relationship edges is not yet implemented.\n", classes)
		}
		if len(files["graph/domain-terms/_index.md"]) > 0 {
			body += "\nExplore the [terminology graph](/graph/domain-terms/).\n"
		}
		files["entity-diagram/_index.md"] = frontmatter(map[string]any{"title": "Entity diagram", "url": "/entity-diagram/"}, body)
	}
}

func renderArchitectureIndex(files map[string][]byte) {
	var body strings.Builder
	for _, projection := range &legacyProjections {
		if projection.anchor == "" || len(files[projection.indexPath]) == 0 {
			continue
		}
		fmt.Fprintf(&body, "## [%s](/%s/) {#%s}\n\n", projection.title, path.Dir(projection.indexPath), projection.anchor)
	}
	if len(files["decisions/_index.md"]) > 0 {
		body.WriteString("## [Architecture decisions](/decisions/)\n\n")
	}
	if len(files["domain-terms/_index.md"]) > 0 {
		body.WriteString("## [Domain glossary](/domain-terms/)\n\n")
	}
	if len(files["req42/scope/_index.md"]) > 0 {
		body.WriteString("## [Scope and interfaces](/req42/scope/)\n\n")
	}
	if len(files["section/R5/_index.md"]) > 0 {
		body.WriteString("## [Roadmap](/section/R5/)\n\n")
	}
	if len(files["metamodel/_index.md"]) > 0 {
		body.WriteString("## [Systems42 metamodel](/metamodel/)\n\n")
	}
	if body.Len() != 0 {
		files["arc42/_index.md"] = frontmatter(map[string]any{"title": "Architecture views"}, body.String())
	}
}

func renderLegacyView(files map[string][]byte, model *Model, projection legacyProjection) {
	var entities []*Entity
	for _, entity := range sortedEntities(model, projection.entityType) {
		if entity.legacyPublicRoute != "" {
			entities = append(entities, entity)
			files[path.Join("page", projection.folder, slug(entity)+".md")] = renderEntity(entity, model)
		}
	}
	if len(entities) == 0 || projection.indexPath == "" {
		return
	}
	var index strings.Builder
	switch projection.entityType {
	case "building-block":
		writeWhiteBoxDiagram(&index, "Level 1", "", model)
		index.WriteString("## All building blocks\n\n")
		writeArchitectureTree(&index, entities, model)
	case "deployment-node":
		writeDeploymentDiagram(&index, model)
		index.WriteString("## Nodes\n\n")
		writeArchitectureTree(&index, entities, model)
	case "crosscutting-concept":
		writeConceptGroups(&index, entities, model)
	case "runtime-scenario":
		for _, entity := range entities {
			writeLegacyIndexItem(&index, entity)
			fmt.Fprintf(&index, " Steps: %d.", len(entity.RuntimeSteps))
			if targets := legacyTargets(entity, "realizes"); len(targets) > 0 {
				fmt.Fprintf(&index, " Realizes: %s.", renderTargets(targets, model))
			}
			index.WriteByte('\n')
		}
	case "decision-record":
		index.WriteString("## Decision records {#decisions-table}\n\n")
		for _, entity := range entities {
			reference := model.adrReferences[entity.ID]
			fmt.Fprintf(&index, "- [%s](%s) — %s. Imported record status: %s. ",
				entity.ID, entity.legacyPublicRoute, backlogText(entity.Title), specificationStatus(entity))
			if label := canonicalADRLabel(reference); label != "" {
				fmt.Fprintf(&index, "%s. ", label)
			}
			fmt.Fprintln(&index, canonicalDecisionStatus(reference))
		}
	case "domain-term":
		writeDomainGlossary(&index, entities, model)
		files["graph/domain-terms/_index.md"] = renderDomainTermNetwork(entities, model)
	case "stakeholder":
		writeStakeholderIndex(&index, entities, model)
	case "roadmap-entry":
		files[projection.indexPath] = renderRoadmapIndex(entities, model)
		files["req42/story-map-by-release/_index.md"] = renderStoryMap(entities, model)
		files["req42/backlog-ranking/_index.md"] = renderBacklogRanking(entities, model)
		return
	case "issue":
		index.WriteString("These questions were preserved from Robotelos-arc. For current work and decisions, see [Robotelos issues](https://github.com/robotelos/robotelos/issues).\n\n## Imported questions {#issues-table}\n\n")
		for _, entity := range entities {
			fmt.Fprintf(&index, "- [%s](%s) — %s. Imported status: %s.\n",
				entity.ID, entity.legacyPublicRoute, backlogText(entity.Title), specificationStatus(entity))
		}
	default:
		for _, entity := range entities {
			writeLegacyIndexItem(&index, entity)
			index.WriteByte('\n')
		}
	}
	metadata := map[string]any{"title": projection.title}
	if projection.entityType == "resource" {
		metadata["url"] = "/section/R4/"
	}
	files[projection.indexPath] = frontmatter(metadata, index.String())
}

func writeLegacyIndexItem(index *strings.Builder, entity *Entity) {
	fmt.Fprintf(index, "- [%s](%s) — %s. Specification status: %s.",
		entity.ID, entity.legacyPublicRoute, backlogText(entity.Title), specificationStatus(entity))
	if entity.DesignState != "" && entity.Type != "solution-strategy" {
		fmt.Fprintf(index, " Architecture state: %s.", backlogText(entity.DesignState))
	}
}

func writeArchitectureTree(index *strings.Builder, entities []*Entity, model *Model) {
	published := make(map[string]bool, len(entities))
	for _, entity := range entities {
		published[entity.ID] = true
	}
	children := make(map[string][]*Entity, len(entities))
	for _, entity := range entities {
		parent := ""
		for _, candidate := range entity.Parents {
			if published[candidate] {
				parent = candidate
				break
			}
		}
		children[parent] = append(children[parent], entity)
	}
	var writeChildren func(string, int)
	writeChildren = func(parent string, depth int) {
		for _, entity := range children[parent] {
			index.WriteString(strings.Repeat("  ", depth))
			writeLegacyIndexItem(index, entity)
			if targets := legacyTargets(entity, "uses"); len(targets) > 0 {
				fmt.Fprintf(index, " Uses: %s.", renderTargets(targets, model))
			}
			if deployment := entity.Deployment; deployment != nil {
				if entity.Stereotype != "" {
					fmt.Fprintf(index, " Node type: %s.", backlogText(entity.Stereotype))
				}
				if targets := legacyTargets(entity, "hosts"); len(targets) > 0 {
					fmt.Fprintf(index, " Hosts: %s.", renderTargets(targets, model))
				}
				for _, connection := range deployment.Connections {
					fmt.Fprintf(index, " Connects to: %s.", renderDeploymentConnection(connection, model))
				}
			}
			index.WriteByte('\n')
			writeChildren(entity.ID, depth+1)
		}
	}
	writeChildren("", 0)
}

func writeConceptGroups(index *strings.Builder, concepts []*Entity, model *Model) {
	groups := make(map[string][]*Entity)
	var categories []string
	for _, concept := range concepts {
		category := concept.Category
		if category == "" {
			category = "Uncategorized"
		}
		if len(groups[category]) == 0 {
			categories = append(categories, category)
		}
		groups[category] = append(groups[category], concept)
	}
	sort.Strings(categories)
	for _, category := range categories {
		fmt.Fprintf(index, "## %s\n\n", backlogText(category))
		for _, concept := range groups[category] {
			writeLegacyIndexItem(index, concept)
			switch {
			case concept.AppliesToWholeSystem:
				index.WriteString(" Applies to: Whole system.")
			default:
				targets := legacyTargets(concept, "applies-to")
				if len(targets) > 0 {
					fmt.Fprintf(index, " Applies to: %s.", renderTargets(targets, model))
				}
			}
			index.WriteByte('\n')
		}
		index.WriteByte('\n')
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

// renderGoalIndex keeps the per-goal fragments of the reviewed legacy page, so
// existing deep links into the goal tree still land on their goal.
func renderGoalIndex(goals []*Entity, legacyFragments map[string]bool) []byte {
	var body strings.Builder
	body.WriteString("# Robotelos goals\n\n")
	children := make(map[string][]*Entity)
	var roots []*Entity
	public := make(map[string]bool, len(goals))
	for _, goal := range goals {
		public[goal.ID] = true
	}
	for _, goal := range goals {
		if len(goal.Parents) == 0 || !public[goal.Parents[0]] {
			roots = append(roots, goal)
		} else {
			children[goal.Parents[0]] = append(children[goal.Parents[0]], goal)
		}
	}
	var writeTree func(*Entity, int)
	writeTree = func(entity *Entity, depth int) {
		body.WriteString(strings.Repeat("  ", depth))
		body.WriteString("- ")
		for _, fragment := range []string{entity.ID, slug(entity)} {
			if legacyFragments[fragment] {
				fmt.Fprintf(&body, "{{< anchor %q >}}", fragment)
			}
		}
		body.WriteString("[")
		body.WriteString(entity.ID)
		body.WriteString("](")
		body.WriteString(entityURL(entity))
		body.WriteString(") — ")
		body.WriteString(entity.Title)
		if len(entity.Parents) > 0 && !public[entity.Parents[0]] {
			body.WriteString(" (parent relationship omitted because the parent is not published)")
		}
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
	if entity.Category != "" {
		metadata["category"] = entity.Category
	}
	if entity.DesignState != "" {
		metadata["state"] = entity.DesignState
	}
	if entity.CodeLocation != "" {
		metadata["location"] = entity.CodeLocation
	}
	if deployment := entity.Deployment; deployment != nil && deployment.Technology != "" {
		metadata["technology"] = deployment.Technology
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
	redactions := make([]string, 0, 3)
	if setPublicRelationMetadata(metadata, "parent", entity.ParentState, entity.Parents, model) {
		redactions = append(redactions, "parent")
	}
	if entity.Type == "functional-requirement" {
		if setPublicRelationMetadata(metadata, "goal", entity.GoalState, entity.Goals, model) {
			redactions = append(redactions, "goal")
		}
	}
	if entity.SourcesState != RelationAbsent {
		if setPublicRelationMetadata(metadata, "sources", entity.SourcesState, entity.Sources, model) {
			redactions = append(redactions, "sources")
		}
	}
	if len(redactions) > 0 {
		metadata["publication-redactions"] = redactions
	}
	var content strings.Builder
	if entity.legacyPublicRoute != "" {
		statusLabel := "Specification status"
		switch entity.Type {
		case "decision-record":
			statusLabel = "Imported record status"
		case "issue":
			statusLabel = "Imported status"
			content.WriteString("Historical capture from Robotelos-arc. See [Robotelos issues](https://github.com/robotelos/robotelos/issues) for the current backlog.\n\n")
		}
		fmt.Fprintf(&content, "**%s:** %s\n\n", statusLabel, specificationStatus(entity))
		if entity.Category != "" {
			fmt.Fprintf(&content, "**Category:** %s\n\n", backlogText(entity.Category))
		}
		if entity.DesignState != "" {
			label := "Architecture state"
			if entity.Type == "solution-strategy" {
				label = "Strategy state"
			}
			fmt.Fprintf(&content, "**%s:** %s\n\n", label, backlogText(entity.DesignState))
		}
		if entity.CodeLocation != "" {
			fmt.Fprintf(&content, "**Implementation location:** %s\n\n", inlineCode(entity.CodeLocation))
		}
		if deployment := entity.Deployment; deployment != nil {
			if entity.Stereotype != "" {
				fmt.Fprintf(&content, "**Node type:** %s\n\n", backlogText(entity.Stereotype))
			}
			if deployment.Technology != "" {
				fmt.Fprintf(&content, "**Technology:** %s\n\n", backlogText(deployment.Technology))
			}
		}
		if quality := entity.Quality; quality != nil && quality.Testable != nil {
			fmt.Fprintf(&content, "**Marked testable in the specification:** %t\n\n", *quality.Testable)
		}
	}
	if entity.legacyPublicRoute != "" && entity.Terminology != nil {
		writeDomainTermFields(&content, entity.Terminology)
	}
	if entity.legacyPublicRoute != "" {
		if entity.Stakeholder != nil {
			writeStakeholderDetails(&content, entity.Stakeholder)
		}
		if entity.ExternalInterface != nil {
			writeInterfaceDetails(&content, entity.ExternalInterface)
		}
	}
	if entity.legacyPublicRoute != "" && entity.Roadmap != nil {
		writeRoadmapDetails(&content, entity.Roadmap, model)
	}
	if entity.Type == "decision-record" {
		writeDecisionReference(&content, model.adrReferences[entity.ID])
	} else {
		body := strings.TrimSpace(string(escapeMarkdownPlaceholders([]byte(rewriteWikiLinks(entity, model)))))
		if body != "" {
			content.WriteString(body)
			content.WriteString("\n\n")
		}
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
	if entity.legacyPublicRoute != "" {
		writeLegacyRelations(&content, entity, model)
	}
	if entity.SourcesState != RelationAbsent {
		sourcesVisible := make([]string, 0, len(entity.Sources))
		sources := make([]string, 0, len(entity.Sources))
		for _, source := range entity.Sources {
			label := source
			if target, ok := model.Entities[source]; ok {
				if target.LocalAuthoring {
					continue
				}
				if strings.HasPrefix(target.Path, "raw/sources/") {
					label = strings.TrimSuffix(target.Path, filepath.Ext(target.Path))
				} else if target.publicRouteReviewed && target.legacyPublicRoute == "" {
					continue
				}
			}
			sourcesVisible = append(sourcesVisible, source)
			sources = append(sources, inlineCode(label))
		}
		if len(sources) > 0 {
			content.WriteString("**Sources:** ")
			content.WriteString(strings.Join(sources, ", "))
			content.WriteString("\n\n")
		} else if len(entity.Sources) > 0 && len(sourcesVisible) == 0 {
			content.WriteString("**Sources:** unpublished source\n\n")
		}
	}
	if entity.legacyPublicRoute != "" {
		writeArchitectureInteractions(&content, entity, model)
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

func canonicalDecisionStatus(reference adrReference) string {
	switch {
	case reference.file == "":
		return "Canonical ADR reference unavailable."
	case reference.status == "":
		return "Canonical ADR status unspecified."
	default:
		return "Canonical ADR status: " + backlogText(reference.status)
	}
}

func canonicalADRLabel(reference adrReference) string {
	if reference.number == "" {
		return ""
	}
	label := "ADR " + reference.number
	if reference.file != "" {
		return "[" + label + "](" + canonicalADRURL + reference.file + ")"
	}
	return label
}

func writeDecisionReference(output *strings.Builder, reference adrReference) {
	if label := canonicalADRLabel(reference); label != "" {
		fmt.Fprintf(output, "**ADR reference:** %s\n\n", label)
	}
	if reference.status != "" {
		fmt.Fprintf(output, "**Canonical ADR status:** %s\n\n", backlogText(reference.status))
	} else {
		fmt.Fprintf(output, "%s\n\n", canonicalDecisionStatus(reference))
	}
}

func writeLegacyRelations(output *strings.Builder, entity *Entity, model *Model) {
	if entity.AppliesToWholeSystem {
		output.WriteString("**Applies to:** Whole system.\n\n")
	}
	if entity.Type == "building-block" {
		var children []string
		for _, backlink := range model.Backlinks[entity.ID] {
			child := model.Entities[backlink.FromID]
			if backlink.Kind == "parent" && child != nil && child.Type == "building-block" && child.legacyPublicRoute != "" {
				children = append(children, child.ID)
			}
		}
		if len(children) > 0 {
			fmt.Fprintf(output, "**Child building blocks:** %s\n\n", renderTargets(children, model))
		}
	}
	for _, field := range []struct{ relation, label string }{
		{"related", "Related specifications"},
		{"drivers", "Drivers"},
		{"uses", "Uses"},
		{"applies-to", "Applies to"},
		{"hosts", "Hosts"},
		{"realizes", "Realizes"},
		{"shaped-by", "Decisions"},
		{"amends", "Amends"},
		{"superseded-by", "Superseded by"},
	} {
		targets := legacyTargets(entity, field.relation)
		if len(targets) > 0 {
			fmt.Fprintf(output, "**%s:** %s\n\n", field.label, renderTargets(targets, model))
		}
	}
}

func writeArchitectureInteractions(output *strings.Builder, entity *Entity, model *Model) {
	switch entity.Type {
	case "building-block":
		writeWhiteBoxDiagram(output, "White box", entity.ID, model)
	case "context":
		writeContextDiagram(output, entity, model)
	}
	if len(entity.RuntimeSteps) > 0 {
		writeSequenceDiagram(output, entity.RuntimeSteps, model)
		output.WriteString("## Runtime steps\n\n")
		for index, step := range entity.RuntimeSteps {
			fmt.Fprintf(output, "%d. %s → %s — %s", index+1,
				renderArchitectureEndpoint(step.From, model), renderArchitectureEndpoint(step.To, model), backlogText(step.Message))
			if step.Note != "" {
				fmt.Fprintf(output, " (%s)", backlogText(step.Note))
			}
			output.WriteByte('\n')
		}
		output.WriteByte('\n')
	}
	if deployment := entity.Deployment; deployment != nil && len(deployment.Connections) > 0 {
		output.WriteString("## Connections\n\n")
		for _, connection := range deployment.Connections {
			fmt.Fprintf(output, "- %s\n", renderDeploymentConnection(connection, model))
		}
		output.WriteByte('\n')
	}
}

func renderDeploymentConnection(connection DeploymentConnection, model *Model) string {
	var output strings.Builder
	output.WriteString(renderArchitectureEndpoint(connection.To, model))
	if connection.Protocol != "" {
		fmt.Fprintf(&output, " — %s", backlogText(connection.Protocol))
	}
	if connection.Note != "" {
		fmt.Fprintf(&output, " (%s)", backlogText(connection.Note))
	}
	return output.String()
}

func renderArchitectureEndpoint(value string, model *Model) string {
	source := []byte(strings.TrimSpace(value))
	links := parseWikiLinkText(source, 0, len(source))
	if len(links) != 1 {
		return backlogText(value)
	}
	link := links[0]
	id, exists := model.aliases[link.Target]
	if !exists {
		return backlogText(value)
	}
	label := id
	if link.Label != "" {
		label = backlogText(link.Label)
	}
	target := model.Entities[id]
	if target == nil {
		return label
	}
	if entityURL(target) == "" {
		if target.LocalAuthoring || target.publicRouteReviewed {
			return "unpublished target"
		}
		return label
	}
	destination := entityURL(target)
	if link.Fragment != "" {
		destination += "#" + url.PathEscape(link.Fragment)
	}
	return "[" + label + "](" + destination + ")"
}

func legacyTargets(entity *Entity, relation string) []string {
	var targets []string
	for _, edge := range entity.TypedEdges {
		if edge.Relation == relation {
			targets = append(targets, edge.TargetID)
		}
	}
	return targets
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
		case ok && target != nil && !target.LocalAuthoring && strings.HasPrefix(target.Path, "raw/sources/"):
			// Raw evidence is deliberately not published as a Hugo page. Keep its
			// canonical repository path visible without creating a public route.
			output.WriteString(escapeMarkdown(label))
			output.WriteString(" (source: ")
			output.WriteString(inlineCode(link.Target))
			output.WriteByte(')')
		case ok && target != nil && (target.LocalAuthoring || target.publicRouteReviewed && target.legacyPublicRoute == "") && model.adrReferences[targetID].file != "":
			output.WriteString(canonicalADRLabel(model.adrReferences[targetID]))
		case ok && target != nil && (target.LocalAuthoring || target.publicRouteReviewed && target.legacyPublicRoute == ""):
			output.WriteString("unpublished target")
		case ok && model.adrReferences[targetID].file != "":
			reference := model.adrReferences[targetID]
			fmt.Fprintf(&output, "[%s](%s%s)", escapeMarkdown(label), canonicalADRURL, reference.file)
		case ok && target != nil && entityURL(target) == "":
			if target.LocalAuthoring || target.publicRouteReviewed {
				output.WriteString("unpublished target")
			} else {
				output.WriteString(escapeMarkdown(label))
				output.WriteString(" (unpublished target: ")
				output.WriteString(inlineCode(link.Target))
				output.WriteByte(')')
			}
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
		if entity, ok := model.Entities[id]; ok && (entity.LocalAuthoring || entity.publicRouteReviewed && entity.legacyPublicRoute == "") {
			if reference := model.adrReferences[id]; reference.file != "" {
				rendered = append(rendered, canonicalADRLabel(reference))
			} else {
				rendered = append(rendered, "unpublished record")
			}
			continue
		}
		if reference := model.adrReferences[id]; reference.file != "" {
			link := "[" + id + "](" + canonicalADRURL + reference.file + ")"
			if reference.status != "" {
				link += " (" + backlogText(reference.status) + ")"
			}
			rendered = append(rendered, link)
		} else if entity, ok := model.Entities[id]; ok {
			if route := entityURL(entity); route != "" {
				rendered = append(rendered, "["+id+"]("+route+")")
			} else if entity.LocalAuthoring || entity.publicRouteReviewed {
				rendered = append(rendered, "unpublished record")
			} else {
				rendered = append(rendered, escapeMarkdown(id))
			}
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

func setPublicRelationMetadata(metadata map[string]any, key string, state RelationState, ids []string, model *Model) bool {
	if state != RelationLinked {
		setRelationMetadata(metadata, key, state, ids)
		return false
	}
	visible := publicRelationTargets(ids, model)
	if len(visible) == len(ids) {
		metadata[key] = visible
		return false
	}
	if len(visible) > 0 {
		metadata[key] = visible
	}
	return true
}

func publicRelationTargets(ids []string, model *Model) []string {
	public := make([]string, 0, len(ids))
	for _, id := range ids {
		entity, exists := model.Entities[id]
		if exists && (entity.LocalAuthoring || !strings.HasPrefix(entity.Path, "raw/sources/") && entity.publicRouteReviewed && entityURL(entity) == "") {
			continue
		}
		public = append(public, id)
	}
	return public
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
	if entity.LocalAuthoring {
		return ""
	}
	if entity.publicRouteReviewed {
		return entity.legacyPublicRoute
	}
	if entity.legacyPublicRoute != "" {
		return entity.legacyPublicRoute
	}
	switch entity.Type {
	case "goal":
		return "/page/goals/" + urlPath(slug(entity)) + "/"
	case "functional-requirement":
		return "/functional-requirements/" + urlPath(slug(entity)) + "/"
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
