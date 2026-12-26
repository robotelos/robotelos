// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"fmt"
	"strings"
)

// RenderBacklogView projects a validated public snapshot into a Hugo page.
// The snapshot carries work state and trace edges, but no verification result.
func RenderBacklogView(model *Model, snapshot IssueSnapshot, stale bool) []byte {
	var body strings.Builder
	fmt.Fprintf(&body, "Snapshot for %s retrieved at %s.\n\n", backlogText(snapshot.Repository), backlogText(snapshot.RetrievedAt))
	if stale {
		body.WriteString("**Stale snapshot.** GitHub may show more recent work state.\n\n")
	}
	if !snapshot.Completeness.Complete {
		body.WriteString("**Incomplete snapshot.** Some issues or relationships could not be retrieved.\n\n")
	}
	if len(snapshot.Issues) == 0 {
		body.WriteString("No issues were available in this snapshot.\n")
	}
	edgesByIssue := make(map[int][]TraceEdge, len(snapshot.Issues))
	for _, edge := range QueryIssueTrace(snapshot, TraceQuery{}) {
		edgesByIssue[edge.IssueNumber] = append(edgesByIssue[edge.IssueNumber], edge)
	}
	for _, issue := range snapshot.Issues {
		fmt.Fprintf(&body, "## [#%d](%s) %s\n\n", issue.Number, issue.URL, backlogText(issue.Title))
		fmt.Fprintf(&body, "- GitHub work state: %s", backlogText(issue.State))
		if issue.StateSource == "synthetic_fixture" {
			body.WriteString(" (Synthetic fixture)")
		}
		body.WriteByte('\n')
		if issue.Trace != nil {
			fmt.Fprintf(&body, "- Kind: %s\n", backlogText(issue.Trace.Kind))
		}
		if issue.ParentIssue != nil {
			fmt.Fprintf(&body, "- Parent: [#%d](https://github.com/%s/issues/%d) (%s)\n", *issue.ParentIssue, snapshot.Repository, *issue.ParentIssue, backlogText(issue.ParentRelation))
		} else if issue.ParentRelation != "none" {
			fmt.Fprintf(&body, "- Parent relation: %s\n", backlogText(issue.ParentRelation))
		}
		if issue.Trace != nil {
			fmt.Fprintf(&body, "- Trace source: %s\n", backlogText(strings.ReplaceAll(issue.TraceSource, "_", " ")))
		}
		for _, edge := range edgesByIssue[issue.Number] {
			entity := model.Entities[edge.SpecID]
			switch {
			case entity != nil && entityURL(entity) != "":
				fmt.Fprintf(&body, "- %s: [%s](%s)\n", edge.Field, backlogText(edge.SpecID), entityURL(entity))
			case entity != nil && (entity.LocalAuthoring || entity.publicRouteReviewed):
				fmt.Fprintf(&body, "- %s: unpublished target\n", edge.Field)
			default:
				fmt.Fprintf(&body, "- %s: %s\n", edge.Field, backlogText(edge.SpecID))
			}
		}
		body.WriteString("- Verification unavailable in this issue snapshot.\n\n")
	}
	return frontmatter(map[string]any{"title": "Product backlog", "url": "/product/backlog/"}, body.String())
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
