//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	grpcstatus "google.golang.org/grpc/status"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// A fleet reports what it did with the secret revocations it received (plan-secrets-3b.md, step 0d). These run the
// coordinator against PostgreSQL: the report is validated against the fleet's own grant records, written in the fleet's
// one transaction as robotelos_fleet, and never takes the release or pool statuses of the same message with it.

type secretRig struct {
	s      *stack.Stack
	tn     stack.Tenant
	fleet  platformtest.Fleet
	agent  string
	digest string
	ctx    context.Context
}

func newSecretRig(t *testing.T) *secretRig {
	t.Helper()
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	a, v := s.Publish(t, tn, "support")
	deployDev(t, s, tn, a.ID, 1, 0)
	return &secretRig{s: s, tn: tn, fleet: fl, agent: a.ID, digest: v.Digest, ctx: s.Env.Ctx()}
}

// grant records a version of the account delivered to the fleet, in dev, and returns its id.
func (r *secretRig) grant(account, fleetID, ref string) string {
	r.s.Env.T.Helper()
	v := uuid.NewString()
	recordSecretVersion(r.s.Env, account, fleetID, ref, v)
	return v
}

// revoke records the revocation of a version, as the account's application would.
func (r *secretRig) revoke(account, ref, version string) {
	r.s.Env.T.Helper()
	r.s.Env.Exec(`INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by) VALUES ($1, 'dev', $2, $3, $4)`,
		account, ref, version, uuid.NewString())
}

// revoked is a version of the tenant granted to the rig's fleet and revoked.
func (r *secretRig) revokedVersion(ref string) string {
	r.s.Env.T.Helper()
	v := r.grant(r.tn.Account.ID, r.fleet.ID, ref)
	r.revoke(r.tn.Account.ID, ref, v)
	return v
}

func (r *secretRig) state(version string) string {
	r.s.Env.T.Helper()
	return platformtest.Value[string](r.s.Env, `SELECT COALESCE((SELECT state FROM secret_version_states WHERE fleet_id = $1 AND version_id = $2), '')`, r.fleet.ID, version)
}

func (r *secretRig) stateAccount(version string) string {
	r.s.Env.T.Helper()
	return platformtest.Value[string](r.s.Env, `SELECT account_id::text FROM secret_version_states WHERE fleet_id = $1 AND version_id = $2`, r.fleet.ID, version)
}

func (r *secretRig) updatedAt(version string) string {
	r.s.Env.T.Helper()
	return platformtest.Value[string](r.s.Env, `SELECT updated_at::text FROM secret_version_states WHERE fleet_id = $1 AND version_id = $2`, r.fleet.ID, version)
}

func (r *secretRig) events(kind string) int64 {
	r.s.Env.T.Helper()
	return r.s.Env.Count(`SELECT count(*) FROM fleet_events WHERE fleet_id = $1 AND kind = $2`, r.fleet.ID, kind)
}

func (r *secretRig) observedSecrets() int64 {
	r.s.Env.T.Helper()
	return r.s.Env.Count(`SELECT count(*) FROM fleet_observed_objects WHERE fleet_id = $1 AND kind = 'secret'`, r.fleet.ID)
}

func (r *secretRig) states() int64 {
	r.s.Env.T.Helper()
	return r.s.Env.Count(`SELECT count(*) FROM secret_version_states WHERE fleet_id = $1`, r.fleet.ID)
}

func (r *secretRig) lastSeq() int64 {
	r.s.Env.T.Helper()
	return r.s.Env.Count(`SELECT COALESCE((SELECT last_seq FROM fleet_observation_sessions WHERE fleet_id = $1), -1)`, r.fleet.ID)
}

func (r *secretRig) report(t *testing.T, epoch string, seq int64, entries ...fleetsync.SecretReportEntry) int64 {
	t.Helper()
	acked, err := r.s.Coordinator.ReportSecretsSeq(r.ctx, r.fleet.ID, epoch, seq, entries)
	if err != nil {
		t.Fatalf("ReportSecretsSeq(%s, %d) = %v", epoch, seq, err)
	}
	return acked
}

func secretEntry(version, state string) fleetsync.SecretReportEntry {
	return fleetsync.SecretReportEntry{VersionID: version, State: state}
}

func secretObject(version, state string) fleet.ObservedObject {
	return fleet.ObservedObject{Kind: "secret", Name: version, Phase: state}
}

// 1. An APPLIED report lands with the account of the grant, one event, and is acknowledged.
func TestAnAppliedSecretReportLandsWithTheGrantsAccount(t *testing.T) {
	r := newSecretRig(t)
	v := r.revokedVersion("secret://models/m1")
	if acked := r.report(t, "epoch-a", 1, secretEntry(v, fleetsync.SecretStateApplied)); acked != 1 {
		t.Fatalf("acked %d, want 1", acked)
	}
	if r.state(v) != "APPLIED" || r.stateAccount(v) != r.tn.Account.ID {
		t.Fatalf("state %q of account %s, want APPLIED of %s", r.state(v), r.stateAccount(v), r.tn.Account.ID)
	}
	if r.events("secret.revoked") != 1 {
		t.Fatalf("%d secret.revoked events, want 1", r.events("secret.revoked"))
	}
	msg := platformtest.Value[string](r.s.Env, `SELECT message FROM fleet_events WHERE fleet_id = $1 AND kind = 'secret.revoked' AND account_id IS NULL`, r.fleet.ID)
	if !strings.Contains(msg, v) {
		t.Fatalf("event message %q does not name the version", msg)
	}
	if n := r.s.Env.Count(`SELECT count(*) FROM fleet_observed_objects WHERE fleet_id = $1 AND kind = 'secret' AND name = $2 AND phase = 'APPLIED'`, r.fleet.ID, v); n != 1 {
		t.Fatalf("%d observed rows of the version, want 1", n)
	}
}

// 2. The same whole set reported again changes nothing: no second event, updated_at unchanged.
func TestARepeatedSecretReportChangesNothing(t *testing.T) {
	r := newSecretRig(t)
	v := r.revokedVersion("secret://models/m1")
	r.report(t, "epoch-a", 1, secretEntry(v, fleetsync.SecretStateApplied))
	before := r.updatedAt(v)
	full := fleetsync.SecretReportEntry{Environment: "dev", SecretRef: "secret://models/m1", VersionID: v, State: fleetsync.SecretStateApplied}
	if acked := r.report(t, "epoch-a", 2, full); acked != 2 {
		t.Fatalf("acked %d, want 2", acked)
	}
	r.report(t, "epoch-b", 1, secretEntry(v, fleetsync.SecretStateApplied)) // the agent restarted
	if r.events("secret.revoked") != 1 || r.updatedAt(v) != before || r.state(v) != "APPLIED" {
		t.Fatalf("after repeats: %d events, updated_at %s (was %s), state %s", r.events("secret.revoked"), r.updatedAt(v), before, r.state(v))
	}
}

// 3. UNRESOLVED, then APPLIED; a late UNRESOLVED after APPLIED leaves APPLIED and the call succeeds.
func TestUnresolvedMovesToAppliedAndNeverBack(t *testing.T) {
	r := newSecretRig(t)
	v := r.revokedVersion("secret://models/m1")
	r.report(t, "epoch-a", 1, secretEntry(v, fleetsync.SecretStateUnresolved))
	if r.state(v) != "UNRESOLVED" || r.events("secret.unresolved") != 1 {
		t.Fatalf("state %q, %d unresolved events", r.state(v), r.events("secret.unresolved"))
	}
	r.report(t, "epoch-a", 2, secretEntry(v, fleetsync.SecretStateUnresolved))
	if r.events("secret.unresolved") != 1 {
		t.Fatalf("a repeated UNRESOLVED became %d events", r.events("secret.unresolved"))
	}
	r.report(t, "epoch-a", 3, secretEntry(v, fleetsync.SecretStateApplied))
	if acked := r.report(t, "epoch-a", 4, secretEntry(v, fleetsync.SecretStateUnresolved)); acked != 4 {
		t.Fatalf("a late UNRESOLVED was acked %d, want 4", acked)
	}
	if r.state(v) != "APPLIED" || r.events("secret.revoked") != 1 || r.events("secret.unresolved") != 1 {
		t.Fatalf("state %q, %d revoked and %d unresolved events", r.state(v), r.events("secret.revoked"), r.events("secret.unresolved"))
	}
}

// 4. A REQUESTED state written by the control plane is moved forward by the fleet's report.
func TestAReportMovesARequestedStateForward(t *testing.T) {
	r := newSecretRig(t)
	v := r.revokedVersion("secret://models/m1")
	if _, err := r.s.Env.Control.Exec(r.ctx, `INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
		VALUES ($1, $2, 'dev', 'secret://models/m1', $3, 'REQUESTED')`, r.tn.Account.ID, r.fleet.ID, v); err != nil {
		t.Fatal(err)
	}
	r.report(t, "epoch-a", 1, secretEntry(v, fleetsync.SecretStateApplied))
	if r.state(v) != "APPLIED" || r.events("secret.revoked") != 1 {
		t.Fatalf("state %q, %d events, want APPLIED and 1", r.state(v), r.events("secret.revoked"))
	}
}

// 5. Every bad entry is refused on its own; the good entries of the same report land and the sequence advances.
func TestRefusedSecretEntriesDoNotAbortTheReport(t *testing.T) {
	r := newSecretRig(t)
	good := r.revokedVersion("secret://models/good")
	// Another fleet's version, granted there and revoked.
	other := r.s.Env.NewFleet("nonprod", r.tn.Account)
	foreign := r.grant(r.tn.Account.ID, other.ID, "secret://models/foreign")
	r.revoke(r.tn.Account.ID, "secret://models/foreign", foreign)
	unrevoked := r.grant(r.tn.Account.ID, r.fleet.ID, "secret://models/unrevoked")
	envMismatch := r.revokedVersion("secret://models/env")
	refMismatch := r.revokedVersion("secret://models/ref")
	unspecified := r.revokedVersion("secret://models/unspecified")
	// A second account, granted to the fleet when the version was recorded, and withdrawn since.
	gone := r.s.NewTenant()
	r.s.Env.Grant(r.fleet, gone.Account)
	withdrawn := r.grant(gone.Account.ID, r.fleet.ID, "secret://models/gone")
	r.revoke(gone.Account.ID, "secret://models/gone", withdrawn)
	r.s.Env.Exec(`DELETE FROM fleet_account_grants WHERE fleet_id = $1 AND account_id = $2`, r.fleet.ID, gone.Account.ID)

	acked := r.report(t, "epoch-a", 1,
		secretEntry(good, fleetsync.SecretStateApplied),
		secretEntry(foreign, fleetsync.SecretStateApplied),
		secretEntry(unrevoked, fleetsync.SecretStateApplied),
		secretEntry(uuid.NewString(), fleetsync.SecretStateApplied),
		fleetsync.SecretReportEntry{Environment: "prod", VersionID: envMismatch, State: fleetsync.SecretStateApplied},
		fleetsync.SecretReportEntry{SecretRef: "secret://models/other", VersionID: refMismatch, State: fleetsync.SecretStateApplied},
		secretEntry(unspecified, ""),
		secretEntry("not-a-uuid", fleetsync.SecretStateApplied),
		secretEntry(good, fleetsync.SecretStateUnresolved), // a duplicate keeps the first
		secretEntry(withdrawn, fleetsync.SecretStateApplied),
	)
	if acked != 1 || r.lastSeq() != 1 {
		t.Fatalf("acked %d, last seq %d, want the report applied as 1", acked, r.lastSeq())
	}
	if r.state(good) != "APPLIED" || r.states() != 1 {
		t.Fatalf("state of the good entry %q, %d states, want APPLIED and only it", r.state(good), r.states())
	}
	if n := r.s.Env.Count(`SELECT count(*) FROM secret_version_states WHERE version_id IN ($1, $2)`, foreign, withdrawn); n != 0 {
		t.Fatalf("%d states of another fleet's or a withdrawn account's version", n)
	}
	if r.events("secret.revoked") != 1 || r.events("secret.unresolved") != 0 {
		t.Fatalf("%d revoked and %d unresolved events, want 1 and 0", r.events("secret.revoked"), r.events("secret.unresolved"))
	}
}

// 5, on the stream: a malformed id or a refused entry beside a release status refuses only itself.
func TestRefusedSecretObjectsOnTheStreamDoNotAbortTheMessage(t *testing.T) {
	r := newSecretRig(t)
	good := r.revokedVersion("secret://models/good")
	if err := r.s.Coordinator.BeginObservation(r.ctx, r.fleet.ID, "epoch-a", "test"); err != nil {
		t.Fatal(err)
	}
	world := []fleet.ObservedObject{
		releaseObject(r.tn.Account.ID, r.agent, 1, "Ready", r.digest),
		secretObject("not-a-uuid", fleetsync.SecretStateApplied),
		secretObject(uuid.NewString(), fleetsync.SecretStateApplied),
		secretObject(good, "REQUESTED"),
	}
	if acked, err := r.s.Coordinator.ApplyState(r.ctx, r.fleet.ID, "epoch-a", 1, world); err != nil || acked != 1 {
		t.Fatalf("ApplyState = %d, %v, want 1", acked, err)
	}
	if phase := platformtest.Value[string](r.s.Env, `SELECT phase FROM agent_rollout_observations WHERE fleet_id = $1 AND agent_id = $2`, r.fleet.ID, r.agent); phase != "Ready" {
		t.Fatalf("the release status of the message is %q, want Ready", phase)
	}
	if r.states() != 0 || r.observedSecrets() != 0 {
		t.Fatalf("%d states and %d secret observations from refused objects", r.states(), r.observedSecrets())
	}
	for i, name := range []string{"not-a-uuid", "also/not-a-uuid"} {
		if acked, err := r.s.Coordinator.ApplyUpsert(r.ctx, r.fleet.ID, "epoch-a", int64(2+i), secretObject(name, fleetsync.SecretStateApplied)); err != nil || acked != int64(2+i) {
			t.Fatalf("an upsert of %q = %d, %v, want it refused and acknowledged", name, acked, err)
		}
	}
	if r.states() != 0 || r.observedSecrets() != 0 || r.lastSeq() != 3 {
		t.Fatalf("%d states, %d observations, last seq %d after malformed upserts", r.states(), r.observedSecrets(), r.lastSeq())
	}
}

// 6. A fleet shared by two accounts: each state carries the account of its grant, and an account reads only its own.
func TestASharedFleetWritesEachStateUnderItsAccount(t *testing.T) {
	r := newSecretRig(t)
	two := r.s.NewTenant()
	r.s.Env.Grant(r.fleet, two.Account)
	v1 := r.revokedVersion("secret://models/one")
	v2 := r.grant(two.Account.ID, r.fleet.ID, "secret://models/two")
	r.revoke(two.Account.ID, "secret://models/two", v2)
	r.report(t, "epoch-a", 1, secretEntry(v1, fleetsync.SecretStateApplied), secretEntry(v2, fleetsync.SecretStateUnresolved))
	if r.stateAccount(v1) != r.tn.Account.ID || r.stateAccount(v2) != two.Account.ID {
		t.Fatalf("accounts %s and %s, want %s and %s", r.stateAccount(v1), r.stateAccount(v2), r.tn.Account.ID, two.Account.ID)
	}
	readAs := func(account string) []string {
		var versions []string
		err := pgx.BeginFunc(r.ctx, r.s.Env.App, func(tx pgx.Tx) error {
			if _, err := tx.Exec(r.ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
				return err
			}
			rows, err := tx.Query(r.ctx, `SELECT version_id::text FROM secret_version_states`)
			if err != nil {
				return err
			}
			versions, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return versions
	}
	if got := readAs(r.tn.Account.ID); len(got) != 1 || got[0] != v1 {
		t.Fatalf("account one reads %v, want only %s", got, v1)
	}
	if got := readAs(two.Account.ID); len(got) != 1 || got[0] != v2 {
		t.Fatalf("account two reads %v, want only %s", got, v2)
	}
}

// 7. Secrets are a set of their own: a secret report keeps the release and pool rows, and a release or pool report keeps
// the secret rows and states.
func TestSecretReportsAndOtherReportsLeaveEachOtherAlone(t *testing.T) {
	r := newSecretRig(t)
	v := r.revokedVersion("secret://models/m1")
	if _, err := r.s.Coordinator.ReportStatusSeq(r.ctx, r.fleet.ID, "epoch-a", 1, []fleetsync.StatusReport{status(r.tn.Account.ID, r.agent, 1, "Ready", r.digest)}); err != nil {
		t.Fatal(err)
	}
	r.s.Env.Exec(`INSERT INTO fleet_observed_objects (fleet_id, kind, name, epoch, seq) VALUES ($1, 'pool', 'pool-1', 'epoch-a', 1)`, r.fleet.ID)
	others := func() (int64, int64) {
		return r.s.Env.Count(`SELECT count(*) FROM fleet_observed_objects WHERE fleet_id = $1 AND kind IN ('release', 'pool')`, r.fleet.ID),
			r.s.Env.Count(`SELECT count(*) FROM agent_rollout_observations WHERE fleet_id = $1`, r.fleet.ID)
	}
	for _, step := range []struct {
		epoch string
		seq   int64
	}{{"epoch-a", 2}, {"epoch-b", 1}} {
		r.report(t, step.epoch, step.seq, secretEntry(v, fleetsync.SecretStateApplied))
		if objects, observations := others(); objects != 2 || observations != 1 {
			t.Fatalf("after a secret report in %s: %d release and pool rows, %d release observations, want 2 and 1", step.epoch, objects, observations)
		}
	}
	if _, err := r.s.Coordinator.ReportStatusSeq(r.ctx, r.fleet.ID, "epoch-b", 2, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Coordinator.ReportPoolsSeq(r.ctx, r.fleet.ID, "epoch-b", 3, nil); err != nil {
		t.Fatal(err)
	}
	if r.observedSecrets() != 1 || r.state(v) != "APPLIED" {
		t.Fatalf("after empty release and pool sets: %d secret rows, state %q", r.observedSecrets(), r.state(v))
	}
}

// 8. A state is never deleted when its version vanishes from what the fleet reports.
func TestSecretStatesSurviveEveryVanish(t *testing.T) {
	r := newSecretRig(t)
	v1, v2 := r.revokedVersion("secret://models/m1"), r.revokedVersion("secret://models/m2")
	r.report(t, "epoch-a", 1, secretEntry(v1, fleetsync.SecretStateApplied), secretEntry(v2, fleetsync.SecretStateUnresolved))
	check := func(when string) {
		t.Helper()
		if r.state(v1) != "APPLIED" || r.state(v2) != "UNRESOLVED" {
			t.Fatalf("%s: states %q and %q, want APPLIED and UNRESOLVED", when, r.state(v1), r.state(v2))
		}
	}
	r.report(t, "epoch-a", 2)
	if r.observedSecrets() != 0 {
		t.Fatalf("an empty set left %d secret observations", r.observedSecrets())
	}
	check("an empty set")
	r.report(t, "epoch-a", 3, secretEntry(v1, fleetsync.SecretStateApplied), secretEntry(v2, fleetsync.SecretStateUnresolved))
	if err := r.s.Coordinator.BeginObservation(r.ctx, r.fleet.ID, "epoch-s", "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Coordinator.ApplyState(r.ctx, r.fleet.ID, "epoch-s", 1, []fleet.ObservedObject{releaseObject(r.tn.Account.ID, r.agent, 1, "Ready", r.digest)}); err != nil {
		t.Fatal(err)
	}
	check("a state of the world without secrets")
	if _, err := r.s.Coordinator.ApplyUpsert(r.ctx, r.fleet.ID, "epoch-s", 2, secretObject(v1, fleetsync.SecretStateApplied)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Coordinator.ApplyDelete(r.ctx, r.fleet.ID, "epoch-s", 3, "secret", strings.ToUpper(v1)); err != nil {
		t.Fatal(err)
	}
	if r.observedSecrets() != 0 {
		t.Fatalf("a delete left %d secret observations", r.observedSecrets())
	}
	check("a delete")
	r.report(t, "epoch-z", 1)
	check("a new epoch")
}

// 9. A stale sequence writes nothing; a report without an epoch or a sequence is invalid.
func TestAStaleSecretReportWritesNothing(t *testing.T) {
	r := newSecretRig(t)
	v1, v2 := r.revokedVersion("secret://models/m1"), r.revokedVersion("secret://models/m2")
	r.report(t, "epoch-a", 5, secretEntry(v1, fleetsync.SecretStateUnresolved))
	if acked := r.report(t, "epoch-a", 4, secretEntry(v1, fleetsync.SecretStateApplied), secretEntry(v2, fleetsync.SecretStateApplied)); acked != 5 {
		t.Fatalf("a stale report was acked %d, want 5", acked)
	}
	if r.state(v1) != "UNRESOLVED" || r.state(v2) != "" || r.events("secret.revoked") != 0 {
		t.Fatalf("a stale report wrote: %q, %q, %d events", r.state(v1), r.state(v2), r.events("secret.revoked"))
	}
	for name, call := range map[string]func() error{
		"no epoch": func() error { _, err := r.s.Coordinator.ReportSecretsSeq(r.ctx, r.fleet.ID, "", 6, nil); return err },
		"no sequence": func() error {
			_, err := r.s.Coordinator.ReportSecretsSeq(r.ctx, r.fleet.ID, "epoch-a", 0, nil)
			return err
		},
	} {
		if err := call(); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s = %v, want ErrInvalid", name, err)
		}
	}
}

// 10. The stream's state of the world and its upserts give the same states as the unary report; a superseded stream
// writes none. The agent's message is never stored.
func TestTheStreamWritesTheSameSecretStates(t *testing.T) {
	r := newSecretRig(t)
	v1, v2, v3 := r.revokedVersion("secret://models/m1"), r.revokedVersion("secret://models/m2"), r.revokedVersion("secret://models/m3")
	if err := r.s.Coordinator.BeginObservation(r.ctx, r.fleet.ID, "epoch-a", "test"); err != nil {
		t.Fatal(err)
	}
	loud := secretObject(strings.ToUpper(v1), fleetsync.SecretStateApplied)
	loud.Message, loud.Digest, loud.Generation = "agent text", "sha256:x", 7
	if _, err := r.s.Coordinator.ApplyState(r.ctx, r.fleet.ID, "epoch-a", 1, []fleet.ObservedObject{loud, secretObject(v2, fleetsync.SecretStateUnresolved)}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Coordinator.ApplyUpsert(r.ctx, r.fleet.ID, "epoch-a", 2, secretObject(v2, fleetsync.SecretStateApplied)); err != nil {
		t.Fatal(err)
	}
	if r.state(v1) != "APPLIED" || r.state(v2) != "APPLIED" || r.events("secret.revoked") != 2 || r.events("secret.unresolved") != 1 {
		t.Fatalf("states %q, %q; %d revoked, %d unresolved events", r.state(v1), r.state(v2), r.events("secret.revoked"), r.events("secret.unresolved"))
	}
	if n := r.s.Env.Count(`SELECT count(*) FROM fleet_observed_objects WHERE fleet_id = $1 AND kind = 'secret' AND name = $2 AND message = '' AND digest = '' AND generation = 0`, r.fleet.ID, v1); n != 1 {
		t.Fatal("the secret observation is not stored under its canonical id with only its state")
	}
	// A newer stream began; the old one may not write a state.
	if err := r.s.Coordinator.BeginObservation(r.ctx, r.fleet.ID, "epoch-b", "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Coordinator.ApplyUpsert(r.ctx, r.fleet.ID, "epoch-a", 3, secretObject(v3, fleetsync.SecretStateApplied)); !errors.Is(err, fleetsync.ErrSuperseded) {
		t.Fatalf("a superseded upsert = %v, want ErrSuperseded", err)
	}
	if _, err := r.s.Coordinator.ApplyState(r.ctx, r.fleet.ID, "epoch-a", 4, []fleet.ObservedObject{secretObject(v3, fleetsync.SecretStateApplied)}); !errors.Is(err, fleetsync.ErrSuperseded) {
		t.Fatalf("a superseded state of the world = %v, want ErrSuperseded", err)
	}
	if r.state(v3) != "" {
		t.Fatalf("a superseded stream wrote state %q", r.state(v3))
	}
}

// 11. The report over gRPC and over POST /v1/fleet/secrets, for the fleet of the credential.
func TestReportSecretsOverGRPCAndHTTP(t *testing.T) {
	r := newSecretRig(t)
	v1, v2 := r.revokedVersion("secret://models/m1"), r.revokedVersion("secret://models/m2")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := r.s.Coordinator.GRPCServer(logger)
	go func() { _ = server.Serve(l) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient(l.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	client := fleetv1.NewFleetSyncClient(conn)
	ctx := metadata.AppendToOutgoingContext(r.ctx, "authorization", "Bearer "+r.fleet.Token)

	resp, err := client.ReportSecrets(ctx, &fleetv1.ReportSecretsRequest{Epoch: "epoch-g", Seq: 1, Reports: []*fleetv1.SecretStatus{
		{VersionId: v1, State: fleetv1.SecretRevocationState_SECRET_REVOCATION_STATE_UNRESOLVED},
		{VersionId: v2, State: fleetv1.SecretRevocationState_SECRET_REVOCATION_STATE_UNSPECIFIED},
	}})
	if err != nil || resp.GetAckedSeq() != 1 {
		t.Fatalf("ReportSecrets over gRPC = %v, %v", resp, err)
	}
	if r.state(v1) != "UNRESOLVED" || r.state(v2) != "" {
		t.Fatalf("states %q and %q, want UNRESOLVED and none for UNSPECIFIED", r.state(v1), r.state(v2))
	}
	for name, req := range map[string]*fleetv1.ReportSecretsRequest{"no epoch": {Seq: 2}, "no sequence": {Epoch: "epoch-g"}} {
		if _, err := client.ReportSecrets(ctx, req); grpcstatus.Code(err) != codes.InvalidArgument {
			t.Errorf("%s = %v, want InvalidArgument", name, err)
		}
	}

	gw, err := r.s.Coordinator.NewGateway(logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	web := httptest.NewServer(gw)
	t.Cleanup(web.Close)
	post := func(token, body string) (int, string) {
		req, err := http.NewRequestWithContext(r.ctx, http.MethodPost, web.URL+"/v1/fleet/secrets", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}
	body := `{"epoch":"epoch-g","seq":"2","reports":[{"versionId":"` + v1 + `","state":"SECRET_REVOCATION_STATE_APPLIED"},{"versionId":"` + v2 + `","state":"SECRET_REVOCATION_STATE_APPLIED"}]}`
	if code, _ := post("", body); code != http.StatusUnauthorized {
		t.Fatalf("an unauthenticated POST = %d, want 401", code)
	}
	if code, out := post(r.fleet.Token, body); code != http.StatusOK || !strings.Contains(out, `"ackedSeq":"2"`) {
		t.Fatalf("POST /v1/fleet/secrets = %d %s", code, out)
	}
	if r.state(v1) != "APPLIED" || r.state(v2) != "APPLIED" {
		t.Fatalf("states over HTTP %q and %q, want APPLIED", r.state(v1), r.state(v2))
	}
	if code, _ := post(r.fleet.Token, `{"seq":"3"}`); code != http.StatusBadRequest {
		t.Fatalf("a POST without an epoch = %d, want 400", code)
	}
}

// 12. A state write that fails rolls the whole message back: the sequence does not advance and the agent retries.
func TestAFailedSecretStateWriteDoesNotAdvanceTheSequence(t *testing.T) {
	r := newSecretRig(t)
	v := r.revokedVersion("secret://models/m1")
	r.report(t, "epoch-a", 1)
	r.s.Env.Exec(`CREATE FUNCTION fail_secret_state() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'the disk is full'; END $$`)
	r.s.Env.Exec(`CREATE TRIGGER fail_secret_state BEFORE INSERT ON secret_version_states FOR EACH ROW EXECUTE FUNCTION fail_secret_state()`)
	if _, err := r.s.Coordinator.ReportSecretsSeq(r.ctx, r.fleet.ID, "epoch-a", 2, []fleetsync.SecretReportEntry{secretEntry(v, fleetsync.SecretStateApplied)}); err == nil {
		t.Fatal("a failed state write returned no error")
	}
	if r.lastSeq() != 1 || r.observedSecrets() != 0 || r.events("secret.revoked") != 0 {
		t.Fatalf("after a failed write: last seq %d, %d observations, %d events, want 1, 0, 0", r.lastSeq(), r.observedSecrets(), r.events("secret.revoked"))
	}
	r.s.Env.Exec(`DROP TRIGGER fail_secret_state ON secret_version_states`)
	if acked := r.report(t, "epoch-a", 2, secretEntry(v, fleetsync.SecretStateApplied)); acked != 2 || r.state(v) != "APPLIED" {
		t.Fatalf("the retry = %d, state %q", acked, r.state(v))
	}
}
