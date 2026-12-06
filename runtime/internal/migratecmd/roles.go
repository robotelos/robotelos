// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/persistence/postgres"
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
// file named after the login in passwordDir. There is no way to give a password on the command line.
func parseRoles(specs []string, passwordDir string, getenv func(string) string) ([]roleSpec, error) {
	var out []roleSpec
	for _, s := range specs {
		login, group, ok := strings.Cut(s, "=")
		if !ok || login == "" || group == "" {
			return nil, fmt.Errorf("--role %q: use LOGIN=GROUP", s)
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
			return nil, fmt.Errorf("no password for the role %s: set %s or put a file named %s in --password-dir", login, envName, login)
		}
		out = append(out, roleSpec{Login: login, Group: group, Password: pw})
	}
	return out, nil
}

// roleStatements creates each login role if needed and sets its password, so that a second run finds the
// same roles. Names are checked against a strict pattern, because the statements run without arguments; the
// password travels as a SCRAM verifier, which holds only base64 characters.
func roleStatements(roles []roleSpec) ([]string, error) {
	var out []string
	for _, r := range roles {
		if !identRe.MatchString(r.Login) || !identRe.MatchString(r.Group) {
			return nil, fmt.Errorf("role names must match %s: %q, %q", identRe, r.Login, r.Group)
		}
		if r.Password == "" {
			return nil, fmt.Errorf("the password of %s is empty", r.Login)
		}
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, fmt.Errorf("make a password salt: %w", err)
		}
		pw := scramVerifier(r.Password, salt)
		out = append(out,
			fmt.Sprintf("DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '%s') THEN CREATE ROLE %s; END IF; END $$", r.Login, r.Login),
			fmt.Sprintf("ALTER ROLE %s LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD '%s'", r.Login, pw),
			fmt.Sprintf("GRANT %s TO %s", r.Group, r.Login),
		)
	}
	return out, nil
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

func runRoles(ctx context.Context, args []string, env Env) error {
	flags := newFlags("roles")
	specs := flags.StringArray("role", nil, "LOGIN=GROUP: a login role and the group it joins (repeatable)")
	passwordDir := flags.String("password-dir", "", "directory with one password file per login role")
	wait := flags.Duration("wait", 30*time.Second, "how long to wait for PostgreSQL to accept connections")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if len(flags.Args()) != 0 || len(*specs) == 0 {
		return errors.New("usage: robotelos-migrate roles --role LOGIN=GROUP [--role ...] [--password-dir DIR] [--wait 30s]")
	}
	roles, err := parseRoles(*specs, *passwordDir, env.Getenv)
	if err != nil {
		return err
	}
	stmts, err := roleStatements(roles)
	if err != nil {
		return err
	}
	url := env.Getenv("ROBOTELOS_DATABASE_URL")
	if url == "" {
		return errors.New("ROBOTELOS_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(ctx, *wait+migrationTimeout)
	defer cancel()
	err = waitFor(ctx, func(ctx context.Context) error {
		s, err := postgres.Open(ctx, url)
		if err != nil {
			return err
		}
		return s.Close()
	}, *wait, time.Second)
	if err != nil {
		return err
	}
	store, err := postgres.Open(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	for _, r := range roles {
		if err := requirePlainGroup(ctx, store, r.Group); err != nil {
			return err
		}
	}
	for _, stmt := range stmts {
		if err := store.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("set up the login roles: %w", err)
		}
	}
	for _, r := range roles {
		if _, err := fmt.Fprintf(env.Stdout, "role %s ready (member of %s, NOBYPASSRLS)\n", r.Login, r.Group); err != nil {
			return err
		}
	}
	return nil
}

// requirePlainGroup refuses a group that is not a NOLOGIN, non-superuser role without BYPASSRLS. A login role
// that joins any other role can SET ROLE to it, which would undo the NOBYPASSRLS this command promises.
func requirePlainGroup(ctx context.Context, store *postgres.Store, group string) error {
	exists, canLogin, superuser, bypass, err := store.RoleAttributes(ctx, group)
	if err != nil {
		return err
	}
	switch {
	case !exists:
		return fmt.Errorf("the group role %s does not exist; run up first, the migrations create it", group)
	case canLogin || superuser || bypass:
		return fmt.Errorf("the group role %s can log in, is a superuser or bypasses row level security; a login role must join a plain NOLOGIN group", group)
	}
	return nil
}

// scramIterations is PostgreSQL's default scram_iterations.
const scramIterations = 4096

// scramVerifier is the SCRAM-SHA-256 verifier of password as PostgreSQL stores it (RFC 5802, RFC 7677). Sent in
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
