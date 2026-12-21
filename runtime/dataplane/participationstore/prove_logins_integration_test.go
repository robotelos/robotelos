//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const (
	callsPassword  = "pw-of-the-calls-5f1d"
	searchPassword = "pw-of-the-search-9c3e"
)

// loginRig is a database of its own with two real logins that are what the process agrees on: one member of the controller role, one
// of the sweeper role. Roles are cluster-wide: they have random names and are dropped at the end.
type loginRig struct {
	t             *testing.T
	ctx           context.Context
	admin         *sql.DB
	schema        pgtest.Schema
	calls, search string // the names of the logins
}

func randomRole(t *testing.T) string {
	t.Helper()
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return "pl_" + hex.EncodeToString(b[:])
}

func newLoginRig(t *testing.T) *loginRig {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	schema := pgtest.NewDatabase(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	r := &loginRig{t: t, ctx: ctx, admin: pgtest.OpenDB(t, schema.Admin, 2), schema: schema, calls: randomRole(t), search: randomRole(t)}
	r.exec(
		`CREATE ROLE `+r.calls+` LOGIN PASSWORD '`+callsPassword+`' IN ROLE robotelos_participation`,
		`CREATE ROLE `+r.search+` LOGIN PASSWORD '`+searchPassword+`' IN ROLE robotelos_participation_sweeper`)
	t.Cleanup(func() { r.dropRole(r.calls, r.search) })
	return r
}

// dropRole drops roles that this rig made, also when a test made them the owner of a table.
func (r *loginRig) dropRole(roles ...string) {
	for _, role := range roles {
		for _, q := range []string{`REASSIGN OWNED BY ` + role + ` TO CURRENT_USER`, `DROP OWNED BY ` + role, `DROP ROLE IF EXISTS ` + role} {
			if _, err := r.admin.ExecContext(context.Background(), q); err != nil {
				r.t.Errorf("%s: %v", q, err)
			}
		}
	}
}

func (r *loginRig) exec(stmts ...string) {
	r.t.Helper()
	for _, s := range stmts {
		if _, err := r.admin.ExecContext(r.ctx, s); err != nil {
			r.t.Fatalf("%s: %v", s, err)
		}
	}
}

// as is the URL of a login of this rig, in this database unless kv says otherwise.
func (r *loginRig) as(login, password string, kv ...string) string {
	r.t.Helper()
	return pgtest.WithParams(r.t, urlOf(r.t, r.schema.Admin, login, password), kv...)
}

func urlOf(t *testing.T, base, user, password string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(user, password)
	return u.String()
}

func (r *loginRig) agreed() (calls, search string) {
	return r.as(r.calls, callsPassword), r.as(r.search, searchPassword)
}

// proof opens the two pools and runs the proof.
func (r *loginRig) proof(callsURL, searchURL string) error {
	r.t.Helper()
	store, err := New(pgtest.OpenDB(r.t, callsURL, 2), testTiming)
	if err != nil {
		r.t.Fatal(err)
	}
	finder, err := NewFinder(pgtest.OpenDB(r.t, searchURL, 2))
	if err != nil {
		r.t.Fatal(err)
	}
	return ProveLogins(r.ctx, store, finder)
}

// otherSchema makes a schema with the tables of the participation and the version, as another installation would have them. The
// version is recorded when withVersion is set.
func (r *loginRig) otherSchema(withVersion bool) string {
	r.t.Helper()
	const name = "other_schema"
	s := r.schema.Name
	r.exec(`CREATE SCHEMA ` + name)
	for _, table := range []string{
		"robotelos_participation_store", "robotelos_participation_calls", "robotelos_participations",
		"robotelos_participation_write_offs", "robotelos_schema_migrations",
	} {
		r.exec(`CREATE TABLE ` + name + `.` + table + ` (LIKE ` + s + `.` + table + ` INCLUDING DEFAULTS)`)
	}
	if withVersion {
		r.exec(`INSERT INTO ` + name + `.robotelos_schema_migrations (version, name, checksum) VALUES ('` + RequiredSchemaVersion + `', 'x', 'x')`)
	}
	r.exec(`GRANT USAGE ON SCHEMA `+name+` TO robotelos_participation, robotelos_participation_sweeper`,
		`GRANT SELECT ON `+name+`.robotelos_schema_migrations TO robotelos_participation, robotelos_participation_sweeper`)
	return name
}

// Two logins that are what the process agrees on are accepted, and every other pair is refused with ErrRefused that names the login
// and the rule. No refusal holds a password or the address of the database.
func TestProveLoginsAcceptsTheTwoAgreedLoginsAndRefusesEveryOtherPair(t *testing.T) {
	cases := []struct {
		name string
		want string // empty: accepted. Else a part of the refusal, which names the login.
		set  func(r *loginRig) (calls, search string)
	}{
		{"the two agreed logins", "", (*loginRig).agreed},
		{"a superuser for the calls", "the login of the calls is a superuser", func(r *loginRig) (string, string) {
			r.exec(`ALTER ROLE ` + r.calls + ` SUPERUSER`)
			return r.agreed()
		}},
		{"a superuser for the search", "the login of the search is a superuser", func(r *loginRig) (string, string) {
			r.exec(`ALTER ROLE ` + r.search + ` SUPERUSER`)
			return r.agreed()
		}},
		{"a superuser with SET ROLE to the controller role", "the login of the calls is a superuser", func(r *loginRig) (string, string) {
			r.exec(`ALTER ROLE ` + r.calls + ` SUPERUSER`)
			return r.as(r.calls, callsPassword, "options", "-c role=robotelos_participation"), r.as(r.search, searchPassword)
		}},
		{"a login that bypasses row-level security, calls", "the login of the calls is a superuser or bypasses", func(r *loginRig) (string, string) {
			r.exec(`ALTER ROLE ` + r.calls + ` BYPASSRLS`)
			return r.agreed()
		}},
		{"a login that bypasses row-level security, search", "the login of the search is a superuser or bypasses", func(r *loginRig) (string, string) {
			r.exec(`ALTER ROLE ` + r.search + ` BYPASSRLS`)
			return r.agreed()
		}},
		{"a calls login that is a member of no role", "the login of the calls does not work as its own role", func(r *loginRig) (string, string) {
			r.exec(`REVOKE robotelos_participation FROM ` + r.calls)
			return r.agreed()
		}},
		{"a search login that is a member of no role", "the login of the search does not work as its own role", func(r *loginRig) (string, string) {
			r.exec(`REVOKE robotelos_participation_sweeper FROM ` + r.search)
			return r.agreed()
		}},
		{"the two logins swapped", "the login of the calls does not work as its own role", func(r *loginRig) (string, string) {
			return r.as(r.search, searchPassword), r.as(r.calls, callsPassword)
		}},
		{"one login in both roles, calls", "the login of the calls is a member of a role other", func(r *loginRig) (string, string) {
			r.exec(`GRANT robotelos_participation_sweeper TO ` + r.calls)
			return r.agreed()
		}},
		{"one login in both roles, search", "the login of the search is a member of a role other", func(r *loginRig) (string, string) {
			r.exec(`GRANT robotelos_participation TO ` + r.search)
			return r.agreed()
		}},
		{"also a member of the operator", "the login of the calls is a member of a role other", func(r *loginRig) (string, string) {
			r.exec(`GRANT robotelos_participation_operator TO ` + r.calls)
			return r.agreed()
		}},
		{"also a member of the application role", "the login of the search is a member of a role other", func(r *loginRig) (string, string) {
			r.exec(`GRANT robotelos_app TO ` + r.search)
			return r.agreed()
		}},
		{"also a member of a predefined role", "the login of the calls is a member of a role other", func(r *loginRig) (string, string) {
			r.exec(`GRANT pg_read_all_data TO ` + r.calls)
			return r.agreed()
		}},
		{"a member of the operator that SET ROLE hides", "the login of the calls is a member of a role other", func(r *loginRig) (string, string) {
			r.exec(`GRANT robotelos_participation_operator TO ` + r.calls)
			return r.as(r.calls, callsPassword, "options", "-c role=robotelos_participation"), r.as(r.search, searchPassword)
		}},
		{"an owner of the tables that SET ROLE hides", "the login of the search owns the participation tables", func(r *loginRig) (string, string) {
			r.exec(`ALTER TABLE robotelos_participations OWNER TO ` + r.search)
			return r.as(r.calls, callsPassword), r.as(r.search, searchPassword, "options", "-c role=robotelos_participation_sweeper")
		}},
		{"a member that inherits nothing and may not SET ROLE", "the login of the search does not work as its own role", func(r *loginRig) (string, string) {
			r.exec(`REVOKE robotelos_participation_sweeper FROM `+r.search,
				`GRANT robotelos_participation_sweeper TO `+r.search+` WITH INHERIT FALSE, SET FALSE`)
			return r.agreed()
		}},
		{"an owner of the tables, calls", "the login of the calls owns the participation tables", func(r *loginRig) (string, string) {
			r.exec(`ALTER TABLE robotelos_participation_calls OWNER TO ` + r.calls)
			return r.agreed()
		}},
		{"an owner of the tables, search", "the login of the search owns the participation tables", func(r *loginRig) (string, string) {
			r.exec(`ALTER TABLE robotelos_participations OWNER TO ` + r.search)
			return r.agreed()
		}},
		{"a missing version row", "the migration " + RequiredSchemaVersion + ": run robotelos-migrate up", func(r *loginRig) (string, string) {
			r.exec(`DELETE FROM robotelos_schema_migrations WHERE version = '` + RequiredSchemaVersion + `'`)
			return r.agreed()
		}},
		{"a missing version table", "the migration " + RequiredSchemaVersion + ": run robotelos-migrate up", func(r *loginRig) (string, string) {
			r.exec(`ALTER TABLE robotelos_schema_migrations RENAME TO renamed_versions`)
			return r.agreed()
		}},
		{"no participation table", "sees no table of the participation", func(r *loginRig) (string, string) {
			r.exec(`ALTER TABLE robotelos_participations RENAME TO renamed_participations`)
			return r.agreed()
		}},
		{"the search login sees no version row", "the login of the search sees no record", func(r *loginRig) (string, string) {
			other := r.otherSchema(false)
			return r.agreed0(), r.as(r.search, searchPassword, "search_path", other)
		}},
		{"the same tables in another database of the same server", "reach two different databases", func(r *loginRig) (string, string) {
			second := pgtest.NewDatabase(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
			return r.agreed0(), pgtest.WithParams(t, urlOf(t, second.Admin, r.search, searchPassword))
		}},
		{"another schema by search_path", "do not see the same participation tables", func(r *loginRig) (string, string) {
			other := r.otherSchema(true)
			return r.agreed0(), r.as(r.search, searchPassword, "search_path", other)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newLoginRig(t)
			calls, search := c.set(r)
			err := r.proof(calls, search)
			if c.want == "" {
				if err != nil {
					t.Fatalf("the agreed logins: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an ErrRefused with %q", err, c.want)
			}
			for _, secret := range []string{callsPassword, searchPassword, "postgres://", "127.0.0.1", "localhost"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("the refusal holds %q: %v", secret, err)
				}
			}
		})
	}
}

func (r *loginRig) agreed0() string { c, _ := r.agreed(); return c }

// A database that does not answer is no refusal: the caller may try again.
func TestProveLoginsAnswersADatabaseThatIsGoneWithAnErrorThatIsNoRefusal(t *testing.T) {
	r := newLoginRig(t)
	callsURL, searchURL := r.agreed()
	callsDB, searchDB := pgtest.OpenDB(t, callsURL, 2), pgtest.OpenDB(t, searchURL, 2)
	store, err := New(callsDB, testTiming)
	if err != nil {
		t.Fatal(err)
	}
	finder, err := NewFinder(searchDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := ProveLogins(r.ctx, store, finder); err != nil {
		t.Fatalf("both open: %v", err)
	}
	_ = searchDB.Close()
	if err := ProveLogins(r.ctx, store, finder); err == nil || errors.Is(err, ErrRefused) {
		t.Fatalf("the search database is closed: %v", err)
	}
	_ = callsDB.Close()
	if err := ProveLogins(r.ctx, store, finder); err == nil || errors.Is(err, ErrRefused) {
		t.Fatalf("the calls database is closed: %v", err)
	}
}

// A login that may not read the table of the versions gets a permission error: the database answered, and nothing is known, so it is
// no refusal.
func TestProveLoginsDoesNotCallAPermissionErrorARefusal(t *testing.T) {
	r := newLoginRig(t)
	r.exec(`REVOKE SELECT ON robotelos_schema_migrations FROM robotelos_participation`)
	callsURL, searchURL := r.agreed()
	if err := r.proof(callsURL, searchURL); err == nil || errors.Is(err, ErrRefused) {
		t.Fatalf("got %v, want an error that is no refusal", err)
	}
}

// A login that is no member gets a refusal, and no permission error, although it may read nothing.
func TestProveLoginsRefusesALoginWithoutRightsBeforeItReadsAnything(t *testing.T) {
	r := newLoginRig(t)
	stranger := randomRole(t)
	r.exec(`CREATE ROLE ` + stranger + ` LOGIN PASSWORD 'pw-of-the-stranger'`)
	t.Cleanup(func() { r.dropRole(stranger) })
	_, searchURL := r.agreed()
	err := r.proof(r.as(stranger, "pw-of-the-stranger"), searchURL)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("got %v, want a refusal", err)
	}
}

// A key that somebody else holds is not fresh. The proof is no refusal then, because it learned nothing about the logins.
func TestProveLoginsNeedsAFreshKey(t *testing.T) {
	r := newLoginRig(t)
	taken := int64(7_000_000_001)
	old := newKey
	newKey = func() int64 { return taken }
	t.Cleanup(func() { newKey = old })
	holder, err := r.admin.Conn(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	var got bool
	if err := holder.QueryRowContext(r.ctx, `SELECT pg_try_advisory_lock($1)`, taken).Scan(&got); err != nil || !got {
		t.Fatalf("occupy the key: %v, %v", got, err)
	}
	callsURL, searchURL := r.agreed()
	if err := r.proof(callsURL, searchURL); err == nil || errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "fresh key") {
		t.Fatalf("got %v, want an error about the key that is no refusal", err)
	}
}

// The key is random: two proofs do not take the same one.
func TestTheKeyOfTheProofIsRandom(t *testing.T) {
	seen := map[int64]bool{}
	for range 8 {
		seen[newKey()] = true
	}
	if len(seen) != 8 {
		t.Fatalf("eight keys gave %d different ones", len(seen))
	}
}

// proofs opens the two transactions of a rig without running the proof.
func (r *loginRig) proofs() (calls, search *proof) {
	r.t.Helper()
	callsURL, searchURL := r.agreed()
	var err error
	calls, err = beginProof(r.ctx, pgtest.OpenDB(r.t, callsURL, 1), side{what: "the login of the calls", role: roleController}, time.Minute, time.Minute)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(calls.end)
	search, err = beginProof(r.ctx, pgtest.OpenDB(r.t, searchURL, 1), side{what: "the login of the search", role: roleSweeper}, time.Minute, time.Minute)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(search.end)
	return calls, search
}

// kill ends the backend of a transaction and waits until it is gone, with the locks that it held.
func (r *loginRig) kill(p *proof) {
	r.t.Helper()
	var pid int
	if err := p.ask(r.ctx, "pid", `SELECT pg_backend_pid()`, nil, &pid); err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.admin.ExecContext(r.ctx, `SELECT pg_terminate_backend($1)`, pid); err != nil {
		r.t.Fatal(err)
	}
	wait.Eventually(r.t, "the backend is gone", 30*time.Second, func() bool {
		var n int
		if err := r.admin.QueryRowContext(r.ctx, `SELECT count(*) FROM pg_stat_activity WHERE pid = $1`, pid).Scan(&n); err != nil {
			r.t.Fatal(err)
		}
		return n == 0
	})
}

// When the store's backend is gone between its lock and the finder's try, the finder gets the key, which says nothing about the
// databases. That is an error of the database and no refusal.
func TestAStoreThatLostItsBackendBeforeTheFindersTryIsNoRefusal(t *testing.T) {
	r := newLoginRig(t)
	calls, search := r.proofs()
	key, err := takeKey(r.ctx, calls)
	if err != nil {
		t.Fatal(err)
	}
	r.kill(calls)
	if err := tryKey(r.ctx, calls, search, key); err == nil || errors.Is(err, ErrRefused) {
		t.Fatalf("got %v, want a database error that is no refusal", err)
	}
}

// With the store's transaction alive, the finder that gets the key is refused. One that does not get it passes.
func TestTheFinderThatGetsTheKeyIsRefusedAndOneThatDoesNotPasses(t *testing.T) {
	r := newLoginRig(t)
	calls, search := r.proofs()
	key, err := takeKey(r.ctx, calls)
	if err != nil {
		t.Fatal(err)
	}
	if err := tryKey(r.ctx, calls, search, key); err != nil {
		t.Fatalf("the same database: %v", err)
	}
	if err := tryKey(r.ctx, calls, search, key+1); !errors.Is(err, ErrRefused) {
		t.Fatalf("a key that the store does not hold: %v, want a refusal", err)
	}
}

// Each step that asks the database gives an error that is no refusal when the backend of its transaction is gone.
func TestEveryStepOfTheProofReportsALostBackendAsAnErrorThatIsNoRefusal(t *testing.T) {
	r := newLoginRig(t)
	calls, search := r.proofs()
	r.kill(calls)
	if _, err := calls.proveRights(r.ctx); err == nil || errors.Is(err, ErrRefused) {
		t.Errorf("the rights: %v", err)
	}
	if _, err := takeKey(r.ctx, calls); err == nil || errors.Is(err, ErrRefused) {
		t.Errorf("the key: %v", err)
	}
	other, search2 := r.proofs()
	r.kill(search2)
	if err := tryKey(r.ctx, other, search2, 1); err == nil || errors.Is(err, ErrRefused) {
		t.Errorf("the finder's try: %v", err)
	}
	_ = search
}

// The transaction of the proof is read only and has the limits of the store, which end with it.
func TestTheTransactionOfTheProofIsReadOnlyAndBounded(t *testing.T) {
	r := newLoginRig(t)
	callsURL, _ := r.agreed()
	p, err := beginProof(r.ctx, pgtest.OpenDB(t, callsURL, 1), side{what: "x", role: roleController}, 7*time.Second, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.end)
	for setting, want := range map[string]string{"transaction_read_only": "on", "idle_in_transaction_session_timeout": "7s", "lock_timeout": "3s"} {
		var got string
		if err := p.ask(r.ctx, setting, `SELECT current_setting('`+setting+`')`, nil, &got); err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", setting, got, err, want)
		}
	}
	if _, err := p.tx.ExecContext(r.ctx, `CREATE TABLE written_by_the_proof (id int)`); err == nil {
		t.Error("the transaction of the proof could write")
	}
}

// A limit that PostgreSQL does not take is an error of the beginning, and no transaction stays open.
func TestAnIdleLimitThatPostgreSQLRefusesIsAnErrorOfTheBeginning(t *testing.T) {
	r := newLoginRig(t)
	callsURL, _ := r.agreed()
	if _, err := beginProof(r.ctx, pgtest.OpenDB(t, callsURL, 1), side{what: "x", role: roleController}, -time.Second, time.Second); err == nil {
		t.Fatal("a negative idle limit was taken")
	}
}

// quotedRole makes a login whose name needs quotes (capital letters and a hyphen) in one of the two agreed roles. It returns the name
// as SQL has to write it, and the name itself for the URL.
func (r *loginRig) quotedRole(base, password, in string) (sqlName, name string) {
	r.t.Helper()
	name = "Pl-" + strings.TrimPrefix(randomRole(r.t), "pl_") + "-" + base
	sqlName = `"` + name + `"`
	r.exec(`CREATE ROLE ` + sqlName + ` LOGIN PASSWORD '` + password + `' IN ROLE ` + in)
	r.t.Cleanup(func() { r.dropRole(sqlName) })
	return sqlName, name
}

// A login whose name needs quotes is no problem: the name is read as a name, never as an identifier.
func TestProveLoginsAcceptsRightLoginsWhoseNamesNeedQuotes(t *testing.T) {
	r := newLoginRig(t)
	_, calls := r.quotedRole("Calls", callsPassword, "robotelos_participation")
	_, search := r.quotedRole("Search", searchPassword, "robotelos_participation_sweeper")
	if err := r.proof(r.as(calls, callsPassword), r.as(search, searchPassword)); err != nil {
		t.Fatalf("two right logins with quoted names: %v", err)
	}
}

// An owner whose name needs quotes is found, also when SET ROLE hides it as current_user.
func TestProveLoginsRefusesAnOwnerWhoseNameNeedsQuotes(t *testing.T) {
	for _, setRole := range []bool{false, true} {
		name := "plain"
		if setRole {
			name = "hidden by SET ROLE"
		}
		t.Run(name, func(t *testing.T) {
			r := newLoginRig(t)
			quoted, calls := r.quotedRole("Calls", callsPassword, "robotelos_participation")
			r.exec(`ALTER TABLE robotelos_participation_calls OWNER TO ` + quoted)
			callsURL := r.as(calls, callsPassword)
			if setRole {
				callsURL = r.as(calls, callsPassword, "options", "-c role=robotelos_participation")
			}
			_, searchURL := r.agreed()
			err := r.proof(callsURL, searchURL)
			if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "the login of the calls owns the participation tables") {
				t.Fatalf("got %v, want a refusal that the owner owns the tables", err)
			}
		})
	}
}
