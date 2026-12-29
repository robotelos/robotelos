// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseagent

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/configprovider"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

// cleanReactArtifact is a react release that passes every rule of a run and names the model of the process.
const cleanReactArtifact = `{"schemaVersion":4,"settings":{"strategy":"react"},"model":{"provider":"ollama","model":"qwen3:8b"},` +
	`"tools":[{"versionId":"t1","definition":{"name":"search","inputSchema":{"type":"object"}},` +
	`"server":{"id":"s1","versionId":"sv1","name":"crm","forwardUserToken":false}}],"skills":[]}`

type reactRouter struct{}

func (reactRouter) Route(context.Context, string, string, string, split.Conversation) (split.Choice, error) {
	return split.Choice{Variant: split.Stable, Release: releasestore.Release{
		ReleaseID: "r1", Digest: fleet.ReleaseDigest([]byte(cleanReactArtifact)), SchemaVersion: fleet.SupportedSchemaVersion, Artifact: cleanReactArtifact,
	}}, nil
}

// The gateway builds its provider without the react option (datapool.go), so a react release, however clean, is not
// served as a plain chat turn: the turn fails as "cannot run" and the model is never called.
func TestAReactReleaseIsNotServedAsPlainChatWhenTheProviderHasNoReactOption(t *testing.T) {
	provider, err := configprovider.New(reactRouter{}, configprovider.Sizes{})
	if err != nil {
		t.Fatal(err)
	}
	co := &fakeCompleter{text: "hello there"}
	a, err := New(Config{Admitter: provider, Completer: co, Conversations: seed(t, account), Environment: "dev", AgentID: "agent-1"})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := a.Reply(context.Background(), history())
	if err != nil {
		t.Fatalf("error = %v, want a failed turn", err)
	}
	if turn.Outcome != "failed" || !strings.Contains(text(t, turn), "cannot run") || co.calls.Load() != 0 {
		t.Fatalf("turn = %+v, model calls %d, want a failed \"cannot run\" turn and no model call", turn, co.calls.Load())
	}
}

func (r reactRouter) Follow(ctx context.Context, a, g, e string, c split.Conversation) (split.Choice, error) {
	return r.Route(ctx, a, g, e, c)
}
