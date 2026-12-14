// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package fleets is the platform administration of fleets and their shared runtime pools. It
// is platform-owned: fleets and pools are not any account's, so these operations are for
// platform administrators and run as robotelos_control. A pool intent is desired infrastructure
// only; it never mentions an agent, and removing an agent never removes a pool.
package fleets

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/robotelos/robotelos/runtime/controlplane/internal/fleetevents"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/fleetstatus"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// Service administers fleets and runtime pools.
type Service struct {
	pool    *pgxpool.Pool
	isAdmin func(userID string) bool
}

// Admin is a verified caller claiming platform administration; the service checks it.
type Admin struct{ UserID string }

// New constructs the service over robotelos_control; isAdmin decides who administers the platform.
func New(pool *pgxpool.Pool, isAdmin func(userID string) bool) (*Service, error) {
	if pool == nil || isAdmin == nil {
		return nil, errors.New("a pool and an administrator check are required")
	}
	return &Service{pool: pool, isAdmin: isAdmin}, nil
}

// PoolObservation is the status type fleets report; it is the protocol's type.
type PoolObservation = fleet.PoolStatus

// Fleet is a registered fleet. Token is set only by the call that created or rotated it.
type Fleet struct {
	ID     string
	Name   string
	Class  string
	Status string
	Token  string
	// Observed is the connection and what the fleet reports; ListFleets fills it, the other calls leave it zero.
	Observed fleetstatus.Status
}

// PoolSpec is the desired shape of a shared runtime pool.
type PoolSpec struct {
	Name        string
	Profile     json.RawMessage
	ReplicasMin int
	ReplicasMax int
	Placement   json.RawMessage
}

// Pool is a pool intent with the last status its fleet reported.
type Pool struct {
	ID                 string
	FleetID            string
	Name               string
	Generation         int64
	Digest             string
	State              string
	ReplicasMin        int
	ReplicasMax        int
	Profile            json.RawMessage
	Placement          json.RawMessage
	ObservedGeneration int64
	ReadyReplicas      int
	// InSync is true when the fleet observed the generation that is desired now.
	InSync bool
}

var nameFormat = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

func (s *Service) require(a Admin) error {
	if !core.IsUUID(a.UserID) || !s.isAdmin(a.UserID) {
		return core.Errorf(core.ErrForbidden, "fleets and runtime pools are administered by the platform")
	}
	return nil
}

func (s *Service) inTx(ctx context.Context, a Admin, fn func(context.Context, pgx.Tx) error) error {
	if err := s.require(a); err != nil {
		return err
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(ctx, tx)
	})
	if err != nil {
		return pglock.Classify(err) //nolint:wrapcheck // fn returns the service's own vocabulary errors; pgx adds only the transaction failure
	}
	return nil
}

func audit(ctx context.Context, tx pgx.Tx, a Admin, action, resourceID string, detail any) error {
	body, _ := json.Marshal(detail)
	if _, err := tx.Exec(ctx, `INSERT INTO audit_events (actor_user_id, action, resource_type, resource_id, detail) VALUES ($1, $2, 'fleet', $3, $4)`, a.UserID, action, resourceID, body); err != nil {
		return fmt.Errorf("append audit event: %w", err)
	}
	return nil
}

func outbox(ctx context.Context, tx pgx.Tx, eventType, fleetID string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO outbox_events (event_type, payload) VALUES ($1, jsonb_build_object('fleetId', $2::text))`, eventType, fleetID); err != nil {
		return fmt.Errorf("append outbox event: %w", err)
	}
	return nil
}

func newToken() (token, hash string, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", fmt.Errorf("generate credential: %w", err)
	}
	token = "mfl_" + hex.EncodeToString(b[:])
	sum := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(sum[:]), nil
}

// CreateFleet registers a fleet of class "nonprod" or "prod" and returns its enrollment
// credential, which is not stored and cannot be read again.
func (s *Service) CreateFleet(ctx context.Context, a Admin, name, class string) (Fleet, error) {
	if !nameFormat.MatchString(name) || len(name) > 63 {
		return Fleet{}, core.Errorf(core.ErrInvalid, "a fleet name is 1 to 63 lower-case letters, digits and hyphens")
	}
	// A fleet named like an id would be read as one (issue #230). Pool names keep the same rule (PoolSpec.validate).
	if err := core.CheckNameIsNoID(name); err != nil {
		return Fleet{}, err
	}
	if class != "nonprod" && class != "prod" {
		return Fleet{}, core.Errorf(core.ErrInvalid, "a fleet class is nonprod or prod")
	}
	var f Fleet
	err := s.inTx(ctx, a, func(ctx context.Context, tx pgx.Tx) error {
		token, hash, err := newToken()
		if err != nil {
			return err
		}
		f = Fleet{Name: name, Class: class, Status: "active", Token: token}
		if err := tx.QueryRow(ctx, `INSERT INTO fleets (name, fleet_class) VALUES ($1, $2) RETURNING id::text`, name, class).Scan(&f.ID); err != nil {
			if core.PgCode(err) == "23505" {
				return core.Errorf(core.ErrConflict, "a fleet named %q already exists", name)
			}
			return fmt.Errorf("create fleet: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fleet_revisions (fleet_id) VALUES ($1)`, f.ID); err != nil {
			return fmt.Errorf("create revision: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fleet_registrations (fleet_id, credential_hash) VALUES ($1, $2)`, f.ID, hash); err != nil {
			return fmt.Errorf("register credential: %w", err)
		}
		return audit(ctx, tx, a, "fleet.create", f.ID, map[string]any{"name": name, "class": class})
	})
	return f, err
}

// ListFleets lists the registered fleets with the connection and what each reports (all of its releases and pools).
func (s *Service) ListFleets(ctx context.Context, a Admin) ([]Fleet, error) {
	var out []Fleet
	err := s.inTx(ctx, a, func(ctx context.Context, tx pgx.Tx) error {
		out = nil
		rows, err := tx.Query(ctx, `SELECT id::text, name, fleet_class, status FROM fleets ORDER BY name`)
		if err != nil {
			return fmt.Errorf("list fleets: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var f Fleet
			if err := rows.Scan(&f.ID, &f.Name, &f.Class, &f.Status); err != nil {
				return err
			}
			out = append(out, f)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		ids := make([]string, len(out))
		for i, f := range out {
			ids[i] = f.ID
		}
		observed, err := fleetstatus.Read(ctx, tx, ids)
		if err != nil {
			return fmt.Errorf("read the fleets' connection: %w", err)
		}
		for i := range out {
			out[i].Observed = observed[out[i].ID]
		}
		return nil
	})
	return out, err
}

// RotateCredential revokes the fleet's credentials and issues a new one.
func (s *Service) RotateCredential(ctx context.Context, a Admin, fleetID string) (string, error) {
	var token string
	err := s.inTx(ctx, a, func(ctx context.Context, tx pgx.Tx) error {
		if err := mustExist(ctx, tx, fleetID); err != nil {
			return err
		}
		t, hash, err := newToken()
		if err != nil {
			return err
		}
		token = t
		if _, err := tx.Exec(ctx, `UPDATE fleet_registrations SET revoked_at = now() WHERE fleet_id = $1 AND revoked_at IS NULL`, fleetID); err != nil {
			return fmt.Errorf("revoke credentials: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fleet_registrations (fleet_id, credential_hash) VALUES ($1, $2)`, fleetID, hash); err != nil {
			return fmt.Errorf("register credential: %w", err)
		}
		return audit(ctx, tx, a, "fleet.credential.rotate", fleetID, map[string]any{})
	})
	return token, err
}

func mustExist(ctx context.Context, tx pgx.Tx, fleetID string) error {
	if !core.IsUUID(fleetID) {
		return core.Errorf(core.ErrNotFound, "fleet does not exist")
	}
	var one int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM fleets WHERE id = $1`, fleetID).Scan(&one); errors.Is(err, pgx.ErrNoRows) {
		return core.Errorf(core.ErrNotFound, "fleet does not exist")
	} else if err != nil {
		return fmt.Errorf("read fleet: %w", err)
	}
	return nil
}

// GrantAccount lets the fleet serve an account's releases. Granting twice changes nothing.
func (s *Service) GrantAccount(ctx context.Context, a Admin, fleetID, accountID string) error {
	return s.inTx(ctx, a, func(ctx context.Context, tx pgx.Tx) error {
		if err := mustExist(ctx, tx, fleetID); err != nil {
			return err
		}
		if !core.IsUUID(accountID) {
			return core.Errorf(core.ErrInvalid, "%q is not an account id", accountID)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, fleetID, accountID)
		if err != nil {
			if core.IsForeignKeyViolation(err) {
				return core.Errorf(core.ErrInvalid, "the account does not exist")
			}
			return fmt.Errorf("grant account: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		if err := outbox(ctx, tx, "fleet.changed", fleetID); err != nil {
			return fmt.Errorf("append outbox event: %w", err)
		}
		return audit(ctx, tx, a, "fleet.grant", fleetID, map[string]any{"accountId": accountID})
	})
}

// RevokeAccount stops the fleet from serving an account; the fleet unloads what it held.
func (s *Service) RevokeAccount(ctx context.Context, a Admin, fleetID, accountID string) error {
	return s.inTx(ctx, a, func(ctx context.Context, tx pgx.Tx) error {
		if err := mustExist(ctx, tx, fleetID); err != nil {
			return err
		}
		if !core.IsUUID(accountID) {
			return core.Errorf(core.ErrInvalid, "%q is not an account id", accountID)
		}
		tag, err := tx.Exec(ctx, `DELETE FROM fleet_account_grants WHERE fleet_id = $1 AND account_id = $2`, fleetID, accountID)
		if err != nil {
			return fmt.Errorf("revoke account: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		if err := outbox(ctx, tx, "fleet.changed", fleetID); err != nil {
			return fmt.Errorf("append outbox event: %w", err)
		}
		return audit(ctx, tx, a, "fleet.revoke", fleetID, map[string]any{"accountId": accountID})
	})
}

func (p PoolSpec) validate() error {
	if !nameFormat.MatchString(p.Name) || len(p.Name) > 63 {
		return core.Errorf(core.ErrInvalid, "a pool name is 1 to 63 lower-case letters, digits and hyphens")
	}
	// A pool is fetched, replaced and deleted by name, and a name shaped like an id would be read as one (issue #478).
	if err := core.CheckNameIsNoID(p.Name); err != nil {
		return err
	}
	var profile map[string]any
	if err := json.Unmarshal(p.Profile, &profile); err != nil || len(profile) == 0 {
		return core.Errorf(core.ErrInvalid, "a pool needs a profile (a non-empty JSON object)")
	}
	if p.ReplicasMin < 0 || p.ReplicasMax < p.ReplicasMin || p.ReplicasMax > 1000 {
		return core.Errorf(core.ErrInvalid, "replicas must satisfy 0 <= min <= max <= 1000")
	}
	if len(p.Placement) > 0 {
		var placement map[string]any
		if err := json.Unmarshal(p.Placement, &placement); err != nil {
			return core.Errorf(core.ErrInvalid, "placement must be a JSON object")
		}
	}
	return nil
}

// digest is the content address of the pool's infrastructure intent.
func (p PoolSpec) digest() string {
	var profile, placement any
	_ = json.Unmarshal(p.Profile, &profile)
	if len(p.Placement) > 0 {
		_ = json.Unmarshal(p.Placement, &placement)
	}
	body, _ := json.Marshal(map[string]any{"profile": profile, "min": p.ReplicasMin, "max": p.ReplicasMax, "placement": placement})
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// PutRuntimePool creates or changes a pool intent of a fleet. Sending the intent it already has
// changes nothing; any other change is the next generation, and wakes the fleet.
func (s *Service) PutRuntimePool(ctx context.Context, a Admin, fleetID string, spec PoolSpec) (Pool, error) {
	if err := spec.validate(); err != nil {
		return Pool{}, err
	}
	var out Pool
	err := s.inTx(ctx, a, func(ctx context.Context, tx pgx.Tx) error {
		if err := mustExist(ctx, tx, fleetID); err != nil {
			return err
		}
		digest := spec.digest()
		placement := spec.Placement
		if len(placement) == 0 {
			placement = json.RawMessage("{}")
		}
		var existing Pool
		err := tx.QueryRow(ctx, `SELECT id::text, generation, digest, state FROM runtime_pool_intents WHERE fleet_id = $1 AND name = $2 FOR UPDATE`, fleetID, spec.Name).Scan(&existing.ID, &existing.Generation, &existing.Digest, &existing.State)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if err := tx.QueryRow(ctx, `INSERT INTO runtime_pool_intents (fleet_id, name, profile, replicas_min, replicas_max, placement, digest)
				VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id::text`, fleetID, spec.Name, spec.Profile, spec.ReplicasMin, spec.ReplicasMax, placement, digest).Scan(&existing.ID); err != nil {
				return fmt.Errorf("create pool: %w", err)
			}
			existing.Generation = 1
		case err != nil:
			return fmt.Errorf("read pool: %w", err)
		case existing.Digest == digest && existing.State == "ACTIVE":
			out, err = readPool(ctx, tx, fleetID, spec.Name)
			return err
		default:
			existing.Generation++
			if _, err := tx.Exec(ctx, `UPDATE runtime_pool_intents SET profile = $2, replicas_min = $3, replicas_max = $4, placement = $5, digest = $6,
				generation = $7, state = 'ACTIVE', updated_at = now() WHERE id = $1`, existing.ID, spec.Profile, spec.ReplicasMin, spec.ReplicasMax, placement, digest, existing.Generation); err != nil {
				return fmt.Errorf("update pool: %w", err)
			}
		}
		if err := outbox(ctx, tx, "pool.changed", fleetID); err != nil {
			return fmt.Errorf("append outbox event: %w", err)
		}
		if err := audit(ctx, tx, a, "pool.put", fleetID, map[string]any{"pool": spec.Name, "generation": existing.Generation, "digest": digest}); err != nil {
			return err
		}
		out, err = readPool(ctx, tx, fleetID, spec.Name)
		return err
	})
	return out, err
}

// DeleteRuntimePool marks a pool for removal. The fleet removes the infrastructure; no agent
// is touched, and no agent's removal ever reaches a pool.
func (s *Service) DeleteRuntimePool(ctx context.Context, a Admin, fleetID, name string) error {
	return s.inTx(ctx, a, func(ctx context.Context, tx pgx.Tx) error {
		if err := mustExist(ctx, tx, fleetID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE runtime_pool_intents SET state = 'DELETING', generation = generation + 1, updated_at = now()
			WHERE fleet_id = $1 AND name = $2 AND state = 'ACTIVE'`, fleetID, name)
		if err != nil {
			return fmt.Errorf("mark pool for deletion: %w", err)
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runtime_pool_intents WHERE fleet_id = $1 AND name = $2)`, fleetID, name).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return core.Errorf(core.ErrNotFound, "pool %q does not exist", name)
			}
			return nil
		}
		if err := outbox(ctx, tx, "pool.changed", fleetID); err != nil {
			return fmt.Errorf("append outbox event: %w", err)
		}
		return audit(ctx, tx, a, "pool.delete", fleetID, map[string]any{"pool": name})
	})
}

// GetRuntimePool returns a pool intent with its observed status.
func (s *Service) GetRuntimePool(ctx context.Context, a Admin, fleetID, name string) (Pool, error) {
	var out Pool
	err := s.inTx(ctx, a, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = readPool(ctx, tx, fleetID, name)
		return err
	})
	return out, err
}

// ListRuntimePools lists a fleet's pools.
func (s *Service) ListRuntimePools(ctx context.Context, a Admin, fleetID string) ([]Pool, error) {
	var out []Pool
	err := s.inTx(ctx, a, func(ctx context.Context, tx pgx.Tx) error {
		out = nil
		rows, err := tx.Query(ctx, `SELECT name FROM runtime_pool_intents WHERE fleet_id = $1 ORDER BY name`, fleetID)
		if err != nil {
			return fmt.Errorf("list pools: %w", err)
		}
		var names []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return err
			}
			names = append(names, n)
		}
		rows.Close()
		for _, n := range names {
			p, err := readPool(ctx, tx, fleetID, n)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

func readPool(ctx context.Context, tx pgx.Tx, fleetID, name string) (Pool, error) {
	if !core.IsUUID(fleetID) {
		return Pool{}, core.Errorf(core.ErrNotFound, "pool does not exist")
	}
	var p Pool
	err := tx.QueryRow(ctx, `SELECT i.id::text, i.fleet_id::text, i.name, i.generation, i.digest, i.state, i.replicas_min, i.replicas_max, i.profile, i.placement,
			COALESCE(s.observed_generation, 0), COALESCE(s.ready_replicas, 0)
		FROM runtime_pool_intents i LEFT JOIN runtime_pool_status s ON s.pool_id = i.id WHERE i.fleet_id = $1 AND i.name = $2`, fleetID, name).Scan(
		&p.ID, &p.FleetID, &p.Name, &p.Generation, &p.Digest, &p.State, &p.ReplicasMin, &p.ReplicasMax, &p.Profile, &p.Placement, &p.ObservedGeneration, &p.ReadyReplicas)
	if errors.Is(err, pgx.ErrNoRows) {
		return Pool{}, core.Errorf(core.ErrNotFound, "pool %q does not exist", name)
	}
	if err != nil {
		return Pool{}, fmt.Errorf("read pool: %w", err)
	}
	p.InSync = p.ObservedGeneration == p.Generation
	return p, nil
}

// Event is one transition a fleet reported, with the events about the fleet itself that an account never sees.
type Event struct {
	ID               int64
	AccountID        string
	Kind             string
	AgentID          string
	Environment      string
	Generation       int64
	Phase            string
	Digest           string
	CandidateDigest  string
	CandidatePercent int
	Message          string
	CreatedAt        time.Time
}

// ListEvents returns one page of what a fleet reported, newest first, and the cursor of the next page (0 on the last).
// It includes the events about the fleet itself (its pools, its connection), which are for the platform's
// administrators only.
func (s *Service) ListEvents(ctx context.Context, a Admin, fleetID string, limit int, before int64) ([]Event, int64, error) {
	if !core.IsUUID(fleetID) {
		return nil, 0, core.Errorf(core.ErrNotFound, "fleet does not exist")
	}
	size, err := fleetevents.PageSize(limit, before)
	if err != nil {
		return nil, 0, err //nolint:wrapcheck // the service's own vocabulary error
	}
	var out []Event
	var next int64
	err = s.inTx(ctx, a, func(ctx context.Context, tx pgx.Tx) error {
		out, next = nil, 0
		rows, err := tx.Query(ctx, `SELECT id, COALESCE(account_id::text, ''), kind, COALESCE(agent_id::text, ''), COALESCE(environment, ''), COALESCE(generation, 0), phase, digest,
				candidate_digest, candidate_percent, message, created_at
			FROM fleet_events WHERE fleet_id = $1 AND ($2 = 0 OR id < $2) ORDER BY id DESC LIMIT $3`, fleetID, before, size+1)
		if err != nil {
			return fmt.Errorf("list the fleet's events: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var e Event
			if err := rows.Scan(&e.ID, &e.AccountID, &e.Kind, &e.AgentID, &e.Environment, &e.Generation, &e.Phase, &e.Digest, &e.CandidateDigest, &e.CandidatePercent, &e.Message, &e.CreatedAt); err != nil {
				return err
			}
			out = append(out, e)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(out) > size {
			out = out[:size]
			next = out[size-1].ID
		}
		return nil
	})
	return out, next, err
}
