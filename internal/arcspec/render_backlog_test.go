// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

func TestBacklogTitleRendersAsPlainText(t *testing.T) {
	title := "See https://example.test/guide, www.example.test or docs@example.test"
	snapshot := IssueSnapshot{Issues: []SnapshotIssue{{Number: 1, URL: "https://github.com/acme/repo/issues/1", Title: title, State: "closed", StateSource: "live"}}}
	page := RenderBacklogView(&Model{}, snapshot, false)
	_, afterStart, _ := bytes.Cut(page, []byte("---\n"))
	_, source, _ := bytes.Cut(afterStart, []byte("\n---\n"))
	var output bytes.Buffer
	if err := goldmark.New(goldmark.WithExtensions(extension.Linkify)).Convert(source, &output); err != nil {
		t.Fatal(err)
	}
	rendered := output.String()
	if !strings.Contains(rendered, title) || strings.Count(rendered, "<a ") != 1 || !strings.Contains(rendered, `href="https://github.com/acme/repo/issues/1"`) {
		t.Fatalf("issue title should render as text beside the canonical GitHub link: %s", rendered)
	}
}

func TestBacklogShowsTheIssueHierarchyAndKeepsWorkStateApartFromFulfillment(t *testing.T) {
	model := &Model{Entities: map[string]*Entity{
		"GOAL-1": {ID: "GOAL-1", Type: "goal", Title: "Goal", Path: "wiki/goals/GOAL-1.md"},
		"FR-1":   {ID: "FR-1", Type: "functional-requirement", Title: "Requirement", Path: "wiki/functional-requirements/FR-1.md", Status: "draft", Goals: []string{"GOAL-1"}},
	}}
	number := func(value int) *int { return &value }
	missing := "managed trace is missing"
	issue := func(value int, state string, parent *int) SnapshotIssue {
		relation := "none"
		if parent != nil {
			relation = "native"
		}
		return SnapshotIssue{Number: value, Title: "Issue", State: state, StateSource: "live", URL: "https://github.com/acme/repo/issues/" + strconv.Itoa(value), ParentIssue: parent, ParentRelation: relation, TraceError: &missing}
	}
	story := issue(3, "closed", number(2))
	story.TraceError, story.TraceSource = nil, "managed_block"
	story.Trace = &IssueTracePayload{Kind: "story", Trace: IssueTraceFields{FunctionalRequirements: []string{"FR-1"}, AcceptanceScenarios: []string{"PA-J1"}}}
	snapshot := IssueSnapshot{
		Repository: "acme/repo", RetrievedAt: "2026-01-01T00:00:00Z",
		Completeness: SnapshotCompleteness{Errors: []string{"issue #1 managed trace is missing", "issue #2 managed trace is missing", "issue #4 managed trace is missing"}},
		Issues:       []SnapshotIssue{issue(1, "open", nil), issue(2, "open", number(1)), story, issue(4, "closed", nil)},
	}
	page := string(RenderBacklogView(model, snapshot, false))
	for _, expected := range []string{
		"## Epics with their features and stories\n\n- [#1](https://github.com/acme/repo/issues/1) Issue — open\n  - [#2](",
		"\n    - [#3](https://github.com/acme/repo/issues/3) Issue — closed, story\n      - Belongs to: PA-J1, [FR-1](/functional-requirements/FR-1/)\n",
		"## Other closed issues\n\n- [#4](",
		"3 of 4 issues do not name the goals and requirements",
		"| [GOAL-1](/page/goals/GOAL-1/) | [FR-1](/functional-requirements/FR-1/) Requirement | draft | [#3](https://github.com/acme/repo/issues/3) | closed | PA-J1 | Verification unavailable |",
	} {
		if !strings.Contains(page, expected) {
			t.Errorf("backlog lacks %q: %s", expected, page)
		}
	}
	if strings.Contains(page, "Incomplete snapshot") {
		t.Error("a missing trace block was reported as an issue that could not be read")
	}
	snapshot.Completeness.Errors = append(snapshot.Completeness.Errors, "page 2 unavailable")
	if !strings.Contains(string(RenderBacklogView(model, snapshot, false)), "**Incomplete snapshot.**") {
		t.Error("a page that could not be read was not reported")
	}

	views := map[string][]byte{"functional-requirements/FR-1.md": []byte("page\n"), "page/goals/GOAL-1.md": []byte("goal\n")}
	AddBacklogLinks(views, model, snapshot)
	if got := string(views["functional-requirements/FR-1.md"]); !strings.Contains(got, "## GitHub issues\n\n- [#3](https://github.com/acme/repo/issues/3) Issue — closed\n") || !strings.Contains(got, "does not show that this page is fulfilled") {
		t.Errorf("requirement page lacks its issue: %s", got)
	}
	if got := string(views["page/goals/GOAL-1.md"]); got != "goal\n" {
		t.Errorf("a page that no issue names changed: %s", got)
	}
}
