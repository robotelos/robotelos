// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package releasestore is public so that the fleet agent, a separate module, can use it. It is the data plane's side of release distribution (ADR 0013). A Writer
// stores compiled releases and moves the active pointer in the data database, as the fleet
// agent's runtime adapter. A Reader admits a run: it reads the active pointer and the compiled
// release from the data database and from nowhere else, so a run starts, resumes and replays
// without the control database. Neither side knows a control plane table.
package releasestore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/fleet"
)

var (
	// ErrNotActive means nothing, or only a revoked release, serves the agent in the environment.
	ErrNotActive = errors.New("no active release")
	// ErrDigestConflict means a release id is already stored with another digest. It is an alert:
	// a release is immutable and its id names one digest for ever.
	ErrDigestConflict = errors.New("a release with this id is stored with another digest")
	// ErrDigestMismatch means the stored text does not hash to its digest.
	ErrDigestMismatch = errors.New("the stored release does not match its digest")
	// ErrSuperseded means the pointer already holds a newer generation, or the same generation with
	// another release: what was asked for is not what serves. A caller must not report it as applied.
	ErrSuperseded = errors.New("the active pointer holds another release")
)

var environments = map[string]bool{"dev": true, "stg": true, "prod": true}

// Writer activates releases in the data database. It implements fleet.Runtime, so the fleet agent
// uses it in place of a directory. Connect it as robotelos_release_writer.
type Writer struct{ pool *pgxpool.Pool }

var (
	_ fleet.CandidateRuntime = (*Writer)(nil)
	_ fleet.RevisionMarks    = (*Writer)(nil)
)

// ServesCandidates marks the Writer as a runtime that serves a candidate next to the stable release.
func (w *Writer) ServesCandidates() {}

// NewWriter returns a Writer over a pool connected as the release writer role.
func NewWriter(pool *pgxpool.Pool) (*Writer, error) {
	if pool == nil {
		return nil, errors.New("a data database pool is required")
	}
	return &Writer{pool: pool}, nil
}

// key is the parsed form of "account/agent/environment".
type key struct {
	account, agent uuid.UUID
	env            string
}

func parseKey(s string) (key, error) {
	parts := strings.Split(s, "/")
	if len(parts) != 3 {
		return key{}, fmt.Errorf("invalid release key %q", s)
	}
	account, err1 := uuid.Parse(parts[0])
	agent, err2 := uuid.Parse(parts[1])
	if err1 != nil || err2 != nil || !environments[parts[2]] {
		return key{}, fmt.Errorf("invalid release key %q", s)
	}
	return key{account, agent, parts[2]}, nil
}

// Candidate is a second release that serves a share of the conversations of an agent in an
// environment, next to the stable one. The data plane chooses between them when a conversation
// starts.
type Candidate struct {
	ReleaseID     string
	Digest        string
	SchemaVersion int
	// Artifact is the exact canonical text the digest covers.
	Artifact string
	// Percent is the share of matching conversations that get the candidate, 0 to 100.
	Percent int
	// Match is a label selector over what the server knows about a conversation; empty matches all.
	Match string
}

// MaxMatchBytes is the longest match a candidate may carry.
const MaxMatchBytes = 2048

func (c Candidate) validate() (uuid.UUID, error) {
	id, err := uuid.Parse(c.ReleaseID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("invalid candidate release id %q", c.ReleaseID)
	}
	if c.Percent < 0 || c.Percent > 100 {
		return uuid.Nil, fmt.Errorf("a candidate share is 0 to 100 percent, not %d", c.Percent)
	}
	if len(c.Match) > MaxMatchBytes || !utf8.ValidString(c.Match) || strings.ContainsRune(c.Match, 0) {
		return uuid.Nil, errors.New("the candidate match is not valid text of at most 2048 bytes")
	}
	if c.SchemaVersion < 1 {
		return uuid.Nil, fmt.Errorf("invalid candidate schema version %d", c.SchemaVersion)
	}
	if err := fleet.VerifyDigest([]byte(c.Artifact), c.Digest); err != nil {
		return uuid.Nil, err //nolint:wrapcheck // the fleet package's own sentinel
	}
	return id, nil
}

// Load stores the release and points the agent's environment at it, in one transaction. The
// digest is verified first, and the database verifies it again. Loading a release that is
// already stored is harmless; so is an older generation than the pointer holds, which a
// reordered message from the distributor may carry: the pointer only moves forward. A pointer
// loaded this way has no candidate unless the item carries one.
func (w *Writer) Load(ctx context.Context, it fleet.Item) error {
	var candidate *Candidate
	if c := it.Candidate; c != nil {
		candidate = &Candidate{ReleaseID: c.ReleaseID, Digest: c.Digest, SchemaVersion: c.SchemaVersion, Artifact: c.Artifact, Percent: c.Percent, Match: c.Match}
	}
	return w.Activate(ctx, it, candidate)
}

// Activate is Load with an optional candidate. The stable release, the candidate and the pointer
// are written in one transaction, so a refused candidate leaves nothing behind, and at a higher
// generation the pair replaces the previous pair, or clears it when there is no candidate.
func (w *Writer) Activate(ctx context.Context, it fleet.Item, candidate *Candidate) error {
	k, err := parseKey(it.Key())
	if err != nil {
		return err
	}
	release, err := uuid.Parse(it.ReleaseID)
	if err != nil {
		return fmt.Errorf("invalid release id %q", it.ReleaseID)
	}
	if err := fleet.VerifyDigest([]byte(it.Artifact), it.Digest); err != nil {
		return err //nolint:wrapcheck // the fleet package's own sentinel
	}
	if it.Generation < 1 {
		return fmt.Errorf("invalid generation %d", it.Generation)
	}
	var epoch any // NULL for a delivery from an agent that predates epochs
	if it.ControlEpoch != "" {
		e, err := uuid.Parse(it.ControlEpoch)
		if err != nil {
			return fmt.Errorf("invalid control epoch %q", it.ControlEpoch)
		}
		epoch = e
	}
	var candidateID uuid.UUID
	if candidate != nil {
		if candidateID, err = candidate.validate(); err != nil {
			return err
		}
		if candidateID == release {
			return errors.New("the candidate is the stable release")
		}
	}
	err = pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		if err := store(ctx, tx, k, release, it.Digest, it.SchemaVersion, it.Artifact); err != nil {
			return err
		}
		var cID, cDigest, cMatch any
		var cPercent any
		if candidate != nil {
			if err := store(ctx, tx, k, candidateID, candidate.Digest, candidate.SchemaVersion, candidate.Artifact); err != nil {
				return err
			}
			cID, cDigest, cPercent, cMatch = candidateID, candidate.Digest, candidate.Percent, candidate.Match
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
			                             candidate_release_id, candidate_digest, candidate_percent, candidate_match, control_epoch, allowed_subject)
			VALUES ($1, $2, $3, $4, $5, $6, 'ACTIVE', $7, $8, $9, $10, $11, $12)
			ON CONFLICT (account_id, agent_id, environment) DO UPDATE
			   SET release_id = EXCLUDED.release_id, digest = EXCLUDED.digest, generation = EXCLUDED.generation, state = 'ACTIVE',
			       allowed_subject = EXCLUDED.allowed_subject,
			       candidate_release_id = EXCLUDED.candidate_release_id, candidate_digest = EXCLUDED.candidate_digest,
			       candidate_percent = EXCLUDED.candidate_percent, candidate_match = EXCLUDED.candidate_match,
			       control_epoch = COALESCE(EXCLUDED.control_epoch, serving_releases.control_epoch)
			 WHERE serving_releases.generation < EXCLUDED.generation
			    OR (EXCLUDED.control_epoch IS NOT NULL AND EXCLUDED.control_epoch IS DISTINCT FROM serving_releases.control_epoch)`,
			k.account, k.agent, k.env, release, it.Digest, it.Generation, cID, cDigest, cPercent, cMatch, epoch, it.AllowedSubject)
		if err != nil {
			return fmt.Errorf("move the active pointer: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
		// The pointer did not move. That is harmless only if it already holds exactly this release at this
		// generation (a repeated delivery); anything else means another release serves.
		var heldGeneration int64
		var heldRelease uuid.UUID
		var heldDigest, heldState string
		if err := tx.QueryRow(ctx, `SELECT generation, release_id, digest, state FROM serving_releases
			WHERE account_id = $1 AND agent_id = $2 AND environment = $3`, k.account, k.agent, k.env).Scan(&heldGeneration, &heldRelease, &heldDigest, &heldState); err != nil {
			return fmt.Errorf("read the active pointer: %w", err)
		}
		if heldGeneration == it.Generation && heldRelease == release && heldDigest == it.Digest && heldState == "ACTIVE" {
			return nil
		}
		return fmt.Errorf("%w: it holds generation %d (%s), not %d", ErrSuperseded, heldGeneration, heldState, it.Generation)
	})
	if err != nil {
		return fmt.Errorf("activate release %s: %w", it.ReleaseID, err)
	}
	return nil
}

// store adds a compiled release, harmlessly if it is already there, and checks that the id still
// names the digest it was stored with.
func store(ctx context.Context, tx pgx.Tx, k key, release uuid.UUID, digest string, schemaVersion int, artifact string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO compiled_releases (account_id, release_id, digest, schema_version, artifact, agent_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (account_id, release_id) DO NOTHING`,
		k.account, release, digest, schemaVersion, artifact, k.agent); err != nil {
		return fmt.Errorf("store the compiled release: %w", err)
	}
	var stored string
	if err := tx.QueryRow(ctx, `SELECT digest FROM compiled_releases WHERE account_id = $1 AND release_id = $2`, k.account, release).Scan(&stored); err != nil {
		return fmt.Errorf("read the stored release: %w", err)
	}
	if stored != digest {
		return fmt.Errorf("%w: release %s holds %s, not %s", ErrDigestConflict, release, stored, digest)
	}
	return nil
}

// Probe checks that the key has an active release, and a candidate if it has one, whose stored text still hashes to its digest.
func (w *Writer) Probe(ctx context.Context, keyText string) error {
	k, err := parseKey(keyText)
	if err != nil {
		return err
	}
	a, err := readSplit(ctx, w.pool, k, false)
	if err != nil {
		return err
	}
	if err := verify(a.Stable); err != nil {
		return err
	}
	if a.Candidate != nil {
		return verify(a.Candidate.Release)
	}
	return nil
}

// Unload revokes the pointer of the key at the generation it holds, and with it the candidate. The release stays stored, so
// a run that pinned it can still be replayed. Unloading what is not active is harmless.
func (w *Writer) Unload(ctx context.Context, keyText string) error {
	k, err := parseKey(keyText)
	if err != nil {
		return err
	}
	if _, err := w.pool.Exec(ctx, `UPDATE serving_releases SET state = 'REVOKED',
			candidate_release_id = NULL, candidate_digest = NULL, candidate_percent = NULL, candidate_match = NULL
		WHERE account_id = $1 AND agent_id = $2 AND environment = $3 AND state = 'ACTIVE'`, k.account, k.agent, k.env); err != nil {
		return fmt.Errorf("revoke the active pointer: %w", err)
	}
	return nil
}

// HasMark says whether a revision was stored for the agent and environment of the key: the database marks the first
// usable revision once and never removes the mark (effective_revision_marks, ADR 0049). The fleet agent reads it on every
// apply of an item without a revision and refuses that item when a mark exists.
func (w *Writer) HasMark(ctx context.Context, keyText string) (bool, error) {
	k, err := parseKey(keyText)
	if err != nil {
		return false, err
	}
	var marked bool
	if err := w.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM effective_revision_marks
		WHERE account_id = $1 AND agent_id = $2 AND environment = $3)`, k.account, k.agent, k.env).Scan(&marked); err != nil {
		return false, fmt.Errorf("read the revision mark: %w", err)
	}
	return marked, nil
}

// Release is what admission hands to the engine: the active release of one agent in one environment.
type Release struct {
	AccountID     string
	AgentID       string
	Environment   string
	ReleaseID     string
	Digest        string
	Generation    int64
	SchemaVersion int
	// Artifact is the exact canonical text the digest covers.
	Artifact string
	// AllowedSubject is the only subject a call may come from; empty for a release any caller may run.
	AllowedSubject string
}

// Reader admits runs from the data database. Connect it as robotelos_app (one account at a time,
// by row level security) or robotelos_engine.
type Reader struct{ pool *pgxpool.Pool }

// NewReader returns a Reader over a pool connected to the data database.
func NewReader(pool *pgxpool.Pool) (*Reader, error) {
	if pool == nil {
		return nil, errors.New("a data database pool is required")
	}
	return &Reader{pool: pool}, nil
}

// Admit returns the release that serves the agent in the environment. It reads only the data
// database. A pointer that is revoked or missing is ErrNotActive; stored text that does not
// match its digest is ErrDigestMismatch and is never handed out.
func (r *Reader) Admit(ctx context.Context, accountID, agentID, environment string) (Release, error) {
	k, err := parseKey(accountID + "/" + agentID + "/" + environment)
	if err != nil {
		return Release{}, err
	}
	rel, err := read(ctx, r.pool, k, true)
	if err != nil {
		return Release{}, err
	}
	if err := verify(rel); err != nil {
		return Release{}, err
	}
	return rel, nil
}

// Active is what serves an agent in an environment: the stable release and, when one is set, a
// candidate. Both come from one row of one transaction, so they always belong together.
type Active struct {
	Stable    Release
	Candidate *CandidateRelease
	// CandidateError says why a candidate that exists was not handed out: its stored text does not match
	// its digest. The stable release serves alone then; the caller should log it and carry on.
	CandidateError error
}

// CandidateRelease is the candidate of an Active: a release with its share and match.
type CandidateRelease struct {
	Release
	Percent int
	Match   string
}

// AdmitSplit is Admit with the candidate. It reads only the data database, and verifies both
// releases against their digests before handing them out.
func (r *Reader) AdmitSplit(ctx context.Context, accountID, agentID, environment string) (Active, error) {
	k, err := parseKey(accountID + "/" + agentID + "/" + environment)
	if err != nil {
		return Active{}, err
	}
	out, err := readSplit(ctx, r.pool, k, true)
	if err != nil {
		return Active{}, err
	}
	if err := verify(out.Stable); err != nil {
		return Active{}, err
	}
	if out.Candidate != nil {
		if err := verify(out.Candidate.Release); err != nil {
			// A candidate that does not verify never takes the stable release down with it.
			out.Candidate, out.CandidateError = nil, err
		}
	}
	return out, nil
}

func verify(r Release) error {
	if fleet.VerifyDigest([]byte(r.Artifact), r.Digest) != nil {
		return fmt.Errorf("%w: release %s", ErrDigestMismatch, r.ReleaseID)
	}
	return nil
}

// read loads the active release of a key. With bound set, the transaction is bound to the
// key's account for row level security, as admission is.
func read(ctx context.Context, pool *pgxpool.Pool, k key, bound bool) (Release, error) {
	a, err := readSplit(ctx, pool, k, bound)
	return a.Stable, err
}

// readSplit loads the stable release and the candidate of a key in one statement of one
// transaction. With bound set, the transaction is bound to the key's account for row level
// security, as admission is.
func readSplit(ctx context.Context, pool *pgxpool.Pool, k key, bound bool) (Active, error) {
	var out Active
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if bound {
			if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, k.account.String()); err != nil {
				return fmt.Errorf("bind the account: %w", err)
			}
		}
		var state string
		var cID, cDigest, cMatch, cArtifact *string
		var cPercent, cSchema *int
		err := tx.QueryRow(ctx, `
			SELECT a.release_id::text, a.digest, a.generation, a.state, r.schema_version, r.artifact, a.allowed_subject,
			       a.candidate_release_id::text, a.candidate_digest, a.candidate_percent::int, a.candidate_match, c.schema_version, c.artifact
			  FROM serving_releases a
			  JOIN compiled_releases r ON r.account_id = a.account_id AND r.release_id = a.release_id AND r.digest = a.digest
			  LEFT JOIN compiled_releases c ON c.account_id = a.account_id AND c.release_id = a.candidate_release_id AND c.digest = a.candidate_digest
			 WHERE a.account_id = $1 AND a.agent_id = $2 AND a.environment = $3`, k.account, k.agent, k.env).
			Scan(&out.Stable.ReleaseID, &out.Stable.Digest, &out.Stable.Generation, &state, &out.Stable.SchemaVersion, &out.Stable.Artifact, &out.Stable.AllowedSubject,
				&cID, &cDigest, &cPercent, &cMatch, &cSchema, &cArtifact)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotActive
		}
		if err != nil {
			return fmt.Errorf("read the active release: %w", err)
		}
		if state != "ACTIVE" {
			return fmt.Errorf("%w: revoked at generation %d", ErrNotActive, out.Stable.Generation)
		}
		out.Stable.AccountID, out.Stable.AgentID, out.Stable.Environment = k.account.String(), k.agent.String(), k.env
		if cID != nil {
			if cDigest == nil || cPercent == nil || cMatch == nil || cSchema == nil || cArtifact == nil {
				return fmt.Errorf("the candidate %s of the pointer is not a stored release", *cID)
			}
			out.Candidate = &CandidateRelease{Percent: *cPercent, Match: *cMatch}
			out.Candidate.AccountID, out.Candidate.AgentID, out.Candidate.Environment = out.Stable.AccountID, out.Stable.AgentID, k.env
			out.Candidate.ReleaseID, out.Candidate.Digest, out.Candidate.Generation = *cID, *cDigest, out.Stable.Generation
			out.Candidate.SchemaVersion, out.Candidate.Artifact = *cSchema, *cArtifact
		}
		return nil
	})
	return out, err //nolint:wrapcheck // errors are wrapped where they arise
}
