// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package accounts owns Robotelos user, personal account, and team account
// lifecycle operations. Authentication providers supply verified identities;
// this package decides which Robotelos records and memberships exist.
package accounts

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

var (
	ErrAccountNotFound               = errors.New("account not found")
	ErrUserNotFound                  = errors.New("user not found")
	ErrDeleteEmailMismatch           = errors.New("confirm email does not match")
	ErrDeleteTeamOwner               = errors.New("transfer or delete team projects you own before deleting your account")
	ErrDeleteBlockedByOwnedResource  = errors.New("remove or transfer resources you still own before deleting your account")
	ErrIdentityDeletionNotConfigured = errors.New("identity provider deletion is not configured on this server")
	ErrInvalidPictureURL             = errors.New("picture_url must be empty or an https URL")
	ErrInvalidKind                   = errors.New("kind must be members or customers")
	// ErrSlugLooksLikeID refuses a display name whose slug would look like an id (issue #230). The slug is not adjusted
	// silently; the caller picks another name.
	ErrSlugLooksLikeID = errors.New(core.NameIsNoIDRule)
)

// IdentityDeleter removes a person in the OIDC provider (for example Keycloak).
type IdentityDeleter interface {
	DeleteIdentityUser(ctx context.Context, issuer, subject string) error
}

// User is the Robotelos profile linked to one or more external identities.
type User struct {
	ID              string `json:"user_id"`
	Email           string `json:"email"`
	DisplayName     string `json:"display_name,omitempty"`
	ActiveAccountID string `json:"active_account_id,omitempty"`
}

// Account mirrors the established accounts vocabulary and field names.
type Account struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Slug              string `json:"slug,omitempty"`
	IsPersonalAccount bool   `json:"is_personal_account"`
	AccountRole       string `json:"account_role"`
	PictureURL        string `json:"picture_url,omitempty"`
	// Kind is who uses the workspace's agents: KindMembers or KindCustomers (ADR 0041, point 8). It is set when the
	// account is created and cannot change.
	Kind string `json:"kind,omitempty"`
	// Permissions are what the caller's role may do in the account (role_permissions), sorted, so a page can hide what it
	// would refuse. The server still checks every call.
	Permissions []string `json:"permissions,omitempty"`
}

// rolePermissionsSQL selects the permissions of the role in column m.account_role as an array, empty when there are none.
const rolePermissionsSQL = `COALESCE((SELECT array_agg(rp.permission ORDER BY rp.permission) FROM role_permissions rp WHERE rp.role = m.account_role), '{}')`

// permissionsOfRole returns the permissions of a role, sorted.
func permissionsOfRole(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, role string,
) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT permission FROM role_permissions WHERE role = $1 ORDER BY permission`, role)
	if err != nil {
		return nil, fmt.Errorf("read the permissions of the role: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Service owns account persistence and authorization-aware account queries.
type Service struct {
	pool            *pgxpool.Pool
	identityDeleter IdentityDeleter
	identityIssuer  string
}

// New constructs an account service over the restricted Robotelos application
// database role.
func New(pool *pgxpool.Pool, options ...Option) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	service := &Service{pool: pool}
	for _, option := range options {
		option(service)
	}
	return service, nil
}

// Option configures the account service.
type Option func(*Service)

// WithIdentityDeleter enables IdP user removal during personal account deletion.
func WithIdentityDeleter(deleter IdentityDeleter) Option {
	return func(s *Service) { s.identityDeleter = deleter }
}

// WithIdentityIssuer limits IdP user removal to identities from the given issuer.
func WithIdentityIssuer(issuer string) Option {
	return func(s *Service) {
		s.identityIssuer = strings.TrimRight(strings.TrimSpace(issuer), "/")
	}
}

// ProvisionIdentity idempotently links a verified external identity to a user
// and creates that user's personal account on first sign-in. Email addresses
// never auto-link different OIDC subjects.
func (s *Service) ProvisionIdentity(ctx context.Context, issuer, subject, email, displayName string) (User, error) {
	issuer = strings.TrimSpace(issuer)
	subject = strings.TrimSpace(subject)
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)
	if issuer == "" || subject == "" || email == "" {
		return User{}, errors.New("issuer, subject, and verified email are required")
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("begin identity transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || chr(31) || $2, 0))`, issuer, subject); err != nil {
		return User{}, fmt.Errorf("lock OIDC identity provisioning: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.oidc_issuer', $1, true), set_config('robotelos.oidc_subject', $2, true)`, issuer, subject); err != nil {
		return User{}, fmt.Errorf("set OIDC identity context: %w", err)
	}
	var id string
	err = tx.QueryRow(ctx, `SELECT user_id FROM robotelos_external_identities WHERE issuer = $1 AND subject = $2`, issuer, subject).Scan(&id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return User{}, fmt.Errorf("find external identity: %w", err)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		id = uuid.NewString()
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, id); err != nil {
		return User{}, fmt.Errorf("set Robotelos user context: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO robotelos_users (user_id, email, display_name) VALUES ($1, $2, NULLIF($3, '')) ON CONFLICT (user_id) DO UPDATE SET email = EXCLUDED.email, display_name = COALESCE(EXCLUDED.display_name, robotelos_users.display_name), updated_at = now()`, id, email, displayName); err != nil {
		return User{}, fmt.Errorf("upsert Robotelos user: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO robotelos_external_identities (issuer, subject, user_id, email, email_verified) VALUES ($1, $2, $3, $4, true) ON CONFLICT (issuer, subject) DO UPDATE SET email = EXCLUDED.email, email_verified = true, last_authenticated_at = now()`, issuer, subject, id, email); err != nil {
		return User{}, fmt.Errorf("upsert external identity: %w", err)
	}
	personalName := displayName
	if personalName == "" {
		personalName = strings.SplitN(email, "@", 2)[0]
	}
	if _, err := tx.Exec(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, email, is_personal_account, created_by, updated_by) VALUES ($1, $1, $2, $3, true, $1, $1) ON CONFLICT (primary_owner_user_id) WHERE is_personal_account = true DO NOTHING`, id, personalName, email); err != nil {
		return User{}, fmt.Errorf("create personal account: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role, created_by, updated_by) SELECT $1, id, 'owner', $1, $1 FROM accounts WHERE primary_owner_user_id = $1 AND is_personal_account ON CONFLICT (user_id, account_id) DO NOTHING`, id); err != nil {
		return User{}, fmt.Errorf("create personal account membership: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE robotelos_users SET active_account_id = COALESCE(active_account_id, (SELECT id FROM accounts WHERE primary_owner_user_id = $1 AND is_personal_account)), updated_at = now() WHERE user_id = $1`, id); err != nil {
		return User{}, fmt.Errorf("set initial active account: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("commit identity transaction: %w", err)
	}
	return User{ID: id, Email: email, DisplayName: displayName}, nil
}

// List returns only the caller's account memberships. RLS remains an
// additional tenant boundary; the user id comes from the authenticated session.
func (s *Service) List(ctx context.Context, userID string) ([]Account, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, errors.New("user id is required")
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin account list: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, userID); err != nil {
		return nil, fmt.Errorf("set account query identity: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT a.id, a.name, COALESCE(a.slug, ''), a.is_personal_account, m.account_role, COALESCE(a.picture_url, ''), a.kind, `+rolePermissionsSQL+` FROM accounts a JOIN accounts_memberships m ON m.account_id = a.id WHERE m.user_id = $1 ORDER BY a.is_personal_account DESC, a.name, a.id`, userID)
	if err != nil {
		return nil, fmt.Errorf("query account memberships: %w", err)
	}
	defer rows.Close()
	var result []Account
	for rows.Next() {
		var account Account
		if err := rows.Scan(&account.ID, &account.Name, &account.Slug, &account.IsPersonalAccount, &account.AccountRole, &account.PictureURL, &account.Kind, &account.Permissions); err != nil {
			return nil, fmt.Errorf("scan account membership: %w", err)
		}
		result = append(result, account)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate account memberships: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit account list: %w", err)
	}
	return result, nil
}

// CurrentUser returns the caller's Robotelos profile and persisted workspace
// preference. The selected account remains a preference; it does not grant
// access to that account.
func (s *Service) CurrentUser(ctx context.Context, userID string) (User, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return User{}, errors.New("user id is required")
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("begin current user query: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, userID); err != nil {
		return User{}, fmt.Errorf("set current user identity: %w", err)
	}
	var user User
	err = tx.QueryRow(ctx, `SELECT user_id, email, COALESCE(display_name, ''), COALESCE(active_account_id::text, '') FROM robotelos_users WHERE user_id = $1`, userID).
		Scan(&user.ID, &user.Email, &user.DisplayName, &user.ActiveAccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("load current user profile: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("commit current user query: %w", err)
	}
	return user, nil
}

// SetActiveAccount stores a user-level workspace preference after verifying a
// persisted membership. The preference does not grant access to the account.
func (s *Service) SetActiveAccount(ctx context.Context, userID, accountID string) (Account, error) {
	userID = strings.TrimSpace(userID)
	accountID = strings.TrimSpace(accountID)
	if userID == "" || accountID == "" {
		return Account{}, ErrAccountNotFound
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Account{}, fmt.Errorf("begin active account update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, userID); err != nil {
		return Account{}, fmt.Errorf("set active account user identity: %w", err)
	}
	var account Account
	err = tx.QueryRow(ctx, `
		UPDATE robotelos_users u
		SET active_account_id = a.id, updated_at = now()
		FROM accounts a
		JOIN accounts_memberships m ON m.account_id = a.id AND m.user_id = $1
		WHERE u.user_id = $1 AND a.id = $2
		RETURNING a.id, a.name, COALESCE(a.slug, ''), a.is_personal_account, m.account_role, COALESCE(a.picture_url, ''), a.kind, `+rolePermissionsSQL, userID, accountID).
		Scan(&account.ID, &account.Name, &account.Slug, &account.IsPersonalAccount, &account.AccountRole, &account.PictureURL, &account.Kind, &account.Permissions)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("set active account: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Account{}, fmt.Errorf("commit active account update: %w", err)
	}
	return account, nil
}

// SelectableAccount returns an account only when the caller has a persisted
// membership in it. It does not change the caller's active-account preference.
func (s *Service) SelectableAccount(ctx context.Context, userID, accountID string) (Account, error) {
	userID = strings.TrimSpace(userID)
	accountID = strings.TrimSpace(accountID)
	if userID == "" || accountID == "" {
		return Account{}, ErrAccountNotFound
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Account{}, fmt.Errorf("begin account membership check: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, userID); err != nil {
		return Account{}, fmt.Errorf("set account membership identity: %w", err)
	}
	var account Account
	err = tx.QueryRow(ctx, `
		SELECT a.id, a.name, COALESCE(a.slug, ''), a.is_personal_account, m.account_role, COALESCE(a.picture_url, ''), a.kind, `+rolePermissionsSQL+`
		FROM accounts a
		JOIN accounts_memberships m ON m.account_id = a.id AND m.user_id = $1
		WHERE a.id = $2`, userID, accountID).
		Scan(&account.ID, &account.Name, &account.Slug, &account.IsPersonalAccount, &account.AccountRole, &account.PictureURL, &account.Kind, &account.Permissions)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("check account membership: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Account{}, fmt.Errorf("commit account membership check: %w", err)
	}
	return account, nil
}

// The two kinds of workspace (ADR 0041, point 8): its members use the agents, or its customers do.
const (
	KindMembers   = "members"
	KindCustomers = "customers"
)

// CreateTeamAccount creates a team account and its owner membership in one
// transaction. Callers pass the authenticated user from the server session.
// The kind is KindMembers or KindCustomers; empty means members. It cannot change afterwards.
func (s *Service) CreateTeamAccount(ctx context.Context, userID, displayName, kind string) (Account, error) {
	userID = strings.TrimSpace(userID)
	displayName = strings.TrimSpace(displayName)
	if userID == "" {
		return Account{}, errors.New("user id is required")
	}
	switch kind {
	case "":
		kind = KindMembers
	case KindMembers, KindCustomers:
	default:
		return Account{}, ErrInvalidKind
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Account{}, fmt.Errorf("begin team account creation: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, userID); err != nil {
		return Account{}, fmt.Errorf("set account owner context: %w", err)
	}
	accountID := uuid.NewString()
	account := Account{ID: accountID, Name: displayName, IsPersonalAccount: false, AccountRole: "owner", Kind: kind}
	baseSlug := accountSlugBase(displayName)
	// A slug shaped like an id would be read as one (issue #230); suffixed slugs below never have that shape.
	if core.IsUUID(baseSlug) {
		return Account{}, fmt.Errorf("%w: the display name %q would give the slug %q", ErrSlugLooksLikeID, displayName, baseSlug)
	}
	created := false
	for suffix := range 10000 {
		account.Slug = baseSlug
		if suffix > 0 {
			account.Slug = fmt.Sprintf("%s-%d", baseSlug, suffix)
		}
		err := tx.QueryRow(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, slug, is_personal_account, kind, created_by, updated_by) VALUES ($1, $2, $3, $4, false, $5, $2, $2) ON CONFLICT (slug) DO NOTHING RETURNING id`, account.ID, userID, account.Name, account.Slug, kind).Scan(&account.ID)
		if err == nil {
			created = true
			break
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return Account{}, fmt.Errorf("insert team account: %w", err)
		}
	}
	if !created {
		return Account{}, errors.New("could not allocate a unique account slug")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role, created_by, updated_by) VALUES ($1, $2, 'owner', $1, $1)`, userID, account.ID); err != nil {
		return Account{}, fmt.Errorf("add account owner membership: %w", err)
	}
	if account.Permissions, err = permissionsOfRole(ctx, tx, "owner"); err != nil {
		return Account{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Account{}, fmt.Errorf("commit account creation: %w", err)
	}
	return account, nil
}

// UpdatePersonalAccount changes the caller's personal workspace name and/or
// avatar URL. Only fields the caller sets are updated.
func (s *Service) UpdatePersonalAccount(ctx context.Context, userID string, name, pictureURL *string) (Account, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return Account{}, errors.New("user id is required")
	}
	if name == nil && pictureURL == nil {
		return Account{}, errors.New("at least one field is required")
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return Account{}, fmt.Errorf("begin personal account update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, userID); err != nil {
		return Account{}, fmt.Errorf("set personal account update identity: %w", err)
	}
	setClauses := []string{"updated_at = now()", "updated_by = $1"}
	args := []any{userID}
	argn := 2
	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if len(trimmed) < 2 {
			return Account{}, errors.New("name must be at least 2 characters")
		}
		if len(trimmed) > 100 {
			return Account{}, errors.New("name must be at most 100 characters")
		}
		setClauses = append(setClauses, fmt.Sprintf("name = $%d", argn))
		args = append(args, trimmed)
		argn++
	}
	if pictureURL != nil {
		trimmed := strings.TrimSpace(*pictureURL)
		if err := validatePictureURL(trimmed); err != nil {
			return Account{}, err
		}
		setClauses = append(setClauses, fmt.Sprintf("picture_url = NULLIF($%d, '')", argn))
		args = append(args, trimmed)
	}
	query := fmt.Sprintf(`
		UPDATE accounts a
		SET %s
		FROM accounts_memberships m
		WHERE a.primary_owner_user_id = $1 AND a.is_personal_account = true
		  AND m.user_id = $1 AND m.account_id = a.id
		RETURNING a.id, a.name, COALESCE(a.slug, ''), a.is_personal_account, m.account_role, COALESCE(a.picture_url, ''), a.kind, `+rolePermissionsSQL,
		strings.Join(setClauses, ", "))
	var account Account
	err = tx.QueryRow(ctx, query, args...).
		Scan(&account.ID, &account.Name, &account.Slug, &account.IsPersonalAccount, &account.AccountRole, &account.PictureURL, &account.Kind, &account.Permissions)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("update personal account: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Account{}, fmt.Errorf("commit personal account update: %w", err)
	}
	return account, nil
}

// DeletePersonalAccount removes the signed-in user when preconditions pass.
func (s *Service) DeletePersonalAccount(ctx context.Context, userID, confirmEmail string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return errors.New("user id is required")
	}
	confirmEmail = strings.TrimSpace(confirmEmail)
	if confirmEmail == "" {
		return errors.New("confirm email is required")
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return fmt.Errorf("begin personal account delete: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.user_id', $1, true)`, userID); err != nil {
		return fmt.Errorf("set personal account delete identity: %w", err)
	}
	var email string
	if err := tx.QueryRow(ctx, `SELECT email FROM robotelos_users WHERE user_id = $1`, userID).Scan(&email); errors.Is(err, pgx.ErrNoRows) {
		return ErrUserNotFound
	} else if err != nil {
		return fmt.Errorf("load user for delete: %w", err)
	}
	if !strings.EqualFold(email, confirmEmail) {
		return ErrDeleteEmailMismatch
	}
	var teamOwnerCount int
	if err := tx.QueryRow(ctx, `
		SELECT count(*)::int FROM accounts_memberships m
		JOIN accounts a ON a.id = m.account_id
		WHERE m.user_id = $1 AND m.account_role = 'owner' AND a.is_personal_account = false`, userID).Scan(&teamOwnerCount); err != nil {
		return fmt.Errorf("check team ownership for delete: %w", err)
	}
	if teamOwnerCount > 0 {
		return ErrDeleteTeamOwner
	}
	var personalAccountID string
	if err := tx.QueryRow(ctx, `
		SELECT a.id FROM accounts a
		JOIN accounts_memberships m ON m.account_id = a.id AND m.user_id = $1
		WHERE a.is_personal_account = true
		LIMIT 1`, userID).Scan(&personalAccountID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("resolve personal account for delete: %w", err)
	} else if err == nil {
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, personalAccountID); err != nil {
			return fmt.Errorf("set personal account for delete preconditions: %w", err)
		}
	}
	blocked, err := s.userOwnsBlockingResource(ctx, tx, userID)
	if err != nil {
		return err
	}
	if blocked {
		return ErrDeleteBlockedByOwnedResource
	}
	type externalIdentity struct {
		issuer, subject string
	}
	rows, err := tx.Query(ctx, `SELECT issuer, subject FROM robotelos_external_identities WHERE user_id = $1`, userID)
	if err != nil {
		return fmt.Errorf("list external identities for delete: %w", err)
	}
	defer rows.Close()
	var identities []externalIdentity
	for rows.Next() {
		var id externalIdentity
		if err := rows.Scan(&id.issuer, &id.subject); err != nil {
			return fmt.Errorf("read external identity for delete: %w", err)
		}
		identities = append(identities, id)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate external identities for delete: %w", err)
	}
	if len(identities) > 0 && s.identityDeleter == nil {
		return ErrIdentityDeletionNotConfigured
	}
	if _, err := tx.Exec(ctx, `DELETE FROM robotelos_users WHERE user_id = $1`, userID); err != nil {
		if core.IsForeignKeyViolation(err) {
			return ErrDeleteBlockedByOwnedResource
		}
		return fmt.Errorf("delete robotelos user: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit personal account delete: %w", err)
	}
	if s.identityDeleter != nil {
		for _, id := range identities {
			if s.identityIssuer != "" && !issuersEqual(id.issuer, s.identityIssuer) {
				continue
			}
			if err := s.identityDeleter.DeleteIdentityUser(ctx, id.issuer, id.subject); err != nil {
				return fmt.Errorf("delete identity provider user %s: %w", id.subject, err)
			}
		}
	}
	return nil
}

func validatePictureURL(url string) error {
	if url == "" {
		return nil
	}
	if len(url) > 1000 {
		return errors.New("picture_url must be at most 1000 characters")
	}
	if !strings.HasPrefix(strings.ToLower(url), "https://") {
		return ErrInvalidPictureURL
	}
	return nil
}

func issuersEqual(got, want string) bool {
	normalize := func(s string) string {
		return strings.ToLower(strings.TrimRight(strings.TrimSpace(s), "/"))
	}
	return normalize(got) == normalize(want)
}

func (s *Service) userOwnsBlockingResource(ctx context.Context, tx pgx.Tx, userID string) (bool, error) {
	for _, table := range []string{"agents", "prompts", "skills", "test_fixtures", "personas", "mock_users"} {
		var present bool
		if err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&present); err != nil {
			return false, fmt.Errorf("check %s table for delete preconditions: %w", table, err)
		}
		if !present {
			continue
		}
		query := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE owner_user_id = $1)`, table)
		var owned bool
		if err := tx.QueryRow(ctx, query, userID).Scan(&owned); err != nil {
			return false, fmt.Errorf("check %s ownership for delete: %w", table, err)
		}
		if owned {
			return true, nil
		}
	}
	return false, nil
}

var slugCharacters = regexp.MustCompile(`[^a-z0-9]+`)

func accountSlugBase(name string) string {
	base := strings.Trim(slugCharacters.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "account"
	}
	return base
}
