//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package skills_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/channels"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// A skill version may name only the enabled workspace channels of its account.
func TestASkillVersionNamesOnlyEnabledWorkspaceChannels(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	chans, err := channels.New(f.env.App)
	if err != nil {
		t.Fatal(err)
	}

	in := spec("channelled")
	in.Channels = []string{"web", "telegram"}
	if _, err = f.svc.Create(ctx, f.owner, in); !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), "telegram") || strings.Contains(err.Error(), "web,") {
		t.Fatalf("a channel the account does not have: %v, want invalid naming telegram only", err)
	}

	telegram, err := chans.Create(ctx, f.owner, channels.Spec{ChannelKey: "telegram", DisplayName: "Telegram", SortOrder: 50, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	created := f.create(t, f.owner, in)
	if created.Version != 1 || len(created.Channels) != 2 {
		t.Fatalf("the skill with a configured channel: %+v", created)
	}

	// Another account's channel does not count.
	otherIn := spec("elsewhere")
	otherIn.Channels = []string{"telegram"}
	if _, err = f.svc.Create(ctx, f.outsider, otherIn); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a channel of another account: %v, want invalid", err)
	}

	if _, err = chans.Update(ctx, f.owner, telegram.ID, channels.Update{DisplayName: "Telegram", SortOrder: 50, Enabled: false}, channels.Force()); err != nil {
		t.Fatal(err)
	}
	// What is stored stays readable.
	if got := f.get(t, f.owner, created.ID, 0); len(got.Channels) != 2 {
		t.Fatalf("the stored version after the channel was switched off: %+v", got)
	}
	// A change that stores no new version is not refused for it.
	renamed := in
	renamed.Description = "a new description"
	if _, err = f.svc.Update(ctx, f.owner, created.ID, renamed); err != nil {
		t.Fatalf("a description change with a disabled channel: %v", err)
	}
	if v := f.versions(created.ID); v != 1 {
		t.Fatalf("versions after a description change = %d, want 1", v)
	}
	// A new version may not keep the switched-off channel, and may after the channel is dropped from it.
	changed := in
	changed.Instructions = "Be kinder"
	if _, err = f.svc.Update(ctx, f.owner, created.ID, changed); !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), "telegram") {
		t.Fatalf("a new version naming a disabled channel: %v, want invalid", err)
	}
	changed.Channels = []string{"web"}
	if _, err = f.svc.Update(ctx, f.owner, created.ID, changed); err != nil {
		t.Fatalf("a new version with the enabled channel only: %v", err)
	}
	// The default of an empty list is web, which is checked like any other.
	empty := spec("defaulted")
	empty.Channels = nil
	if _, err = f.svc.Create(ctx, f.owner, empty); err != nil {
		t.Fatalf("the default channel of a new account: %v", err)
	}
}
