// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeVoices records which RPC the tool reached and with what.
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

func (f *fakeVoices) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeVoices) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.syncError = nil, nil
}

func (f *fakeVoices) ListSelectableVoices(_ context.Context, r *controlplanev1.ListSelectableVoicesRequest) (*controlplanev1.ListVoiceCatalogResponse, error) {
	f.record("ListSelectableVoices:" + r.GetAccountId() + "/" + r.GetLanguage())
	return &controlplanev1.ListVoiceCatalogResponse{Voices: []*controlplanev1.VoiceCatalogEntry{{Id: "v1", DisplayName: "German voice"}}}, nil
}

func (f *fakeVoices) ListVoiceCatalog(context.Context, *controlplanev1.ListVoiceCatalogRequest) (*controlplanev1.ListVoiceCatalogResponse, error) {
	f.record("ListVoiceCatalog")
	return &controlplanev1.ListVoiceCatalogResponse{SyncEndpoint: "https://api.example.test/v1/voices"}, nil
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
	return &controlplanev1.SyncVoiceCatalogResponse{Provider: "elevenlabs", Seen: 3, Upserted: 3, ListingCoverage: "complete"}, nil
}

func TestEveryVoiceCatalogToolCallsItsOwnRPC(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	tests := map[string]struct {
		arguments map[string]any
		want      string
	}{
		"VoiceCatalog/ListSelectableVoices": {map[string]any{"account_id": "a1", "language": "de-AT"}, "ListSelectableVoices:a1/de-AT"},
		"VoiceCatalog/ListVoiceCatalog":     {map[string]any{}, "ListVoiceCatalog"},
		"VoiceCatalog/SetVoiceCuration":     {map[string]any{"voice_ids": []string{"v1", "v2"}, "is_curated": true}, "SetVoiceCuration:v1,v2/approve"},
		"VoiceCatalog/SyncVoiceCatalog":     {map[string]any{}, "SyncVoiceCatalog"},
	}
	for rpc, test := range tests {
		tool := AuthoringToolForMethod[rpc]
		if tool == "" {
			t.Fatalf("%s has no tool", rpc)
		}
		h.voices.reset()
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: test.arguments})
		if err != nil || result.IsError {
			t.Fatalf("%s: %+v, %v", tool, result, err)
		}
		if got := h.voices.seen(); len(got) != 1 || got[0] != test.want {
			t.Errorf("tool %s reached %v, want [%s]", tool, got, test.want)
		}
	}
}

// The tools that change the catalog are not read-only, and the one that lists it for a workspace is.
func TestTheVoiceCatalogToolsDeclareWhatTheyChange(t *testing.T) {
	h := newHarness(t)
	listed, err := h.connect(t, h.token(nil)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	readonly := map[string]bool{
		AuthoringToolForMethod["VoiceCatalog/ListSelectableVoices"]: true,
		AuthoringToolForMethod["VoiceCatalog/ListVoiceCatalog"]:     true,
		AuthoringToolForMethod["VoiceCatalog/SetVoiceCuration"]:     false,
		AuthoringToolForMethod["VoiceCatalog/SyncVoiceCatalog"]:     false,
	}
	found := 0
	for _, tool := range listed.Tools {
		want, ok := readonly[tool.Name]
		if !ok {
			continue
		}
		found++
		if got := tool.Annotations != nil && tool.Annotations.ReadOnlyHint; got != want {
			t.Errorf("tool %s read-only = %v, want %v", tool.Name, got, want)
		}
	}
	if found != len(readonly) {
		t.Fatalf("found %d of %d voice catalog tools", found, len(readonly))
	}
}

// A refused sync reaches the model with the sentence of the API: the URL called and the provider's code.
func TestARefusedSyncReachesTheModelWithTheSentence(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	h.voices.syncError = status.Error(codes.FailedPrecondition, "The provider rate-limited the request (429). Called https://api.example.test/v1/voices. Retry shortly.")
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: AuthoringToolForMethod["VoiceCatalog/SyncVoiceCatalog"], Arguments: map[string]any{}})
	if err != nil || !result.IsError {
		t.Fatalf("a refused sync = %+v, %v; want a tool error", result, err)
	}
	var text strings.Builder
	for _, c := range result.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	if !strings.Contains(text.String(), "rate-limited") || !strings.Contains(text.String(), "https://api.example.test/v1/voices") {
		t.Fatalf("the tool error = %q, want the sentence of the API", text.String())
	}
}
