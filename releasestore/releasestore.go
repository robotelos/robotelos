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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	// ErrRevisionRequired means a revision was stored for the agent and environment (a mark exists, ADR 0049) and the
	// item carries none. Nothing was written: the release that served keeps serving.
	ErrRevisionRequired = errors.New("a revision was stored for this agent and environment; an item without one is refused")
	// ErrRevisionMismatch means a revision the item carries is not the hash of its document: the item names connections
	// other than the ones it was computed for.
	ErrRevisionMismatch = errors.New("the effective revision does not match the release and its connections")
	// ErrRevisionNotStored means the pointer does not hold the item's revisions, stamped with its generation and control
	// epoch, after the activation; for example the item has no control epoch. Nothing was written. A caller must not
	// report the revision as stored.
	ErrRevisionNotStored = errors.New("the active pointer does not hold the item's effective revisions")
	// ErrRevisionDocument means a stored revision document does not hash to its revision, is missing, or names another
	// account, agent, environment or release digest than the pointer it belongs to.
	ErrRevisionDocument = errors.New("the stored revision document does not hold")
)

var environments = map[string]bool{"dev": true, "stg": true, "prod": true}

// Writer activates releases in the data database. It implements fleet.Runtime, so the fleet agent
// uses it in place of a directory. Connect it as robotelos_release_writer.
type Writer struct{ pool *pgxpool.Pool }

var (
	_ fleet.CandidateRuntime = (*Writer)(nil)
	_ fleet.RevisionRuntime  = (*Writer)(nil)
	_ fleet.RevisionMarks    = (*Writer)(nil)
)

// ServesCandidates marks the Writer as a runtime that serves a candidate next to the stable release.
func (w *Writer) ServesCandidates() {}

// StoresEffectiveRevisions marks the Writer as a runtime that stores the effective revisions of what it activates: an
// Activate that returns nil for an item with revisions has stored them with the pointer (ADR 0049).
func (w *Writer) StoresEffectiveRevisions() {}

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
	// Connections and EffectiveRevision are the candidate slot's (see fleet.Candidate); the revision is set exactly when
	// the stable release carries one.
	Connections       []fleet.Connection
	EffectiveRevision string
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
		candidate = &Candidate{
			ReleaseID: c.ReleaseID, Digest: c.Digest, SchemaVersion: c.SchemaVersion, Artifact: c.Artifact, Percent: c.Percent, Match: c.Match,
			Connections: c.Connections, EffectiveRevision: c.EffectiveRevision,
		}
	}
	return w.Activate(ctx, it, candidate)
}

// revisionDoc is a revision with the canonical document it hashes.
type revisionDoc struct {
	revision string
	document string
}

// slotRevisions recomputes the documents of the revisions an item carries and checks that each hashes to the revision
// the item names. An item without a stable revision has none, and then its candidate may carry none either; with a
// stable revision, a candidate must carry its own.
func slotRevisions(it fleet.Item, candidate *Candidate) (stable, cand *revisionDoc, err error) {
	if it.EffectiveRevision == "" {
		if candidate != nil && candidate.EffectiveRevision != "" {
			return nil, nil, fmt.Errorf("%w: the candidate carries a revision without a stable one", ErrRevisionMismatch)
		}
		return nil, nil, nil
	}
	if stable, err = documentFor(it, it.Digest, it.Connections, it.EffectiveRevision); err != nil {
		return nil, nil, err
	}
	if candidate != nil {
		if candidate.EffectiveRevision == "" {
			return nil, nil, fmt.Errorf("%w: the candidate carries no revision next to a stable one", ErrRevisionMismatch)
		}
		if cand, err = documentFor(it, candidate.Digest, candidate.Connections, candidate.EffectiveRevision); err != nil {
			return nil, nil, err
		}
	}
	return stable, cand, nil
}

func documentFor(it fleet.Item, digest string, connections []fleet.Connection, revision string) (*revisionDoc, error) {
	doc, err := fleet.RevisionDocument(fleet.RevisionInput{
		AccountID: it.AccountID, AgentID: it.AgentID, Environment: it.Environment, ReleaseDigest: digest, Connections: connections,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRevisionMismatch, err)
	}
	if hashOf(doc) != revision {
		return nil, fmt.Errorf("%w: %s", ErrRevisionMismatch, revision)
	}
	return &revisionDoc{revision: revision, document: string(doc)}, nil
}

func hashOf(doc []byte) string {
	sum := sha256.Sum256(doc)
	return "sha256:" + hex.EncodeToString(sum[:])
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
	stableRev, candidateRev, err := slotRevisions(it, candidate)
	if err != nil {
		return err
	}
	a := activation{k: k, release: release, it: it, candidate: candidate, candidateID: candidateID, epoch: epoch, stable: stableRev, cand: candidateRev}
	if err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error { return a.run(ctx, tx) }); err != nil {
		return fmt.Errorf("activate release %s: %w", it.ReleaseID, err)
	}
	return nil
}

// activation is one Activate inside its transaction.
type activation struct {
	k           key
	release     uuid.UUID
	it          fleet.Item
	candidate   *Candidate
	candidateID uuid.UUID
	epoch       any // a uuid.UUID, or nil without a control epoch
	stable      *revisionDoc
	cand        *revisionDoc
}

// run stores the releases and the revision documents, moves the pointer, and then checks inside the same transaction
// what a concurrent writer could otherwise slip past: for an item without a revision, the mark (read after the pointer
// write, which waits for a concurrent first activation of the same key to commit); for an item with one, that the
// pointer holds exactly its revisions, stamped with its generation and epoch.
func (a activation) run(ctx context.Context, tx pgx.Tx) error {
	if err := store(ctx, tx, a.k, a.release, a.it.Digest, a.it.SchemaVersion, a.it.Artifact); err != nil {
		return err
	}
	var cID, cDigest, cMatch, cPercent any
	if a.candidate != nil {
		if err := store(ctx, tx, a.k, a.candidateID, a.candidate.Digest, a.candidate.SchemaVersion, a.candidate.Artifact); err != nil {
			return err
		}
		cID, cDigest, cPercent, cMatch = a.candidateID, a.candidate.Digest, a.candidate.Percent, a.candidate.Match
	}
	// The revisions and their stamp are written together, and only with an epoch: a pointer without one carries no stamp
	// (the guard of the migration), and the post-condition below then refuses the item. Without a revision they are
	// written NULL, so an earlier pointer's revision never survives a move.
	var rev, candRev, revGeneration, revEpoch any
	for _, d := range []*revisionDoc{a.stable, a.cand} {
		if d == nil {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO effective_revisions (account_id, revision, document) VALUES ($1, $2, $3)
			ON CONFLICT (account_id, revision) DO NOTHING`, a.k.account, d.revision, d.document); err != nil {
			return fmt.Errorf("store the revision document: %w", err)
		}
	}
	if a.stable != nil && a.epoch != nil {
		rev, revGeneration, revEpoch = a.stable.revision, a.it.Generation, a.epoch
		if a.cand != nil {
			candRev = a.cand.revision
		}
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO serving_releases (account_id, agent_id, environment, release_id, digest, generation, state,
		                             candidate_release_id, candidate_digest, candidate_percent, candidate_match, control_epoch, allowed_subject,
		                             effective_revision, candidate_effective_revision, revision_generation, revision_epoch)
		VALUES ($1, $2, $3, $4, $5, $6, 'ACTIVE', $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		ON CONFLICT (account_id, agent_id, environment) DO UPDATE
		   SET release_id = EXCLUDED.release_id, digest = EXCLUDED.digest, generation = EXCLUDED.generation, state = 'ACTIVE',
		       allowed_subject = EXCLUDED.allowed_subject,
		       candidate_release_id = EXCLUDED.candidate_release_id, candidate_digest = EXCLUDED.candidate_digest,
		       candidate_percent = EXCLUDED.candidate_percent, candidate_match = EXCLUDED.candidate_match,
		       control_epoch = COALESCE(EXCLUDED.control_epoch, serving_releases.control_epoch),
		       effective_revision = EXCLUDED.effective_revision, candidate_effective_revision = EXCLUDED.candidate_effective_revision,
		       revision_generation = EXCLUDED.revision_generation, revision_epoch = EXCLUDED.revision_epoch
		 WHERE serving_releases.generation < EXCLUDED.generation
		    OR (EXCLUDED.control_epoch IS NOT NULL AND EXCLUDED.control_epoch IS DISTINCT FROM serving_releases.control_epoch)`,
		a.k.account, a.k.agent, a.k.env, a.release, a.it.Digest, a.it.Generation, cID, cDigest, cPercent, cMatch, a.epoch, a.it.AllowedPrincipal,
		rev, candRev, revGeneration, revEpoch)
	if err != nil {
		return fmt.Errorf("move the active pointer: %w", err)
	}
	if tag.RowsAffected() != 1 {
		if err := a.unmoved(ctx, tx); err != nil {
			return err
		}
	}
	if a.stable == nil {
		// Read after the pointer write, never before: a concurrent first activation of this key holds the row (or its
		// key) until it commits, so its mark is visible here (ADR 0049, owner decision 2).
		marked, err := hasMark(ctx, tx, a.k)
		if err != nil {
			return err
		}
		if marked {
			return ErrRevisionRequired
		}
		return nil
	}
	return a.holdsRevisions(ctx, tx)
}

// held is the pointer row as it stands.
type held struct {
	generation                                       int64
	release                                          uuid.UUID
	digest, state                                    string
	candidateID                                      *uuid.UUID
	candidateDigest, candidateMatch                  *string
	candidatePercent                                 *int
	controlEpoch, revision, candidateRevision, revEp *string
	revGeneration                                    *int64
}

func readHeld(ctx context.Context, tx pgx.Tx, k key) (held, error) {
	var h held
	if err := tx.QueryRow(ctx, `SELECT generation, release_id, digest, state, candidate_release_id, candidate_digest, candidate_percent::int, candidate_match,
			control_epoch::text, effective_revision, candidate_effective_revision, revision_generation, revision_epoch::text
		FROM serving_releases WHERE account_id = $1 AND agent_id = $2 AND environment = $3`, k.account, k.agent, k.env).
		Scan(&h.generation, &h.release, &h.digest, &h.state, &h.candidateID, &h.candidateDigest, &h.candidatePercent, &h.candidateMatch,
			&h.controlEpoch, &h.revision, &h.candidateRevision, &h.revGeneration, &h.revEp); err != nil {
		return held{}, fmt.Errorf("read the active pointer: %w", err)
	}
	return h, nil
}

// usable says whether the pointer's revisions belong to the position it holds.
func (h held) usable() bool {
	return h.revision != nil && h.controlEpoch != nil && h.revGeneration != nil && h.revEp != nil &&
		*h.revGeneration == h.generation && *h.revEp == *h.controlEpoch
}

// unmoved handles a pointer the upsert did not move. That is harmless only if it already holds exactly this release at
// this generation (a repeated delivery); anything else means another release serves. An item with revisions also needs
// the same candidate; a pointer without usable revisions is then filled once, and one with other revisions is another
// position.
func (a activation) unmoved(ctx context.Context, tx pgx.Tx) error {
	h, err := readHeld(ctx, tx, a.k)
	if err != nil {
		return err
	}
	if h.generation != a.it.Generation || h.release != a.release || h.digest != a.it.Digest || h.state != "ACTIVE" {
		return fmt.Errorf("%w: it holds generation %d (%s), not %d", ErrSuperseded, h.generation, h.state, a.it.Generation)
	}
	if a.stable == nil {
		return nil
	}
	if !a.sameCandidate(h) {
		return fmt.Errorf("%w: it holds another candidate at generation %d", ErrSuperseded, h.generation)
	}
	if h.usable() {
		if *h.revision != a.stable.revision || str(h.candidateRevision) != a.candRevision() {
			return fmt.Errorf("%w: it holds other revisions at generation %d", ErrSuperseded, h.generation)
		}
		return nil
	}
	if a.epoch == nil {
		return nil // nothing can be stamped; the post-condition refuses the item
	}
	var candRev any
	if a.cand != nil {
		candRev = a.cand.revision
	}
	if _, err := tx.Exec(ctx, `UPDATE serving_releases
		   SET effective_revision = $4, candidate_effective_revision = $5, revision_generation = generation, revision_epoch = control_epoch
		 WHERE account_id = $1 AND agent_id = $2 AND environment = $3 AND generation = $6 AND control_epoch = $7`,
		a.k.account, a.k.agent, a.k.env, a.stable.revision, candRev, a.it.Generation, a.epoch); err != nil {
		return fmt.Errorf("fill the revisions of the active pointer: %w", err)
	}
	return nil
}

func (a activation) sameCandidate(h held) bool {
	if a.candidate == nil {
		return h.candidateID == nil
	}
	return h.candidateID != nil && *h.candidateID == a.candidateID && str(h.candidateDigest) == a.candidate.Digest &&
		h.candidatePercent != nil && *h.candidatePercent == a.candidate.Percent && str(h.candidateMatch) == a.candidate.Match
}

func (a activation) candRevision() string {
	if a.cand == nil {
		return ""
	}
	return a.cand.revision
}

// holdsRevisions is the post-condition of an item with revisions: the pointer holds exactly its stable and candidate
// revisions, stamped with its generation and control epoch. Anything else is an error, never a silent success, so the
// fleet never reports a revision that was not stored.
func (a activation) holdsRevisions(ctx context.Context, tx pgx.Tx) error {
	h, err := readHeld(ctx, tx, a.k)
	if err != nil {
		return err
	}
	switch {
	case h.controlEpoch == nil || a.epoch == nil || *h.controlEpoch != a.epoch.(uuid.UUID).String():
		return fmt.Errorf("%w: the pointer has no control epoch of the item", ErrRevisionNotStored)
	case h.generation != a.it.Generation || !h.usable() || *h.revision != a.stable.revision:
		return fmt.Errorf("%w: the pointer holds no usable stable revision of generation %d", ErrRevisionNotStored, a.it.Generation)
	case !a.sameCandidate(h) || str(h.candidateRevision) != a.candRevision():
		return fmt.Errorf("%w: the pointer holds another candidate revision", ErrRevisionNotStored)
	}
	return nil
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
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

// Probe checks that the key has an active release, and a candidate if it has one, whose stored text still hashes to its
// digest. A pointer that carries a revision must carry a usable one (stamped with the position it holds) whose stored
// documents hash to it and name the pointer's account, agent, environment and digests.
func (w *Writer) Probe(ctx context.Context, keyText string) error {
	k, err := parseKey(keyText)
	if err != nil {
		return err
	}
	a, carries, err := readSplit(ctx, w.pool, k, false)
	if err != nil {
		return err
	}
	if err := verify(a.Stable); err != nil {
		return err
	}
	if a.Candidate != nil {
		if err := verify(a.Candidate.Release); err != nil {
			return err
		}
	}
	if carries && a.Stable.EffectiveRevision == "" {
		return fmt.Errorf("%w: the pointer carries a revision that is not usable at generation %d", ErrRevisionDocument, a.Stable.Generation)
	}
	return a.RevisionError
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
	return hasMark(ctx, w.pool, k)
}

// rowQuerier is a pool or a transaction.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func hasMark(ctx context.Context, q rowQuerier, k key) (bool, error) {
	var marked bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM effective_revision_marks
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
	// AllowedPrincipal is the only principal a call may come from; empty for a release any caller may run.
	AllowedPrincipal string
	// EffectiveRevision is the revision of the release with its connections (ADR 0049); empty when the pointer carries
	// none that is usable for the position it holds, or when its stored document does not hold (see Active.RevisionError).
	EffectiveRevision string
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
	// RevisionError says why a revision the pointer carries for the position it holds was not handed out: its stored
	// document is missing, does not hash to it, or names another account, agent, environment or release. That slot's
	// EffectiveRevision is then empty and the releases still serve; the caller should log it and carry on (ADR 0049).
	RevisionError error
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
	out, _, err := readSplit(ctx, r.pool, k, true)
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
	a, _, err := readSplit(ctx, pool, k, bound)
	return a.Stable, err
}

// readSplit loads the stable release and the candidate of a key in one statement of one
// transaction. With bound set, the transaction is bound to the key's account for row level
// security, as admission is.
//
// carries says whether the pointer carries a stable revision at all, usable or not.
func readSplit(ctx context.Context, pool *pgxpool.Pool, k key, bound bool) (Active, bool, error) {
	var out Active
	var carries bool
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if bound {
			if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, k.account.String()); err != nil {
				return fmt.Errorf("bind the account: %w", err)
			}
		}
		var state string
		var cID, cDigest, cMatch, cArtifact *string
		var cPercent, cSchema *int
		var h held
		var doc, cDoc *string
		err := tx.QueryRow(ctx, `
			SELECT a.release_id::text, a.digest, a.generation, a.state, r.schema_version, r.artifact, a.allowed_subject,
			       a.candidate_release_id::text, a.candidate_digest, a.candidate_percent::int, a.candidate_match, c.schema_version, c.artifact,
			       a.control_epoch::text, a.effective_revision, a.candidate_effective_revision, a.revision_generation, a.revision_epoch::text,
			       er.document, ec.document
			  FROM serving_releases a
			  JOIN compiled_releases r ON r.account_id = a.account_id AND r.release_id = a.release_id AND r.digest = a.digest
			  LEFT JOIN compiled_releases c ON c.account_id = a.account_id AND c.release_id = a.candidate_release_id AND c.digest = a.candidate_digest
			  LEFT JOIN effective_revisions er ON er.account_id = a.account_id AND er.revision = a.effective_revision
			  LEFT JOIN effective_revisions ec ON ec.account_id = a.account_id AND ec.revision = a.candidate_effective_revision
			 WHERE a.account_id = $1 AND a.agent_id = $2 AND a.environment = $3`, k.account, k.agent, k.env).
			Scan(&out.Stable.ReleaseID, &out.Stable.Digest, &out.Stable.Generation, &state, &out.Stable.SchemaVersion, &out.Stable.Artifact, &out.Stable.AllowedPrincipal,
				&cID, &cDigest, &cPercent, &cMatch, &cSchema, &cArtifact,
				&h.controlEpoch, &h.revision, &h.candidateRevision, &h.revGeneration, &h.revEp, &doc, &cDoc)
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
		h.generation = out.Stable.Generation
		carries = h.revision != nil
		out.setRevisions(h, doc, cDoc)
		return nil
	})
	return out, carries, err //nolint:wrapcheck // errors are wrapped where they arise
}

// setRevisions hands out the revision of each slot only while its stamp names the position the pointer holds and its
// stored document hashes to it and names this pointer. A stale stamp gives no revision and no error: an older writer
// moved the pointer. A document that does not hold gives no revision and a RevisionError; the releases still serve.
func (out *Active) setRevisions(h held, doc, cDoc *string) {
	if !h.usable() {
		return
	}
	var errs []error
	if err := checkDocument(*h.revision, doc, out.Stable); err != nil {
		errs = append(errs, err)
	} else {
		out.Stable.EffectiveRevision = *h.revision
	}
	if out.Candidate != nil {
		if h.candidateRevision == nil {
			errs = append(errs, fmt.Errorf("%w: the candidate has no revision next to a stable one", ErrRevisionDocument))
		} else if err := checkDocument(*h.candidateRevision, cDoc, out.Candidate.Release); err != nil {
			errs = append(errs, err)
		} else {
			out.Candidate.EffectiveRevision = *h.candidateRevision
		}
	}
	out.RevisionError = errors.Join(errs...)
}

// checkDocument hashes a stored revision document again and checks that it names the release it is used for.
func checkDocument(revision string, doc *string, rel Release) error {
	if doc == nil {
		return fmt.Errorf("%w: revision %s is not stored", ErrRevisionDocument, revision)
	}
	if hashOf([]byte(*doc)) != revision {
		return fmt.Errorf("%w: revision %s does not hash to its document", ErrRevisionDocument, revision)
	}
	var named struct {
		Account       string `json:"account"`
		Agent         string `json:"agent"`
		Environment   string `json:"environment"`
		ReleaseDigest string `json:"releaseDigest"`
	}
	if err := json.Unmarshal([]byte(*doc), &named); err != nil {
		return fmt.Errorf("%w: revision %s: %w", ErrRevisionDocument, revision, err)
	}
	if named.Account != rel.AccountID || named.Agent != rel.AgentID || named.Environment != rel.Environment || named.ReleaseDigest != rel.Digest {
		return fmt.Errorf("%w: revision %s names another account, agent, environment or release", ErrRevisionDocument, revision)
	}
	return nil
}
