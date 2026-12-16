// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrRevisionRefused means the effective revision of a key does not yield a connection that may be used: its stored
// document does not hash to it, cannot be read, names another account, agent, environment or release, or the entry of
// the server needs a credential. Nothing was sent. The error never carries a value of the document.
var ErrRevisionRefused = errors.New("the effective revision refuses the connection")

// documentSchema is the only schema of the revision document this lookup reads (fleet.RevisionSchema).
const documentSchema = 1

// authNone is the only auth type the lookup hands out; a server that needs a credential waits for #470.
const authNone = "none"

// revisionDocument is the revision document as fleet writes it (fleet.RevisionDocument). It is decoded here, by its
// own strict decoder, because this package may not import fleet; a test decodes fleet's output to catch drift.
type revisionDocument struct {
	Schema        int                  `json:"schema"`
	Account       string               `json:"account"`
	Agent         string               `json:"agent"`
	Environment   string               `json:"environment"`
	ReleaseDigest string               `json:"releaseDigest"`
	Connections   []revisionConnection `json:"connections"`
}

type revisionConnection struct {
	Server         string `json:"server"`
	ServerVersion  string `json:"serverVersion"`
	BindingVersion string `json:"bindingVersion"`
	Transport      string `json:"transport"`
	AuthType       string `json:"authType"`
	URL            string `json:"url"`
	SecretRef      string `json:"secretRef"`
}

// decodeDocument reads a revision document strictly: one object, no unknown field, schema 1 only.
func decodeDocument(raw []byte) (revisionDocument, error) {
	var doc revisionDocument
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return revisionDocument{}, fmt.Errorf("%w: the document cannot be read", ErrRevisionRefused)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return revisionDocument{}, fmt.Errorf("%w: data after the document", ErrRevisionRefused)
	}
	if doc.Schema != documentSchema {
		return revisionDocument{}, fmt.Errorf("%w: the document has another schema", ErrRevisionRefused)
	}
	return doc, nil
}

// Lookup finds the connection of a key in the effective revision the key names, in the data database (ADR 0049). It
// implements Connections. Connect it as robotelos_engine: every read is bound to the key's account by row level
// security.
type Lookup struct{ pool *pgxpool.Pool }

// NewLookup returns a Lookup over a pool connected to the data database.
func NewLookup(pool *pgxpool.Pool) (*Lookup, error) {
	if pool == nil {
		return nil, errors.New("mcpconn: a data database pool is required")
	}
	return &Lookup{pool: pool}, nil
}

// Connection implements Connections. It reads the document of the key's revision under the key's account, checks
// that it hashes to the revision and names the key's account, agent, environment and release, and returns the
// address and transport of the key's server. A server that needs a credential is refused.
func (l *Lookup) Connection(ctx context.Context, key Key) (Connection, error) {
	if err := key.validate(); err != nil {
		return Connection{}, err
	}
	acct, err := uuid.Parse(key.AccountID)
	if err != nil {
		return Connection{}, fmt.Errorf("%w: the account is not an id", ErrRevisionRefused)
	}
	var document string
	err = pgx.BeginTxFunc(ctx, l.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, acct.String()); err != nil {
			return fmt.Errorf("bind the account: %w", err)
		}
		return tx.QueryRow(ctx, `SELECT document FROM effective_revisions WHERE account_id = $1 AND revision = $2`, acct, key.EffectiveRevision).Scan(&document)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Connection{}, fmt.Errorf("mcpconn: the effective revision has no document: %w", ErrNotFound)
	}
	if err != nil {
		return Connection{}, fmt.Errorf("mcpconn: read the effective revision: %w", err)
	}
	sum := sha256.Sum256([]byte(document))
	if "sha256:"+hex.EncodeToString(sum[:]) != key.EffectiveRevision {
		return Connection{}, fmt.Errorf("%w: the document does not hash to its revision", ErrRevisionRefused)
	}
	doc, err := decodeDocument([]byte(document))
	if err != nil {
		return Connection{}, err
	}
	switch {
	case doc.Account != key.AccountID:
		return Connection{}, fmt.Errorf("%w: the document names another account", ErrRevisionRefused)
	case doc.Agent != key.AgentID:
		return Connection{}, fmt.Errorf("%w: the document names another agent", ErrRevisionRefused)
	case doc.Environment != key.Environment:
		return Connection{}, fmt.Errorf("%w: the document names another environment", ErrRevisionRefused)
	case doc.ReleaseDigest != key.ReleaseDigest:
		return Connection{}, fmt.Errorf("%w: the document names another release", ErrRevisionRefused)
	}
	for _, c := range doc.Connections {
		if c.Server != key.ServerID {
			continue
		}
		if c.AuthType != authNone || c.SecretRef != "" {
			return Connection{}, fmt.Errorf("%w: the server needs a credential", ErrRevisionRefused)
		}
		return Connection{URL: c.URL, Transport: c.Transport}, nil
	}
	return Connection{}, fmt.Errorf("mcpconn: the effective revision has no such server: %w", ErrNotFound)
}
