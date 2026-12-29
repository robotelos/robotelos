// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"cmp"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The generated Markdown holds the text of a page. The Hugo layout
// "architecture" adds the frame: navigation, breadcrumb, title and labels. It
// reads them from the front matter field "arc".

const overviewRoute = "/architecture/"

type viewCrumb struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

// viewFrame describes the frame of one generated page.
type viewFrame struct {
	Area     string      `yaml:"area,omitempty"`
	Page     string      `yaml:"page"`
	Code     string      `yaml:"code,omitempty"`
	Count    int         `yaml:"count,omitempty"`
	Lead     string      `yaml:"lead,omitempty"`
	OwnTitle bool        `yaml:"own-title,omitempty"`
	Kind     string      `yaml:"kind,omitempty"`
	Labels   []string    `yaml:"labels,omitempty"`
	Format   string      `yaml:"format,omitempty"`
	Created  string      `yaml:"created,omitempty"`
	Updated  string      `yaml:"updated,omitempty"`
	Crumbs   []viewCrumb `yaml:"crumbs,omitempty"`
}

// The kinds of a generated page. A hub shows its sections as cards.
const (
	pageHub    = "hub"
	pageIndex  = "index"
	pageEntity = "entity"
)

type viewSection struct {
	file, route, area, code, title, entityType, lead, parent string
}

var viewSections = [...]viewSection{
	{file: "architecture/_index.md", route: overviewRoute, title: "Architecture and requirements", lead: "What Robotelos should do, how it is built, and why. Every page comes from the specification in the repository."},
	{file: "req42/_index.md", route: "/req42/", area: "requirements", title: "Requirements", lead: "Goals, needs and plans."},
	{file: "arc42/_index.md", route: "/arc42/", area: "architecture", title: "Architecture", lead: "Structure, interfaces and views."},
	{file: "commons/_index.md", route: "/commons/", area: "commons", title: "Commons", lead: "Sections that requirements and architecture share."},
	{file: "goals/_index.md", route: "/goals/", area: "requirements", code: "R1", title: "Vision & Goals", entityType: "goal", lead: "The vision and the goals that serve it.", parent: "/req42/"},
	{file: "req42/functional-requirements/_index.md", route: "/req42/functional-requirements/", area: "requirements", code: "R2", title: "Functional Requirements", entityType: "functional-requirement", lead: "Epics, features and stories, and the goals that they serve.", parent: "/req42/"},
	{file: "req42/models/_index.md", route: "/req42/models/", area: "requirements", code: "R3", title: "Supporting Models", parent: "/req42/"},
	{file: "entity-diagram/_index.md", route: "/entity-diagram/", area: "requirements", title: "Entity diagram", lead: "A class diagram of the structured domain terms.", parent: "/req42/models/"},
	{file: "section/R4/_index.md", route: "/section/R4/", area: "requirements", code: "R4", title: "Resources & Team(s)", entityType: "resource", parent: "/req42/"},
	{file: "section/R5/_index.md", route: "/section/R5/", area: "requirements", code: "R5", title: "Roadmap", entityType: "roadmap-entry", lead: "Planned deliverables, their timing and who is responsible.", parent: "/req42/"},
	{file: "req42/story-map-by-release/_index.md", route: "/req42/story-map-by-release/", area: "requirements", title: "Story map by release", parent: "/section/R5/"},
	{file: "req42/backlog-ranking/_index.md", route: "/req42/backlog-ranking/", area: "requirements", title: "Backlog ranking", parent: "/section/R5/"},
	{file: "arc42/strategy/_index.md", route: "/arc42/strategy/", area: "architecture", code: "A1", title: "Solution Strategy", entityType: "solution-strategy", lead: "The fundamental decisions and why they fit together (arc42 section 4).", parent: "/arc42/"},
	{file: "arc42/building-blocks/_index.md", route: "/arc42/building-blocks/", area: "architecture", code: "A2", title: "Building Block View", entityType: "building-block", lead: "The static decomposition of Robotelos into building blocks (arc42 section 5).", parent: "/arc42/"},
	{file: "arc42/deployment/_index.md", route: "/arc42/deployment/", area: "architecture", code: "A3", title: "Deployment View", entityType: "deployment-node", lead: "The technical infrastructure and which building blocks run where (arc42 section 7).", parent: "/arc42/"},
	{file: "arc42/runtime/_index.md", route: "/arc42/runtime/", area: "architecture", code: "A4", title: "Runtime View", entityType: "runtime-scenario", lead: "Concrete flows through the system (arc42 section 6). Each scenario has a sequence diagram on its own page.", parent: "/arc42/"},
	{file: "arc42/concepts/_index.md", route: "/arc42/concepts/", area: "architecture", code: "A5", title: "Crosscutting Concepts", entityType: "crosscutting-concept", lead: "Practices, patterns and rules that several building blocks or nodes follow (arc42 section 8).", parent: "/arc42/"},
	{file: "req42/scope/_index.md", route: "/req42/scope/", area: "commons", code: "C1", title: "Scope & Context", entityType: "external-interface", lead: "The system boundary, the neighbours of Robotelos and the data that they exchange.", parent: "/commons/"},
	{file: "req42/quality/_index.md", route: "/req42/quality/", area: "commons", code: "C2", title: "Quality Requirements", entityType: "quality-requirement", lead: "Quality scenarios with a measure. The page of each requirement holds the whole scenario.", parent: "/commons/"},
	{file: "req42/constraints/_index.md", route: "/req42/constraints/", area: "commons", code: "C3", title: "Constraints", entityType: "constraint", lead: "Limits on the solution.", parent: "/commons/"},
	{file: "stakeholders/_index.md", route: "/stakeholders/", area: "commons", code: "C4", title: "Stakeholders", entityType: "stakeholder", lead: "The people and roles with a stake in Robotelos.", parent: "/commons/"},
	{file: "domain-terms/_index.md", route: "/domain-terms/", area: "commons", code: "C5", title: "Domain Terms", entityType: "domain-term", lead: "The language of Robotelos, with one meaning for each term.", parent: "/commons/"},
	{file: "graph/domain-terms/_index.md", route: "/graph/domain-terms/", area: "commons", title: "Term network", lead: "How the domain terms relate to each other.", parent: "/domain-terms/"},
	{file: "decisions/_index.md", route: "/decisions/", area: "commons", code: "C6", title: "Decisions", entityType: "decision-record", lead: "Decision records and the state of the ADRs that they mirror.", parent: "/commons/"},
	{file: "issues/_index.md", route: "/issues/", area: "commons", code: "C7", title: "Risks & Assumptions", entityType: "issue", lead: "Open questions, contradictions and gaps in the specification.", parent: "/commons/"},
	{file: "metamodel/_index.md", route: "/metamodel/", title: "Metamodel"},
	{file: "product/backlog.md", route: backlogRoute, area: "backlog", title: "Product backlog", lead: "The GitHub issues of Robotelos, and the goals and requirements that they name."},
}

func viewSectionBy(match func(viewSection) bool) (viewSection, bool) {
	index := slices.IndexFunc(viewSections[:], match)
	if index < 0 {
		return viewSection{}, false
	}
	return viewSections[index], true
}

// sectionOfType returns the index page that lists the pages of a type.
func sectionOfType(entityType string) (viewSection, bool) {
	if entityType == "context" {
		entityType = "external-interface"
	}
	return viewSectionBy(func(section viewSection) bool { return section.entityType == entityType && entityType != "" })
}

// viewCrumbs returns the pages above a route, from the overview down.
func viewCrumbs(route string, model *Model) []viewCrumb {
	var crumbs []viewCrumb
	for route != "" {
		section, found := viewSectionBy(func(section viewSection) bool { return section.route == route })
		if !found {
			break
		}
		if publicSection(section, model) {
			crumbs = append(crumbs, viewCrumb{Name: section.title, URL: section.route})
		}
		route = section.parent
	}
	if model.legacyPublicRoutes["/req42/"] {
		crumbs = append(crumbs, viewCrumb{Name: "Overview", URL: overviewRoute})
	}
	slices.Reverse(crumbs)
	return crumbs
}

func publicSection(section viewSection, model *Model) bool {
	switch section.route {
	case "/goals/", "/req42/functional-requirements/":
		return true
	default:
		return model.legacyPublicRoutes[section.route]
	}
}

// frameView adds the layout and the frame to a generated index page.
func frameView(name string, page []byte, model *Model) []byte {
	section, found := viewSectionBy(func(section viewSection) bool { return section.file == name })
	if !found {
		return page
	}
	frame := viewFrame{Area: section.area, Page: pageIndex, Code: section.code, Lead: section.lead}
	switch section.route {
	case overviewRoute, "/req42/", "/arc42/", "/commons/":
		frame.Page = pageHub
	case "/metamodel/":
		frame.OwnTitle = true
	}
	if section.route != overviewRoute {
		frame.Crumbs = viewCrumbs(section.parent, model)
	}
	if section.entityType != "" {
		frame.Count = len(publicEntitiesOfType(model, section.entityType))
	}
	encoded := frontmatter(map[string]any{"layout": "architecture", "arc": frame}, "")
	encoded = bytes.TrimSuffix(encoded, []byte("---\n\n"))
	return append(encoded, bytes.TrimPrefix(page, []byte("---\n"))...)
}

// entityFrame describes the header of a detail page.
func entityFrame(entity *Entity, model *Model) viewFrame {
	frame := viewFrame{Page: pageEntity, Kind: strings.ReplaceAll(entity.Type, "-", " "), Created: entity.Created, Updated: entity.Updated}
	if entity.Type == "functional-requirement" && entity.Level != "" {
		frame.Kind = entity.Level
	}
	if section, found := sectionOfType(entity.Type); found {
		frame.Area = section.area
		frame.Crumbs = viewCrumbs(section.route, model)
	}
	for _, label := range []string{entity.Status, entity.DesignState, entity.PlanningPriority} {
		if label != "" {
			frame.Labels = append(frame.Labels, label)
		}
	}
	if entity.Quality != nil && entity.Quality.Priority != "" {
		frame.Labels = append(frame.Labels, entity.Quality.Priority)
	}
	return frame
}

var chipText = strings.NewReplacer(`"`, "", "`", "", `\`, "", "{", "", "}", "", "<", "", ">", "", "|", "")

// chip renders a short value as a label.
func chip(value string) string {
	value = strings.TrimSpace(chipText.Replace(strings.Join(strings.Fields(value), " ")))
	if value == "" {
		return ""
	}
	return `{{< arc-chip "` + value + `" >}}`
}

func chips(values []string) string {
	var output []string
	for _, value := range values {
		if label := chip(value); label != "" {
			output = append(output, label)
		}
	}
	return strings.Join(output, " ")
}

func statusChip(entity *Entity) string {
	return chip(cmp.Or(entity.Status, "unspecified"))
}

// recordCount shows how many pages a section has and their status.
func recordCount(entities []*Entity, unit string) string {
	statuses := ""
	if len(entities) > 0 {
		statuses = chipText.Replace(specificationStatusCounts(entities))
	}
	return fmt.Sprintf("{{< arc-count %d %q %q >}}", len(entities), unit, statuses)
}

// writeTable writes a Markdown table. The cells hold Markdown.
func writeTable(output *strings.Builder, head []string, rows [][]string) {
	if len(rows) == 0 {
		return
	}
	writeRow := func(cells []string) {
		output.WriteByte('|')
		for _, cell := range cells {
			output.WriteString(" " + tableCell(cell) + " |")
		}
		output.WriteByte('\n')
	}
	writeRow(head)
	output.WriteString("|" + strings.Repeat(" --- |", len(head)) + "\n")
	for _, row := range rows {
		writeRow(row)
	}
	output.WriteByte('\n')
}

var unescapedPipe = regexp.MustCompile(`(^|[^\\])\|`)

func tableCell(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	return unescapedPipe.ReplaceAllString(value, `$1\|`)
}

func idLink(entity *Entity) string {
	return "[" + entity.ID + "](" + entityURL(entity) + ")"
}

func titleLink(entity *Entity) string {
	return "[" + backlogText(strings.ReplaceAll(entity.Title, "`", "")) + "](" + entityURL(entity) + ")"
}

// targetLinks renders the published targets of a relation as short links.
func targetLinks(ids []string, model *Model) string {
	if len(ids) == 0 {
		return "—"
	}
	return renderTargets(ids, model)
}

// targetList renders the targets of a relation with their titles.
func targetList(ids []string, model *Model) string {
	var output strings.Builder
	for _, id := range ids {
		output.WriteString("- " + renderTargets([]string{id}, model))
		if target := model.Entities[id]; target != nil && entityURL(target) != "" {
			output.WriteString(" " + backlogText(target.Title))
		}
		output.WriteByte('\n')
	}
	return output.String()
}

// publishedAnchors are the standards that the metamodel page describes.
var publishedAnchors = map[string]bool{
	"acceptance-criteria": true, "arc42": true, "invest": true, "madr": true, "moscow": true, "pam": true,
	"q42": true, "req42": true, "smart": true, "story-mapping": true, "user-story-format": true,
}

// anchorRoute returns the description of a standard, or an empty string.
func anchorRoute(target string, model *Model) string {
	name := strings.ToLower(target)
	if !publishedAnchors[name] || !model.legacyPublicRoutes["/metamodel/"] {
		return ""
	}
	return "/metamodel/#anchor-" + name
}

var (
	followsBlock    = regexp.MustCompile(`(?m)^> follows (.*(?:\n>.*)*)\n?`)
	followsInline   = regexp.MustCompile(`[ \t]*(?:&gt;|>) follows \[[^\]]*\]\([^)]*\)(?: \([^)]*\))?`)
	followsMirror   = regexp.MustCompile(`(?s)^\. Mirrors robotelos .*$`)
	followsStandard = regexp.MustCompile(`^(?:\[[^\]]*\]\([^)]*\)|[^\s.(]+)(?: \([^)]*\))?`)
)

// bodyAndFormat removes the title, which the layout shows, and the line that
// names the standard of the page. It returns that standard.
func bodyAndFormat(body, title string) (string, string) {
	body = strings.TrimSpace(body)
	first, rest, _ := strings.Cut(body, "\n")
	if heading, ok := strings.CutPrefix(first, "# "); ok && strings.TrimSpace(heading) == title {
		body = strings.TrimSpace(rest)
	}
	format := ""
	if match := followsBlock.FindStringSubmatchIndex(body); len(match) > 3 && match[0] == 0 {
		text := strings.ReplaceAll(body[match[2]:match[3]], "\n>", " ")
		format = followsStandard.FindString(text)
		note := strings.TrimLeft(followsMirror.ReplaceAllString(text[len(format):], ""), ". ")
		body = strings.TrimSpace(note + "\n\n" + body[match[1]:])
	}
	return followsInline.ReplaceAllString(body, ""), format
}

// bulletField returns the text after a label such as "**Measure.**" in a list.
func bulletField(markdown, label string) string {
	marker := "- **" + label + ".**"
	for line := range strings.Lines(markdown) {
		if rest, found := strings.CutPrefix(strings.TrimSpace(line), marker); found {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

func renderedParagraph(entity *Entity, label string, model *Model) string {
	return string(escapeMarkdownPlaceholders([]byte(labeledParagraph(rewriteWikiLinks(entity, model), label))))
}

// renderOverview is the entry page of the specification.
func renderOverview(files map[string][]byte, model *Model) {
	if !model.legacyPublicRoutes["/req42/"] {
		return
	}
	var body strings.Builder
	for _, area := range []string{"/req42/", "/arc42/", "/commons/"} {
		hub, _ := viewSectionBy(func(section viewSection) bool { return section.route == area })
		if len(files[hub.file]) == 0 {
			continue
		}
		fmt.Fprintf(&body, "## [%s](%s)\n\n%s\n\n", hub.title, hub.route, hub.lead)
		var inArea []*Entity
		for _, section := range &viewSections {
			if section.parent == area && section.entityType != "issue" && section.entityType != "" {
				inArea = append(inArea, sectionEntities(section.entityType, model)...)
			}
		}
		writeIssueFlag(&body, inArea, model)
		for _, section := range &viewSections {
			if section.parent != area || section.code == "" || len(files[section.file]) == 0 || !publicSection(section, model) {
				continue
			}
			fmt.Fprintf(&body, "- %s [%s](%s)", section.code, section.title, section.route)
			if section.entityType != "" {
				fmt.Fprintf(&body, " %d", len(publicEntitiesOfType(model, section.entityType)))
			}
			body.WriteByte('\n')
		}
		body.WriteByte('\n')
	}
	var recent []*Entity
	for _, entity := range model.Entities {
		if published(entity) && entity.Updated != "" {
			recent = append(recent, entity)
		}
	}
	slices.SortFunc(recent, func(a, b *Entity) int {
		if a.Updated != b.Updated {
			return strings.Compare(b.Updated, a.Updated)
		}
		return strings.Compare(a.ID, b.ID)
	})
	var rows [][]string
	for _, entity := range recent[:min(len(recent), 10)] {
		rows = append(rows, []string{idLink(entity), titleLink(entity), entity.Updated, statusChip(entity)})
	}
	if len(rows) > 0 {
		body.WriteString("## Latest changes\n\n")
		writeTable(&body, []string{"ID", "Title", "Updated", "Status"}, rows)
	}
	files[path.Join("architecture", "_index.md")] = frontmatter(map[string]any{"title": "Architecture and requirements", "url": overviewRoute}, body.String())
}

// HideFolders stops Hugo from making an empty page for a folder that has no
// index page, such as /page/goals/. It leaves a folder alone that has an index
// page in siteContent, the hand-written content, because both are merged.
func HideFolders(files map[string][]byte, siteContent string) error {
	folders := make(map[string]bool)
	for name := range files {
		for folder := path.Dir(name); folder != "."; folder = path.Dir(folder) {
			folders[folder] = true
		}
	}
	for folder := range folders {
		index := path.Join(folder, "_index.md")
		if len(files[index]) != 0 {
			continue
		}
		written, err := filepath.Glob(filepath.Join(siteContent, filepath.FromSlash(folder), "_index*.md"))
		if err != nil {
			return fmt.Errorf("find the index page of %s: %w", folder, err)
		}
		if len(written) == 0 {
			files[index] = frontmatter(map[string]any{"title": path.Base(folder), "build": map[string]string{"render": "never", "list": "never"}}, "")
		}
	}
	return nil
}
