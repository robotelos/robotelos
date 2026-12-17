// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	neturl "net/url"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/internal/clikit"
)

const (
	devIdentityUsage = "usage: robotelos-migrate dev-identity --issuer URL --subject SUBJECT --user-id UUID --email EMAIL (with ROBOTELOS_ENVIRONMENT=development)"

	devIdentityLong = `Development only: insert into the control database what the first sign-in of one identity would insert: the
Robotelos user with the given id, its external identity (issuer and subject, email verified), its personal account and
its owner membership, and the personal account as its active account. robotelos dev up uses it for the dev user of its
built-in Keycloak, so that the user id is known before the first sign-in and can be a platform administrator.

It works like a sign-in: one transaction, the same lock on issuer and subject and the same row level security settings,
so the owner of the database needs no superuser rights. It can run again and changes nothing then. It refuses when the
issuer and subject belong to another user, and when another user's account has the email (a control database seeded
from another state directory). It refuses unless ROBOTELOS_ENVIRONMENT is development. Neither the URL nor its password
is ever printed; no argument is a secret.

Environment:
  ROBOTELOS_DATABASE_URL     PostgreSQL connection string of the owner of the control database (read from the environment only)
  ROBOTELOS_ENVIRONMENT      must be development`
)

// devIdentity is the identity that dev-identity seeds.
type devIdentity struct{ Issuer, Subject, UserID, Email string }

// check validates the arguments before anything connects. No value is a secret, but none is repeated either: a message names
// the flag.
func (d devIdentity) check() error {
	u, err := neturl.Parse(d.Issuer)
	if d.Issuer == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return clikit.Usagef("--issuer must be the absolute URL of the OIDC issuer; %s", devIdentityUsage)
	}
	if strings.TrimSpace(d.Subject) == "" {
		return clikit.Usagef("--subject must be the subject (sub claim) of the identity; %s", devIdentityUsage)
	}
	if !uuidRe.MatchString(d.UserID) {
		return clikit.Usagef("--user-id must be a lower-case UUID; %s", devIdentityUsage)
	}
	if local, domain, ok := strings.Cut(d.Email, "@"); !ok || local == "" || domain == "" {
		return clikit.Usagef("--email must be an email address; %s", devIdentityUsage)
	}
	return nil
}

// runDevIdentity seeds one identity. It refuses unless ROBOTELOS_ENVIRONMENT is development, before it reads the URL.
func runDevIdentity(ctx context.Context, env Env, d devIdentity) error {
	if env.Getenv("ROBOTELOS_ENVIRONMENT") != "development" {
		return clikit.Usagef("dev-identity seeds a sign-in identity and runs only with ROBOTELOS_ENVIRONMENT=development")
	}
	d.Issuer, d.Subject, d.Email = strings.TrimSpace(d.Issuer), strings.TrimSpace(d.Subject), strings.ToLower(strings.TrimSpace(d.Email))
	if err := d.check(); err != nil {
		return err
	}
	url, err := ownerURL(env)
	if err != nil {
		return err
	}
	return redact(url, seedIdentity(ctx, env, url, d))
}

// errEmailTaken is the refusal when another user's account has the email.
var errEmailTaken = errors.New("another user's account in the control database has this email: the database was seeded from another state directory. " +
	"Use a new control database, or remove that user from this one; nothing was changed")

// seedIdentity is ProvisionIdentity of runtime/controlplane/accounts with fixed ids and without the updates of a later sign-in: every
// insert does nothing when the row exists, so a second run changes nothing.
func seedIdentity(ctx context.Context, env Env, url string, d devIdentity) error {
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	db, err := openDatabase(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	tx, err := db.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin the identity seed: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || chr(31) || $2, 0))`, d.Issuer, d.Subject); err != nil {
		return fmt.Errorf("lock the identity: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.oidc_issuer', $1, true), set_config('robotelos.oidc_subject', $2, true)`, d.Issuer, d.Subject); err != nil {
		return fmt.Errorf("set the identity context: %w", err)
	}
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT user_id::text FROM robotelos_external_identities WHERE issuer = $1 AND subject = $2`, d.Issuer, d.Subject).Scan(&existing)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("find the identity: %w", err)
	}
	if existing != "" && existing != d.UserID {
		return errors.New("the identity (issuer and subject) belongs to another user than --user-id; nothing was changed")
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, d.UserID); err != nil {
		return fmt.Errorf("set the user context: %w", err)
	}
	personal := strings.SplitN(d.Email, "@", 2)[0]
	var changed int64
	for _, s := range []struct {
		what  string
		query string
		args  []any
	}{
		{"insert the user", `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2) ON CONFLICT (user_id) DO NOTHING`, []any{d.UserID, d.Email}},
		{"insert the external identity", `INSERT INTO robotelos_external_identities (issuer, subject, user_id, email, email_verified) VALUES ($1, $2, $3, $4, true)
			ON CONFLICT (issuer, subject) DO NOTHING`, []any{d.Issuer, d.Subject, d.UserID, d.Email}},
		{"create the personal account", `INSERT INTO accounts (id, primary_owner_user_id, name, email, is_personal_account, created_by, updated_by)
			VALUES ($1, $1, $2, $3, true, $1, $1) ON CONFLICT (primary_owner_user_id) WHERE is_personal_account = true DO NOTHING`, []any{d.UserID, personal, d.Email}},
		{"create the owner membership", `INSERT INTO accounts_memberships (user_id, account_id, account_role, created_by, updated_by)
			SELECT $1, id, 'owner', $1, $1 FROM accounts WHERE primary_owner_user_id = $1 AND is_personal_account ON CONFLICT (user_id, account_id) DO NOTHING`, []any{d.UserID}},
		{"set the active account", `UPDATE robotelos_users SET active_account_id = (SELECT id FROM accounts WHERE primary_owner_user_id = $1 AND is_personal_account),
			updated_at = now() WHERE user_id = $1 AND active_account_id IS NULL`, []any{d.UserID}},
	} {
		res, err := tx.ExecContext(ctx, s.query, s.args...)
		if err != nil {
			if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" && pgErr.ConstraintName == "accounts_email_key" {
				return errEmailTaken
			}
			return fmt.Errorf("%s: %w", s.what, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("%s: count the rows: %w", s.what, err)
		}
		changed += n
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit the identity seed: %w", err)
	}
	msg := "dev identity seeded"
	if changed == 0 {
		msg = "dev identity exists; nothing changed"
	}
	_, err = fmt.Fprintf(env.Stdout, "%s (user %s)\n", msg, d.UserID)
	return err
}
