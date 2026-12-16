// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/secure/precis"
	"golang.org/x/text/unicode/norm"

	"github.com/robotelos/robotelos/internal/clikit"
)

// roleSpec is one login role: it belongs to Group (a NOLOGIN role the migrations create), so row level
// security applies to it.
type roleSpec struct {
	Login    string
	Group    string
	Password string
}

var identRe = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// passwordEnvPrefix is followed by the login role's name in upper case.
const passwordEnvPrefix = "ROBOTELOS_ROLE_PASSWORD_"

// parseRoles turns LOGIN=GROUP specs into roles and reads each password from the environment, or from the
// file named after the login in passwordDir. There is no way to give a password on the command line. A malformed
// spec, a bad role name, a missing password and a password that Unicode normalization would change are usage
// errors; a password file that cannot be read is not.
func parseRoles(specs []string, passwordDir string, getenv func(string) string) ([]roleSpec, error) {
	var out []roleSpec
	for _, s := range specs {
		login, group, ok := strings.Cut(s, "=")
		if !ok || login == "" || group == "" {
			return nil, clikit.Usagef("--role %q: use LOGIN=GROUP", s)
		}
		if !identRe.MatchString(login) || !identRe.MatchString(group) {
			return nil, clikit.Usagef("role names must match %s: %q, %q", identRe, login, group)
		}
		envName := passwordEnvPrefix + strings.ToUpper(login)
		pw := getenv(envName)
		if pw == "" && passwordDir != "" && identRe.MatchString(login) {
			raw, err := os.ReadFile(filepath.Join(passwordDir, login)) //nolint:gosec // the login passed identRe: no path separator
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("read the password file of %s: %w", login, err)
			}
			pw = strings.TrimRight(string(raw), "\r\n")
		}
		if pw == "" {
			return nil, clikit.Usagef("no password for the role %s: set %s or put a file named %s in --password-dir", login, envName, login)
		}
		if !normalizationStable(pw) {
			return nil, clikit.Usagef("the password of the role %s would change under Unicode normalization (SASLprep, NFKC), so a client "+
				"would hash other bytes than the stored verifier; choose a password without such characters, for example ASCII letters and digits", login)
		}
		out = append(out, roleSpec{Login: login, Group: group, Password: pw})
	}
	return out, nil
}

// normalizationStable reports whether pw is valid UTF-8 that neither the PRECIS OpaqueString profile (the successor
// of SASLprep, which clients such as pgx apply before SCRAM) nor NFKC would change. scramVerifier hashes the raw
// bytes; a client that normalizes first would send a proof of other bytes, and the login would never succeed.
func normalizationStable(pw string) bool {
	if !utf8.ValidString(pw) {
		return false
	}
	p, err := precis.OpaqueString.String(pw)
	return err == nil && p == pw && norm.NFKC.String(pw) == pw
}

// createStatement creates the login role if it is missing. Two callers at once can both pass the existence check,
// so a duplicate is caught as well (db/AGENTS.md). The name is checked against a strict pattern, because the
// statement runs without arguments.
func createStatement(login string) (string, error) {
	if !identRe.MatchString(login) {
		return "", fmt.Errorf("role names must match %s: %q", identRe, login)
	}
	return fmt.Sprintf("DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '%s') THEN "+
		"BEGIN CREATE ROLE %s; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END; END IF; END $$", login, login), nil
}

// alterStatement lets the login role log in with its password. NOSUPERUSER and NOBYPASSRLS are sent only when the
// role has that attribute now: PostgreSQL refuses either clause from an owner that lacks the attribute itself (a
// CREATEROLE owner), even when it would change nothing. The password travels as a SCRAM verifier, which holds only
// base64 characters.
func alterStatement(r roleSpec, superuser, bypassRLS bool) (string, error) {
	if !identRe.MatchString(r.Login) {
		return "", fmt.Errorf("role names must match %s: %q", identRe, r.Login)
	}
	if r.Password == "" {
		return "", fmt.Errorf("the password of %s is empty", r.Login)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("make a password salt: %w", err)
	}
	clauses := "LOGIN"
	if superuser {
		clauses += " NOSUPERUSER"
	}
	if bypassRLS {
		clauses += " NOBYPASSRLS"
	}
	return fmt.Sprintf("ALTER ROLE %s %s PASSWORD '%s'", r.Login, clauses, scramVerifier(r.Password, salt)), nil
}

// grantStatement makes the login a member of its group.
func grantStatement(r roleSpec) (string, error) {
	if !identRe.MatchString(r.Login) || !identRe.MatchString(r.Group) {
		return "", fmt.Errorf("role names must match %s: %q, %q", identRe, r.Login, r.Group)
	}
	return fmt.Sprintf("GRANT %s TO %s", r.Group, r.Login), nil
}

// waitFor retries try until it succeeds, the timeout passes or ctx ends.
func waitFor(ctx context.Context, try func(context.Context) error, timeout, interval time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		err := try(ctx)
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("PostgreSQL did not become ready within %s: %w", timeout, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

func runRoles(ctx context.Context, env Env, specs []string, passwordDir string, wait time.Duration) error {
	if len(specs) == 0 {
		return clikit.Usage(errors.New(rolesUsage))
	}
	roles, err := parseRoles(specs, passwordDir, env.Getenv)
	if err != nil {
		return err
	}
	url, err := databaseURL(env)
	if err != nil {
		return err
	}
	// The error text of a driver may hold parts of the URL: hide the URL and its password in every failure.
	return redact(url, setUpRoles(ctx, env, url, roles, wait))
}

// setUpRoles creates and updates every login in one transaction, so that a failure leaves all of them as they were.
func setUpRoles(ctx context.Context, env Env, url string, roles []roleSpec, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait+migrationTimeout)
	defer cancel()
	err := waitFor(ctx, func(ctx context.Context) error {
		d, err := openDatabase(ctx, url)
		if err != nil {
			return err
		}
		return d.Close()
	}, wait, time.Second)
	if err != nil {
		return err
	}
	d, err := openDatabase(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin the login roles: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, r := range roles {
		if err := requirePlainGroup(ctx, tx, r.Group); err != nil {
			return err
		}
	}
	for _, r := range roles {
		if err := setUpRole(ctx, tx, r); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit the login roles: %w", err)
	}
	for _, r := range roles {
		if _, err := fmt.Fprintf(env.Stdout, "role %s ready (member of %s, NOBYPASSRLS)\n", r.Login, r.Group); err != nil {
			return err
		}
	}
	return nil
}

// setUpRole creates the login if needed, sets its password and its group, and then checks what it promises: the
// login can log in, is a member of its group, and is neither a superuser nor bypasses row level security.
func setUpRole(ctx context.Context, tx *sql.Tx, r roleSpec) error {
	create, err := createStatement(r.Login)
	if err != nil {
		return err
	}
	grant, err := grantStatement(r)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, create); err != nil {
		return fmt.Errorf("create the login role %s: %w", r.Login, err)
	}
	var superuser, bypassRLS bool
	if err := tx.QueryRowContext(ctx, `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = $1`, r.Login).Scan(&superuser, &bypassRLS); err != nil {
		return fmt.Errorf("read the login role %s: %w", r.Login, err)
	}
	alter, err := alterStatement(r, superuser, bypassRLS)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, alter); err != nil {
		return fmt.Errorf("set the login and password of %s: %w", r.Login, err)
	}
	if _, err := tx.ExecContext(ctx, grant); err != nil {
		return fmt.Errorf("make %s a member of %s: %w", r.Login, r.Group, err)
	}
	var canLogin, member bool
	if err := tx.QueryRowContext(ctx, `SELECT rolcanlogin, rolsuper, rolbypassrls, pg_has_role(rolname, $2, 'member')
		FROM pg_roles WHERE rolname = $1`, r.Login, r.Group).Scan(&canLogin, &superuser, &bypassRLS, &member); err != nil {
		return fmt.Errorf("check the login role %s: %w", r.Login, err)
	}
	if !canLogin || superuser || bypassRLS || !member {
		return fmt.Errorf("the login role %s is not what was set: login %t, superuser %t, bypassrls %t, member of %s %t",
			r.Login, canLogin, superuser, bypassRLS, r.Group, member)
	}
	return nil
}

// requirePlainGroup refuses a group that is not a NOLOGIN, non-superuser role without BYPASSRLS. A login role
// that joins any other role can SET ROLE to it, which would undo the NOBYPASSRLS this command promises.
func requirePlainGroup(ctx context.Context, tx *sql.Tx, group string) error {
	var canLogin, superuser, bypass bool
	err := tx.QueryRowContext(ctx, `SELECT rolcanlogin, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = $1`, group).
		Scan(&canLogin, &superuser, &bypass)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("the group role %s does not exist; run up first, the migrations create it", group)
	case err != nil:
		return fmt.Errorf("read role %s: %w", group, err)
	case canLogin || superuser || bypass:
		return fmt.Errorf("the group role %s can log in, is a superuser or bypasses row level security; a login role must join a plain NOLOGIN group", group)
	}
	return nil
}

// scramIterations is PostgreSQL's default scram_iterations.
const scramIterations = 4096

// scramVerifier is the SCRAM-SHA-256 verifier of password as PostgreSQL stores it (RFC 5802, RFC 7677), made from
// the password's raw bytes; parseRoles refuses a password that a client's normalization would change. Sent in
// ALTER ROLE ... PASSWORD, PostgreSQL stores it as it is, so the plain password never reaches the server's
// statement text, its logs or pg_stat_statements.
func scramVerifier(password string, salt []byte) string {
	salted, err := pbkdf2.Key(sha256.New, password, salt, scramIterations, sha256.Size)
	if err != nil { // only for an unsupported hash or key length, neither of which is used here
		panic(err)
	}
	mac := func(msg string) []byte {
		h := hmac.New(sha256.New, salted)
		h.Write([]byte(msg))
		return h.Sum(nil)
	}
	stored := sha256.Sum256(mac("Client Key"))
	enc := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", scramIterations, enc(salt), enc(stored[:]), enc(mac("Server Key")))
}
