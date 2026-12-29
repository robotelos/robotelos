// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/arcspec"
)

type fakeIssueSnapshotSource struct {
	info       snapshotRepositoryInfo
	infoErr    error
	pages      []issueSnapshotPage
	pageErrors map[int]error
	calls      int
}

func (source *fakeIssueSnapshotSource) RepositoryInfo(context.Context, string) (snapshotRepositoryInfo, error) {
	return source.info, source.infoErr
}

func (source *fakeIssueSnapshotSource) IssuePage(_ context.Context, _, _ string) (issueSnapshotPage, error) {
	index := source.calls
	source.calls++
	if err := source.pageErrors[index]; err != nil {
		return issueSnapshotPage{}, err
	}
	if index >= len(source.pages) {
		return issueSnapshotPage{}, errors.New("unexpected page request")
	}
	return source.pages[index], nil
}

func snapshotCommandFixture(t *testing.T) (string, string, *arcspec.Model) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	model, err := arcspec.LoadModel(filepath.Join(root, "architecture", "arc"))
	if err != nil {
		t.Fatal(err)
	}
	return root, filepath.Join(root, "architecture", "backlog", "v1", "template-catalog.yaml"), model
}

func snapshotTraceBody(parent string) string {
	trace := `{"schemaVersion":1,"kind":"epic","trace":{"goals":["GOAL-001"]` + parent + `}}`
	return "<!-- robotelos-backlog:v1:begin -->\n" + trace + "\n<!-- robotelos-backlog:v1:end -->\nprivate raw body value"
}

func snapshotRemoteIssue(number int, title string, parent *int) arcspec.RemoteIssue {
	issue := arcspec.RemoteIssue{Number: number, Title: title, Body: snapshotTraceBody(""), State: "open", UpdatedAt: "2026-12-19T12:00:00Z", URL: "https://github.com/acme/repo/issues/" + strconv.Itoa(number), NativeParentCapability: "supported", NativeParentKnown: true}
	if parent != nil {
		issue.NativeParentIssue = parent
		issue.NativeParentRepository = "acme/repo"
	}
	return issue
}

func TestFetchIssueSnapshotVerifiesPublicScopeAndNativeParentGraph(t *testing.T) {
	_, catalog, model := snapshotCommandFixture(t)
	parent := 1
	source := &fakeIssueSnapshotSource{info: snapshotRepositoryInfo{FullName: "acme/repo", Visibility: "public"}, pages: []issueSnapshotPage{{TotalCount: 2, LabelsComplete: true, Issues: []arcspec.RemoteIssue{snapshotRemoteIssue(1, "Parent", nil), snapshotRemoteIssue(2, "Child", &parent)}}}}
	snapshot, err := fetchIssueSnapshot(context.Background(), source, "ACME/Repo", "2026-12-19T13:00:00Z", catalog, model)
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Completeness.Complete || snapshot.Repository != "acme/repo" || snapshot.Completeness.PageCount != 1 || snapshot.Completeness.IssueCount != 2 || snapshot.Issues[1].ParentRelation != "native" || snapshot.Issues[1].ParentIssue == nil || *snapshot.Issues[1].ParentIssue != 1 {
		t.Fatalf("complete public snapshot = %+v", snapshot)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "private raw body value") {
		t.Fatalf("snapshot leaked a raw issue body: %s", encoded)
	}
	if source.calls != 1 {
		t.Fatalf("snapshot requested %d pages, want 1", source.calls)
	}
}

func TestFetchIssueSnapshotFailsClosedBeforeIssueReadForPrivateRepository(t *testing.T) {
	_, catalog, model := snapshotCommandFixture(t)
	source := &fakeIssueSnapshotSource{info: snapshotRepositoryInfo{FullName: "acme/repo", Visibility: "private", Private: true}}
	if _, err := fetchIssueSnapshot(context.Background(), source, "acme/repo", "2026-12-19T13:00:00Z", catalog, model); err == nil || !strings.Contains(err.Error(), "verified public") {
		t.Fatalf("private repository result = %v", err)
	}
	if source.calls != 0 {
		t.Fatalf("private repository fetched %d issue pages", source.calls)
	}
}

func TestFetchIssueSnapshotFailsClosedWhenRepositoryVisibilityReadIsDenied(t *testing.T) {
	denied := &fakeIssueSnapshotSource{infoErr: errors.New("PRIVATE-API-DENIAL")}
	if _, err := fetchIssueSnapshot(context.Background(), denied, "acme/repo", "2026-12-19T13:00:00Z", "catalog", nil); err == nil || !strings.Contains(err.Error(), "verified public") || strings.Contains(err.Error(), "PRIVATE-API-DENIAL") {
		t.Fatalf("visibility denial was not safely rejected: %v", err)
	}
	if denied.calls != 0 {
		t.Fatalf("visibility denial fetched %d issue pages", denied.calls)
	}
}

func TestFetchIssueSnapshotDiscardsAllPagesWhenVisibilityChanges(t *testing.T) {
	_, catalog, model := snapshotCommandFixture(t)
	source := &fakeIssueSnapshotSource{
		info:       snapshotRepositoryInfo{FullName: "acme/repo", Visibility: "public"},
		pageErrors: map[int]error{0: errSnapshotRepositoryNotPublic},
	}
	if snapshot, err := fetchIssueSnapshot(context.Background(), source, "acme/repo", "2026-12-19T13:00:00Z", catalog, model); err == nil || !strings.Contains(err.Error(), "snapshot discarded") || len(snapshot.Issues) != 0 {
		t.Fatalf("visibility change did not discard the snapshot: snapshot=%+v err=%v", snapshot, err)
	}
}

func TestFetchIssueSnapshotAllowsExplicitEmptyFirstPageFailure(t *testing.T) {
	_, catalog, model := snapshotCommandFixture(t)
	source := &fakeIssueSnapshotSource{
		info:       snapshotRepositoryInfo{FullName: "acme/repo", Visibility: "public"},
		pageErrors: map[int]error{0: errors.New("private transport detail")},
	}
	snapshot, err := fetchIssueSnapshot(context.Background(), source, "acme/repo", "2026-12-19T13:00:00Z", catalog, model)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Completeness.Complete || snapshot.Completeness.PageCount != 0 || len(snapshot.Issues) != 0 || len(snapshot.Completeness.Errors) != 1 || snapshot.Completeness.Errors[0] != "page 1 unavailable" {
		t.Fatalf("first page failure was not represented safely: %+v", snapshot.Completeness)
	}
}

func TestFetchIssueSnapshotMarksUnstableIssueCountIncomplete(t *testing.T) {
	_, catalog, model := snapshotCommandFixture(t)
	source := &fakeIssueSnapshotSource{info: snapshotRepositoryInfo{FullName: "acme/repo", Visibility: "public"}, pages: []issueSnapshotPage{{TotalCount: 2, LabelsComplete: true, Issues: []arcspec.RemoteIssue{snapshotRemoteIssue(1, "One", nil)}}}}
	snapshot, err := fetchIssueSnapshot(context.Background(), source, "acme/repo", "2026-12-19T13:00:00Z", catalog, model)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Completeness.Complete || len(snapshot.Issues) != 1 || snapshot.Completeness.Errors[0] != "snapshot retrieval incomplete" {
		t.Fatalf("count mismatch was presented as complete: %+v", snapshot.Completeness)
	}
}

func TestFetchIssueSnapshotSimulatesOpenClosedAndReopenedStatesTruthfully(t *testing.T) {
	_, catalog, model := snapshotCommandFixture(t)
	states := []string{"open", "closed", "open"}
	for index, state := range states {
		issue := snapshotRemoteIssue(900, "Lifecycle fixture", nil)
		issue.State = state
		issue.UpdatedAt = time.Date(2026, 12, 19, 12+index, 0, 0, 0, time.UTC).Format(time.RFC3339)
		source := &fakeIssueSnapshotSource{info: snapshotRepositoryInfo{FullName: "acme/repo", Visibility: "public"}, pages: []issueSnapshotPage{{TotalCount: 1, LabelsComplete: true, Issues: []arcspec.RemoteIssue{issue}}}}
		snapshot, err := fetchIssueSnapshot(context.Background(), source, "acme/repo", time.Date(2026, 12, 19, 13+index, 0, 0, 0, time.UTC).Format(time.RFC3339), catalog, model)
		if err != nil {
			t.Fatal(err)
		}
		if !snapshot.Completeness.Complete || snapshot.Issues[0].State != state || snapshot.Issues[0].StateSource != "live" {
			t.Fatalf("state transition %d was misreported: %+v", index, snapshot.Issues[0])
		}
	}
}

func TestFetchIssueSnapshotPreservesPartialFailureAndStaleTraceOutput(t *testing.T) {
	root, _, _ := snapshotCommandFixture(t)
	source := &fakeIssueSnapshotSource{
		info:       snapshotRepositoryInfo{FullName: "acme/repo", Visibility: "public"},
		pages:      []issueSnapshotPage{{TotalCount: 2, HasNextPage: true, EndCursor: "cursor-1", LabelsComplete: true, Issues: []arcspec.RemoteIssue{snapshotRemoteIssue(1, "Older issue", nil)}}},
		pageErrors: map[int]error{1: errors.New("private failure detail must not be echoed")},
	}
	var output bytes.Buffer
	command := newIssueSnapshotCommandWithSource(&root, func() issueSnapshotSource { return source }, func() time.Time { return time.Date(2026, 12, 19, 13, 0, 0, 0, time.UTC) })
	command.SetOut(&output)
	command.SetArgs([]string{"--repo", "acme/repo"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	var snapshot arcspec.IssueSnapshot
	if err := json.Unmarshal(output.Bytes(), &snapshot); err != nil {
		t.Fatalf("decode partial snapshot output: %v", err)
	}
	if snapshot.Completeness.Complete || snapshot.Completeness.PageCount != 1 || len(snapshot.Issues) != 1 || len(snapshot.Completeness.Errors) != 1 || snapshot.Completeness.Errors[0] != "page 2 unavailable" {
		t.Fatalf("partial fetch was hidden or misreported: %+v", snapshot.Completeness)
	}
	if strings.Contains(output.String(), "private failure detail") {
		t.Fatal("snapshot command echoed an untrusted transport error")
	}

	path := filepath.Join(t.TempDir(), "snapshot.json")
	if err := os.WriteFile(path, output.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	query := newIssueTraceCommand(&root, func() time.Time { return time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC) })
	var traceOutput bytes.Buffer
	query.SetOut(&traceOutput)
	query.SetArgs([]string{"--snapshot", path, "--spec-id", "GOAL-001"})
	if err := query.Execute(); err != nil {
		t.Fatal(err)
	}
	var result issueTraceResult
	if err := json.Unmarshal(traceOutput.Bytes(), &result); err != nil {
		t.Fatalf("decode trace query: %v", err)
	}
	if result.Complete || !result.Stale || result.AsOf != snapshot.RetrievedAt || len(result.Edges) != 1 || result.Edges[0].IssueNumber != 1 {
		t.Fatalf("trace result did not preserve snapshot age/completeness: %+v", result)
	}
}

func TestTraceQueryRequiresExactlyOneSelector(t *testing.T) {
	for _, query := range []arcspec.TraceQuery{{}, {IssueNumber: -1}, {IssueNumber: 1, SpecID: "GOAL-001"}, {SpecID: "bad id"}} {
		if err := validateTraceQuery(query); err == nil {
			t.Errorf("invalid query accepted: %+v", query)
		}
	}
	if err := validateTraceQuery(arcspec.TraceQuery{IssueNumber: 7}); err != nil {
		t.Fatalf("issue query rejected: %v", err)
	}
	if err := validateTraceQuery(arcspec.TraceQuery{SpecID: "GOAL-001"}); err != nil {
		t.Fatalf("spec query rejected: %v", err)
	}
}

func TestEncodeIssueSnapshotMatchesOfflineReaderLimit(t *testing.T) {
	if _, err := encodeIssueSnapshot(arcspec.IssueSnapshot{Issues: []arcspec.SnapshotIssue{{Title: strings.Repeat("x", issueSnapshotMaxOutputBytes)}}}); err == nil || !strings.Contains(err.Error(), "output exceeds") {
		t.Fatalf("oversized snapshot was emitted even though the offline reader rejects it: %v", err)
	}
	base, err := json.MarshalIndent(arcspec.IssueSnapshot{Issues: []arcspec.SnapshotIssue{{Title: ""}}}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	boundary := arcspec.IssueSnapshot{Issues: []arcspec.SnapshotIssue{{Title: strings.Repeat("x", issueSnapshotMaxOutputBytes-len(base)-1)}}}
	encoded, err := encodeIssueSnapshot(boundary)
	if err != nil || len(encoded) != issueSnapshotMaxOutputBytes {
		t.Fatalf("exact output limit should be accepted: bytes=%d err=%v", len(encoded), err)
	}
	boundary.Issues[0].Title += "x"
	if _, err := encodeIssueSnapshot(boundary); err == nil {
		t.Fatal("output one byte over the offline reader limit was accepted")
	}
	smallEncoded, err := encodeIssueSnapshot(arcspec.IssueSnapshot{})
	if err != nil || len(smallEncoded) == 0 || smallEncoded[len(smallEncoded)-1] != '\n' {
		t.Fatalf("bounded snapshot encoding failed: bytes=%d err=%v", len(smallEncoded), err)
	}
}

func TestReviewedIssueTraceFixtureIsBidirectionalAndExplicitlySynthetic(t *testing.T) {
	root, catalog, model := snapshotCommandFixture(t)
	fixturePath := filepath.Join(root, "architecture", "backlog", "v1", "fixtures", "issue-trace-592-779-791.json")
	snapshot, err := arcspec.ReadIssueSnapshotFile(catalog, model, fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Completeness.Complete || len(snapshot.Issues) != 3 {
		t.Fatalf("fixture is not complete: %+v", snapshot.Completeness)
	}
	for _, issue := range snapshot.Issues {
		if issue.StateSource != "synthetic_fixture" || issue.TraceSource != "reviewed_mapping" {
			t.Errorf("fixture state or trace provenance is ambiguous: %+v", issue)
		}
	}
	fr148 := arcspec.QueryIssueTrace(snapshot, arcspec.TraceQuery{SpecID: "FR-148"})
	if len(fr148) != 2 || fr148[0].IssueNumber != 592 || fr148[1].IssueNumber != 791 || fr148[0].StateSource != "synthetic_fixture" || fr148[0].TraceSource != "reviewed_mapping" {
		t.Fatalf("FR-148 reverse trace = %+v", fr148)
	}
	issue791 := arcspec.QueryIssueTrace(snapshot, arcspec.TraceQuery{IssueNumber: 791})
	wantIDs := map[string]bool{"FR-148": false, "FR-149": false, "QR-053": false, "SOL-016": false, "PA-J12": false}
	for _, edge := range issue791 {
		if _, ok := wantIDs[edge.SpecID]; ok {
			wantIDs[edge.SpecID] = true
		}
	}
	for id, found := range wantIDs {
		if !found {
			t.Errorf("issue #791 is missing reviewed trace ID %s", id)
		}
	}
	if snapshot.Issues[1].Number != 779 || snapshot.Issues[1].ParentRelation != "synthetic_fixture" || snapshot.Issues[1].ParentIssue == nil || *snapshot.Issues[1].ParentIssue != 592 {
		t.Fatalf("issue #779 fixture parent edge is not explicitly synthetic: %+v", snapshot.Issues[1])
	}
}

func TestGenerateBacklogUsesValidatedSnapshotWithoutClaimingFulfillment(t *testing.T) {
	root, _, _ := snapshotCommandFixture(t)
	snapshot := filepath.Join(root, "architecture", "backlog", "v1", "fixtures", "issue-trace-592-779-791.json")
	out := filepath.Join(t.TempDir(), "site")
	cmd := newRootCommand()
	cmd.SetArgs([]string{"--root", root, "generate", "--output", out, "--issue-snapshot", snapshot, "--snapshot-as-of", "2026-12-31T12:00:00Z"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(out, "product", "backlog.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"#791", "FR-148", "PA-J12", "Synthetic fixture", "Stale", "Verification unavailable"} {
		if !bytes.Contains(page, []byte(expected)) {
			t.Errorf("backlog page omitted %q", expected)
		}
	}
	if bytes.Contains(page, []byte("private raw body value")) || bytes.Contains(page, []byte("Verified fulfillment")) {
		t.Fatal("snapshot-only page published a raw issue body or claimed verification")
	}
	repeatOut := filepath.Join(t.TempDir(), "site")
	repeat := newRootCommand()
	repeat.SetArgs([]string{"--root", root, "generate", "--output", repeatOut, "--issue-snapshot", snapshot, "--snapshot-as-of", "2026-12-31T12:00:00Z"})
	if err := repeat.Execute(); err != nil {
		t.Fatal(err)
	}
	samePage, err := os.ReadFile(filepath.Join(repeatOut, "product", "backlog.md"))
	if err != nil || !bytes.Equal(page, samePage) {
		t.Fatalf("same snapshot and time produced different backlog output: %v", err)
	}
}

func TestGenerateBacklogRejectsInvalidSnapshotBeforeWriting(t *testing.T) {
	root, _, _ := snapshotCommandFixture(t)
	tmp := t.TempDir()
	snapshot := filepath.Join(tmp, "incomplete.json")
	if err := os.WriteFile(snapshot, []byte(`{"schemaVersion":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "site")
	cmd := newRootCommand()
	cmd.SetArgs([]string{"--root", root, "generate", "--output", out, "--issue-snapshot", snapshot, "--snapshot-as-of", "2026-12-31T12:00:00Z"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("invalid snapshot was accepted for public generation")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("invalid input left staged output: %v", err)
	}
}

func TestGenerateBacklogRejectsSnapshotForAnotherRepository(t *testing.T) {
	root, catalog, model := snapshotCommandFixture(t)
	asOf := "2026-12-19T13:00:00Z"
	remote := snapshotRemoteIssue(1, "Fixture for another repository", nil)
	snapshot, err := arcspec.BuildIssueSnapshot(catalog, model, "acme/repo", asOf, "state=all", 1, true, nil, []arcspec.RemoteIssue{remote})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	path := filepath.Join(tmp, "snapshot.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "site")
	cmd := newRootCommand()
	cmd.SetArgs([]string{"--root", root, "generate", "--output", out, "--issue-snapshot", path, "--snapshot-as-of", asOf})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "reviewed robotelos/robotelos issue snapshot") {
		t.Fatalf("expected rejection at the repository boundary: %v", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("foreign snapshot left staged output: %v", err)
	}
}

func TestGitHubIssuePageAdapterRetainsOnlyPublicTypedFieldsAndParentIdentity(t *testing.T) {
	runner := &scriptedGHRunner{outputs: [][]byte{[]byte(`{"data":{"repository":{"nameWithOwner":"acme/repo","url":"https://github.com/acme/repo","visibility":"PUBLIC","isPrivate":false,"issues":{"totalCount":1,"nodes":[{"number":2,"title":"Child","body":"private raw body","state":"CLOSED","authorAssociation":"MEMBER","updatedAt":"2026-12-19T12:00:00Z","labels":{"nodes":[{"name":"work"}],"pageInfo":{"hasNextPage":false}},"issueType":{"name":"task"},"parent":{"number":1,"repository":{"nameWithOwner":"acme/repo"}}}],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}}`)}}
	store := ghBacklogIssueStore{runner: runner}
	page, err := store.IssuePage(context.Background(), "acme/repo", "cursor-0")
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalCount != 1 || page.HasNextPage || !page.LabelsComplete || len(page.Issues) != 1 {
		t.Fatalf("GraphQL page metadata = %+v", page)
	}
	issue := page.Issues[0]
	if issue.Number != 2 || issue.State != "closed" || issue.Type == nil || *issue.Type != "task" || issue.NativeParentCapability != "supported" || !issue.NativeParentKnown || issue.NativeParentIssue == nil || *issue.NativeParentIssue != 1 || issue.NativeParentRepository != "acme/repo" {
		t.Fatalf("GraphQL issue fields = %+v", issue)
	}
	if issue.URL != "https://github.com/acme/repo/issues/2" || len(runner.args) != 1 || !slices.Contains(runner.args[0], "after=cursor-0") || slices.Contains(runner.args[0], "-F") {
		t.Fatalf("canonical URL or cursor request missing: issue=%+v args=%v", issue, runner.args)
	}
}

func TestGitHubIssuePageAdapterRejectsVisibilityChangeDuringPagination(t *testing.T) {
	runner := &scriptedGHRunner{outputs: [][]byte{[]byte(`{"data":{"repository":{"nameWithOwner":"acme/repo","url":"https://github.com/acme/repo","visibility":"PRIVATE","isPrivate":true,"issues":{"totalCount":0,"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`)}}
	if _, err := (ghBacklogIssueStore{runner: runner}).IssuePage(context.Background(), "acme/repo", ""); !errors.Is(err, errSnapshotRepositoryNotPublic) {
		t.Fatalf("repository visibility change was accepted: %v", err)
	}
}

func TestGitHubIssuePageAdapterSanitizesGraphQLErrors(t *testing.T) {
	runner := &scriptedGHRunner{outputs: [][]byte{[]byte(`{"errors":[{"message":"PRIVATE-SECRET"}]}`)}}
	store := ghBacklogIssueStore{runner: runner}
	if _, err := store.IssuePage(context.Background(), "acme/repo", ""); err == nil || strings.Contains(err.Error(), "PRIVATE-SECRET") {
		t.Fatalf("GraphQL error was not safely sanitized: %v", err)
	}
}

func TestRepositoryInfoRejectsPrivateOrMismatchedRepository(t *testing.T) {
	for _, response := range []string{
		`{"full_name":"acme/repo","html_url":"https://github.com/acme/repo","visibility":"private","private":true}`,
		`{"full_name":"other/repo","html_url":"https://github.com/other/repo","visibility":"public","private":false}`,
	} {
		runner := &scriptedGHRunner{outputs: [][]byte{[]byte(response)}}
		if _, err := (ghBacklogIssueStore{runner: runner}).RepositoryInfo(context.Background(), "acme/repo"); err == nil {
			t.Errorf("unverified repository info accepted: %s", response)
		}
	}
}

func TestRepositoryInfoSanitizesUnavailableCredentials(t *testing.T) {
	runner := &scriptedGHRunner{
		errors: []error{errors.New("gh auth status: token=private-secret missing or expired")},
	}
	_, err := (ghBacklogIssueStore{runner: runner}).RepositoryInfo(context.Background(), "acme/repo")
	if err == nil || !strings.Contains(err.Error(), "could not verify repository visibility") || strings.Contains(err.Error(), "private-secret") {
		t.Fatalf("credential failure was not safely rejected: %v", err)
	}
}

func TestRepositoryInfoAcceptsOnlyCanonicalPublicGitHubURL(t *testing.T) {
	for _, test := range []struct {
		response string
		wantOK   bool
	}{
		{`{"full_name":"acme/repo","html_url":"https://github.com/acme/repo","visibility":"public","private":false}`, true},
		{`{"full_name":"acme/repo","html_url":"https://github.com/Acme/Repo","visibility":"public","private":false}`, true},
		{`{"full_name":"acme/repo","html_url":"https://github.com.evil.example/acme/repo","visibility":"public","private":false}`, false},
		{`{"full_name":"acme/repo","html_url":"https://github.com/acme/repo/","visibility":"public","private":false}`, false},
	} {
		runner := &scriptedGHRunner{outputs: [][]byte{[]byte(test.response)}}
		_, err := (ghBacklogIssueStore{runner: runner}).RepositoryInfo(context.Background(), "acme/repo")
		if (err == nil) != test.wantOK {
			t.Errorf("unexpected validation result for %s: %v", test.response, err)
		}
	}
}

func TestSnapshotLeavesOutIssuesOfPeopleOutsideTheProject(t *testing.T) {
	node := func(number int, association string) string {
		return fmt.Sprintf(`{"number":%d,"title":"Title %d","body":"","state":"OPEN","authorAssociation":%q,"updatedAt":"2026-12-19T12:00:00Z","labels":{"nodes":[],"pageInfo":{"hasNextPage":false}}}`, number, number, association)
	}
	response := `{"data":{"repository":{"nameWithOwner":"acme/repo","url":"https://github.com/acme/repo","visibility":"PUBLIC","isPrivate":false,"issues":{"totalCount":4,"nodes":[` +
		node(1, "OWNER") + "," + node(4, "CONTRIBUTOR") + "," + node(2, "NONE") + "," + node(3, "") + `],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}}`
	store := ghBacklogIssueStore{runner: &scriptedGHRunner{outputs: [][]byte{[]byte(response)}}}
	page, err := store.IssuePage(t.Context(), "acme/repo", "")
	if err != nil || len(page.Issues) != 2 || page.Issues[0].Number != 1 || page.Issues[1].Number != 4 || page.Outside != 2 {
		t.Fatalf("page = %+v, error = %v", page, err)
	}
	root, _, _ := snapshotCommandFixture(t)
	model, err := arcspec.LoadModel(filepath.Join(root, "architecture", "arc"))
	if err != nil {
		t.Fatal(err)
	}
	source := &fakeIssueSnapshotSource{info: snapshotRepositoryInfo{FullName: "acme/repo", Visibility: "public"}, pages: []issueSnapshotPage{page}}
	snapshot, err := fetchIssueSnapshot(t.Context(), source, "acme/repo", "2026-12-19T13:00:00Z", filepath.Join(root, "architecture", "backlog", "v1", "template-catalog.yaml"), model)
	if err != nil || len(snapshot.Issues) != 2 || slices.Contains(snapshot.Completeness.Errors, "snapshot retrieval incomplete") {
		t.Fatalf("snapshot = %+v, error = %v", snapshot, err)
	}
}
