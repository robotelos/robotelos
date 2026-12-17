// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package core is the small shared kernel of the control plane's resource services: the
// error vocabulary, the authenticated actor, the account-scoped transaction that sets the
// row level security context and checks the caller's role, and the outbox and audit
// writers. It knows no resource; each service (agents, deploy, ...) builds on it.
package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/robotelos/robotelos/api/permissions"
	"github.com/robotelos/robotelos/metering"

	"go.opentelemetry.io/otel/trace"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// The error vocabulary. Services wrap one of these with %w and a message; an API adapter
// maps them to status codes, and callers test with errors.Is.
var (
	ErrNotFound           = metering.ErrNotFound
	ErrConflict           = metering.ErrConflict
	ErrInvalid            = metering.ErrInvalid
	ErrForbidden          = errors.New("forbidden")
	ErrFailedPrecondition = metering.ErrFailedPrecondition
)

// Errorf wraps kind with a formatted message.
func Errorf(kind error, format string, args ...any) error {
	return fmt.Errorf("%w: %s", kind, fmt.Sprintf(format, args...))
}

// VersionConflict is a conflict because the caller built a change on a version that is no longer the current one
// (a stale revision or generation). It is an ErrConflict for every caller that tests for the kind, and it carries
// both versions, so the API can return the current one in the error details and a client can offer to reload or force.
type VersionConflict struct {
	Resource  string // what was changed, for the message of the client ("environment prod", "agent draft")
	Current   int64
	Attempted int64
	message   string
}

// NewVersionConflict builds a VersionConflict with a message in the form of Errorf(ErrConflict, ...).
func NewVersionConflict(resource string, current, attempted int64, format string, args ...any) error {
	return &VersionConflict{Resource: resource, Current: current, Attempted: attempted, message: fmt.Sprintf(format, args...)}
}

// VersionCheck is the lock of a change made in place to a stored resource: models, prompts, skills, MCP servers and
// the environments. Every one of them decides the same way, so the rule lives here once. A version is a number from 1
// on; Expected is the version the change was built on and Force stores the change on top of whatever is current.
// Without either, a caller inside the service changes the resource as it is now; the API requires one or the other.
type VersionCheck struct {
	Expected *int64
	Force    bool
}

// Check refuses a version below 1 (even with Force: 0 is no version, it is a mistake) as an invalid argument, and
// a change built on a version the resource has left as a VersionConflict, unless Force is set.
func (c VersionCheck) Check(resource string, current int64) error {
	if c.Expected == nil {
		return nil
	}
	if *c.Expected < 1 {
		return Errorf(ErrInvalid, "expected_version must be at least 1 (the number of the version the change was built on), got %d", *c.Expected)
	}
	if !c.Force && *c.Expected != current {
		return NewVersionConflict(resource, current, *c.Expected,
			"the %s is at version %d, not %d: reload it and apply again", resource, current, *c.Expected)
	}
	return nil
}

func (e *VersionConflict) Error() string { return ErrConflict.Error() + ": " + e.message }

// Is makes a VersionConflict match ErrConflict.
func (e *VersionConflict) Is(target error) bool { return target == ErrConflict }

// Actor is a verified caller acting in one account. UserID comes from the authentication
// adapter and AccountID from the request's resource name; membership is checked on every
// transaction, never assumed.
type Actor struct {
	UserID    string
	AccountID string
	// ClaimedRole is the role the caller holds in AccountID according to a token the control plane signed and this server
	// verified (ADR-MA-009). It is set only from a verified token, never from a request field. When it is empty the caller
	// is looked up in accounts_memberships as before; when it is set no membership is looked up, and the database functions use
	// it for AccountID alone.
	ClaimedRole string
}

var uuidFormat = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsUUID reports whether s is a UUID in its canonical text form.
func IsUUID(s string) bool { return uuidFormat.MatchString(s) }

// NameIsNoIDRule is the rule every named resource keeps (issue #230): a reference shaped like a UUID is read as an id,
// so a name may not have that shape. The proto CEL rules (name.not_uuid, slug.not_uuid) and the database CHECKs
// (*_name_not_uuid, accounts_slug_not_uuid) state the same rule.
const NameIsNoIDRule = "a name must not look like an id (8-4-4-4-12 hex digits)"

// CheckNameIsNoID refuses a name shaped like a UUID as invalid, naming the rule. The character rules of each kind
// stay with the kind.
func CheckNameIsNoID(name string) error {
	if IsUUID(name) {
		return Errorf(ErrInvalid, "%s", NameIsNoIDRule)
	}
	return nil
}

type Permission = permissions.Permission

const (
	PermAgentsRead         = permissions.PermAgentsRead
	PermAgentsCreate       = permissions.PermAgentsCreate
	PermAgentsUpdate       = permissions.PermAgentsUpdate
	PermVersionsPublish    = permissions.PermVersionsPublish
	PermAgentsDeploy       = permissions.PermAgentsDeploy
	PermDeploymentsRead    = permissions.PermDeploymentsRead
	PermDeploymentsManage  = permissions.PermDeploymentsManage
	PermEnvironmentsManage = permissions.PermEnvironmentsManage
	PermEvaluationsRecord  = permissions.PermEvaluationsRecord
	PermPromotionsRead     = permissions.PermPromotionsRead
	PermPromotionsRequest  = permissions.PermPromotionsRequest
	PermPromotionsReview   = permissions.PermPromotionsReview
	PermAuditRead          = permissions.PermAuditRead
	PermModelsRead         = permissions.PermModelsRead
	PermModelsManage       = permissions.PermModelsManage
	PermPromptsRead        = permissions.PermPromptsRead
	PermPromptsManage      = permissions.PermPromptsManage
	PermSkillsRead         = permissions.PermSkillsRead
	PermSkillsManage       = permissions.PermSkillsManage
	PermMcpRead            = permissions.PermMcpRead
	PermMcpManage          = permissions.PermMcpManage
	PermPersonasRead       = permissions.PermPersonasRead
	PermPersonasManage     = permissions.PermPersonasManage
	PermTestsRead          = permissions.PermTestsRead
	PermTestsManage        = permissions.PermTestsManage
	PermChannelsRead       = permissions.PermChannelsRead
	PermChannelsManage     = permissions.PermChannelsManage
	PermUsageRead          = permissions.PermUsageRead
	PermUsageManage        = permissions.PermUsageManage
	PermBillingRead        = permissions.PermBillingRead
	PermBillingManage      = permissions.PermBillingManage
)

// Permissions lists the permission names used by the Control API.
func Permissions() []Permission { return permissions.Permissions() }

// InTx runs fn in one transaction with the account's row level security context set and
// the caller's membership checked against perm. It commits if fn returns nil and rolls
// back otherwise. A serialization failure or deadlock reruns fn, so fn must be repeatable.
func InTx(ctx context.Context, pool *pgxpool.Pool, actor Actor, perm Permission, fn func(context.Context, pgx.Tx) error) error {
	if !IsUUID(actor.UserID) || !IsUUID(actor.AccountID) {
		return Errorf(ErrInvalid, "the actor needs a user id and an account id")
	}
	var err error
	for range 4 {
		err = inTxOnce(ctx, pool, actor, perm, fn)
		if !retryable(err) {
			return err
		}
	}
	return err
}

// inTxOnce is one attempt. A lock wait that reached its bound is marked with pglock.ErrLockTimeout;
// retryable does not retry it, because the holder is still there and a rerun would wait again.
func inTxOnce(ctx context.Context, pool *pgxpool.Pool, actor Actor, perm Permission, fn func(context.Context, pgx.Tx) error) error {
	return pglock.Classify(inTxAttempt(ctx, pool, actor, perm, fn))
}

func inTxAttempt(ctx context.Context, pool *pgxpool.Pool, actor Actor, perm Permission, fn func(context.Context, pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true), set_config('robotelos.user_id', $2, true)`,
		actor.AccountID, actor.UserID); err != nil {
		return fmt.Errorf("set account context: %w", err)
	}
	// Always set, to empty when there is no claim, so nothing of an earlier use of the connection can apply.
	claimedAccount := ""
	if actor.ClaimedRole != "" {
		claimedAccount = actor.AccountID
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.claimed_account', $1, true), set_config('robotelos.claimed_role', $2, true)`,
		claimedAccount, actor.ClaimedRole); err != nil {
		return fmt.Errorf("set claimed role: %w", err)
	}
	if err := authorize(ctx, tx, actor, perm); err != nil {
		return err
	}
	if err := fn(ctx, tx); err != nil {
		return asCallerMistake(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func authorize(ctx context.Context, tx pgx.Tx, actor Actor, perm Permission) error {
	return Require(ctx, tx, actor, perm)
}

// Require checks, inside a transaction, that the actor is a member of the account whose role holds
// the permission. A refusal names the role and the permission, so the caller knows what to ask for.
func Require(ctx context.Context, tx pgx.Tx, actor Actor, perm Permission) error {
	var role string
	var allowed bool
	if actor.ClaimedRole != "" {
		// The role is the one in the verified token: no membership is looked up, and a role that holds nothing is refused.
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM role_permissions p WHERE p.role = $1 AND p.permission = $2)`, actor.ClaimedRole, string(perm)).Scan(&allowed); err != nil {
			return fmt.Errorf("look up permission: %w", err)
		}
		if !allowed {
			return Errorf(ErrForbidden, "the caller's role (%s) does not hold the permission %s", actor.ClaimedRole, perm)
		}
		return nil
	}
	err := tx.QueryRow(ctx, `SELECT m.account_role, EXISTS (SELECT 1 FROM role_permissions p WHERE p.role = m.account_role AND p.permission = $3)
		FROM accounts_memberships m WHERE m.user_id = $1 AND m.account_id = $2`, actor.UserID, actor.AccountID, string(perm)).Scan(&role, &allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return Errorf(ErrForbidden, "the caller is not a member of this account")
	}
	if err != nil {
		return fmt.Errorf("look up permission: %w", err)
	}
	if !allowed {
		return Errorf(ErrForbidden, "the caller's role (%s) does not hold the permission %s", role, perm)
	}
	return nil
}

// Held returns the caller's role in the account and the permissions it holds, sorted.
func Held(ctx context.Context, pool *pgxpool.Pool, actor Actor) (role string, permissions []string, err error) {
	if !IsUUID(actor.UserID) || !IsUUID(actor.AccountID) {
		return "", nil, Errorf(ErrInvalid, "the actor needs a user id and an account id")
	}
	err = InTx(ctx, pool, actor, PermAgentsRead, func(ctx context.Context, tx pgx.Tx) error {
		if actor.ClaimedRole != "" {
			role = actor.ClaimedRole
		} else if err := tx.QueryRow(ctx, `SELECT account_role FROM accounts_memberships WHERE user_id = $1 AND account_id = $2`, actor.UserID, actor.AccountID).Scan(&role); err != nil {
			return Errorf(ErrForbidden, "the caller is not a member of this account")
		}
		rows, err := tx.Query(ctx, `SELECT permission FROM role_permissions WHERE role = $1 ORDER BY permission`, role)
		if err != nil {
			return fmt.Errorf("list permissions: %w", err)
		}
		defer rows.Close()
		permissions = nil
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				return err
			}
			permissions = append(permissions, p)
		}
		return rows.Err()
	})
	return role, permissions, err
}

func retryable(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01")
}

// IsForeignKeyViolation reports whether err is a PostgreSQL foreign key violation. PostgreSQL 19
// reports a delete that an ON DELETE RESTRICT key refuses as restrict_violation (23001), where
// earlier versions reported foreign_key_violation (23503); both mean "still referenced".
func IsForeignKeyViolation(err error) bool {
	code := PgCode(err)
	return code == "23503" || code == "23001"
}

// PgCode returns the SQLSTATE of a PostgreSQL error, or "".
func PgCode(err error) string {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return pgErr.Code
	}
	return ""
}

// AppendOutbox records an event in the caller's transaction, so it exists if and only if
// the change it describes was committed.
func AppendOutbox(ctx context.Context, tx pgx.Tx, accountID, eventType string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode outbox payload: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO outbox_events (account_id, event_type, payload) VALUES ($1, $2, $3)`,
		accountID, eventType, body); err != nil {
		return fmt.Errorf("append outbox event: %w", err)
	}
	return nil
}

// Audit records who did what, in the caller's transaction.
func Audit(ctx context.Context, tx pgx.Tx, actor Actor, action, resourceType, resourceID string, detail any) error {
	body, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("encode audit detail: %w", err)
	}
	// The trace of the request that caused this entry, so the entry and the request's spans meet.
	var traceID *string
	if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() {
		id := sc.TraceID().String()
		traceID = &id
	}
	// The system (the reconciler advancing a declared step) has no user; the entry says so with no actor.
	if _, err := tx.Exec(ctx, `INSERT INTO audit_events (account_id, actor_user_id, action, resource_type, resource_id, detail, trace_id)
		VALUES ($1, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7)`, actor.AccountID, actor.UserID, action, resourceType, resourceID, body, traceID); err != nil {
		return fmt.Errorf("append audit event: %w", err)
	}
	return nil
}

// asCallerMistake turns PostgreSQL's data exceptions (SQLSTATE class 22: a malformed UUID, text that
// is not valid UTF-8 or holds a NUL byte, a number out of range) into an invalid argument. They mean
// the caller sent a value the database cannot hold, and must not surface as an internal failure.
func asCallerMistake(err error) error {
	if code := PgCode(err); strings.HasPrefix(code, "22") && !errors.Is(err, ErrInvalid) {
		return Errorf(ErrInvalid, "a value in the request is not valid")
	}
	return err
}
