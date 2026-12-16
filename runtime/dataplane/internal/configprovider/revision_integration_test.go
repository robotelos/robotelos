//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// revItem is an item of one control plane epoch whose stable slot carries the revision of one connection to url.
func (r rig) revItem(t *testing.T, epoch string, generation int64, instructions, url string) fleet.Item {
	t.Helper()
	it := r.item("dev", generation, r.release(t, instructions))
	it.ControlEpoch = epoch
	it.Connections = []fleet.Connection{{
		ServerID: "srv-1", ServerName: "srv-1", ServerVersionID: "sv-1", BindingVersionID: "bv-1",
		TransportType: "streamable_http", AuthType: "none", URL: url, Slot: "stable",
	}}
	if err := it.SetEffectiveRevisions(); err != nil || it.EffectiveRevision == "" {
		t.Fatalf("revision %q, %v", it.EffectiveRevision, err)
	}
	return it
}

// The engine receives the revision its conversation was pinned with, from the cached pin as from the stored one,
// after the pointer has moved on to another revision.
func TestTheEngineReceivesTheRevisionOfThePin(t *testing.T) {
	r := newRig(t)
	epoch := uuid.NewString()
	first := r.revItem(t, epoch, 1, "You are the first agent.", "https://a.example/mcp")
	if err := r.writer.Activate(ctx, first, nil); err != nil {
		t.Fatal(err)
	}
	cached := r.provider(t, r.reader).ForEngine("dev")
	admit := func(a engine.AgentAdmitter, conversation string) engine.Agent {
		t.Helper()
		got, err := a.Admit(ctx, r.acct, r.agent, conversation, engine.Origin{})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := admit(cached, "conv-1"); got.EffectiveRevision != first.EffectiveRevision {
		t.Fatalf("admitted revision %q, want %q", got.EffectiveRevision, first.EffectiveRevision)
	}
	second := r.revItem(t, epoch, 2, "You are the second agent.", "https://b.example/mcp")
	if err := r.writer.Activate(ctx, second, nil); err != nil {
		t.Fatal(err)
	}
	if got := admit(cached, "conv-1"); got.EffectiveRevision != first.EffectiveRevision {
		t.Fatalf("the cached pin gave %q, want %q", got.EffectiveRevision, first.EffectiveRevision)
	}
	fresh := r.provider(t, r.reader).ForEngine("dev")
	if got := admit(fresh, "conv-1"); got.EffectiveRevision != first.EffectiveRevision {
		t.Fatalf("the stored pin gave %q, want %q", got.EffectiveRevision, first.EffectiveRevision)
	}
	if got := admit(fresh, "conv-2"); got.EffectiveRevision != second.EffectiveRevision {
		t.Fatalf("a new conversation got %q, want %q", got.EffectiveRevision, second.EffectiveRevision)
	}
}
