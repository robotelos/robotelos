// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package intakegrants is the control plane's side of the signed intake grant (issue 124, design-secrets.md section 4). It
// answers one question for a person who may manage a credential: may I store a value for this secret, in this environment
// of this fleet? If so it allocates the version id, records who asked, and returns a grant signed with the control plane's
// signing key. The fleet's intake, not this package, receives the value; nothing here sees, stores or returns one.
//
// Issue is served by the Secrets API (IssueSecretIntakeGrant, runtime/controlplane/platformapi).
//
// The order is the point. Inside one transaction: the permission and the kind's check, the fleet and the environment, then
// the version id, then the grant record (secret_versions), then the audit entry, then the commit. A refusal before the id leaves no id and no entry. Signing comes
// after the commit, outside the transaction, so the signer (a file, OpenBao, a KMS) never holds a database connection.
// When signing fails the version id and the entry exist, a second entry (credential.grant.sign_failed) says so, and the person
// gets no token; they ask again and get a new version.
package intakegrants

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretintake"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretstore"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
)

// Action is the audit action of an issued grant.
const Action = "credential.grant.issue"

// SignFailedAction is the audit action of a grant whose signature failed after its issue entry was committed.
const SignFailedAction = "credential.grant.sign_failed"

const signFailureAuditTimeout = 5 * time.Second

// Config assembles the service.
type Config struct {
	Pool *pgxpool.Pool
	// Signer signs the claims: the control plane's signing key provider (signingkeys.Provider).
	Signer intakegrant.Signer
	// Kinds are the kinds of reference the intake serves, the ones secretintake.Config takes.
	Kinds []secretintake.Kind
	// Grant options: the issuer, the lifetime and the clock.
	Grant []intakegrant.Option
	// NewVersionID allocates a version id; it is called only after every check has passed. Tests replace it.
	NewVersionID func() string
}

// Request is what a person asks for. The account is the actor's.
type Request struct {
	FleetID     string
	Environment string
	SecretRef   string
}

// Service issues grants.
type Service struct {
	pool   *pgxpool.Pool
	kinds  []secretintake.Kind
	issuer *intakegrant.Issuer
	newID  func() string
}

// New validates the configuration and builds the service.
func New(cfg Config) (*Service, error) {
	if cfg.Pool == nil || cfg.Signer == nil || len(cfg.Kinds) == 0 {
		return nil, errors.New("intakegrants: a database pool, a signer and at least one kind of credential are required")
	}
	issuer, err := intakegrant.NewIssuer(cfg.Signer, cfg.Grant...)
	if err != nil {
		return nil, fmt.Errorf("intakegrants: build the issuer: %w", err)
	}
	newID := cfg.NewVersionID
	if newID == nil {
		newID = uuid.NewString
	}
	return &Service{pool: cfg.Pool, kinds: cfg.Kinds, issuer: issuer, newID: newID}, nil
}

func (s *Service) kindOf(ref string) secretintake.Kind {
	for _, k := range s.kinds {
		if strings.HasPrefix(ref, k.Prefix()) {
			return k
		}
	}
	return nil
}

// Issue returns a grant for the actor's account. It is refused unless the actor holds the permission the kind of the
// reference needs, the reference belongs to the account, the fleet is active and granted to the account, and the
// environment is one of the account's that is switched on. The token is in the result and nowhere else: not in the audit
// entry, not in a log, not in an error.
func (s *Service) Issue(ctx context.Context, actor core.Actor, req Request) (intakegrant.Token, error) {
	kind := s.kindOf(req.SecretRef)
	if kind == nil || !secretstore.ValidRef(req.SecretRef) {
		return intakegrant.Token{}, core.Errorf(core.ErrInvalid, "not a reference to a credential this server holds")
	}
	if !core.IsUUID(req.FleetID) {
		return intakegrant.Token{}, core.Errorf(core.ErrInvalid, "the fleet must be given by its id")
	}
	var versionID string
	err := core.InTx(ctx, s.pool, actor, kind.Permission(), func(ctx context.Context, tx pgx.Tx) error {
		versionID = ""
		if err := kind.Check(ctx, tx, actor.AccountID, req.SecretRef, nil); err != nil {
			return err
		}
		// The environment first: an unknown or disabled one is not reported as a missing fleet.
		if err := checkEnvironment(ctx, tx, actor.AccountID, req.Environment); err != nil {
			return err
		}
		if err := checkFleet(ctx, tx, actor.AccountID, req.FleetID, req.Environment); err != nil {
			return err
		}
		// Every check has passed: only now does a version id exist.
		versionID = s.newID()
		// The grant record: which version was handed to which fleet (plan-secrets-3b.md D3). A revocation is delivered to
		// the fleets that hold such a record, so a grant that cannot be recorded is no grant: the error rolls everything back
		// and nothing is signed.
		if _, err := tx.Exec(ctx, `INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id) VALUES ($1, $2, $3, $4, $5)`,
			actor.AccountID, req.FleetID, req.Environment, req.SecretRef, versionID); err != nil {
			return fmt.Errorf("record the granted secret version: %w", err)
		}
		return core.Audit(ctx, tx, actor, Action, "credential", req.SecretRef, map[string]any{
			"fleetId": req.FleetID, "environment": req.Environment, "versionId": versionID,
		})
	})
	if err != nil {
		return intakegrant.Token{}, err
	}
	tok, err := s.issuer.Sign(intakegrant.Grant{
		Fleet: req.FleetID, Account: actor.AccountID, Environment: req.Environment, SecretRef: req.SecretRef, VersionID: versionID, Actor: actor.UserID,
	})
	if err != nil {
		// The issue entry is committed already. Say in the log that the grant was never handed out; the signing error is
		// returned whatever happens to that entry.
		signErr := fmt.Errorf("sign an intake grant: %w", err)
		if auditErr := s.auditSignFailure(ctx, actor, kind.Permission(), req, versionID); auditErr != nil {
			return intakegrant.Token{}, errors.Join(signErr, auditErr)
		}
		return intakegrant.Token{}, signErr
	}
	return tok, nil
}

// auditSignFailure writes the entry of a failed signature in its own transaction. The request's context may be the reason
// for the failure or may end soon, so the write runs on a context of its own with a short limit.
func (s *Service) auditSignFailure(ctx context.Context, actor core.Actor, perm core.Permission, req Request, versionID string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), signFailureAuditTimeout)
	defer cancel()
	err := core.InTx(ctx, s.pool, actor, perm, func(ctx context.Context, tx pgx.Tx) error {
		return core.Audit(ctx, tx, actor, SignFailedAction, "credential", req.SecretRef, map[string]any{
			"fleetId": req.FleetID, "environment": req.Environment, "versionId": versionID,
		})
	})
	if err != nil {
		return fmt.Errorf("audit a failed intake grant signature: %w", err)
	}
	return nil
}

// checkFleet accepts a fleet that is active, granted to the account and of the class that serves the environment (prod
// fleets serve prod, nonprod fleets the others; fleet_class_of is the database's answer). An unknown, disabled, foreign or
// wrong-class fleet looks alike.
func checkFleet(ctx context.Context, tx pgx.Tx, accountID, fleetID, environment string) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fleets f JOIN fleet_account_grants g ON g.fleet_id = f.id
		WHERE f.id = $1 AND g.account_id = $2 AND f.status = 'active' AND f.fleet_class = fleet_class_of($3))`,
		fleetID, accountID, environment).Scan(&ok); err != nil {
		return fmt.Errorf("look up the fleet of a grant: %w", err)
	}
	if !ok {
		return core.Errorf(core.ErrNotFound, "no active fleet of this account has this id")
	}
	return nil
}

// checkEnvironment accepts one of the account's environments that is switched on.
func checkEnvironment(ctx context.Context, tx pgx.Tx, accountID, environment string) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM environments WHERE account_id = $1 AND environment_name = $2 AND enabled)`,
		accountID, environment).Scan(&ok); err != nil {
		return fmt.Errorf("look up the environment of a grant: %w", err)
	}
	if !ok {
		return core.Errorf(core.ErrInvalid, "the environment is not one of the account's enabled environments")
	}
	return nil
}
