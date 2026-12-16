//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package secrets_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/mcpservers"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secrets"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	env                *platformtest.Env
	svc                *secrets.Service
	acct, other        platformtest.Account
	owner, reporter    core.Actor
	otherOwner         core.Actor
	fleet, fleet2      platformtest.Fleet
	otherFleet         platformtest.Fleet
	modelID, ref       string
	otherRef, otherVer string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	env := platformtest.New(t)
	f := &fixture{env: env}
	f.acct, f.other = env.NewAccount(), env.NewAccount()
	f.owner = core.Actor{UserID: f.acct.Owner.ID, AccountID: f.acct.ID}
	f.reporter = core.Actor{UserID: f.acct.NewMember("reporter").ID, AccountID: f.acct.ID}
	f.otherOwner = core.Actor{UserID: f.other.Owner.ID, AccountID: f.other.ID}
	f.fleet, f.fleet2 = env.NewFleet("nonprod", f.acct), env.NewFleet("nonprod", f.acct)
	f.otherFleet = env.NewFleet("nonprod", f.other)
	f.modelID = uuid.NewString()
	f.ref = models.SecretRefOf(f.modelID)
	f.otherRef = models.SecretRefOf(uuid.NewString())
	f.otherVer = f.grant(f.other.ID, f.otherFleet.ID, f.otherRef, "dev")
	var err error
	if f.svc, err = secrets.New(env.App, models.CredentialKind{}, mcpservers.CredentialKind{}); err != nil {
		t.Fatal(err)
	}
	return f
}

// grant records a version of the reference held by the fleets, as intakegrants.Issue does, and returns its id.
func (f *fixture) grant(account, fleetID, ref, environment string, more ...string) string {
	f.env.T.Helper()
	v := uuid.NewString()
	for _, fl := range append([]string{fleetID}, more...) {
		f.env.Exec(`INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id) VALUES ($1, $2, $3, $4, $5)`, account, fl, environment, ref, v)
	}
	return v
}

func (f *fixture) setState(fleetID, environment, version, state string) {
	f.env.T.Helper()
	f.env.Exec(`INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (account_id, fleet_id, environment, version_id) DO UPDATE SET state = EXCLUDED.state`, f.acct.ID, fleetID, environment, f.ref, version, state)
}

// written counts the rows a revocation writes in an account: revocations, outbox rows and audit entries.
func (f *fixture) written(account string) (revocations, outbox, audit int64) {
	f.env.T.Helper()
	return f.env.Count(`SELECT count(*) FROM secret_revocations WHERE account_id = $1`, account),
		f.env.Count(`SELECT count(*) FROM outbox_events WHERE account_id = $1 AND event_type = 'secret.revoked'`, account),
		f.env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'secret.revoke'`, account)
}

func TestARevocationWritesTheRevocationTheOutboxRowAndTheAuditEntry(t *testing.T) {
	f := newFixture(t)
	v := f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev", f.fleet2.ID)
	got, err := f.svc.Revoke(f.env.Ctx(), f.owner, f.modelID, v)
	if err != nil {
		t.Fatal(err)
	}
	if got != (secrets.Version{VersionID: v, Environment: "dev", State: secrets.StatePending}) {
		t.Errorf("Revoke = %+v", got)
	}
	if r, o, a := f.written(f.acct.ID); r != 1 || o != 1 || a != 1 {
		t.Fatalf("revocations %d, outbox %d, audit %d, want 1 each", r, o, a)
	}
	payload := platformtest.Value[string](f.env, `SELECT payload::text FROM outbox_events WHERE account_id = $1 AND event_type = 'secret.revoked'`, f.acct.ID)
	if !strings.Contains(payload, v) || !strings.Contains(payload, `"dev"`) {
		t.Errorf("outbox payload %s lacks the version or the environment", payload)
	}
	var actor, resourceType, resourceID, detail string
	if err := f.env.Admin.QueryRow(f.env.Ctx(), `SELECT actor_user_id::text, resource_type, resource_id, detail::text FROM audit_events
		WHERE account_id = $1 AND action = 'secret.revoke'`, f.acct.ID).Scan(&actor, &resourceType, &resourceID, &detail); err != nil {
		t.Fatal(err)
	}
	if actor != f.owner.UserID || resourceType != "secret" || resourceID != f.ref || !strings.Contains(detail, v) {
		t.Errorf("audit: %s %s %s %s", actor, resourceType, resourceID, detail)
	}
	// The detail holds the version id and the environment only: no value field of any kind.
	for _, key := range []string{"value", "token", "credential", "secret\""} {
		if strings.Contains(strings.ToLower(detail), key) {
			t.Errorf("the audit detail holds %q: %s", key, detail)
		}
	}
	by := platformtest.Value[string](f.env, `SELECT requested_by::text FROM secret_revocations WHERE version_id = $1`, v)
	if by != f.owner.UserID {
		t.Errorf("requested_by = %s", by)
	}
}

func TestARepeatedRevocationSucceedsAndWritesNothingMore(t *testing.T) {
	f := newFixture(t)
	v := f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev")
	for range 3 {
		if _, err := f.svc.Revoke(f.env.Ctx(), f.owner, f.modelID, v); err != nil {
			t.Fatal(err)
		}
	}
	if r, o, a := f.written(f.acct.ID); r != 1 || o != 1 || a != 1 {
		t.Errorf("after three revocations: revocations %d, outbox %d, audit %d, want 1 each", r, o, a)
	}
}

func TestAnUnknownMalformedOrMismatchedVersionIsNotFoundAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	v := f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev")
	for name, c := range map[string]struct{ id, version string }{
		"an unknown version":           {f.modelID, uuid.NewString()},
		"a malformed version":          {f.modelID, "not-a-uuid"},
		"a version of another secret":  {uuid.NewString(), v},
		"the reference instead of id":  {"models/" + f.modelID, v},
		"an empty id":                  {"", v},
		"a version of another account": {strings.TrimPrefix(f.otherRef, models.SecretRefPrefix), f.otherVer},
	} {
		if _, err := f.svc.Revoke(f.env.Ctx(), f.owner, c.id, c.version); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
	for _, account := range []string{f.acct.ID, f.other.ID} {
		if r, o, a := f.written(account); r+o+a != 0 {
			t.Errorf("account %s: revocations %d, outbox %d, audit %d after refusals", account, r, o, a)
		}
	}
	// Account B's rows are as they were.
	if n := f.env.Count(`SELECT count(*) FROM secret_versions WHERE account_id = $1`, f.other.ID); n != 1 {
		t.Errorf("account B has %d grant records, want 1", n)
	}
}

func TestWithoutTheManagePermissionARevocationIsForbiddenAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	v := f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev")
	if _, err := f.svc.Revoke(f.env.Ctx(), f.reporter, f.modelID, v); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("a reporter: err = %v, want ErrForbidden", err)
	}
	stranger := core.Actor{UserID: f.otherOwner.UserID, AccountID: f.acct.ID}
	if _, err := f.svc.Revoke(f.env.Ctx(), stranger, f.modelID, v); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("a member of another account: err = %v, want ErrForbidden", err)
	}
	if r, o, a := f.written(f.acct.ID); r+o+a != 0 {
		t.Errorf("revocations %d, outbox %d, audit %d after a refusal", r, o, a)
	}
}

// One transaction: when any of the three writes fails, none of them stays.
func TestAFailedWriteRollsBackAllThree(t *testing.T) {
	for name, constraint := range map[string]string{
		"the revocation":  `ALTER TABLE secret_revocations ADD CONSTRAINT refuse CHECK (false) NOT VALID`,
		"the outbox row":  `ALTER TABLE outbox_events ADD CONSTRAINT refuse CHECK (event_type <> 'secret.revoked') NOT VALID`,
		"the audit entry": `ALTER TABLE audit_events ADD CONSTRAINT refuse CHECK (action <> 'secret.revoke') NOT VALID`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			v := f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev")
			f.env.Exec(constraint)
			if _, err := f.svc.Revoke(f.env.Ctx(), f.owner, f.modelID, v); err == nil {
				t.Fatal("the revocation succeeded although a write was refused")
			}
			if r, o, a := f.written(f.acct.ID); r+o+a != 0 {
				t.Errorf("revocations %d, outbox %d, audit %d after a failed write, want none", r, o, a)
			}
		})
	}
}

func TestTheStateOfAVersionPerEnvironment(t *testing.T) {
	f := newFixture(t)
	granted := f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev")
	pending := f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev", f.fleet2.ID)
	revoked := f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev", f.fleet2.ID)
	half := f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev", f.fleet2.ID)
	unresolved := f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev", f.fleet2.ID)
	for _, v := range []string{pending, revoked, half, unresolved} {
		if _, err := f.svc.Revoke(f.env.Ctx(), f.owner, f.modelID, v); err != nil {
			t.Fatal(err)
		}
	}
	f.setState(f.fleet.ID, "dev", pending, "REQUESTED")
	f.setState(f.fleet.ID, "dev", revoked, "APPLIED")
	f.setState(f.fleet2.ID, "dev", revoked, "APPLIED")
	f.setState(f.fleet.ID, "dev", half, "APPLIED") // the second fleet has not confirmed
	f.setState(f.fleet.ID, "dev", unresolved, "APPLIED")
	f.setState(f.fleet2.ID, "dev", unresolved, "UNRESOLVED")

	got, err := f.svc.Get(f.env.Ctx(), f.reporter, f.modelID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{granted: secrets.StateGranted, pending: secrets.StatePending, revoked: secrets.StateRevoked, half: secrets.StatePending, unresolved: secrets.StateUnresolved}
	if got.ID != f.modelID || len(got.Versions) != len(want) {
		t.Fatalf("Get = %+v", got)
	}
	for _, v := range got.Versions {
		if v.Environment != "dev" || want[v.VersionID] != v.State {
			t.Errorf("version %s: %+v, want %s", v.VersionID, v, want[v.VersionID])
		}
	}
	for i := 1; i < len(got.Versions); i++ {
		if got.Versions[i-1].VersionID > got.Versions[i].VersionID {
			t.Errorf("the versions are not in a stable order: %+v", got.Versions)
		}
	}
}

func TestASecretOfAnotherAccountOrWithoutVersionsIsNotFound(t *testing.T) {
	f := newFixture(t)
	f.grant(f.acct.ID, f.fleet.ID, f.ref, "dev")
	for name, id := range map[string]string{
		"another account's secret": strings.TrimPrefix(f.otherRef, models.SecretRefPrefix),
		"a secret never granted":   uuid.NewString(),
		"a path":                   "models/" + f.modelID,
		"empty":                    "",
	} {
		if _, err := f.svc.Get(f.env.Ctx(), f.owner, id); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
	if _, err := f.svc.Get(f.env.Ctx(), core.Actor{UserID: f.otherOwner.UserID, AccountID: f.acct.ID}, f.modelID); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("a member of another account: err = %v, want ErrForbidden", err)
	}
}

func TestNewNeedsAPoolAndAKind(t *testing.T) {
	if _, err := secrets.New(nil, models.CredentialKind{}); err == nil {
		t.Error("no pool: accepted")
	}
	f := newFixture(t)
	if _, err := secrets.New(f.env.App); err == nil {
		t.Error("no kind: accepted")
	}
}
