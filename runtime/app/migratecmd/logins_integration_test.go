//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"database/sql"
	"net"
	neturl "net/url"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// urlAs is base with another user and password.
func urlAs(t *testing.T, base, user, password string) string {
	t.Helper()
	u, err := neturl.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.User = neturl.UserPassword(user, password)
	return u.String()
}

func mustExec(t *testing.T, db *sql.DB, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// dropRoles drops the roles at the end of the test, in the order given: cluster-wide roles outlive a schema.
func dropRoles(t *testing.T, admin *sql.DB, roles ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, r := range roles {
			_, _ = admin.Exec(`DROP ROLE IF EXISTS ` + r)
		}
	})
}

type loginState struct{ exists, canLogin, super, bypass, member bool }

func stateOf(t *testing.T, admin *sql.DB, login, group string) loginState {
	t.Helper()
	var s loginState
	err := admin.QueryRow(`SELECT true, rolcanlogin, rolsuper, rolbypassrls, pg_has_role(rolname, $2, 'member')
		FROM pg_roles WHERE rolname = $1`, login, group).Scan(&s.exists, &s.canLogin, &s.super, &s.bypass, &s.member)
	if err == sql.ErrNoRows {
		return loginState{}
	}
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func wantReadyLogin(t *testing.T, admin *sql.DB, base, login, group, password string) {
	t.Helper()
	if s := stateOf(t, admin, login, group); !s.exists || !s.canLogin || s.super || s.bypass || !s.member {
		t.Fatalf("%s: %+v, want a login member of %s, neither superuser nor bypassing row level security", login, s, group)
	}
	if err := pgtest.OpenDB(t, urlAs(t, base, login, password), 1).Ping(); err != nil {
		t.Fatalf("%s cannot log in with its password: %v", login, err)
	}
}

// The owner of a production database is no superuser, only CREATEROLE. roles works for it: it creates the login,
// finds it on a second run, and takes over a login that the old psql step made, once the owner holds ADMIN on it.
func TestRolesWorksForANonSuperuserCreateRoleOwner(t *testing.T) {
	t.Chdir(t.TempDir())
	base := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	admin := pgtest.OpenDB(t, pgtest.BaseURL(t), 1)
	owner, group, fresh, old := randomLogin(t), randomLogin(t), randomLogin(t), randomLogin(t)
	const ownerPW = "owner-pw"
	dropRoles(t, admin, fresh, old, group, owner)
	mustExec(t, admin, "CREATE ROLE "+owner+" LOGIN CREATEROLE PASSWORD '"+ownerPW+"'")
	ownerURL := urlAs(t, base, owner, ownerPW)
	// The group comes from the migrations, which the owner runs: it holds ADMIN on what it creates.
	mustExec(t, pgtest.OpenDB(t, ownerURL, 1), "CREATE ROLE "+group+" NOLOGIN")
	// The old step ran as a superuser, with this exact statement; the owner needs ADMIN on that login to change it.
	mustExec(t, admin,
		"CREATE ROLE "+old+" LOGIN NOSUPERUSER NOBYPASSRLS IN ROLE "+group+" PASSWORD 'old-pw'",
		"GRANT "+old+" TO "+owner+" WITH ADMIN OPTION, INHERIT FALSE, SET FALSE")

	vars := map[string]string{
		"ROBOTELOS_DATABASE_URL":                            ownerURL,
		"ROBOTELOS_ROLE_PASSWORD_" + strings.ToUpper(fresh): "fresh-pw",
		"ROBOTELOS_ROLE_PASSWORD_" + strings.ToUpper(old):   "new-pw",
	}
	for i := 0; i < 2; i++ {
		out, err := runErr(t, vars, "roles", "--wait", "5s", "--role", fresh+"="+group, "--role", old+"="+group)
		if err != nil || !strings.Contains(out, "role "+fresh+" ready") || !strings.Contains(out, "role "+old+" ready") {
			t.Fatalf("roles run %d as a CREATEROLE owner = %q, %v", i, out, err)
		}
	}
	wantReadyLogin(t, admin, base, fresh, group, "fresh-pw")
	wantReadyLogin(t, admin, base, old, group, "new-pw")
	if err := pgtest.OpenDB(t, urlAs(t, base, old, "old-pw"), 1).Ping(); err == nil {
		t.Fatal("the old password still logs in")
	}
}

// A login that is a superuser or bypasses row level security loses both. An owner that may not take them away fails,
// and the whole call changes nothing: no other login of the call is created.
func TestRolesTakesSuperuserAndBypassRLSFromALoginOrFailsWithoutChange(t *testing.T) {
	t.Chdir(t.TempDir())
	base := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	admin := pgtest.OpenDB(t, pgtest.BaseURL(t), 1)
	owner, group, super, fresh := randomLogin(t), randomLogin(t), randomLogin(t), randomLogin(t)
	dropRoles(t, admin, fresh, super, group, owner)
	mustExec(t, admin,
		"CREATE ROLE "+owner+" LOGIN CREATEROLE PASSWORD 'owner-pw'",
		"CREATE ROLE "+group+" NOLOGIN",
		"GRANT "+group+" TO "+owner+" WITH ADMIN OPTION, INHERIT FALSE, SET FALSE",
		"CREATE ROLE "+super+" LOGIN SUPERUSER BYPASSRLS")

	vars := map[string]string{
		"ROBOTELOS_DATABASE_URL":                            urlAs(t, base, owner, "owner-pw"),
		"ROBOTELOS_ROLE_PASSWORD_" + strings.ToUpper(fresh): "fresh-pw",
		"ROBOTELOS_ROLE_PASSWORD_" + strings.ToUpper(super): "super-pw",
	}
	if out, err := runErr(t, vars, "roles", "--wait", "5s", "--role", fresh+"="+group, "--role", super+"="+group); err == nil {
		t.Fatalf("a CREATEROLE owner changed a superuser login: %q", out)
	}
	if s := stateOf(t, admin, super, group); !s.super || !s.bypass { // a superuser is a member of every role
		t.Fatalf("the refused call changed the superuser login: %+v", s)
	}
	if s := stateOf(t, admin, fresh, group); s.exists {
		t.Fatal("the refused call created the other login")
	}

	vars["ROBOTELOS_DATABASE_URL"] = base // the superuser
	if out, err := runErr(t, vars, "roles", "--wait", "5s", "--role", super+"="+group); err != nil {
		t.Fatalf("roles as a superuser = %q, %v", out, err)
	}
	wantReadyLogin(t, admin, base, super, group, "super-pw")
}

// One call with an empty password among several fails before it connects, and creates no role.
func TestRolesWithOneEmptyPasswordCreatesNoRole(t *testing.T) {
	t.Chdir(t.TempDir())
	base := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	admin := pgtest.OpenDB(t, pgtest.BaseURL(t), 1)
	group, a, b := randomLogin(t), randomLogin(t), randomLogin(t)
	dropRoles(t, admin, a, b, group)
	mustExec(t, admin, "CREATE ROLE "+group+" NOLOGIN")
	vars := map[string]string{
		"ROBOTELOS_DATABASE_URL":                        base,
		"ROBOTELOS_ROLE_PASSWORD_" + strings.ToUpper(a): "a-pw",
		"ROBOTELOS_ROLE_PASSWORD_" + strings.ToUpper(b): "",
	}
	args := []string{"roles", "--wait", "5s", "--role", a + "=" + group, "--role", b + "=" + group}
	r := runCLI(t, vars, args...)
	if r.code == 0 {
		t.Fatalf("an empty password was accepted: %+v", r)
	}
	for _, login := range []string{a, b} {
		if stateOf(t, admin, login, group).exists {
			t.Fatalf("%s was created although the call failed", login)
		}
	}
}

// A non-ASCII password that Unicode normalization leaves as it is logs in. One that it would change is refused,
// because the client would hash other bytes than the verifier holds; the role is not created.
func TestRolesNonASCIIPasswords(t *testing.T) {
	t.Chdir(t.TempDir())
	base := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	admin := pgtest.OpenDB(t, pgtest.BaseURL(t), 1)
	group, composed, decomposed, ordinal := randomLogin(t), randomLogin(t), randomLogin(t), randomLogin(t)
	dropRoles(t, admin, composed, decomposed, ordinal, group)
	mustExec(t, admin, "CREATE ROLE "+group+" NOLOGIN")
	passwords := map[string]string{composed: "säge-1", decomposed: "säge-1", ordinal: "ª-1"}
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": base}
	for login, pw := range passwords {
		vars["ROBOTELOS_ROLE_PASSWORD_"+strings.ToUpper(login)] = pw
	}
	if out, err := runErr(t, vars, "roles", "--wait", "5s", "--role", composed+"="+group); err != nil {
		t.Fatalf("a composed ä was refused: %q, %v", out, err)
	}
	wantReadyLogin(t, admin, base, composed, group, passwords[composed])
	for _, login := range []string{decomposed, ordinal} {
		args := []string{"roles", "--wait", "5s", "--role", login + "=" + group}
		r := runCLI(t, vars, args...)
		wantUsage(t, r, args, "normaliz")
		if strings.Contains(r.stderr, passwords[login]) {
			t.Fatalf("the refusal prints the password: %q", r.stderr)
		}
		if stateOf(t, admin, login, group).exists {
			t.Fatalf("%s was created with a password that normalization changes", login)
		}
	}
}

// waitRig is a schema, a group and a login that is no superuser (a superuser is a member of every role).
type waitRig struct {
	admin        *sql.DB
	schema       string
	group, login string
	vars         map[string]string
}

func newWaitRig(t *testing.T) *waitRig {
	t.Helper()
	base := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	u, err := neturl.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	r := &waitRig{admin: pgtest.OpenDB(t, pgtest.BaseURL(t), 1), schema: u.Query().Get("search_path"), group: randomLogin(t), login: randomLogin(t)}
	dropRoles(t, r.admin, r.login, r.group)
	mustExec(t, r.admin,
		"CREATE ROLE "+r.login+" LOGIN PASSWORD 'wait-pw'",
		"GRANT USAGE ON SCHEMA "+r.schema+" TO "+r.login)
	r.vars = map[string]string{"ROBOTELOS_DATABASE_URL": waitURL(t, urlAs(t, base, r.login, "wait-pw"))}
	return r
}

// waitURL bounds each connect of the wait and keeps it on IPv4 loopback. On Docker Desktop for Windows a handshake
// with the published port on [::1] can stall until the attempt times out (a probe: 23 of 500 connects to [::1] got
// no answer within 10s; none of 500 to 127.0.0.1 took over 0.7s), which used up the whole wait. So a literal
// localhost host becomes 127.0.0.1, and connect_timeout ends a stalled connect early (pgx applies it per address).
func waitURL(t *testing.T, raw string) string {
	t.Helper()
	u, err := neturl.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Hostname() == "localhost" {
		if port := u.Port(); port != "" {
			u.Host = net.JoinHostPort("127.0.0.1", port)
		} else {
			u.Host = "127.0.0.1"
		}
	}
	q := u.Query()
	if q.Get("connect_timeout") == "" {
		q.Set("connect_timeout", "3")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (r *waitRig) run(t *testing.T, wait string, flags ...string) (result, time.Duration) {
	t.Helper()
	start := time.Now()
	res := runCLI(t, r.vars, append([]string{"wait", "--wait", wait}, flags...)...)
	return res, time.Since(start)
}

// Each condition is the predicate of the psql loop it replaces: unmet, the wait fails at its deadline and names it;
// met, it returns at once.
func TestWaitReturnsOnlyWhenEachConditionHolds(t *testing.T) {
	t.Chdir(t.TempDir())
	r := newWaitRig(t)
	mustExec(t, r.admin, "CREATE ROLE "+r.group+" NOLOGIN")
	for _, c := range []struct {
		flags []string
		named string
		meet  []string
	}{
		{[]string{"--member-of", r.group}, "member of " + r.group, []string{"GRANT " + r.group + " TO " + r.login}},
		{[]string{"--relation", "waited_runs"}, "relation waited_runs", []string{"CREATE TABLE " + r.schema + ".waited_runs (id int)"}},
		{[]string{"--column", r.schema + ".waited_releases.allowed_subject"}, "column " + r.schema + ".waited_releases.allowed_subject", []string{
			"CREATE TABLE " + r.schema + ".waited_releases (id int)",
		}},
	} {
		res, d := r.run(t, "5s", c.flags...)
		wantFailure(t, res, c.flags, c.named)
		if d < 5*time.Second || d > 35*time.Second {
			t.Fatalf("%v: unmet, it returned after %v, want shortly after the 5s deadline", c.flags, d)
		}
		mustExec(t, r.admin, c.meet...)
		if c.flags[0] == "--column" {
			// The table alone is not enough; a dropped column does not count either.
			res, _ = r.run(t, "5s", c.flags...)
			wantFailure(t, res, c.flags, c.named)
			mustExec(t, r.admin, "ALTER TABLE "+r.schema+".waited_releases ADD COLUMN allowed_subject text",
				"ALTER TABLE "+r.schema+".waited_releases DROP COLUMN allowed_subject")
			res, _ = r.run(t, "5s", c.flags...)
			wantFailure(t, res, c.flags, c.named)
			mustExec(t, r.admin, "ALTER TABLE "+r.schema+".waited_releases ADD COLUMN allowed_subject text")
		}
		res, d = r.run(t, "30s", c.flags...)
		if res.code != 0 || d > 30*time.Second {
			t.Fatalf("%v: met, code %d after %v: %+v", c.flags, res.code, d, res)
		}
	}
	all := []string{"--member-of", r.group, "--relation", "waited_runs", "--column", r.schema + ".waited_releases.allowed_subject"}
	if res, _ := r.run(t, "30s", all...); res.code != 0 {
		t.Fatalf("all three conditions: %+v", res)
	}
}

// pg_has_role fails while the group does not exist: that error is retried like an unmet condition, so the wait
// succeeds once the group appears, and fails only at its deadline.
func TestWaitRetriesAQueryErrorUntilTheGroupExists(t *testing.T) {
	t.Chdir(t.TempDir())
	r := newWaitRig(t)
	flags := []string{"--member-of", r.group}
	res, d := r.run(t, "5s", flags...)
	wantFailure(t, res, flags, "does not exist")
	if d < 5*time.Second {
		t.Fatalf("a query error ended the wait after %v, before its deadline", d)
	}
	done := make(chan result, 1)
	go func() {
		res, _ := r.run(t, "60s", flags...)
		done <- res
	}()
	time.Sleep(1500 * time.Millisecond)
	select {
	case res := <-done:
		t.Fatalf("the wait ended before the group existed: %+v", res)
	default:
	}
	mustExec(t, r.admin, "CREATE ROLE "+r.group+" NOLOGIN", "GRANT "+r.group+" TO "+r.login)
	select {
	case res := <-done:
		if res.code != 0 {
			t.Fatalf("the wait failed after the group appeared: %+v", res)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the wait did not see the group")
	}
}
