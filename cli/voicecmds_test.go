// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeVoices records which RPC a command reached and with what.
type fakeVoices struct {
	controlplanev1.UnimplementedVoiceCatalogServer
	mu        sync.Mutex
	calls     []string
	syncError error
}

func (f *fakeVoices) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeVoices) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeVoices) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.syncError = nil, nil
}

func voiceEntry() *controlplanev1.VoiceCatalogEntry {
	return &controlplanev1.VoiceCatalogEntry{Id: "v1", Provider: "elevenlabs", ProviderVoiceId: "voice-de", DisplayName: "German voice", Languages: []string{"de"}, IsCurated: true, IsAvailable: true}
}

func (f *fakeVoices) ListSelectableVoices(_ context.Context, r *controlplanev1.ListSelectableVoicesRequest) (*controlplanev1.ListVoiceCatalogResponse, error) {
	f.record("ListSelectableVoices:" + r.GetAccountId() + "/" + r.GetLanguage())
	return &controlplanev1.ListVoiceCatalogResponse{Voices: []*controlplanev1.VoiceCatalogEntry{voiceEntry()}}, nil
}

func (f *fakeVoices) ListVoiceCatalog(context.Context, *controlplanev1.ListVoiceCatalogRequest) (*controlplanev1.ListVoiceCatalogResponse, error) {
	f.record("ListVoiceCatalog")
	return &controlplanev1.ListVoiceCatalogResponse{Voices: []*controlplanev1.VoiceCatalogEntry{voiceEntry()}, SyncEndpoint: "https://api.example.test/v1/voices"}, nil
}

func (f *fakeVoices) SetVoiceCuration(_ context.Context, r *controlplanev1.SetVoiceCurationRequest) (*controlplanev1.SetVoiceCurationResponse, error) {
	f.record("SetVoiceCuration:" + strings.Join(r.GetVoiceIds(), ",") + "/" + map[bool]string{true: "approve", false: "remove"}[r.GetIsCurated()])
	return &controlplanev1.SetVoiceCurationResponse{Updated: int32(len(r.GetVoiceIds()))}, nil
}

func (f *fakeVoices) SyncVoiceCatalog(context.Context, *controlplanev1.SyncVoiceCatalogRequest) (*controlplanev1.SyncVoiceCatalogResponse, error) {
	f.record("SyncVoiceCatalog")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.syncError != nil {
		return nil, f.syncError
	}
	return &controlplanev1.SyncVoiceCatalogResponse{Provider: "elevenlabs", Seen: 21, Upserted: 21, Withdrawn: 2, ListingCoverage: "complete"}, nil
}

func TestEveryVoiceCatalogCommandCallsItsOwnRPC(t *testing.T) {
	e := newCLIEnv(t)
	tests := map[string]struct {
		args []string
		want string
	}{
		"VoiceCatalog/ListSelectableVoices": {[]string{"voice", "list", "a1", "--language", "de-AT"}, "ListSelectableVoices:a1/de-AT"},
		"VoiceCatalog/ListVoiceCatalog":     {[]string{"voice-catalog", "list"}, "ListVoiceCatalog"},
		"VoiceCatalog/SetVoiceCuration":     {[]string{"voice-catalog", "curate", "--ids", "v1,v2", "--approve"}, "SetVoiceCuration:v1,v2/approve"},
		"VoiceCatalog/SyncVoiceCatalog":     {[]string{"voice-catalog", "sync"}, "SyncVoiceCatalog"},
	}
	for rpc, test := range tests {
		e.voices.reset()
		if _, stderr, err := e.run(test.args...); err != nil {
			t.Fatalf("%s: %v (%s)", strings.Join(test.args, " "), err, stderr)
		}
		if got := e.voices.snapshot(); len(got) != 1 || got[0] != test.want {
			t.Errorf("%s (%s) reached %v, want [%s]", strings.Join(test.args, " "), rpc, got, test.want)
		}
		if want := platformCommandForMethod[rpc]; !strings.HasPrefix(strings.Join(test.args, " "), want) {
			t.Errorf("platformCommandForMethod[%s] = %q, but the test runs %v", rpc, want, test.args)
		}
	}
}

func TestTheVoiceCatalogCommandsPrintTheEndpointTheResultAndTheRefusal(t *testing.T) {
	e := newCLIEnv(t)
	out, _, err := e.run("voice-catalog", "list")
	if err != nil || !strings.Contains(out, "German voice") || !strings.Contains(out, "https://api.example.test/v1/voices") {
		t.Fatalf("list printed %q, %v; want the voices and the sync endpoint", out, err)
	}
	if out, _, err = e.run("voice-catalog", "list", "-o", "json"); err != nil || !strings.Contains(out, `"syncEndpoint"`) {
		t.Fatalf("json list printed %q, %v", out, err)
	}
	out, _, err = e.run("voice-catalog", "sync")
	if err != nil || !strings.Contains(out, "21") || !strings.Contains(out, "2") || !strings.Contains(out, "complete") {
		t.Fatalf("sync printed %q, %v; want the counts and the coverage", out, err)
	}
	e.voices.syncError = status.Error(codes.FailedPrecondition, "The provider rate-limited the request (429). Called https://api.example.test/v1/voices. Retry shortly.")
	if _, _, err = e.run("voice-catalog", "sync"); err == nil || !strings.Contains(err.Error(), "rate-limited") || !strings.Contains(err.Error(), "https://api.example.test/v1/voices") {
		t.Fatalf("a refused sync = %v, want the sentence of the API", err)
	}
}

func TestACurationNamesItsVoicesAndOneDecision(t *testing.T) {
	e := newCLIEnv(t)
	for name, args := range map[string][]string{
		"no ids":         {"voice-catalog", "curate", "--approve"},
		"no decision":    {"voice-catalog", "curate", "--ids", "v1"},
		"both decisions": {"voice-catalog", "curate", "--ids", "v1", "--approve", "--remove"},
	} {
		if _, _, err := e.run(args...); err == nil {
			t.Errorf("%s: the command was accepted", name)
		}
	}
	if got := e.voices.snapshot(); len(got) != 0 {
		t.Fatalf("a refused command reached the API: %v", got)
	}
}
