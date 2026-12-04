// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeChannelsServer is the server side of the Channels service for the tests that go through e.run and the in-process
// gRPC path. It records every request and answers from what the test set up.
type fakeChannelsServer struct {
	controlplanev1.UnimplementedChannelsServer
	mu      sync.Mutex
	pages   map[string]*controlplanev1.ListChannelsResponse // keyed by the page token of the request; "" is the first page
	stored  *controlplanev1.Channel                         // what GetChannel returns; nil means not found
	failGet error
	failPut error // fails Create, Update and Delete, after recording them
	lists   []*controlplanev1.ListChannelsRequest
	gets    []*controlplanev1.GetChannelRequest
	creates []*controlplanev1.CreateChannelRequest
	updates []*controlplanev1.UpdateChannelRequest
	deletes []*controlplanev1.DeleteChannelRequest
}

func (f *fakeChannelsServer) ListChannels(_ context.Context, r *controlplanev1.ListChannelsRequest) (*controlplanev1.ListChannelsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists = append(f.lists, r)
	if p, ok := f.pages[r.GetPageToken()]; ok {
		return p, nil
	}
	return &controlplanev1.ListChannelsResponse{}, nil
}

func (f *fakeChannelsServer) GetChannel(_ context.Context, r *controlplanev1.GetChannelRequest) (*controlplanev1.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets = append(f.gets, r)
	if f.failGet != nil {
		return nil, f.failGet
	}
	if f.stored == nil {
		return nil, status.Error(codes.NotFound, "channel not found")
	}
	return f.stored, nil
}

func (f *fakeChannelsServer) CreateChannel(_ context.Context, r *controlplanev1.CreateChannelRequest) (*controlplanev1.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates = append(f.creates, r)
	if f.failPut != nil {
		return nil, f.failPut
	}
	s := r.GetSpec()
	return &controlplanev1.Channel{Id: channelID, ChannelKey: s.GetChannelKey(), DisplayName: s.GetDisplayName(), SortOrder: s.GetSortOrder(), Enabled: s.GetEnabled(), Version: 1}, nil
}

func (f *fakeChannelsServer) UpdateChannel(_ context.Context, r *controlplanev1.UpdateChannelRequest) (*controlplanev1.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates = append(f.updates, r)
	if f.failPut != nil {
		return nil, f.failPut
	}
	s := r.GetSpec()
	return &controlplanev1.Channel{Id: r.GetChannelId(), ChannelKey: "web", DisplayName: s.GetDisplayName(), SortOrder: s.GetSortOrder(), Enabled: s.GetEnabled(), Version: 9}, nil
}

func (f *fakeChannelsServer) DeleteChannel(_ context.Context, r *controlplanev1.DeleteChannelRequest) (*emptypb.Empty, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, r)
	if f.failPut != nil {
		return nil, f.failPut
	}
	return &emptypb.Empty{}, nil
}

// writes is the number of Create, Update and Delete calls the server saw.
func (f *fakeChannelsServer) writes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.creates) + len(f.updates) + len(f.deletes)
}

func (f *fakeChannelsServer) getCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.gets)
}

func (f *fakeChannelsServer) listRequests() []*controlplanev1.ListChannelsRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*controlplanev1.ListChannelsRequest(nil), f.lists...)
}

func (f *fakeChannelsServer) onlyUpdate(t *testing.T) *controlplanev1.UpdateChannelRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.updates) != 1 {
		t.Fatalf("UpdateChannel calls = %d, want 1", len(f.updates))
	}
	return f.updates[0]
}

func (f *fakeChannelsServer) onlyDelete(t *testing.T) *controlplanev1.DeleteChannelRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.deletes) != 1 {
		t.Fatalf("DeleteChannel calls = %d, want 1", len(f.deletes))
	}
	return f.deletes[0]
}

func testChannel(id, key, name string, enabled bool, order, version int32) *controlplanev1.Channel {
	return &controlplanev1.Channel{Id: id, ChannelKey: key, DisplayName: name, Enabled: enabled, SortOrder: order, Version: version}
}

func channelEnv(t *testing.T) *cliEnv {
	t.Helper()
	e := newCLIEnv(t)
	e.channels.stored = testChannel(channelID, "web", "Web chat", true, 1, 3)
	return e
}

func TestChannelListSendsTheQueryFilterOrderAndPaging(t *testing.T) {
	e := channelEnv(t)
	e.channels.pages = map[string]*controlplanev1.ListChannelsResponse{"": {}}
	if _, stderr, err := e.run("channel", "list", testAccount, "--query", "web", "--enabled", "false", "--order-by", "sort_order desc", "--page-size", "7", "--page-token", "tok"); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	got := e.channels.listRequests()
	if len(got) != 1 {
		t.Fatalf("ListChannels calls = %d, want 1", len(got))
	}
	r := got[0]
	if r.GetAccountId() != testAccount || r.GetQuery() != "web" || r.Enabled == nil || r.GetEnabled() || r.GetOrderBy() != "sort_order desc" || r.GetPageSize() != 7 || r.GetPageToken() != "tok" {
		t.Fatalf("request = %v", r)
	}
}

func TestChannelListEnabledFilter(t *testing.T) {
	for _, c := range []struct {
		args []string
		want *bool
	}{
		{nil, nil},
		{[]string{"--enabled", "true"}, new(true)},
		{[]string{"--enabled", "false"}, new(false)},
	} {
		e := channelEnv(t)
		if _, stderr, err := e.run(append([]string{"channel", "list", testAccount}, c.args...)...); err != nil {
			t.Fatalf("%v: %v\n%s", c.args, err, stderr)
		}
		r := e.channels.listRequests()[0]
		if (r.Enabled == nil) != (c.want == nil) || (c.want != nil && r.GetEnabled() != *c.want) {
			t.Errorf("%v: Enabled = %v, want %v", c.args, r.Enabled, c.want)
		}
	}
}

func TestChannelListRefusesABadEnabledValueAndPageSizeWithoutACall(t *testing.T) {
	for _, args := range [][]string{{"--enabled", "maybe"}, {"--page-size", "x"}} {
		e := channelEnv(t)
		if _, _, err := e.run(append([]string{"channel", "list", testAccount}, args...)...); err == nil {
			t.Errorf("%v: want an error", args)
		}
		if n := len(e.channels.listRequests()); n != 0 {
			t.Errorf("%v: %d calls reached the server", args, n)
		}
	}
}

func TestChannelListPrintsTheTableAndTheFooterWithTheNextPageToken(t *testing.T) {
	e := channelEnv(t)
	e.channels.pages = map[string]*controlplanev1.ListChannelsResponse{"": {
		Channels:      []*controlplanev1.Channel{testChannel("c1", "web", "Web chat", true, 1, 2), testChannel("c2", "sms", "SMS", false, 2, 5)},
		NextPageToken: "next-1", TotalSize: 5,
	}}
	out, stderr, err := e.run("channel", "list", testAccount)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	for _, want := range []string{"ID", "KEY", "NAME", "ENABLED", "ORDER", "VERSION", "c1", "web", "Web chat", "true", "c2", "sms", "false", "2 of 5 shown", "next page: --page-token next-1"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestChannelListAllFollowsThePageTokens(t *testing.T) {
	e := channelEnv(t)
	e.channels.pages = map[string]*controlplanev1.ListChannelsResponse{
		"":   {Channels: []*controlplanev1.Channel{testChannel("c1", "a", "A", true, 1, 1)}, NextPageToken: "p2", TotalSize: 3},
		"p2": {Channels: []*controlplanev1.Channel{testChannel("c2", "b", "B", true, 2, 1)}, NextPageToken: "p3", TotalSize: 3},
		"p3": {Channels: []*controlplanev1.Channel{testChannel("c3", "c", "C", true, 3, 1)}, TotalSize: 3},
	}
	out, stderr, err := e.run("channel", "list", testAccount, "--all")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	reqs := e.channels.listRequests()
	if len(reqs) != 3 || reqs[0].GetPageToken() != "" || reqs[1].GetPageToken() != "p2" || reqs[2].GetPageToken() != "p3" {
		t.Fatalf("requests = %v", reqs)
	}
	for _, id := range []string{"c1", "c2", "c3"} {
		if !strings.Contains(out, id) {
			t.Errorf("output lacks %s:\n%s", id, out)
		}
	}
	if !strings.Contains(out, "3 of 3 shown") || strings.Contains(out, "next page") {
		t.Errorf("footer wrong:\n%s", out)
	}
}

func TestChannelListWithoutAllReadsOnePage(t *testing.T) {
	e := channelEnv(t)
	e.channels.pages = map[string]*controlplanev1.ListChannelsResponse{
		"":   {Channels: []*controlplanev1.Channel{testChannel("c1", "a", "A", true, 1, 1)}, NextPageToken: "p2", TotalSize: 2},
		"p2": {Channels: []*controlplanev1.Channel{testChannel("c2", "b", "B", true, 2, 1)}, TotalSize: 2},
	}
	out, _, err := e.run("channel", "list", testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(e.channels.listRequests()); n != 1 || strings.Contains(out, "c2") {
		t.Fatalf("calls = %d, output:\n%s", n, out)
	}
}

func TestChannelListJSONIsAnArrayOfChannels(t *testing.T) {
	e := channelEnv(t)
	e.channels.pages = map[string]*controlplanev1.ListChannelsResponse{"": {Channels: []*controlplanev1.Channel{testChannel("c1", "web", "Web chat", true, 4, 2)}, TotalSize: 1}}
	out, stderr, err := e.run("channel", "list", testAccount, "-o", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("not a JSON array: %v\n%s", err, out)
	}
	if len(rows) != 1 || rows[0]["id"] != "c1" || rows[0]["channelKey"] != "web" || rows[0]["displayName"] != "Web chat" || !enabledOf(rows[0]) || rows[0]["sortOrder"] != float64(4) {
		t.Fatalf("rows = %v", rows)
	}
}

func TestChannelListEmpty(t *testing.T) {
	e := channelEnv(t)
	out, _, err := e.run("channel", "list", testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "ID") || !strings.Contains(out, "0 of 0 shown") {
		t.Errorf("text output:\n%s", out)
	}
	out, _, err = e.run("channel", "list", testAccount, "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "[]" {
		t.Errorf("json output = %q, want []", out)
	}
}

func TestChannelShowTextAndJSON(t *testing.T) {
	e := channelEnv(t)
	out, stderr, err := e.run("channel", "show", testAccount, channelID)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	want := "channel/" + channelID + " web name:\"Web chat\" enabled:true order:1 version:3\n"
	if out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	if len(e.channels.gets) != 1 || e.channels.gets[0].GetAccountId() != testAccount || e.channels.gets[0].GetChannelId() != channelID {
		t.Errorf("gets = %v", e.channels.gets)
	}
	out, _, err = e.run("channel", "show", testAccount, channelID, "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if got["id"] != channelID || got["channelKey"] != "web" || got["version"] != float64(3) {
		t.Errorf("json = %v", got)
	}
}

func TestChannelShowNotFoundReportsTheFlattenedStatus(t *testing.T) {
	e := newCLIEnv(t)
	_, _, err := e.run("channel", "show", testAccount, channelID)
	if err == nil || err.Error() != "NotFound: channel not found" {
		t.Fatalf("error = %v, want %q", err, "NotFound: channel not found")
	}
}

func TestChannelCreateSendsTheSpecAndPrintsTheChannel(t *testing.T) {
	e := channelEnv(t)
	file := writeChannelSpec(t, `{"channelKey":"web","displayName":"Web chat","description":"d","sortOrder":7,"enabled":true}`)
	out, stderr, err := e.run("channel", "create", testAccount, "--spec-file", file)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if len(e.channels.creates) != 1 {
		t.Fatalf("creates = %d", len(e.channels.creates))
	}
	r := e.channels.creates[0]
	s := r.GetSpec()
	if r.GetAccountId() != testAccount || s.GetChannelKey() != "web" || s.GetDisplayName() != "Web chat" || s.GetDescription() != "d" || s.GetSortOrder() != 7 || !s.GetEnabled() {
		t.Errorf("request = %v", r)
	}
	if want := "channel/" + channelID + " web name:\"Web chat\" enabled:true order:7 version:1\n"; out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	out, _, err = e.run("channel", "create", testAccount, "--spec-file", file, "-o", "json")
	var got map[string]any
	if err != nil || json.Unmarshal([]byte(out), &got) != nil || got["channelKey"] != "web" || got["version"] != float64(1) {
		t.Errorf("json output = %q, err %v", out, err)
	}
}

func TestChannelCreateNeedsASpecFile(t *testing.T) {
	e := channelEnv(t)
	if _, _, err := e.run("channel", "create", testAccount); err == nil || !strings.Contains(err.Error(), "--spec-file is required") {
		t.Fatalf("error = %v", err)
	}
	if e.channels.writes() != 0 {
		t.Error("a request reached the server")
	}
}

func TestChannelUpdateWithoutALockFlagReadsThenWritesTheFetchedVersion(t *testing.T) {
	e := channelEnv(t)
	file := writeChannelSpec(t, `{"displayName":"Renamed","sortOrder":2,"enabled":true}`)
	out, stderr, err := e.run("channel", "update", testAccount, channelID, "--spec-file", file)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if n := e.channels.getCount(); n != 1 {
		t.Fatalf("GetChannel calls = %d, want 1", n)
	}
	r := e.channels.onlyUpdate(t)
	if r.ExpectedVersion == nil || r.GetExpectedVersion() != 3 || r.GetForce() {
		t.Errorf("lock = %v force %v, want version 3 and no force", r.ExpectedVersion, r.GetForce())
	}
	if r.GetAccountId() != testAccount || r.GetChannelId() != channelID || r.GetSpec().GetDisplayName() != "Renamed" || r.GetSpec().GetSortOrder() != 2 || !r.GetSpec().GetEnabled() {
		t.Errorf("request = %v", r)
	}
	if want := "channel/" + channelID + " web name:\"Renamed\" enabled:true order:2 version:9\n"; out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
}

func TestChannelUpdateLockFlags(t *testing.T) {
	file := writeChannelSpec(t, `{"displayName":"Renamed"}`)
	for _, c := range []struct {
		name        string
		args        []string
		wantGets    int
		wantVersion *int32
		wantForce   bool
	}{
		{"expected version", []string{"--expected-version", "5"}, 0, new(int32(5)), false},
		{"expected version 3 equals the stored one and still does no read", []string{"--expected-version", "3"}, 0, new(int32(3)), false},
		{"force", []string{"--force"}, 0, nil, true},
		// Pinned as it is today: lockFlags.validate lets both flags through although the help says N|--force, and the
		// request carries both. See follow-up issue #96.
		{"both flags (pinned)", []string{"--expected-version", "5", "--force"}, 0, new(int32(5)), true},
		{"neither", nil, 1, new(int32(3)), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := channelEnv(t)
			args := append([]string{"channel", "update", testAccount, channelID, "--spec-file", file}, c.args...)
			if _, stderr, err := e.run(args...); err != nil {
				t.Fatalf("%v\n%s", err, stderr)
			}
			if n := e.channels.getCount(); n != c.wantGets {
				t.Errorf("GetChannel calls = %d, want %d", n, c.wantGets)
			}
			r := e.channels.onlyUpdate(t)
			if (r.ExpectedVersion == nil) != (c.wantVersion == nil) || (c.wantVersion != nil && r.GetExpectedVersion() != *c.wantVersion) {
				t.Errorf("ExpectedVersion = %v, want %v", r.ExpectedVersion, c.wantVersion)
			}
			if r.GetForce() != c.wantForce {
				t.Errorf("Force = %v, want %v", r.GetForce(), c.wantForce)
			}
		})
	}
}

func TestChannelUpdateRefusesABadExpectedVersionBeforeAnyCall(t *testing.T) {
	e := channelEnv(t)
	file := writeChannelSpec(t, `{"displayName":"Renamed"}`)
	for _, v := range []string{"two", "-1"} {
		if _, _, err := e.run("channel", "update", testAccount, channelID, "--spec-file", file, "--expected-version", v); err == nil || !strings.Contains(err.Error(), "is not a version number") {
			t.Errorf("%s: error = %v", v, err)
		}
	}
	if e.channels.getCount() != 0 || e.channels.writes() != 0 {
		t.Error("a request reached the server")
	}
}

func TestChannelUpdateConflictIsReportedAsAbortedWithOneWriteAndNoRead(t *testing.T) {
	e := channelEnv(t)
	// The server answers with an ErrorInfo reason (see #97) (VERSION_CONFLICT), but apiError flattens a status to
	// "<Code>: <message>", so the reason is lost on the CLI side and is not asserted here.
	e.channels.failPut = status.Error(codes.Aborted, "the channel changed: stored version 4, expected 3")
	file := writeChannelSpec(t, `{"displayName":"Renamed"}`)
	_, _, err := e.run("channel", "update", testAccount, channelID, "--spec-file", file, "--expected-version", "3")
	if err == nil || err.Error() != "Aborted: the channel changed: stored version 4, expected 3" {
		t.Fatalf("error = %v", err)
	}
	if n := e.channels.getCount(); n != 0 {
		t.Errorf("GetChannel calls = %d, want 0", n)
	}
	if len(e.channels.updates) != 1 || e.channels.writes() != 1 {
		t.Errorf("writes = %d, updates = %d, want exactly one", e.channels.writes(), len(e.channels.updates))
	}
}

func TestChannelUpdateNotFoundOnTheReadStopsBeforeTheWrite(t *testing.T) {
	e := newCLIEnv(t) // nothing stored
	file := writeChannelSpec(t, `{"displayName":"Renamed"}`)
	_, _, err := e.run("channel", "update", testAccount, channelID, "--spec-file", file)
	if err == nil || err.Error() != "NotFound: channel not found" {
		t.Fatalf("error = %v", err)
	}
	if e.channels.writes() != 0 {
		t.Error("the update was sent although the read failed")
	}
}

func TestChannelUpdateNotFoundOnTheWrite(t *testing.T) {
	e := channelEnv(t)
	e.channels.failPut = status.Error(codes.NotFound, "channel not found")
	file := writeChannelSpec(t, `{"displayName":"Renamed"}`)
	_, _, err := e.run("channel", "update", testAccount, channelID, "--spec-file", file, "--force")
	if err == nil || err.Error() != "NotFound: channel not found" {
		t.Fatalf("error = %v", err)
	}
}

func TestChannelUpdateReadsProtoNamesAndRefusesAStringBoolean(t *testing.T) {
	e := channelEnv(t)
	good := writeChannelSpec(t, `{"display_name":"Proto named","sort_order":4,"enabled":true}`)
	if _, stderr, err := e.run("channel", "update", testAccount, channelID, "--spec-file", good, "--force"); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	r := e.channels.onlyUpdate(t)
	if r.GetSpec().GetDisplayName() != "Proto named" || r.GetSpec().GetSortOrder() != 4 || !r.GetSpec().GetEnabled() {
		t.Errorf("spec = %v", r.GetSpec())
	}
	bad := writeChannelSpec(t, `{"displayName":"x","enabled":"yes"}`)
	if _, _, err := e.run("channel", "update", testAccount, channelID, "--spec-file", bad, "--force"); err == nil {
		t.Fatal("a string boolean was accepted")
	}
	if e.channels.writes() != 1 {
		t.Errorf("writes = %d, want only the first", e.channels.writes())
	}
}

func TestChannelUpdateNeedsASpecFile(t *testing.T) {
	e := channelEnv(t)
	if _, _, err := e.run("channel", "update", testAccount, channelID); err == nil || !strings.Contains(err.Error(), "--spec-file is required") {
		t.Fatalf("error = %v", err)
	}
	if e.channels.getCount() != 0 || e.channels.writes() != 0 {
		t.Error("a request reached the server")
	}
}

func TestChannelDeleteLockFlags(t *testing.T) {
	for _, c := range []struct {
		name        string
		args        []string
		wantGets    int
		wantVersion *int32
		wantForce   bool
	}{
		{"expected version", []string{"--expected-version", "5"}, 0, new(int32(5)), false},
		{"force", []string{"--force"}, 0, nil, true},
		// Pinned as it is today, as for update. See follow-up issue #96.
		{"both flags (pinned)", []string{"--expected-version", "5", "--force"}, 0, new(int32(5)), true},
		{"neither", nil, 1, new(int32(3)), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := channelEnv(t)
			args := append([]string{"channel", "delete", testAccount, channelID, "--yes"}, c.args...)
			out, stderr, err := e.run(args...)
			if err != nil {
				t.Fatalf("%v\n%s", err, stderr)
			}
			if want := "deleted channel " + channelID + "\n"; out != want {
				t.Errorf("output = %q, want %q", out, want)
			}
			if n := e.channels.getCount(); n != c.wantGets {
				t.Errorf("GetChannel calls = %d, want %d", n, c.wantGets)
			}
			r := e.channels.onlyDelete(t)
			if r.GetAccountId() != testAccount || r.GetChannelId() != channelID {
				t.Errorf("request = %v", r)
			}
			if (r.ExpectedVersion == nil) != (c.wantVersion == nil) || (c.wantVersion != nil && r.GetExpectedVersion() != *c.wantVersion) {
				t.Errorf("ExpectedVersion = %v, want %v", r.ExpectedVersion, c.wantVersion)
			}
			if r.GetForce() != c.wantForce {
				t.Errorf("Force = %v, want %v", r.GetForce(), c.wantForce)
			}
		})
	}
}

func TestChannelDeleteWithoutYesIsRefusedBeforeAnyCall(t *testing.T) {
	e := channelEnv(t)
	_, _, err := e.run("channel", "delete", testAccount, channelID)
	if err == nil || !strings.Contains(err.Error(), "repeat with --yes") {
		t.Fatalf("error = %v", err)
	}
	if e.channels.getCount() != 0 || e.channels.writes() != 0 {
		t.Error("a request reached the server")
	}
}

func TestChannelDeleteConflictAndNotFound(t *testing.T) {
	e := channelEnv(t)
	e.channels.failPut = status.Error(codes.Aborted, "the channel changed: stored version 4, expected 3")
	_, _, err := e.run("channel", "delete", testAccount, channelID, "--yes", "--expected-version", "3")
	if err == nil || err.Error() != "Aborted: the channel changed: stored version 4, expected 3" {
		t.Fatalf("conflict error = %v", err)
	}
	if e.channels.getCount() != 0 || e.channels.writes() != 1 {
		t.Errorf("gets = %d, writes = %d, want 0 and 1", e.channels.getCount(), e.channels.writes())
	}

	e = newCLIEnv(t) // nothing stored: the read of "neither flag" fails
	_, _, err = e.run("channel", "delete", testAccount, channelID, "--yes")
	if err == nil || err.Error() != "NotFound: channel not found" {
		t.Fatalf("not found error = %v", err)
	}
	if e.channels.writes() != 0 {
		t.Error("the delete was sent although the read failed")
	}
}

// delete takes -o json (commandOutput registers it) but prints its confirmation line whatever the format. Pinned as it
// is today.
func TestChannelDeleteIgnoresOutputJSON(t *testing.T) {
	e := channelEnv(t)
	out, stderr, err := e.run("channel", "delete", testAccount, channelID, "--yes", "--force", "-o", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if want := "deleted channel " + channelID + "\n"; out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
}

func TestChannelText(t *testing.T) {
	for _, c := range []struct {
		name string
		in   *controlplanev1.Channel
		want string
	}{
		{"full", testChannel("c1", "web", "Web chat", true, 3, 2), "channel/c1 web name:\"Web chat\" enabled:true order:3 version:2\n"},
		{"zero values", &controlplanev1.Channel{}, "channel/  name:\"\" enabled:false order:0 version:0\n"},
		{"quotes in the name are escaped", testChannel("c2", "k", `say "hi"`, false, 0, 1), "channel/c2 k name:\"say \\\"hi\\\"\" enabled:false order:0 version:1\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var b bytes.Buffer
			if err := channelText(&b, c.in); err != nil {
				t.Fatal(err)
			}
			if b.String() != c.want {
				t.Errorf("got %q, want %q", b.String(), c.want)
			}
		})
	}
}

func TestChannelMessages(t *testing.T) {
	a, b := testChannel("a", "k1", "A", true, 1, 1), testChannel("b", "k2", "B", false, 2, 2)
	for _, c := range []struct {
		name string
		in   []*controlplanev1.Channel
		want []*controlplanev1.Channel
	}{
		{"nil", nil, nil},
		{"empty", []*controlplanev1.Channel{}, nil},
		{"order is kept", []*controlplanev1.Channel{a, b}, []*controlplanev1.Channel{a, b}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := channelMessages(c.in)
			if got == nil || len(got) != len(c.want) {
				t.Fatalf("got %v, want %d messages (non-nil, so JSON prints [])", got, len(c.want))
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("message %d = %v, want %v", i, got[i], c.want[i])
				}
			}
		})
	}
}

func enabledOf(row map[string]any) bool {
	v, _ := row["enabled"].(bool)
	return v
}
