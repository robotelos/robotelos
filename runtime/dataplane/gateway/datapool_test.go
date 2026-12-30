// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// fakeRows answers the queries of the role check and the schema check.
type fakeRows struct {
	user          string
	super, bypass bool
	// noDataVersion is a ledger without RequiredDataSchemaVersion; ledgerErr is a ledger the login cannot read.
	noDataVersion bool
	ledgerErr     error
	// missing names the items of dataSchema the fake database lacks.
	missing map[string]bool
	err     error
}

func (f fakeRows) queryRow(_ context.Context, query string, dest ...any) error {
	if f.err != nil {
		return f.err
	}
	switch {
	case strings.Contains(query, "robotelos_schema_migrations"):
		if f.ledgerErr != nil {
			return f.ledgerErr
		}
		*dest[0].(*bool) = !f.noDataVersion
	case strings.Contains(query, "pg_roles"):
		*dest[0].(*string), *dest[1].(*bool), *dest[2].(*bool) = f.user, f.super, f.bypass
	case strings.Contains(query, "to_regclass"):
		if len(dest) != len(dataSchema) {
			return fmt.Errorf("the schema check scans %d values for %d items", len(dest), len(dataSchema))
		}
		for i := range dest {
			*dest[i].(*bool) = !f.missing[dataSchema[i].name]
		}
	default:
		return fmt.Errorf("unexpected query %q", query)
	}
	return nil
}

func TestCheckRoleRefusesASuperuserAndBypassrlsUnlessAllowed(t *testing.T) {
	for _, c := range []struct {
		name string
		f    fakeRows
	}{{"superuser", fakeRows{user: "postgres", super: true}}, {"bypassrls", fakeRows{user: "svc", bypass: true}}} {
		t.Run(c.name, func(t *testing.T) {
			err := checkRole(t.Context(), c.f, "data", false)
			if err == nil || !strings.Contains(err.Error(), "bypasses row level security") || !strings.Contains(err.Error(), c.f.user) {
				t.Fatalf("must refuse: %v", err)
			}
			if err := checkRole(t.Context(), c.f, "data", true); err != nil {
				t.Fatalf("the override must allow it: %v", err)
			}
		})
	}
	if err := checkRole(t.Context(), fakeRows{user: "app"}, "data", false); err != nil {
		t.Fatalf("an ordinary role: %v", err)
	}
	if err := checkRole(t.Context(), fakeRows{err: errors.New("down")}, "data", false); err == nil || !strings.Contains(err.Error(), "check the data role") {
		t.Fatalf("a failed query must say what was checked: %v", err)
	}
}

func TestCheckDataSchemaNamesTheMissingTable(t *testing.T) {
	if err := checkDataSchema(t.Context(), fakeRows{}); err != nil {
		t.Fatal(err)
	}
	err := checkDataSchema(t.Context(), fakeRows{missing: map[string]bool{"compiled_releases": true}})
	if err == nil || !strings.Contains(err.Error(), "compiled_releases") || strings.Contains(err.Error(), "serving_releases") {
		t.Fatalf("must name exactly the missing table: %v", err)
	}
	if err := checkDataSchema(t.Context(), fakeRows{err: errors.New("down")}); err == nil {
		t.Fatal("a failed query must fail")
	}
}

// The gateway needs the schema of the effective revision (ADR 0049): its tables and the columns it added to the pointer
// and the conversation pin. A database migrated before it is refused and the message names what is missing.
func TestCheckDataSchemaRequiresTheEffectiveRevision(t *testing.T) {
	want := []string{
		"conversation_releases", "compiled_releases", "serving_releases", "effective_revisions", "effective_revision_marks",
		"serving_releases.effective_revision", "serving_releases.candidate_effective_revision",
		"serving_releases.revision_generation", "serving_releases.revision_epoch", "conversation_releases.effective_revision",
	}
	have := map[string]bool{}
	for _, item := range dataSchema {
		have[item.name] = true
		if strings.Contains(item.present, "information_schema") {
			t.Errorf("%s is checked through information_schema, which hides a table the role has no right on", item.name)
		}
	}
	for _, name := range want {
		if !have[name] {
			t.Errorf("the schema check does not require %s", name)
			continue
		}
		err := checkDataSchema(t.Context(), fakeRows{missing: map[string]bool{name: true}})
		if err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "db/data") {
			t.Errorf("a database without %s must be refused by name: %v", name, err)
		}
	}
	err := checkDataSchema(t.Context(), fakeRows{missing: map[string]bool{"effective_revision_marks": true, "serving_releases.revision_epoch": true}})
	if err == nil || !strings.Contains(err.Error(), "effective_revision_marks, serving_releases.revision_epoch") {
		t.Fatalf("must name every missing item: %v", err)
	}
}

func TestOpenDataPoolNeverEchoesTheURL(t *testing.T) {
	for _, url := range []string{
		"postgres://u:s3cr3t-pw@127.0.0.1:1/db?connect_timeout=1",
		"postgres://u:s3cr3t-pw@127.0.0.1:1/db?sslmode=bogus",
		"postgres://u:s3cr3t-pw@[bad/db",
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		pool, err := openDataPool(ctx, url, 2)
		cancel()
		if err == nil {
			pool.Close()
			t.Fatalf("%s must fail", url)
		}
		if strings.Contains(err.Error(), "s3cr3t-pw") || strings.Contains(err.Error(), url) {
			t.Fatalf("the error echoes the URL: %v", err)
		}
	}
}

func TestRedactKeepsTheCauseButNotTheSecret(t *testing.T) {
	cause := errors.New("dial postgres://u:s3cr3t-pw@h/db: refused")
	err := redact(cause, "postgres://u:s3cr3t-pw@h/db")
	if strings.Contains(err.Error(), "s3cr3t-pw") || !errors.Is(err, cause) {
		t.Fatalf("redact: %v", err)
	}
}

// ---- Resolve ----

type stubAgent struct{ server.Agent }

func newTestResolver(size int) (*releaseAgents, *int) {
	built := new(int)
	r := newReleaseAgents(size, func(string) (server.Agent, error) {
		*built++
		return stubAgent{}, nil
	})
	return r, built
}

func TestResolveIsBoundedAndKeepsTheSameInstanceWhileCached(t *testing.T) {
	r, built := newTestResolver(3)
	a := uuid.NewString()
	first, ok := r.resolve(a)
	if !ok || first.ID != a || first.Version != "1" || first.Display == "" || first.Agent == nil {
		t.Fatalf("resolve: %+v %v", first, ok)
	}
	again, _ := r.resolve(a)
	if again.Agent != first.Agent || *built != 1 {
		t.Fatalf("a cached id must return the same instance (built %d)", *built)
	}
	for range 100 {
		r.resolve(uuid.NewString())
	}
	if n := r.len(); n != 3 {
		t.Fatalf("the cache must hold at most 3, holds %d", n)
	}
	before := *built
	r.resolve(a) // evicted by now: built again, its breaker state is gone by design
	if *built != before+1 {
		t.Fatal("an evicted id must be built again")
	}
}

func TestResolveEvictsTheLeastRecentlyUsed(t *testing.T) {
	r, built := newTestResolver(2)
	a, b, c := uuid.NewString(), uuid.NewString(), uuid.NewString()
	r.resolve(a)
	r.resolve(b)
	r.resolve(a) // a is now the most recent
	r.resolve(c) // evicts b
	n := *built
	r.resolve(a)
	if *built != n {
		t.Fatal("a must still be cached")
	}
	r.resolve(b)
	if *built != n+1 {
		t.Fatal("b must have been evicted")
	}
}

func TestResolveRefusesWhatIsNotACanonicalUUID(t *testing.T) {
	r, built := newTestResolver(4)
	for _, id := range []string{
		"", "concierge", "mock", "not-a-uuid", strings.ToUpper(uuid.NewString()), "{" + uuid.NewString() + "}",
		strings.ReplaceAll(uuid.NewString(), "-", ""), "urn:uuid:" + uuid.NewString(),
	} {
		if _, ok := r.resolve(id); ok {
			t.Errorf("%q must not resolve", id)
		}
	}
	if *built != 0 || r.len() != 0 {
		t.Fatalf("a refused id must build nothing and cache nothing (built %d)", *built)
	}
}

func TestResolveDoesNotCacheABuildFailure(t *testing.T) {
	r := newReleaseAgents(2, func(string) (server.Agent, error) { return nil, errors.New("no") })
	if _, ok := r.resolve(uuid.NewString()); ok || r.len() != 0 {
		t.Fatal("a failed build must not resolve or be cached")
	}
}

func TestResolveIsSafeUnderConcurrency(t *testing.T) {
	r, _ := newTestResolver(8)
	ids := make([]string, 20)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Go(func() {
			for i := range 200 {
				r.resolve(ids[(i+g)%len(ids)])
			}
		})
	}
	wg.Wait()
	if r.len() > 8 {
		t.Fatalf("bound exceeded: %d", r.len())
	}
}

func TestReleaseResolverIsNilWithoutADataPool(t *testing.T) {
	f, err := releaseResolver(Config{}, nil, nil, nil, quiet())
	if f != nil || err != nil {
		t.Fatalf("no data pool, no Resolve: %v %v", f != nil, err)
	}
}

func TestReleaseResolverBuildsGuardedAgentsOverTheDataPool(t *testing.T) {
	// pgxpool connects lazily: nothing is dialled until a query runs.
	pool, err := pgxpool.New(t.Context(), "postgres://u:p@127.0.0.1:1/db")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	f, err := releaseResolver(Config{Environment: "dev"}, pool, &models.Models{}, memstore.New(), quiet())
	if err != nil || f == nil {
		t.Fatalf("resolver: %v %v", f != nil, err)
	}
	id := uuid.NewString()
	spec, ok := f(id)
	if !ok || spec.ID != id || spec.Agent == nil {
		t.Fatalf("a control-plane agent id must resolve: %+v %v", spec, ok)
	}
	if _, isBreaker := spec.Agent.(*server.CircuitBreaker); !isBreaker {
		t.Fatalf("the agent must be behind the circuit breaker, got %T", spec.Agent)
	}
	if _, ok := f("concierge"); ok {
		t.Fatal("a name that is not a UUID must not resolve")
	}
	if _, err := releaseResolver(Config{}, pool, &models.Models{}, memstore.New(), quiet()); err == nil {
		t.Fatal("a resolver without an environment must be refused")
	}
}

// A nil *models.Models inside the Completer interface is not a nil interface, so the check of releaseagent.New
// misses it; the resolver must refuse it at startup.
func TestReleaseResolverRefusesMissingModels(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), "postgres://u:p@127.0.0.1:1/db")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if f, err := releaseResolver(Config{Environment: "dev"}, pool, nil, memstore.New(), quiet()); err == nil || f != nil {
		t.Fatalf("a resolver without models must be refused: %v %v", f != nil, err)
	}
}

// The data database must have recorded the newest data migration. A database that holds the engine chain alone, or a
// data chain that is not complete, is refused and the refusal names the version.
func TestCheckDataVersionNamesTheMissingDataVersion(t *testing.T) {
	if err := checkDataVersion(t.Context(), fakeRows{}); err != nil {
		t.Fatalf("a recorded data version: %v", err)
	}
	err := checkDataVersion(t.Context(), fakeRows{noDataVersion: true})
	if err == nil || !strings.Contains(err.Error(), RequiredDataSchemaVersion) || !strings.Contains(err.Error(), "up data") {
		t.Fatalf("a missing data version must be refused by name: %v", err)
	}
}

// A ledger the login cannot read is a refusal, never a skipped check. On a database with the data chain alone the
// gateway's login has no right on the ledger: only the engine chain grants it to robotelos_app.
func TestCheckDataVersionRefusesALedgerItCannotRead(t *testing.T) {
	denied := errors.New("permission denied for table robotelos_schema_migrations")
	err := checkDataVersion(t.Context(), fakeRows{ledgerErr: denied})
	if err == nil || !errors.Is(err, denied) || !strings.Contains(err.Error(), "engine chain") || !strings.Contains(err.Error(), RequiredDataSchemaVersion) {
		t.Fatalf("an unreadable ledger must be refused, naming the version and the engine chain: %v", err)
	}
}

// A released agent named personal is resolved as personal (ADR 0063); the others are not.
func TestAReleasedAgentNamedPersonalIsResolvedAsPersonal(t *testing.T) {
	r, _ := newTestResolver(3)
	mine := uuid.NewString()
	r.personal = func(id string) bool { return id == mine }
	if spec, ok := r.resolve(mine); !ok || !spec.Personal {
		t.Errorf("the named agent: %+v %v", spec, ok)
	}
	if spec, ok := r.resolve(uuid.NewString()); !ok || spec.Personal {
		t.Errorf("another agent: %+v %v", spec, ok)
	}
}
