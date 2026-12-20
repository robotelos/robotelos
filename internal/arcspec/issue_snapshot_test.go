// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildIssueSnapshotIsDeterministicAndOmitsRawIssueBodies(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	catalog := "../../architecture/backlog/v1/template-catalog.yaml"
	traceBody := "## Traceability\n" + issueTraceBlockBegin + "\n" + `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}` + "\n" + issueTraceBlockEnd + "\n"
	validBody := "## Traceability\n" + issueTraceBlockBegin + "\n" + `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}` + "\n" + issueTraceBlockEnd + "\n"
	issues := []RemoteIssue{
		{Number: 791, Title: "PA-J12 scenario", Body: traceBody + "private body secret", State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/791", Labels: []string{"zeta", "alpha", "alpha"}, NativeParentCapability: "unsupported"},
		{Number: 592, Title: "Architecture work", Body: validBody + "raw body secret", State: "closed", UpdatedAt: "2026-12-18T12:00:00Z", URL: "https://github.com/acme/repo/issues/592", Labels: []string{"work"}, NativeParentCapability: "unsupported"},
	}
	first, err := BuildIssueSnapshot(catalog, model, "ACME/Repo", "2026-12-19T13:00:00Z", "state=all", 2, true, nil, issues)
	if err != nil {
		t.Fatal(err)
	}
	second, err := BuildIssueSnapshot(catalog, model, "acme/repo", "2026-12-20T13:00:00Z", "state=all", 2, true, nil, []RemoteIssue{issues[1], issues[0]})
	if err != nil {
		t.Fatal(err)
	}
	if first.Repository != "acme/repo" || first.Issues[0].Number != 592 || first.Issues[1].Number != 791 || first.SourceRevision != second.SourceRevision {
		t.Fatalf("snapshot normalization/order/digest: first=%+v second=%+v", first, second)
	}
	if !first.Completeness.Complete || first.Completeness.IssueCount != 2 || first.Issues[1].Trace == nil || first.Issues[1].BodyDigest == "" {
		t.Fatalf("snapshot completeness or trace is wrong: %+v", first)
	}
	if strings.Join(first.Issues[1].Labels, ",") != "alpha,zeta" {
		t.Fatalf("labels were not deduplicated and sorted: %v", first.Issues[1].Labels)
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "raw body secret") || strings.Contains(string(encoded), "private body secret") {
		t.Fatalf("snapshot leaked an issue body: %s", encoded)
	}
	parsed, err := ParseIssueSnapshot(catalog, model, encoded)
	if err != nil || parsed.SourceRevision != first.SourceRevision || len(parsed.Issues) != 2 {
		t.Fatalf("valid snapshot round trip: %+v, %v", parsed, err)
	}
	parsed.Issues[1].Title = "tampered title"
	tampered, err := json.Marshal(parsed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseIssueSnapshot(catalog, model, tampered); err == nil || !strings.Contains(err.Error(), "source revision") {
		t.Fatalf("snapshot content tampering did not break its digest: %v", err)
	}
}

func TestBuildIssueSnapshotKeepsPartialFetchExplicitAndSanitizesTraceErrors(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	catalog := "../../architecture/backlog/v1/template-catalog.yaml"
	issue := RemoteIssue{Number: 791, Title: "Malformed", Body: issueTraceBlockBegin + "\n" + `{"schemaVersion":1,"kind":"epic","trace":{"goals":["PRIVATE-SECRET"],"unknown":"do not echo"}}` + "\n" + issueTraceBlockEnd, State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/791", NativeParentCapability: "unsupported"}
	snapshot, err := BuildIssueSnapshot(catalog, model, "acme/repo", "2026-12-19T13:00:00Z", "state=all", 1, false, []string{"page 2 unavailable"}, []RemoteIssue{issue})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Completeness.Complete || len(snapshot.Completeness.Errors) != 2 || snapshot.Issues[0].Trace != nil || snapshot.Issues[0].TraceError == nil {
		t.Fatalf("partial/malformed snapshot state = %+v", snapshot)
	}
	if strings.Contains(*snapshot.Issues[0].TraceError, "PRIVATE-SECRET") || strings.Contains(*snapshot.Issues[0].TraceError, "do not echo") {
		t.Fatalf("trace error echoed untrusted remote contents: %q", *snapshot.Issues[0].TraceError)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseIssueSnapshot(catalog, model, encoded); err != nil {
		t.Fatalf("safe partial snapshot parse failed: %v (errors: %v)", err, snapshot.Completeness.Errors)
	}
	snapshot.Completeness.Errors[0] = "PRIVATE-SECRET"
	encoded, err = json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseIssueSnapshot(catalog, model, encoded); err == nil || !strings.Contains(err.Error(), "unsafe diagnostic") {
		t.Fatalf("unsafe local diagnostic accepted: %v", err)
	}
}

func TestBuildIssueSnapshotDoesNotReportCompleteWithInvalidManagedTrace(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	catalog := "../../architecture/backlog/v1/template-catalog.yaml"
	issue := RemoteIssue{Number: 791, Title: "Malformed", Body: issueTraceBlockBegin + "\n" + `{"schemaVersion":1,"kind":"epic","trace":{"goals":["PRIVATE-SECRET"]}}` + "\n" + issueTraceBlockEnd, State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/791", NativeParentCapability: "unsupported"}
	snapshot, err := BuildIssueSnapshot(catalog, model, "acme/repo", "2026-12-19T13:00:00Z", "state=all", 1, true, nil, []RemoteIssue{issue})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Completeness.Complete || len(snapshot.Completeness.Errors) != 1 || snapshot.Issues[0].TraceError == nil {
		t.Fatalf("invalid managed trace must be visible and make trace completeness false: %+v", snapshot)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "PRIVATE-SECRET") {
		t.Fatalf("snapshot leaked invalid trace content: %s", encoded)
	}
}

func TestBuildIssueSnapshotRejectsIssueURLOutsideRepository(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	issue := RemoteIssue{Number: 791, Title: "Wrong repository", State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/private/repo/issues/791?token=secret"}
	if _, err := BuildIssueSnapshot("../../architecture/backlog/v1/template-catalog.yaml", model, "acme/repo", "2026-12-19T13:00:00Z", "state=all", 1, true, nil, []RemoteIssue{issue}); err == nil {
		t.Fatal("snapshot accepted a non-canonical issue URL outside the selected repository")
	}
}

func TestBuildIssueSnapshotMarksNativeAndFallbackParentConflict(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	catalog := "../../architecture/backlog/v1/template-catalog.yaml"
	body := issueTraceBlockBegin + "\n" + `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}` + "\n" + issueTraceBlockEnd
	childBody := issueTraceBlockBegin + "\n" + `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"parentIssue":1}}` + "\n" + issueTraceBlockEnd
	issues := []RemoteIssue{
		{Number: 1, Title: "Parent", Body: body, State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/1", NativeParentKnown: true, NativeParentCapability: "supported"},
		{Number: 2, Title: "Child", Body: childBody, State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/2", NativeParentKnown: true, NativeParentCapability: "supported"},
	}
	snapshot, err := BuildIssueSnapshot(catalog, model, "acme/repo", "2026-12-19T13:00:00Z", "state=all", 1, true, nil, issues)
	if err != nil {
		t.Fatal(err)
	}
	child := snapshot.Issues[1]
	if snapshot.Completeness.Complete || child.ParentRelation != "conflict" || child.ParentIssue != nil {
		t.Fatalf("native/fallback parent conflict was not explicit: %+v", snapshot)
	}
}

func TestBuildIssueSnapshotUsesTraceFallbackOnlyWhenNativeCapabilityIsUnsupported(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	catalog := "../../architecture/backlog/v1/template-catalog.yaml"
	parentBody := issueTraceBlockBegin + "\n" + `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}` + "\n" + issueTraceBlockEnd
	childBody := issueTraceBlockBegin + "\n" + `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"],"parentIssue":1}}` + "\n" + issueTraceBlockEnd
	issues := []RemoteIssue{
		{Number: 1, Title: "Parent", Body: parentBody, State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/1", NativeParentCapability: "unsupported"},
		{Number: 2, Title: "Child", Body: childBody, State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/2", NativeParentCapability: "unsupported"},
	}
	snapshot, err := BuildIssueSnapshot(catalog, model, "acme/repo", "2026-12-19T13:00:00Z", "state=all", 1, true, nil, issues)
	if err != nil {
		t.Fatal(err)
	}
	child := snapshot.Issues[1]
	if !snapshot.Completeness.Complete || child.ParentRelation != "fallback" || child.ParentIssue == nil || *child.ParentIssue != 1 {
		t.Fatalf("verified unsupported API should use exactly the managed fallback: %+v", snapshot)
	}
	issues[1].NativeParentCapability = "unknown"
	snapshot, err = BuildIssueSnapshot(catalog, model, "acme/repo", "2026-12-19T13:00:00Z", "state=all", 1, true, nil, issues)
	if err != nil {
		t.Fatal(err)
	}
	child = snapshot.Issues[1]
	if snapshot.Completeness.Complete || child.ParentRelation != "unknown" || child.ParentIssue != nil {
		t.Fatalf("unknown native capability must not authorize the fallback: %+v", snapshot)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseIssueSnapshot(catalog, model, encoded)
	if err != nil {
		t.Fatalf("round-trip of an explicitly unresolved parent fallback failed: %v", err)
	}
	if parsed.Issues[1].ParentRelation != "unknown" || parsed.Issues[1].Trace.Trace.ParentIssue == nil || *parsed.Issues[1].Trace.Trace.ParentIssue != 1 {
		t.Fatalf("round-trip lost the unresolved parent evidence: %+v", parsed.Issues[1])
	}
}

func TestBuildIssueSnapshotKeepsSameNumberForeignParentOutOfScope(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	body := issueTraceBlockBegin + "\n" + `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}` + "\n" + issueTraceBlockEnd
	foreignParent := 2
	issue := RemoteIssue{Number: 2, Title: "Issue", Body: body, State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/2", NativeParentIssue: &foreignParent, NativeParentRepository: "other/repo", NativeParentKnown: true, NativeParentCapability: "supported"}
	snapshot, err := BuildIssueSnapshot("../../architecture/backlog/v1/template-catalog.yaml", model, "acme/repo", "2026-12-19T13:00:00Z", "state=all", 1, true, nil, []RemoteIssue{issue})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Completeness.Complete || snapshot.Issues[0].ParentRelation != "outOfScope" || snapshot.Issues[0].ParentIssue != nil {
		t.Fatalf("same-number foreign parent was misclassified: %+v", snapshot)
	}
}

func TestBuildIssueSnapshotRejectsNativeParentCycles(t *testing.T) {
	root, _ := draftFixture(t)
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	body := issueTraceBlockBegin + "\n" + `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]}}` + "\n" + issueTraceBlockEnd
	parent1, parent2 := 2, 1
	issues := []RemoteIssue{
		{Number: 1, Title: "One", Body: body, State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/1", NativeParentIssue: &parent1, NativeParentRepository: "acme/repo", NativeParentKnown: true, NativeParentCapability: "supported"},
		{Number: 2, Title: "Two", Body: body, State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/2", NativeParentIssue: &parent2, NativeParentRepository: "acme/repo", NativeParentKnown: true, NativeParentCapability: "supported"},
	}
	if _, err := BuildIssueSnapshot("../../architecture/backlog/v1/template-catalog.yaml", model, "acme/repo", "2026-12-19T13:00:00Z", "state=all", 1, true, nil, issues); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("native parent cycle was not rejected: %v", err)
	}
}

func TestIssueTraceQueriesAreBidirectionalAndSorted(t *testing.T) {
	goal := "GOAL-021"
	fr := "FR-148"
	trace := &IssueTracePayload{SchemaVersion: 1, Kind: "epic", Trace: IssueTraceFields{Goals: []string{goal}, FunctionalRequirements: []string{fr}}}
	snapshot := IssueSnapshot{Issues: []SnapshotIssue{{Number: 791, URL: "https://github.com/acme/repo/issues/791", Trace: trace}, {Number: 592, URL: "https://github.com/acme/repo/issues/592", Trace: trace}}}
	bySpec := QueryIssueTrace(snapshot, TraceQuery{SpecID: fr})
	byIssue := QueryIssueTrace(snapshot, TraceQuery{IssueNumber: 791})
	if len(bySpec) != 2 || bySpec[0].IssueNumber != 592 || len(byIssue) != 2 || byIssue[0].SpecID != fr || byIssue[1].SpecID != goal {
		t.Fatalf("trace query results: bySpec=%+v byIssue=%+v", bySpec, byIssue)
	}
}
