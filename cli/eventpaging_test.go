// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

const (
	testAccount  = "11111111-1111-1111-1111-111111111111"
	testFleetID  = "22222222-2222-2222-2222-222222222222"
	secondToken  = "tok-2"
	firstPageLen = 50
)

// pagedEvents is the page a fake returns for a token: the first 50 rows with a next token, the rest (up to total) with none.
func pagedEvents(token string, total int) (from, to int, next string) {
	switch token {
	case "":
		if total <= firstPageLen {
			return 0, total, ""
		}
		return 0, firstPageLen, secondToken
	case secondToken:
		return firstPageLen, total, ""
	}
	return 0, 0, ""
}

type fakeAudit struct {
	controlplanev1.AuditClient
	total  int
	failAt string
	reqs   []*controlplanev1.ListAuditEventsRequest
}

func (f *fakeAudit) ListAuditEvents(_ context.Context, in *controlplanev1.ListAuditEventsRequest, _ ...grpc.CallOption) (*controlplanev1.ListAuditEventsResponse, error) {
	f.reqs = append(f.reqs, in)
	if in.GetPageToken() != "" && in.GetPageToken() == f.failAt {
		return nil, errors.New("second page failed")
	}
	from, to, next := pagedEvents(in.GetPageToken(), f.total)
	out := &controlplanev1.ListAuditEventsResponse{NextPageToken: next}
	for i := from; i < to; i++ {
		out.Events = append(out.Events, &controlplanev1.AuditEvent{Action: fmt.Sprintf("act-%03d", i), ResourceType: "agent"})
	}
	return out, nil
}

type fakeFleetEvents struct {
	controlplanev1.FleetEventsClient
	total int
	reqs  []*controlplanev1.ListFleetEventsRequest
}

func (f *fakeFleetEvents) ListFleetEvents(_ context.Context, in *controlplanev1.ListFleetEventsRequest, _ ...grpc.CallOption) (*controlplanev1.ListFleetEventsResponse, error) {
	f.reqs = append(f.reqs, in)
	return fleetEventsPage(in.GetPageToken(), f.total), nil
}

type fakeFleets struct {
	controlplanev1.FleetsClient
	total int
	reqs  []*controlplanev1.ListFleetEventsOfFleetRequest
}

func (f *fakeFleets) ListFleetEventsOfFleet(_ context.Context, in *controlplanev1.ListFleetEventsOfFleetRequest, _ ...grpc.CallOption) (*controlplanev1.ListFleetEventsResponse, error) {
	f.reqs = append(f.reqs, in)
	return fleetEventsPage(in.GetPageToken(), f.total), nil
}

func fleetEventsPage(token string, total int) *controlplanev1.ListFleetEventsResponse {
	from, to, next := pagedEvents(token, total)
	out := &controlplanev1.ListFleetEventsResponse{NextPageToken: next}
	for i := from; i < to; i++ {
		out.Events = append(out.Events, &controlplanev1.FleetEvent{Kind: fmt.Sprintf("kind-%03d", i)})
	}
	return out
}

func runInvocation(t *testing.T, c platformClients, args ...string) (string, error) {
	t.Helper()
	command, rest, ok := findPlatformCommand(args)
	if !ok {
		t.Fatalf("no command matches %q", args)
	}
	invoke, err := buildPlatformForTest(command, rest)
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	err = invoke(t.Context(), c, &out)
	return out.String(), err
}

func TestGetAuditShowsTheFirstPageAndNamesTheNextToken(t *testing.T) {
	f := &fakeAudit{total: 60}
	out, err := runInvocation(t, platformClients{Audit: f}, "get", "audit", "--account", testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out, "act-"); got != 50 {
		t.Errorf("rows = %d, want 50", got)
	}
	if !strings.Contains(out, "50 shown\nnext page: --page-token "+secondToken+"\n") {
		t.Errorf("footer missing or wrong:\n%s", out)
	}
	if strings.Contains(out, "of 0") {
		t.Errorf("footer claims a total the server does not give:\n%s", out)
	}
	if len(f.reqs) != 1 || f.reqs[0].GetPageSize() != 50 || f.reqs[0].GetPageToken() != "" {
		t.Errorf("requests = %v, want one with page size 50 and no token", f.reqs)
	}
}

func TestGetAuditAllFollowsTheToken(t *testing.T) {
	f := &fakeAudit{total: 60}
	out, err := runInvocation(t, platformClients{Audit: f}, "get", "audit", "--account", testAccount, "--all")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out, "act-"); got != 60 {
		t.Errorf("rows = %d, want 60", got)
	}
	if len(f.reqs) != 2 || f.reqs[1].GetPageToken() != secondToken {
		t.Errorf("requests = %v, want a second one carrying %q", f.reqs, secondToken)
	}
	if strings.Contains(out, "next page") {
		t.Errorf("a finished list names a next page:\n%s", out)
	}
}

func TestGetAuditPageTokenSendsItAndShowsOnlyThatPage(t *testing.T) {
	f := &fakeAudit{total: 60}
	out, err := runInvocation(t, platformClients{Audit: f}, "get", "audit", "--account", testAccount, "--page-token", secondToken)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 1 || f.reqs[0].GetPageToken() != secondToken {
		t.Errorf("requests = %v, want one carrying %q", f.reqs, secondToken)
	}
	if got := strings.Count(out, "act-"); got != 10 || !strings.Contains(out, "act-059") || strings.Contains(out, "act-000") {
		t.Errorf("want only the 10 rows of the second page:\n%s", out)
	}
	if strings.Contains(out, "next page") {
		t.Errorf("the last page names a next page:\n%s", out)
	}
}

func TestPageSizeReachesTheRequest(t *testing.T) {
	a := &fakeAudit{total: 5}
	if _, err := runInvocation(t, platformClients{Audit: a}, "get", "audit", "--account", testAccount, "--page-size", "7"); err != nil {
		t.Fatal(err)
	}
	fe := &fakeFleetEvents{total: 5}
	if _, err := runInvocation(t, platformClients{FleetEvents: fe}, "get", "fleet-events", "--account", testAccount, "--page-size", "8"); err != nil {
		t.Fatal(err)
	}
	fl := &fakeFleets{total: 5}
	if _, err := runInvocation(t, platformClients{Fleets: fl}, "fleet", "events", testFleetID, "--page-size", "9"); err != nil {
		t.Fatal(err)
	}
	if a.reqs[0].GetPageSize() != 7 || fe.reqs[0].GetPageSize() != 8 || fl.reqs[0].GetPageSize() != 9 {
		t.Errorf("page sizes = %d, %d, %d; want 7, 8, 9", a.reqs[0].GetPageSize(), fe.reqs[0].GetPageSize(), fl.reqs[0].GetPageSize())
	}
	if _, err := runInvocation(t, platformClients{Audit: a}, "get", "audit", "--account", testAccount, "--page-size", "x"); err == nil || !strings.Contains(err.Error(), "--page-size") {
		t.Errorf("err = %v, want a --page-size error", err)
	}
}

func TestGetFleetEventsAndFleetEventsFollowTheToken(t *testing.T) {
	fe := &fakeFleetEvents{total: 60}
	out, err := runInvocation(t, platformClients{FleetEvents: fe}, "get", "fleet-events", "--account", testAccount, "--all")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out, "kind-"); got != 60 || len(fe.reqs) != 2 || fe.reqs[1].GetPageToken() != secondToken {
		t.Errorf("get fleet-events --all: rows = %d, requests = %v", got, fe.reqs)
	}
	fl := &fakeFleets{total: 60}
	out, err = runInvocation(t, platformClients{Fleets: fl}, "fleet", "events", testFleetID, "--all")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out, "kind-"); got != 60 || len(fl.reqs) != 2 || fl.reqs[1].GetPageToken() != secondToken || fl.reqs[1].GetFleetId() != testFleetID {
		t.Errorf("fleet events --all: rows = %d, requests = %v", got, fl.reqs)
	}
	// Without --all they show the first page and name the next token.
	out, err = runInvocation(t, platformClients{Fleets: &fakeFleets{total: 60}}, "fleet", "events", testFleetID)
	if err != nil || !strings.Contains(out, "50 shown\nnext page: --page-token "+secondToken+"\n") {
		t.Errorf("fleet events: err = %v, output:\n%s", err, out)
	}
	out, err = runInvocation(t, platformClients{FleetEvents: &fakeFleetEvents{total: 60}}, "get", "fleet-events", "--account", testAccount)
	if err != nil || !strings.Contains(out, "50 shown\nnext page: --page-token "+secondToken+"\n") {
		t.Errorf("get fleet-events: err = %v, output:\n%s", err, out)
	}
}

func TestAListThatFitsOnOnePageHasNoFooter(t *testing.T) {
	for name, run := range map[string]func() (string, error){
		"get audit": func() (string, error) {
			return runInvocation(t, platformClients{Audit: &fakeAudit{total: 3}}, "get", "audit", "--account", testAccount)
		},
		"get fleet-events": func() (string, error) {
			return runInvocation(t, platformClients{FleetEvents: &fakeFleetEvents{total: 3}}, "get", "fleet-events", "--account", testAccount)
		},
		"fleet events": func() (string, error) {
			return runInvocation(t, platformClients{Fleets: &fakeFleets{total: 3}}, "fleet", "events", testFleetID)
		},
	} {
		out, err := run()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(out, "next page") || strings.Contains(out, "shown") {
			t.Errorf("%s prints a footer for a list that fits on one page:\n%s", name, out)
		}
	}
}

func TestAFailingLaterPageWithAllPrintsNoPartialList(t *testing.T) {
	f := &fakeAudit{total: 60, failAt: secondToken}
	out, err := runInvocation(t, platformClients{Audit: f}, "get", "audit", "--account", testAccount, "--all")
	if err == nil || !strings.Contains(err.Error(), "second page failed") {
		t.Fatalf("err = %v, want the error of the second page", err)
	}
	if out != "" {
		t.Errorf("printed a partial list:\n%s", out)
	}
}

func TestJSONCarriesTheTokenOfTheFirstPageAndNoneOfTheLast(t *testing.T) {
	read := func(args ...string) *controlplanev1.ListAuditEventsResponse {
		out, err := runInvocation(t, platformClients{Audit: &fakeAudit{total: 60}}, append([]string{"get", "audit", "--account", testAccount, "-o", "json"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		var list controlplanev1.ListAuditEventsResponse
		if err := protojson.Unmarshal([]byte(out), &list); err != nil {
			t.Fatalf("json: %v\n%s", err, out)
		}
		return &list
	}
	if got := read().GetNextPageToken(); got != secondToken {
		t.Errorf("first page token = %q, want %q", got, secondToken)
	}
	last := read("--page-token", secondToken)
	if last.GetNextPageToken() != "" || len(last.GetEvents()) != 10 {
		t.Errorf("last page: token = %q, rows = %d", last.GetNextPageToken(), len(last.GetEvents()))
	}
	if got := len(read("--all").GetEvents()); got != 60 {
		t.Errorf("--all rows = %d, want 60", got)
	}
}

func TestPageFlagsAreRefusedForKindsThatDoNotPage(t *testing.T) {
	for _, kind := range []string{"agents", "fleets", "environments"} {
		for _, flag := range [][]string{{"--page-size", "5"}, {"--page-token", "t"}, {"--all"}} {
			args := append([]string{"get", kind, "--account", testAccount}, flag...)
			_, err := runInvocation(t, platformClients{}, args...)
			if err == nil || !strings.Contains(err.Error(), "get "+kind+" does not page") {
				t.Errorf("%v: err = %v, want a usage error that %s does not page", args, err, kind)
			}
		}
	}
	if _, err := runInvocation(t, platformClients{}, "get", "audit", "--account", testAccount, "--order-by", "x"); err == nil {
		t.Error("get audit accepts --order-by, which the Control API does not take")
	}
}
