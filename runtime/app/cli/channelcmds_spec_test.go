// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeChannels records the requests of the channel spec-file tests through the client interface. The server-side fake
// that runs through the in-process gRPC path is fakeChannelsServer (channelcmds_test.go, registered in newCLIEnv).
type fakeChannels struct {
	mu      sync.Mutex
	creates []*controlplanev1.CreateChannelRequest
	updates []*controlplanev1.UpdateChannelRequest
	gets    int
}

func (f *fakeChannels) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.creates) + len(f.updates) + f.gets
}

func (f *fakeChannels) ListChannels(_ context.Context, _ *controlplanev1.ListChannelsRequest, _ ...grpc.CallOption) (*controlplanev1.ListChannelsResponse, error) {
	return &controlplanev1.ListChannelsResponse{}, nil
}

func (f *fakeChannels) GetChannel(_ context.Context, _ *controlplanev1.GetChannelRequest, _ ...grpc.CallOption) (*controlplanev1.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets++
	return &controlplanev1.Channel{Version: 3}, nil
}

func (f *fakeChannels) CreateChannel(_ context.Context, in *controlplanev1.CreateChannelRequest, _ ...grpc.CallOption) (*controlplanev1.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates = append(f.creates, in)
	return &controlplanev1.Channel{Id: "c1"}, nil
}

func (f *fakeChannels) UpdateChannel(_ context.Context, in *controlplanev1.UpdateChannelRequest, _ ...grpc.CallOption) (*controlplanev1.Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates = append(f.updates, in)
	return &controlplanev1.Channel{Id: "c1"}, nil
}

func (f *fakeChannels) DeleteChannel(_ context.Context, _ *controlplanev1.DeleteChannelRequest, _ ...grpc.CallOption) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func writeChannelSpec(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "spec.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const channelID = "22222222-2222-2222-2222-222222222222"

func TestChannelCreateReadsTheCamelCaseKeysTheHelpDocuments(t *testing.T) {
	f := &fakeChannels{}
	file := writeChannelSpec(t, `{"channelKey":"web","displayName":"Web chat","description":"d","sortOrder":7,"enabled":true}`)
	if _, err := runInvocation(t, platformClients{Channels: f}, "channel", "create", testAccount, "--spec-file", file); err != nil {
		t.Fatal(err)
	}
	if len(f.creates) != 1 {
		t.Fatalf("create calls = %d, want 1", len(f.creates))
	}
	got := f.creates[0].GetSpec()
	if f.creates[0].GetAccountId() != testAccount || got.GetChannelKey() != "web" || got.GetDisplayName() != "Web chat" ||
		got.GetDescription() != "d" || got.GetSortOrder() != 7 || !got.GetEnabled() {
		t.Errorf("request = %v", f.creates[0])
	}
}

func TestChannelCreateReadsTheProtoNamesToo(t *testing.T) {
	f := &fakeChannels{}
	file := writeChannelSpec(t, `{"channel_key":"web","display_name":"Web chat","sort_order":7,"enabled":true}`)
	if _, err := runInvocation(t, platformClients{Channels: f}, "channel", "create", testAccount, "--spec-file", file); err != nil {
		t.Fatal(err)
	}
	got := f.creates[0].GetSpec()
	if got.GetChannelKey() != "web" || got.GetDisplayName() != "Web chat" || got.GetSortOrder() != 7 || !got.GetEnabled() {
		t.Errorf("spec = %v", got)
	}
}

func TestChannelUpdateReadsTheCamelCaseKeysTheHelpDocuments(t *testing.T) {
	f := &fakeChannels{}
	file := writeChannelSpec(t, `{"displayName":"Web chat","description":"d","sortOrder":7,"enabled":true}`)
	if _, err := runInvocation(t, platformClients{Channels: f}, "channel", "update", testAccount, channelID, "--spec-file", file); err != nil {
		t.Fatal(err)
	}
	if len(f.updates) != 1 {
		t.Fatalf("update calls = %d, want 1", len(f.updates))
	}
	in := f.updates[0]
	got := in.GetSpec()
	if in.GetAccountId() != testAccount || in.GetChannelId() != channelID || got.GetDisplayName() != "Web chat" ||
		got.GetDescription() != "d" || got.GetSortOrder() != 7 || !got.GetEnabled() {
		t.Errorf("request = %v", in)
	}
	if in.ExpectedVersion == nil || in.GetExpectedVersion() != 3 {
		t.Errorf("expected version = %v, want the stored 3", in.ExpectedVersion)
	}
}

func TestChannelSpecFileRefusesWhatItCannotMapBeforeAnyRequest(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"unknown key", `{"displayName":"x","bogus":1}`, "bogus"},
		{"case variant", `{"DisplayName":"x"}`, "DisplayName"},
		{"malformed", `{"displayName":`, "spec.json"},
	}
	for _, tc := range cases {
		for _, args := range [][]string{
			{"channel", "create", testAccount},
			{"channel", "update", testAccount, channelID},
		} {
			t.Run(tc.name+" "+args[1], func(t *testing.T) {
				f := &fakeChannels{}
				file := writeChannelSpec(t, tc.body)
				_, err := runInvocation(t, platformClients{Channels: f}, append(args, "--spec-file", file)...)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error = %v, want one naming %q", err, tc.want)
				}
				if n := f.calls(); n != 0 {
					t.Errorf("fake saw %d calls, want 0", n)
				}
			})
		}
	}
}

func TestChannelSpecFileMissingFileIsAnError(t *testing.T) {
	f := &fakeChannels{}
	missing := filepath.Join(t.TempDir(), "nope.json")
	_, err := runInvocation(t, platformClients{Channels: f}, "channel", "create", testAccount, "--spec-file", missing)
	if err == nil || !strings.Contains(err.Error(), "nope.json") {
		t.Fatalf("error = %v, want one naming the file", err)
	}
	if f.calls() != 0 {
		t.Errorf("fake saw calls, want none")
	}
}
