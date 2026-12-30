// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

const (
	backlogRoute         = "/product/backlog/"
	verificationNotKnown = "Verification unavailable"
)

// backlogTree is the hierarchy of one snapshot. The snapshot reader has
// rejected cycles, so every issue is a root or below one.
type backlogTree struct {
	repository string
	model      *Model
	roots      []SnapshotIssue
	children   map[int][]SnapshotIssue
	edges      map[int][]TraceEdge
}

func newBacklogTree(model *Model, snapshot IssueSnapshot) backlogTree {
	tree := backlogTree{
		repository: snapshot.Repository, model: model,
		children: make(map[int][]SnapshotIssue), edges: make(map[int][]TraceEdge),
	}
	known := make(map[int]bool, len(snapshot.Issues))
	for _, issue := range snapshot.Issues {
		known[issue.Number] = true
	}
	for _, issue := range snapshot.Issues {
		if issue.ParentIssue != nil && known[*issue.ParentIssue] {
			tree.children[*issue.ParentIssue] = append(tree.children[*issue.ParentIssue], issue)
		} else {
			tree.roots = append(tree.roots, issue)
		}
	}
	for _, edge := range QueryIssueTrace(snapshot, TraceQuery{}) {
		tree.edges[edge.IssueNumber] = append(tree.edges[edge.IssueNumber], edge)
	}
	return tree
}

// RenderBacklogView projects a validated public snapshot into a Hugo page.
// The snapshot carries work state and trace edges, but no verification result.
func RenderBacklogView(model *Model, snapshot IssueSnapshot, stale bool) []byte {
	var body strings.Builder
	fmt.Fprintf(&body, "Snapshot for %s retrieved at %s.\n\n", backlogText(snapshot.Repository), backlogText(snapshot.RetrievedAt))
	writeSnapshotWarnings(&body, snapshot, stale)
	body.WriteString("The page lists the issues that members and contributors of the project opened. ")
	body.WriteString("An open or closed issue is a work state. It does not show that a requirement is fulfilled. ")
	fmt.Fprintf(&body, "%s in this issue snapshot: it holds no test results.\n\n", verificationNotKnown)
	if len(snapshot.Issues) == 0 {
		body.WriteString("No issues were available in this snapshot.\n")
		return frameView("product/backlog.md", frontmatter(map[string]any{"title": "Product backlog", "url": backlogRoute}, body.String()), model)
	}
	tree := newBacklogTree(model, snapshot)
	var epics, open, closed []SnapshotIssue
	for _, issue := range tree.roots {
		switch {
		case len(tree.children[issue.Number]) > 0 || issue.Trace != nil && issue.Trace.Kind == "epic":
			epics = append(epics, issue)
		case issue.State == "closed":
			closed = append(closed, issue)
		default:
			open = append(open, issue)
		}
	}
	for _, section := range []struct {
		title  string
		issues []SnapshotIssue
	}{
		{"Epics with their features and stories", epics},
		{"Other open issues", open},
		{"Other closed issues", closed},
	} {
		if len(section.issues) == 0 {
			continue
		}
		fmt.Fprintf(&body, "## %s\n\n", section.title)
		for _, issue := range section.issues {
			tree.writeIssue(&body, issue, 0)
		}
		body.WriteByte('\n')
	}
	tree.writeTraceability(&body, snapshot)
	return frameView("product/backlog.md", frontmatter(map[string]any{"title": "Product backlog", "url": backlogRoute}, body.String()), model)
}

// writeSnapshotWarnings keeps two gaps apart: issues that could not be read,
// and issues that were read but do not name their part of the architecture.
func writeSnapshotWarnings(body *strings.Builder, snapshot IssueSnapshot, stale bool) {
	if stale {
		body.WriteString("**Stale snapshot.** GitHub may show more recent work state.\n\n")
	}
	if snapshot.Completeness.Complete {
		return
	}
	untraced, invalid := 0, 0
	for _, issue := range snapshot.Issues {
		if issue.TraceError == nil {
			continue
		}
		if *issue.TraceError == "managed trace is missing" {
			untraced++
		} else {
			invalid++
		}
	}
	if len(snapshot.Completeness.Errors) == 0 || len(snapshot.Completeness.Errors) > untraced+invalid {
		body.WriteString("**Incomplete snapshot.** Some issues or relationships could not be retrieved.\n\n")
	}
	if untraced > 0 {
		fmt.Fprintf(body, "**Incomplete traceability.** %d of %d issues do not name the goals and requirements that they belong to.\n\n", untraced, len(snapshot.Issues))
	}
	if invalid > 0 {
		fmt.Fprintf(body, "**Invalid traceability.** %d of %d issues have a trace block that could not be read.\n\n", invalid, len(snapshot.Issues))
	}
}

func (tree backlogTree) writeIssue(body *strings.Builder, issue SnapshotIssue, depth int) {
	indent := strings.Repeat("  ", depth)
	fmt.Fprintf(body, "%s- %s %s — %s", indent, issueLink(issue.Number, issue.URL), backlogText(issue.Title), workState(issue.State, issue.StateSource))
	if issue.Trace != nil {
		fmt.Fprintf(body, ", %s", backlogText(issue.Trace.Kind))
	}
	body.WriteByte('\n')
	switch issue.ParentRelation {
	case "", "none", "native":
	case "fallback":
		fmt.Fprintf(body, "%s  - Parent named in the issue text, not in the GitHub hierarchy\n", indent)
	default:
		fmt.Fprintf(body, "%s  - Parent relation: %s\n", indent, backlogText(issue.ParentRelation))
	}
	if edges := tree.edges[issue.Number]; len(edges) > 0 {
		var targets []string
		for _, edge := range edges {
			targets = append(targets, tree.target(edge.SpecID))
		}
		fmt.Fprintf(body, "%s  - Belongs to: %s", indent, strings.Join(targets, ", "))
		if issue.TraceSource != "managed_block" {
			fmt.Fprintf(body, " (%s)", backlogText(strings.ReplaceAll(issue.TraceSource, "_", " ")))
		}
		body.WriteByte('\n')
	}
	for _, child := range tree.children[issue.Number] {
		tree.writeIssue(body, child, depth+1)
	}
}

// target links a published architecture page and never names an unpublished one.
func (tree backlogTree) target(id string) string {
	entity := tree.model.Entities[id]
	switch {
	case entity != nil && entityURL(entity) != "":
		return fmt.Sprintf("[%s](%s)", backlogText(id), entityURL(entity))
	case entity != nil && (entity.LocalAuthoring || entity.publicRouteReviewed):
		return "unpublished target"
	default:
		return backlogText(id)
	}
}

// writeTraceability follows goal, requirement, issue and acceptance scenario.
func (tree backlogTree) writeTraceability(body *strings.Builder, snapshot IssueSnapshot) {
	issuesByRequirement := make(map[string][]SnapshotIssue)
	for _, issue := range snapshot.Issues {
		if issue.Trace == nil {
			continue
		}
		for _, id := range issue.Trace.Trace.FunctionalRequirements {
			issuesByRequirement[id] = append(issuesByRequirement[id], issue)
		}
	}
	ids := make([]string, 0, len(issuesByRequirement))
	for id := range issuesByRequirement {
		if entity := tree.model.Entities[id]; entity != nil && entityURL(entity) != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	sort.Strings(ids)
	body.WriteString("## From goal to acceptance scenario\n\n")
	body.WriteString("| Goal | Requirement | Specification status | Issue | Work state | Acceptance scenarios | Test evidence |\n")
	body.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, id := range ids {
		entity := tree.model.Entities[id]
		var goals []string
		for _, goal := range entity.Goals {
			goals = append(goals, tree.target(goal))
		}
		for _, issue := range issuesByRequirement[id] {
			var scenarios []string
			for _, scenario := range issue.Trace.Trace.AcceptanceScenarios {
				scenarios = append(scenarios, backlogText(scenario))
			}
			fmt.Fprintf(body, "| %s | %s %s | %s | %s | %s | %s | %s |\n",
				orNone(goals), tree.target(id), backlogText(entity.Title), specificationStatus(entity),
				issueLink(issue.Number, issue.URL), workState(issue.State, issue.StateSource), orNone(scenarios), verificationNotKnown)
		}
	}
}

// AddBacklogLinks adds to each published architecture page the issues that
// name it. A page that no issue names stays as it is.
func AddBacklogLinks(views map[string][]byte, model *Model, snapshot IssueSnapshot) {
	issuesByEntity := make(map[string][]SnapshotIssue)
	issues := make(map[int]SnapshotIssue, len(snapshot.Issues))
	for _, issue := range snapshot.Issues {
		issues[issue.Number] = issue
	}
	for _, edge := range QueryIssueTrace(snapshot, TraceQuery{}) {
		issuesByEntity[edge.SpecID] = append(issuesByEntity[edge.SpecID], issues[edge.IssueNumber])
	}
	const requirementsIndex = "req42/functional-requirements/_index.md"
	if page, exists := views[requirementsIndex]; exists {
		views[requirementsIndex] = append(bytes.Clone(page), "\nThe [product backlog]("+backlogRoute+") shows the GitHub issues that name these requirements.\n"...)
	}
	for id, linked := range issuesByEntity {
		entity := model.Entities[id]
		if entity == nil {
			continue
		}
		file := strings.Trim(entityURL(entity), "/") + ".md"
		page, exists := views[file]
		if !exists {
			continue
		}
		var body strings.Builder
		body.WriteString("\n## GitHub issues\n\n")
		for _, issue := range linked {
			fmt.Fprintf(&body, "- %s %s — %s\n", issueLink(issue.Number, issue.URL), backlogText(issue.Title), workState(issue.State, issue.StateSource))
		}
		fmt.Fprintf(&body, "\nWork state from the [product backlog](%s), retrieved at %s. A closed issue does not show that this page is fulfilled.\n", backlogRoute, backlogText(snapshot.RetrievedAt))
		views[file] = append(bytes.Clone(page), body.String()...)
	}
}

func issueLink(number int, url string) string {
	return fmt.Sprintf("[#%d](%s)", number, url)
}

func workState(state, source string) string {
	label := backlogText(state)
	if source == "synthetic_fixture" {
		label += " (Synthetic fixture)"
	}
	return label
}

func orNone(values []string) string {
	if len(values) == 0 {
		return "None recorded"
	}
	return strings.Join(values, ", ")
}

var backlogTextEscaper = strings.NewReplacer(
	"&", "&amp;", "<", "&lt;", ">", "&gt;", "{", "&#123;", "}", "&#125;",
	"[", "&#91;", "]", "&#93;", "(", "&#40;", ")", "&#41;", "|", "&#124;",
	"`", "&#96;", "*", "&#42;", "_", "&#95;", "~", "&#126;", "\\", "&#92;",
	":", "&#58;", ".", "&#46;", "@", "&#64;",
)

func backlogText(value string) string {
	return backlogTextEscaper.Replace(strings.Join(strings.Fields(value), " "))
}
