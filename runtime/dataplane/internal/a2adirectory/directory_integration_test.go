//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2adirectory_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2abinding"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2adirectory"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/platformtest"
)

var ctx = context.Background()

type rig struct {
	w   *releasestore.Writer
	dir *a2adirectory.Directory
}

func newRig(t *testing.T) rig {
	t.Helper()
	db := platformtest.NewDataDB(t)
	w, err := releasestore.NewWriter(db.Writer)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := a2adirectory.New(db.App, "prod")
	if err != nil {
		t.Fatal(err)
	}
	return rig{w: w, dir: dir}
}

func artifact(name, visibility string) string {
	vis := ""
	if visibility != "" {
		vis = fmt.Sprintf(`,"visibility":%q,"description":"d"`, visibility)
	}
	return fmt.Sprintf(`{"agent":{"id":"x","name":%q%s},"schemaVersion":1}`, name, vis)
}

func (r rig) serve(t *testing.T, account, env, art, subject, state string) {
	t.Helper()
	it := fleet.Item{
		AccountID: account, AgentID: uuid.NewString(), Environment: env, Generation: 1, State: "ACTIVE",
		ReleaseID: uuid.NewString(), Digest: fleet.ReleaseDigest([]byte(art)), SchemaVersion: 1, Artifact: art, AllowedPrincipal: subject,
	}
	if err := r.w.Load(ctx, it); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := r.w.Probe(ctx, it.Key()); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if state == "REVOKED" {
		if err := r.w.Unload(ctx, it.Key()); err != nil {
			t.Fatalf("revoke: %v", err)
		}
	}
}

func TestAPublicActiveAgentIsFoundByNameInItsOwnAccount(t *testing.T) {
	r := newRig(t)
	acct := uuid.NewString()
	r.serve(t, acct, "prod", artifact("summarizer", "public"), "", "ACTIVE")
	a, err := r.dir.PublicAgent(ctx, acct, "summarizer")
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "summarizer" || a.Description != "d" {
		t.Errorf("agent %+v", a)
	}
}

func TestEverythingThatIsNotAPublicActiveAgentOfTheCallerIsNotFound(t *testing.T) {
	r := newRig(t)
	mine, other := uuid.NewString(), uuid.NewString()
	r.serve(t, mine, "prod", artifact("pub", "public"), "", "ACTIVE")
	r.serve(t, mine, "prod", artifact("internal-one", "internal"), "", "ACTIVE")
	r.serve(t, mine, "prod", artifact("no-vis", ""), "", "ACTIVE")
	r.serve(t, mine, "prod", artifact("personal", "public"), "par_owner", "ACTIVE")
	r.serve(t, mine, "dev", artifact("dev-only", "public"), "", "ACTIVE")
	r.serve(t, mine, "prod", artifact("revoked", "public"), "", "REVOKED")

	cases := []struct{ name, account, agent string }{
		{"another account", other, "pub"},
		{"unknown name", mine, "ghost"},
		{"internal", mine, "internal-one"},
		{"no visibility", mine, "no-vis"},
		{"personal agent", mine, "personal"},
		{"other environment", mine, "dev-only"},
		{"revoked", mine, "revoked"},
		{"account that is not a uuid", "not-a-uuid", "pub"},
		{"empty account", "", "pub"},
	}
	for _, c := range cases {
		if _, err := r.dir.PublicAgent(ctx, c.account, c.agent); !errors.Is(err, a2abinding.ErrAgentNotFound) {
			t.Errorf("%s: %v, want ErrAgentNotFound", c.name, err)
		}
	}
}

func TestNewValidatesItsArguments(t *testing.T) {
	if _, err := a2adirectory.New(nil, "prod"); err == nil {
		t.Error("a nil pool must be refused")
	}
	db := platformtest.NewDataDB(t)
	if _, err := a2adirectory.New(db.App, "production"); err == nil {
		t.Error("an unknown environment must be refused")
	}
}

func TestADatabaseFailureIsNotANotFound(t *testing.T) {
	db := platformtest.NewDataDB(t)
	dir, err := a2adirectory.New(db.App, "prod")
	if err != nil {
		t.Fatal(err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := dir.PublicAgent(cctx, uuid.NewString(), "x"); err == nil || errors.Is(err, a2abinding.ErrAgentNotFound) {
		t.Errorf("a cancelled context is a failure, got %v", err)
	}
}

// One artifact in the account that is not JSON must not turn lookups into failures: the lookup is about the agent asked for.
func TestAServedArtifactThatIsNotJSONDoesNotBreakLookups(t *testing.T) {
	r := newRig(t)
	acct := uuid.NewString()
	r.serve(t, acct, "prod", "not json at all", "", "ACTIVE")
	r.serve(t, acct, "prod", artifact("pub", "public"), "", "ACTIVE")
	if _, err := r.dir.PublicAgent(ctx, acct, "ghost"); !errors.Is(err, a2abinding.ErrAgentNotFound) {
		t.Errorf("unknown name next to a bad artifact: %v", err)
	}
	if a, err := r.dir.PublicAgent(ctx, acct, "pub"); err != nil || a.Name != "pub" {
		t.Errorf("the public agent next to a bad artifact: %+v %v", a, err)
	}
}

// Two served releases can carry one name (a renamed agent keeps its old name in its release until it is released again).
// The answer must not depend on the scan order: the pointer that moved last wins.
func TestTwoServedReleasesWithOneNameAnswerWithTheNewestPointer(t *testing.T) {
	r := newRig(t)
	acct := uuid.NewString()
	older := fmt.Sprintf(`{"agent":{"id":"old","name":"dup","visibility":"public","description":"older"},"n":%d}`, 1)
	newer := fmt.Sprintf(`{"agent":{"id":"new","name":"dup","visibility":"public","description":"newer"},"n":%d}`, 2)
	r.serve(t, acct, "prod", older, "", "ACTIVE")
	r.serve(t, acct, "prod", newer, "", "ACTIVE")
	for range 5 {
		a, err := r.dir.PublicAgent(ctx, acct, "dup")
		if err != nil || a.Description != "newer" {
			t.Fatalf("got %+v %v, want the newest pointer", a, err)
		}
	}
}

// The newest pointer answers for a name whatever its visibility: an agent that took a name over and is internal hides the
// older public agent that carried it, so the card never describes an agent the control plane no longer calls by that name.
func TestANewerInternalAgentOfTheSameNameHidesAnOlderPublicOne(t *testing.T) {
	r := newRig(t)
	acct := uuid.NewString()
	r.serve(t, acct, "prod", `{"agent":{"id":"old","name":"dup","visibility":"public","description":"older"}}`, "", "ACTIVE")
	r.serve(t, acct, "prod", `{"agent":{"id":"new","name":"dup","visibility":"internal"}}`, "", "ACTIVE")
	if a, err := r.dir.PublicAgent(ctx, acct, "dup"); !errors.Is(err, a2abinding.ErrAgentNotFound) {
		t.Fatalf("got %+v %v, want not found", a, err)
	}
	// An internal agent of another name does not matter, and a later public one of the same name answers again.
	r.serve(t, acct, "prod", `{"agent":{"id":"third","name":"dup","visibility":"public","description":"third"}}`, "", "ACTIVE")
	if a, err := r.dir.PublicAgent(ctx, acct, "dup"); err != nil || a.Description != "third" {
		t.Fatalf("got %+v %v, want the newest public one", a, err)
	}
}
