// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package secrets is the account's view of the secret versions its fleets hold, and their revocation
// (docs/architecture/plan-secrets-3b.md, step A). A person revokes one version; the revocation, its outbox row (from
// which the reconciler advances the revision of every fleet holding the version) and its audit entry are written in one
// transaction as robotelos_app. The state of a version is derived from the grant records, the revocations and what the
// fleets reported; this package never writes a state.
//
// Nothing here sees a value. Responses, errors, outbox rows and audit entries carry references, version ids and
// environments only.
package secrets

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// RevokeAction is the audit action of a revocation.
const RevokeAction = "secret.revoke"

// RevokedEvent is the outbox event of a revocation; the reconciler advances the holding fleets' revisions from it.
const RevokedEvent = "secret.revoked"

// The states of a version in one environment.
const (
	StateGranted    = "GRANTED"
	StatePending    = "PENDING"
	StateRevoked    = "REVOKED"
	StateUnresolved = "UNRESOLVED"
)

// Kind is one kind of reference: its prefix and the permission that manages what it names (secretintake.Kind fits).
type Kind interface {
	Prefix() string
	Permission() core.Permission
}

// Reader is an optional part of a Kind: the permission that reads what the reference names. Without it reading the
// state needs the manage permission.
type Reader interface {
	ReadPermission() core.Permission
}

// Version is one version of a secret in one environment and its state.
type Version struct {
	VersionID   string
	Environment string
	State       string
}

// Secret is the versions of one secret granted to fleets.
type Secret struct {
	ID       string
	Versions []Version
}

// Service revokes versions and reports their state.
type Service struct {
	pool  *pgxpool.Pool
	kinds []Kind
}

// New builds the service.
func New(pool *pgxpool.Pool, kinds ...Kind) (*Service, error) {
	if pool == nil || len(kinds) == 0 {
		return nil, errors.New("secrets: a database pool and at least one kind of credential are required")
	}
	return &Service{pool: pool, kinds: kinds}, nil
}

func (s *Service) kindOf(ref string) Kind {
	for _, k := range s.kinds {
		if strings.HasPrefix(ref, k.Prefix()) {
			return k
		}
	}
	return nil
}

func readPermission(k Kind) core.Permission {
	if r, ok := k.(Reader); ok {
		return r.ReadPermission()
	}
	return k.Permission()
}

var errNoVersion = core.Errorf(core.ErrNotFound, "no version of this secret has this id")

// Revoke revokes one version of the secret id in the actor's account. The version is resolved by its id inside the
// account's transaction; an unknown, foreign or malformed version, or one of another secret, is ErrNotFound and writes
// nothing. Then the permission that manages the kind is required. A repeat succeeds and writes nothing more.
func (s *Service) Revoke(ctx context.Context, actor core.Actor, id, versionID string) (Version, error) {
	if !core.IsUUID(versionID) || id == "" {
		return Version{}, errNoVersion
	}
	versionID = strings.ToLower(versionID)
	var out Version
	// Membership first (every role reads agents); the permission of the kind comes after the version is known.
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsRead, func(ctx context.Context, tx pgx.Tx) error {
		var environment, ref string
		err := tx.QueryRow(ctx, `SELECT environment, secret_ref FROM secret_versions WHERE account_id = $1 AND version_id = $2 LIMIT 1`,
			actor.AccountID, versionID).Scan(&environment, &ref)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoVersion
		}
		if err != nil {
			return fmt.Errorf("look up a secret version: %w", err)
		}
		kind := s.kindOf(ref)
		if kind == nil || ref != kind.Prefix()+id {
			return errNoVersion
		}
		if err := core.Require(ctx, tx, actor, kind.Permission()); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, actor.AccountID, environment, ref, versionID, actor.UserID)
		if err != nil {
			return fmt.Errorf("record a secret revocation: %w", err)
		}
		if tag.RowsAffected() == 1 {
			detail := map[string]any{"versionId": versionID, "environment": environment}
			if err := core.AppendOutbox(ctx, tx, actor.AccountID, RevokedEvent, detail); err != nil {
				return err
			}
			if err := core.Audit(ctx, tx, actor, RevokeAction, "secret", ref, detail); err != nil {
				return err
			}
		}
		versions, err := states(ctx, tx, actor.AccountID, []string{ref}, versionID)
		if err != nil {
			return err
		}
		if len(versions) != 1 {
			return fmt.Errorf("the state of a revoked secret version: %d rows", len(versions))
		}
		out = versions[0].Version
		return nil
	})
	if err != nil {
		return Version{}, err
	}
	return out, nil
}

// Get returns the versions of the secret id granted to fleets in the actor's account, with their states. A secret with
// no granted version, or of another account, is ErrNotFound.
func (s *Service) Get(ctx context.Context, actor core.Actor, id string) (Secret, error) {
	if id == "" || strings.Contains(id, "/") {
		return Secret{}, core.Errorf(core.ErrNotFound, "no secret has this id")
	}
	out := Secret{ID: id}
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsRead, func(ctx context.Context, tx pgx.Tx) error {
		refs := make([]string, 0, len(s.kinds))
		for _, k := range s.kinds {
			refs = append(refs, k.Prefix()+id)
		}
		versions, err := states(ctx, tx, actor.AccountID, refs, "")
		if err != nil {
			return err
		}
		if len(versions) == 0 {
			return core.Errorf(core.ErrNotFound, "no secret has this id")
		}
		held := map[string]bool{}
		for _, v := range versions {
			held[v.ref] = true
		}
		for ref := range held {
			if err := core.Require(ctx, tx, actor, readPermission(s.kindOf(ref))); err != nil {
				return err
			}
		}
		out.Versions = make([]Version, 0, len(versions))
		for _, v := range versions {
			out.Versions = append(out.Versions, v.Version)
		}
		return nil
	})
	if err != nil {
		return Secret{}, err
	}
	return out, nil
}

type refVersion struct {
	Version
	ref string
}

// states derives the state of each (version, environment) of the references from the grant records, the revocations and
// the fleets' reports, as robotelos_app (which cannot write a state): no revocation is GRANTED; a revocation every holding
// fleet APPLIED is REVOKED; one a fleet reported UNRESOLVED (and not every fleet APPLIED) is UNRESOLVED; anything else is
// PENDING. versionID, when given, narrows to one version.
func states(ctx context.Context, tx pgx.Tx, accountID string, refs []string, versionID string) ([]refVersion, error) {
	rows, err := tx.Query(ctx, `SELECT v.version_id::text, v.environment, v.secret_ref, (r.version_id IS NOT NULL), COALESCE(st.state, '')
		FROM secret_versions v
		LEFT JOIN secret_revocations r ON r.account_id = v.account_id AND r.environment = v.environment AND r.version_id = v.version_id
		LEFT JOIN secret_version_states st ON st.account_id = v.account_id AND st.fleet_id = v.fleet_id
			AND st.environment = v.environment AND st.version_id = v.version_id
		WHERE v.account_id = $1 AND v.secret_ref = ANY($2) AND ($3 = '' OR v.version_id::text = $3)
		ORDER BY v.environment, v.version_id`, accountID, refs, versionID)
	if err != nil {
		return nil, fmt.Errorf("read the states of secret versions: %w", err)
	}
	defer rows.Close()
	type acc struct {
		refVersion
		revoked                bool
		fleets, applied, unres int
	}
	byKey := map[string]*acc{}
	var order []string
	for rows.Next() {
		var version, environment, ref, state string
		var revoked bool
		if err := rows.Scan(&version, &environment, &ref, &revoked, &state); err != nil {
			return nil, fmt.Errorf("scan the state of a secret version: %w", err)
		}
		key := environment + "/" + version
		a := byKey[key]
		if a == nil {
			a = &acc{refVersion: refVersion{Version: Version{VersionID: version, Environment: environment}, ref: ref}}
			byKey[key] = a
			order = append(order, key)
		}
		a.revoked = a.revoked || revoked
		a.fleets++
		switch state {
		case "APPLIED":
			a.applied++
		case "UNRESOLVED":
			a.unres++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the states of secret versions: %w", err)
	}
	sort.Strings(order)
	out := make([]refVersion, 0, len(order))
	for _, key := range order {
		a := byKey[key]
		switch {
		case !a.revoked:
			a.State = StateGranted
		case a.applied == a.fleets:
			a.State = StateRevoked
		case a.unres > 0:
			a.State = StateUnresolved
		default:
			a.State = StatePending
		}
		out = append(out, a.refVersion)
	}
	return out, nil
}
