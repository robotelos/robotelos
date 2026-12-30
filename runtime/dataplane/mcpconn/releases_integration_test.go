//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// point stores a release and the pointer of acct, agent in dev as the release writer.
func point(t *testing.T, r lookupRig, acct, agent, artifact, state string) {
	digest := revisionOf(artifact)
	t.Helper()
	ctx := context.Background()
	release := uuid.NewString()
	if _, err := r.db.Writer.Exec(ctx, `INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id) VALUES ($1, $2, $3, 1, $4, $5)`,
		acct, release, digest, artifact, agent); err != nil {
		t.Fatalf("store the release: %v", err)
	}
	if _, err := r.db.Writer.Exec(ctx, `INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state) VALUES ($1, $2, 'dev', $3, $4, 1, $5)`,
		acct, agent, release, digest, state); err != nil {
		t.Fatalf("store the pointer: %v", err)
	}
}

func TestReleasesSaysWhetherThePointerOfTheAccountAgentAndEnvironmentIsActive(t *testing.T) {
	r := newLookupRig(t)
	releases, err := NewReleases(r.db.Engine)
	if err != nil {
		t.Fatal(err)
	}
	const artifact = `{"release":"current"}`
	current, older := revisionOf(artifact), revisionOf(`{"release":"older"}`)
	revokedAgent, otherAccount := uuid.NewString(), uuid.NewString()
	point(t, r, r.acct, r.agent, artifact, "ACTIVE")
	point(t, r, r.acct, revokedAgent, artifact, "REVOKED")
	point(t, r, otherAccount, r.agent, artifact, "ACTIVE")

	for _, c := range []struct {
		name                        string
		account, agent, env, digest string
		want                        bool
	}{
		{"active", r.acct, r.agent, "dev", current, true},
		{"an older release of the active pointer", r.acct, r.agent, "dev", older, true},
		{"revoked", r.acct, revokedAgent, "dev", current, false},
		{"missing agent", r.acct, uuid.NewString(), "dev", current, false},
		{"another environment", r.acct, r.agent, "prod", current, false},
		{"the agent of another account", uuid.NewString(), r.agent, "dev", current, false},
		{"not an id", r.acct, "concierge", "dev", current, false},
	} {
		got, err := releases.ReleaseActive(context.Background(), c.account, c.agent, c.env, c.digest)
		if err != nil || got != c.want {
			t.Errorf("%s: active = %v, %v; want %v", c.name, got, err, c.want)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := releases.ReleaseActive(ctx, r.acct, r.agent, "dev", current); err == nil {
		t.Error("a cancelled read answered: want an error, which is no answer")
	}
	if _, err := NewReleases(nil); err == nil {
		t.Error("NewReleases(nil) succeeded")
	}
}
