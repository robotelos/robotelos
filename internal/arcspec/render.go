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
	"regexp"
	"slices"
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
		var route string
		switch entity.Type {
		case "goal":
			route = "/page/goals/" + urlPath(slug(entity)) + "/"
		case "functional-requirement":
			route = "/functional-requirements/" + urlPath(slug(entity)) + "/"
		}
		model.publish(entity, route, goalAndRequirementSections[entity.Type])
	}
	for _, projection := range &legacyProjections {
		for _, entity := range sortedEntities(model, projection.entityType) {
			if !strings.HasPrefix(entity.Path, "wiki/"+projection.folder+"/") {
				continue
			}
			section := "/req42/scope/" // context and external interfaces have no index of their own
			if projection.indexPath != "" {
				section = "/" + strings.TrimSuffix(projection.indexPath, "_index.md")
			}
			model.publish(entity, "/page/"+projection.folder+"/"+urlPath(slug(entity))+"/", section)
		}
	}
	return nil
}

var goalAndRequirementSections = map[string]string{"goal": "/goals/", "functional-requirement": "/req42/functional-requirements/"}

// publish gives a page its route. A page of the former site keeps the route that the
// inventory names, and a page without one stays unpublished. A page written here is
// public like any other wiki page of a published section.
func (model *Model) publish(entity *Entity, route, section string) {
	if route == "" {
		return
	}
	if entity.LocalAuthoring && strings.HasPrefix(entity.Path, "wiki/") && model.legacyPublicRoutes[section] {
		entity.LocalAuthoring = false
		model.legacyPublicRoutes[route] = true
	}
	if model.legacyPublicRoutes[route] {
		entity.legacyPublicRoute = route
	}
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
	files["goals/_index.md"] = renderGoalIndex(goals, model)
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
		renderCommonsIndex(files, model)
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
	renderArchitectureIndex(files, model)
	renderOverview(files, model)
	for name, page := range files {
		files[name] = frameView(name, page, model)
	}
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

func renderArchitectureIndex(files map[string][]byte, model *Model) {
	var body strings.Builder
	for _, projection := range &legacyProjections {
		if projection.anchor == "" || len(files[projection.indexPath]) == 0 {
			continue
		}
		fmt.Fprintf(&body, "## %s: [%s](/%s/) {#%s}\n\n", strings.ToUpper(strings.TrimPrefix(projection.anchor, "tile-")), projection.title, path.Dir(projection.indexPath), projection.anchor)
		entities := publicEntitiesOfType(model, projection.entityType)
		body.WriteString(recordCount(entities, "pages") + "\n\n")
		writeIssueFlag(&body, entities, model)
		if section, found := sectionOfType(projection.entityType); found {
			body.WriteString(section.lead + "\n\n")
		}
	}
	for _, related := range []struct{ file, title, route, lead string }{
		{"decisions/_index.md", "Architecture decisions", "/decisions/", "Why the architecture is as it is."},
		{"domain-terms/_index.md", "Domain glossary", "/domain-terms/", "The terms that the architecture uses."},
		{"req42/scope/_index.md", "Scope and interfaces", "/req42/scope/", "The system boundary and its neighbours."},
		{"section/R5/_index.md", "Roadmap", "/section/R5/", "What is planned next."},
		{"metamodel/_index.md", "Systems42 metamodel", "/metamodel/", "The page types and relations of this specification."},
	} {
		if len(files[related.file]) > 0 {
			fmt.Fprintf(&body, "## [%s](%s)\n\n%s\n\n", related.title, related.route, related.lead)
		}
	}
	if body.Len() != 0 {
		files["arc42/_index.md"] = frontmatter(map[string]any{"title": "Architecture"}, body.String())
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
		writeDeploymentTable(&index, entities, model)
	case "crosscutting-concept":
		writeConceptGroups(&index, entities, model)
	case "decision-record":
		writeDecisionTable(&index, entities, model)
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
		writeEntityTable(&index, entities, []tableColumn{
			{"Kind", func(entity *Entity) string { return chip(entity.Kind) }},
			{"Category", func(entity *Entity) string { return chip(entity.Category) }},
			{"Severity", func(entity *Entity) string { return chip(entity.Severity) }},
		})
	case "runtime-scenario":
		writeEntityTable(&index, entities, []tableColumn{
			{"Steps", func(entity *Entity) string { return strconv.Itoa(len(entity.RuntimeSteps)) }},
			{"Realizes", func(entity *Entity) string { return targetLinks(legacyTargets(entity, "realizes"), model) }},
			stateColumn,
		})
	case "solution-strategy":
		writeEntityTable(&index, entities, []tableColumn{
			{"In short", func(entity *Entity) string { return renderedParagraph(entity, "In short", model) }},
			{"Drivers", func(entity *Entity) string { return targetLinks(legacyTargets(entity, "drivers"), model) }},
			stateColumn,
		})
	case "quality-requirement":
		writeEntityTable(&index, entities, []tableColumn{
			{"Measure", func(entity *Entity) string {
				return string(escapeMarkdownPlaceholders([]byte(bulletField(rewriteWikiLinks(entity, model), "Measure"))))
			}},
			{"Dimensions", func(entity *Entity) string {
				if entity.Quality == nil {
					return ""
				}
				return chips(entity.Quality.Dimensions)
			}},
			{"Priority", func(entity *Entity) string {
				if entity.Quality == nil {
					return ""
				}
				return chip(entity.Quality.Priority)
			}},
		})
	case "constraint":
		writeEntityTable(&index, entities, []tableColumn{
			{"Limit", func(entity *Entity) string { return renderedParagraph(entity, "Constraint", model) }},
			{"Category", func(entity *Entity) string { return chip(entity.Category) }},
		})
	default:
		writeEntityTable(&index, entities, nil)
	}
	metadata := map[string]any{"title": projection.title}
	if projection.entityType == "resource" {
		metadata["url"] = "/section/R4/"
	}
	files[projection.indexPath] = frontmatter(metadata, index.String())
}

type tableColumn struct {
	title string
	value func(*Entity) string
}

var stateColumn = tableColumn{"State", func(entity *Entity) string { return chip(entity.DesignState) }}

// writeEntityTable lists pages with their ID, title, more columns and status.
func writeEntityTable(output *strings.Builder, entities []*Entity, columns []tableColumn) {
	head := []string{"ID", "Title"}
	for _, column := range columns {
		head = append(head, column.title)
	}
	head = append(head, "Status")
	rows := make([][]string, 0, len(entities))
	for _, entity := range entities {
		row := []string{idLink(entity), titleLink(entity)}
		for _, column := range columns {
			row = append(row, column.value(entity))
		}
		rows = append(rows, append(row, statusChip(entity)))
	}
	writeTable(output, head, rows)
}

// writeDecisionTable lists the decisions with the state of their ADRs.
func writeDecisionTable(output *strings.Builder, entities []*Entity, model *Model) {
	output.WriteString("Each page is generated from the ADR in the repository. The column ADR status shows the state of the decision, the last column the review state of its entry in this specification.\n\n## Decision records {#decisions-table}\n\n")
	writeEntityTable(output, entities, []tableColumn{
		{"ADR", func(entity *Entity) string { return canonicalADRLabel(model.adrReferences[entity.ID]) }},
		{"ADR status", func(entity *Entity) string { return chip(shortADRStatus(model.adrReferences[entity.ID].status)) }},
		{"Drivers", func(entity *Entity) string { return targetLinks(legacyTargets(entity, "drivers"), model) }},
		{"Decided", func(entity *Entity) string { return backlogText(entity.Decided) }},
	})
}

// shortADRStatus returns the state at the start of an ADR status line. A mixed
// or qualified state stays visible as such.
func shortADRStatus(status string) string {
	if strings.Contains(status, ";") && strings.Contains(status, "Accepted") && strings.Contains(status, "Proposed") {
		if first, _, _ := strings.Cut(status, ","); len(first) < 40 {
			return "Mixed"
		}
	}
	end := strings.IndexAny(status, ",.(;:")
	if end >= 0 {
		status = status[:end]
	}
	words := strings.Fields(status)
	return strings.Join(words[:min(len(words), 4)], " ")
}

func writeDeploymentTable(output *strings.Builder, entities []*Entity, model *Model) {
	writeEntityTable(output, entities, []tableColumn{
		{"Kind", func(entity *Entity) string { return chip(entity.Stereotype) }},
		{"Hosts", func(entity *Entity) string { return targetLinks(legacyTargets(entity, "hosts"), model) }},
		{"Connects to", func(entity *Entity) string {
			if entity.Deployment == nil || len(entity.Deployment.Connections) == 0 {
				return "—"
			}
			var connections []string
			for _, connection := range entity.Deployment.Connections {
				connections = append(connections, renderDeploymentConnection(connection, model))
			}
			return strings.Join(connections, "; ")
		}},
		stateColumn,
	})
}

func writeListItem(index *strings.Builder, entity *Entity) {
	fmt.Fprintf(index, "- %s %s %s", idLink(entity), titleLink(entity), statusChip(entity))
	if state := chip(entity.DesignState); state != "" {
		index.WriteString(" " + state)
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
			writeListItem(index, entity)
			if targets := legacyTargets(entity, "uses"); len(targets) > 0 {
				fmt.Fprintf(index, " Uses: %s.", renderTargets(targets, model))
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
		fmt.Fprintf(index, "## %s\n\n", backlogText(categoryTitle(category)))
		for _, concept := range groups[category] {
			writeListItem(index, concept)
			switch {
			case concept.AppliesToWholeSystem:
				index.WriteString(" Applies to: whole system.")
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

var categoryTitles = map[string]string{
	"user-experience": "User experience", "safety-security": "Safety and security",
	"patterns": "Architecture and design patterns", "under-the-hood": "Under the hood",
	"development": "Development", "operations": "Operations",
}

func categoryTitle(category string) string {
	if title := categoryTitles[category]; title != "" {
		return title
	}
	return category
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

// renderGoalIndex shows the vision and each goal with its text. It keeps the
// per-goal fragments of the reviewed legacy page, so existing deep links into
// the goal tree still land on their goal.
func renderGoalIndex(goals []*Entity, model *Model) []byte {
	var body strings.Builder
	public := make(map[string]bool, len(goals))
	for _, goal := range goals {
		public[goal.ID] = true
	}
	servedBy := make(map[string][]string)
	for _, requirement := range publicEntitiesOfType(model, "functional-requirement") {
		for _, goal := range requirement.Goals {
			if requirement.Level != "story" {
				servedBy[goal] = append(servedBy[goal], requirement.ID)
			}
		}
	}
	body.WriteString("## All goals\n\n")
	writeEntityTable(&body, goals, []tableColumn{
		{"Kind", func(goal *Entity) string { return chip(goal.Stereotype) }},
		{"Served by", func(goal *Entity) string { return targetLinks(servedBy[goal.ID], model) }},
	})
	for _, goal := range goals {
		body.WriteString("## ")
		for _, fragment := range []string{goal.ID, slug(goal)} {
			if model.legacyGoalFragments[fragment] {
				fmt.Fprintf(&body, "{{< anchor %q >}}", fragment)
			}
		}
		fmt.Fprintf(&body, "%s %s\n\n", idLink(goal), backlogText(goal.Title))
		if len(goal.Parents) > 0 && !public[goal.Parents[0]] {
			body.WriteString("The parent relationship is omitted because the parent is not published.\n\n")
		}
		text, _ := bodyAndFormat(entityBody(goal, model), goal.Title)
		if text != "" {
			body.WriteString(headingLine.ReplaceAllString(text, "**$1**") + "\n\n")
		}
	}
	return frontmatter(map[string]any{"title": "Vision & Goals", "description": "Robotelos goals and their hierarchy."}, body.String())
}

// headingLine matches a heading. The goal index shows the text of all goals on
// one page, where their headings would repeat.
var headingLine = regexp.MustCompile(`(?m)^#{1,6} (.+)$`)

func entityBody(entity *Entity, model *Model) string {
	return strings.TrimSpace(string(escapeMarkdownPlaceholders([]byte(rewriteWikiLinks(entity, model)))))
}

func renderTraceability(requirements []*Entity, model *Model) []byte {
	var body strings.Builder
	writeEpicCards(&body, requirements, model)
	writeGoalDiagram(&body, requirements, model)
	body.WriteString("## All requirements\n\n")
	writeEntityTable(&body, requirements, []tableColumn{
		{"Level", func(entity *Entity) string { return chip(entity.Level) }},
		{"Goals served", func(entity *Entity) string {
			if entity.GoalState == RelationEmpty {
				return "Enabler"
			}
			return targetLinks(entity.Goals, model)
		}},
		{"Parent", func(entity *Entity) string { return targetLinks(entity.Parents, model) }},
		{"Priority", func(entity *Entity) string { return chip(entity.PlanningPriority) }},
		{"Delivery", func(entity *Entity) string { return chip(entity.Delivery) }},
	})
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
	frame := entityFrame(entity, model)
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
	if entity.Type == "issue" && entity.legacyPublicRoute != "" {
		fmt.Fprintf(&content, "Historical capture from Robotelos-arc. Imported status: %s. See [Robotelos issues](https://github.com/robotelos/robotelos/issues) for the current backlog.\n\n", specificationStatus(entity))
	}
	if facts := entityFacts(entity, model); facts != "" {
		content.WriteString("{{< arc-facts >}}\n" + facts + "{{< /arc-facts >}}\n\n")
	}
	if entity.legacyPublicRoute != "" {
		writePageIssues(&content, entity, model)
		writeEntityDiagrams(&content, entity, model)
		writeRuntimeChecks(&content, entity, model)
	}
	// The text of a decision is its ADR. Without the ADR there is none.
	if reference := model.adrReferences[entity.ID]; entity.Type != "decision-record" || reference.file != "" {
		body, format := bodyAndFormat(entityBody(entity, model), entity.Title)
		if entity.Type == "decision-record" {
			body = reference.page
		}
		frame.Format = format
		if body != "" {
			content.WriteString(body)
			content.WriteString("\n\n")
		}
	}
	if entity.legacyPublicRoute != "" {
		writeArchitectureInteractions(&content, entity, model)
		if entity.Type == "functional-requirement" {
			writeBreakdownDiagram(&content, entity, model)
		}
	}
	content.WriteString("## Relationships\n\n")
	if entity.Type == "functional-requirement" {
		if entity.GoalState == RelationLinked {
			content.WriteString("**Goals served:**\n\n" + targetList(entity.Goals, model) + "\n")
		} else {
			content.WriteString("**Goals served:** " + renderRelationState(entity.GoalState, entity.Goals, model) + "\n\n")
		}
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
	if len(entity.Parents) > 0 {
		content.WriteString("**Parent:**\n\n" + targetList(entity.Parents, model) + "\n")
	}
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
	writeBacklinks(&content, entity, model)
	metadata["layout"], metadata["arc"] = "architecture", frame
	metadata["linkTitle"] = entity.ID
	return frontmatter(metadata, content.String())
}

// entityFacts lists the fields of a page that its header does not show.
func entityFacts(entity *Entity, model *Model) string {
	if entity.legacyPublicRoute == "" {
		return ""
	}
	var facts strings.Builder
	if entity.Category != "" {
		fmt.Fprintf(&facts, "**Category:** %s\n\n", backlogText(entity.Category))
	}
	if entity.Severity != "" {
		fmt.Fprintf(&facts, "**Severity:** %s\n\n", backlogText(entity.Severity))
	}
	if entity.CodeLocation != "" {
		fmt.Fprintf(&facts, "**Implementation location:** %s\n\n", inlineCode(entity.CodeLocation))
	}
	if deployment := entity.Deployment; deployment != nil {
		if entity.Stereotype != "" {
			fmt.Fprintf(&facts, "**Node type:** %s\n\n", backlogText(entity.Stereotype))
		}
		if deployment.Technology != "" {
			fmt.Fprintf(&facts, "**Technology:** %s\n\n", backlogText(deployment.Technology))
		}
	}
	if quality := entity.Quality; quality != nil {
		if len(quality.Dimensions) > 0 {
			fmt.Fprintf(&facts, "**Quality dimensions:** %s\n\n", backlogText(strings.Join(quality.Dimensions, ", ")))
		}
		if quality.Testable != nil {
			fmt.Fprintf(&facts, "**Marked testable in the specification:** %t\n\n", *quality.Testable)
		}
	}
	if entity.Terminology != nil {
		writeDomainTermFields(&facts, entity.Terminology)
	}
	if entity.Stakeholder != nil {
		writeStakeholderDetails(&facts, entity.Stakeholder)
	}
	if external := entity.ExternalInterface; external != nil {
		writeInterfaceDetails(&facts, external)
	}
	if entity.Roadmap != nil {
		writeRoadmapDetails(&facts, entity.Roadmap, model)
	}
	if entity.Type == "decision-record" {
		writeDecisionReference(&facts, model.adrReferences[entity.ID])
		if entity.Decided != "" {
			fmt.Fprintf(&facts, "**Decided:** %s\n\n", backlogText(entity.Decided))
		}
	}
	return facts.String()
}

// writeBacklinks names each page that links here once, with its relations.
func writeBacklinks(content *strings.Builder, entity *Entity, model *Model) {
	var order []*Entity
	relations := make(map[string][]string)
	for _, backlink := range model.Backlinks[entity.ID] {
		source, ok := model.Entities[backlink.FromID]
		if !ok || entityURL(source) == "" {
			continue
		}
		if relations[source.ID] == nil {
			order = append(order, source)
		}
		kind := backlink.Kind
		if kind == "body" {
			kind = "text"
		}
		if !slices.Contains(relations[source.ID], kind) {
			relations[source.ID] = append(relations[source.ID], kind)
		}
	}
	if len(order) == 0 {
		return
	}
	content.WriteString("## Referenced by\n\n")
	var rows [][]string
	for _, source := range order {
		rows = append(rows, []string{idLink(source), titleLink(source), backlogText(strings.Join(relations[source.ID], ", "))})
	}
	writeTable(content, []string{"ID", "Title", "Relation"}, rows)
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
		fmt.Fprintf(output, "**Canonical ADR status:** %s\n\n", backlogText(strings.ReplaceAll(reference.status, "**", "")))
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
			fmt.Fprintf(output, "**Child building blocks:**\n\n%s\n", targetList(children, model))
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
			fmt.Fprintf(output, "**%s:**\n\n%s\n", field.label, targetList(targets, model))
		}
	}
}

// writeEntityDiagrams draws a page before its text.
func writeEntityDiagrams(output *strings.Builder, entity *Entity, model *Model) {
	switch entity.Type {
	case "building-block":
		writeWhiteBoxDiagram(output, "White box", entity.ID, model)
	case "context":
		writeContextDiagram(output, entity, model)
	}
	if len(entity.RuntimeSteps) > 0 {
		writeSequenceDiagram(output, entity.RuntimeSteps, model)
	}
}

func writeArchitectureInteractions(output *strings.Builder, entity *Entity, model *Model) {
	if external := entity.ExternalInterface; external != nil && len(external.Flows) != 0 {
		output.WriteString("## Data flows\n\n")
		writeInterfaceFlows(output, external.Flows)
	}
	if len(entity.RuntimeSteps) > 0 {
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
			if published(target) && target.Title != "" {
				label = target.Title
			}
		}
		switch {
		case !ok && anchorRoute(link.Target, model) != "":
			fmt.Fprintf(&output, "[%s](%s)", escapeMarkdown(label), anchorRoute(link.Target, model))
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
		case ok && model.adrReferences[targetID].file != "" && !published(target):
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
		if reference := model.adrReferences[id]; reference.file != "" && !published(model.Entities[id]) {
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
