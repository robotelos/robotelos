//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package channels_test

import (
	"errors"
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/audit"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/channels"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	env                                      *platformtest.Env
	svc                                      *channels.Service
	audit                                    *audit.Service
	owner, maintainer, developer, otherOwner core.Actor
	account, other                           platformtest.Account
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	env := platformtest.New(t)
	svc, err := channels.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	auditSvc, err := audit.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	a, b := env.NewAccount(), env.NewAccount()
	actor := func(a platformtest.Account, u platformtest.User) core.Actor {
		return core.Actor{UserID: u.ID, AccountID: a.ID}
	}
	return &fixture{
		env: env, svc: svc, audit: auditSvc, account: a, other: b,
		owner: actor(a, a.Owner), maintainer: actor(a, a.NewMember("maintainer")), developer: actor(a, a.NewMember("developer")), otherOwner: actor(b, b.Owner),
	}
}

func spec(key, name string) channels.Spec {
	return channels.Spec{ChannelKey: key, DisplayName: name, SortOrder: 40, Enabled: true}
}

func TestANewAccountStartsWithTheDefaultChannelsInOrder(t *testing.T) {
	f := newFixture(t)
	got, err := f.svc.List(f.env.Ctx(), f.developer, channels.ListParams{})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, c := range got.Channels {
		keys = append(keys, c.ChannelKey)
	}
	want := []string{"app", "web", "phone", "ivr"}
	if len(keys) != 4 || keys[0] != want[0] || keys[1] != want[1] || keys[2] != want[2] || keys[3] != want[3] || got.Total != 4 {
		t.Fatalf("default channels = %v (total %d), want %v ordered by sort order", keys, got.Total, want)
	}
}

func TestChannelCRUDVersionLockAndPermissions(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	created, err := f.svc.Create(ctx, f.maintainer, spec("slack", "Slack"))
	if err != nil {
		t.Fatal(err)
	}
	if created.Version != 1 || created.ChannelKey != "slack" || !created.Enabled || created.SortOrder != 40 {
		t.Fatalf("created channel: %+v", created)
	}
	if _, err = f.svc.Create(ctx, f.developer, spec("teams", "Teams")); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a developer creates a channel: %v, want forbidden", err)
	}
	if _, err = f.svc.Create(ctx, f.owner, spec("slack", "Slack again")); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a duplicate key: %v, want conflict", err)
	}
	if _, err = f.svc.Create(ctx, f.owner, spec("Bad-Key", "Bad")); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a malformed key: %v, want invalid", err)
	}
	if _, err = f.svc.Create(ctx, f.owner, spec("empty_name", "  ")); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a blank name: %v, want invalid", err)
	}

	got, err := f.svc.Get(ctx, f.developer, created.ID)
	if err != nil || got.ID != created.ID {
		t.Fatalf("a developer reads the channel: %+v, %v", got, err)
	}
	// The key never changes: an update names the display fields only.
	updated, err := f.svc.Update(ctx, f.owner, created.ID, channels.Update{DisplayName: "Slack workspace", Description: "Team chat", SortOrder: 50, Enabled: false}, channels.ExpectVersion(1))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.ChannelKey != "slack" || updated.DisplayName != "Slack workspace" || updated.Enabled || updated.Description != "Team chat" || updated.SortOrder != 50 {
		t.Fatalf("updated channel: %+v", updated)
	}
	if _, err = f.svc.Update(ctx, f.owner, created.ID, channels.Update{DisplayName: "stale", Enabled: true}, channels.ExpectVersion(1)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale update: %v, want conflict", err)
	}
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) || conflict.Current != 2 {
		t.Fatalf("the stale update did not report version 2: %v", err)
	}
	forced, err := f.svc.Update(ctx, f.owner, created.ID, channels.Update{DisplayName: "forced", Enabled: true}, channels.Force())
	if err != nil || forced.Version != 3 {
		t.Fatalf("a forced update: %+v, %v", forced, err)
	}
	if _, err = f.svc.Update(ctx, f.developer, created.ID, channels.Update{DisplayName: "no", Enabled: true}, channels.ExpectVersion(3)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a developer updates: %v, want forbidden", err)
	}
	if err = f.svc.Delete(ctx, f.owner, created.ID, channels.ExpectVersion(2)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale delete: %v, want conflict", err)
	}
	if err = f.svc.Delete(ctx, f.developer, created.ID, channels.ExpectVersion(3)); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a developer deletes: %v, want forbidden", err)
	}
	if err = f.svc.Delete(ctx, f.owner, created.ID, channels.ExpectVersion(3)); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.Get(ctx, f.owner, created.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a deleted channel: %v, want not found", err)
	}
}

func TestChannelsStayInTheirAccountAndAreAudited(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	created, err := f.svc.Create(ctx, f.owner, spec("discord", "Discord"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.Get(ctx, f.otherOwner, created.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a cross-account read: %v, want not found", err)
	}
	if _, err = f.svc.Update(ctx, f.otherOwner, created.ID, channels.Update{DisplayName: "x", Enabled: true}, channels.Force()); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a cross-account update: %v, want not found", err)
	}
	other, err := f.svc.List(ctx, f.otherOwner, channels.ListParams{Query: "discord"})
	if err != nil || len(other.Channels) != 0 {
		t.Fatalf("a cross-account list: %+v, %v", other, err)
	}
	// The same key is free in another account.
	if _, err = f.svc.Create(ctx, f.otherOwner, spec("discord", "Discord")); err != nil {
		t.Fatalf("the same key in another account: %v", err)
	}
	entries, _, err := f.audit.List(ctx, f.owner, audit.Filter{ResourceType: "workspace_channel", ResourceID: created.ID})
	if err != nil || len(entries) != 1 || entries[0].Action != "workspace_channel.create" {
		t.Fatalf("the audit trail: %+v, %v", entries, err)
	}
}

func TestChannelListSearchesFiltersAndPages(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	for _, k := range []string{"slack", "teams", "telegram"} {
		if _, err := f.svc.Create(ctx, f.owner, spec(k, k)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.svc.List(ctx, f.developer, channels.ListParams{Query: "tel"})
	if err != nil || len(got.Channels) != 1 || got.Channels[0].ChannelKey != "telegram" || got.Total != 1 {
		t.Fatalf("a search for tel: %+v, %v", got, err)
	}
	if _, err = f.svc.Update(ctx, f.owner, got.Channels[0].ID, channels.Update{DisplayName: "telegram", SortOrder: 40}, channels.Force()); err != nil {
		t.Fatal(err)
	}
	disabled := false
	off, err := f.svc.List(ctx, f.developer, channels.ListParams{Enabled: &disabled})
	if err != nil || len(off.Channels) != 1 || off.Channels[0].ChannelKey != "telegram" {
		t.Fatalf("the disabled channels: %+v, %v", off, err)
	}
	codec := page.RandomCodec()
	request := func(token string) channels.ListParams {
		t.Helper()
		q, err := page.Begin(codec, channels.PageSpec, page.Request{Resource: "channels", Account: f.developer.AccountID, Principal: f.developer.UserID, PageSize: 3, PageToken: token})
		if err != nil {
			t.Fatalf("begin the channel page: %v", err)
		}
		return channels.ListParams{Page: q}
	}
	first, err := f.svc.List(ctx, f.developer, request(""))
	if err != nil || len(first.Channels) != 3 || first.NextPageToken == "" || first.Total != 7 || first.Channels[0].ChannelKey != "app" {
		t.Fatalf("the first page of 3: %+v, %v", first, err)
	}
	second, err := f.svc.List(ctx, f.developer, request(first.NextPageToken))
	if err != nil || len(second.Channels) != 3 || second.NextPageToken == "" || second.Channels[0].ChannelKey != "ivr" {
		t.Fatalf("the second page: %+v, %v", second, err)
	}
	third, err := f.svc.List(ctx, f.developer, request(second.NextPageToken))
	if err != nil || len(third.Channels) != 1 || third.NextPageToken != "" {
		t.Fatalf("the last page: %+v, %v", third, err)
	}
}
