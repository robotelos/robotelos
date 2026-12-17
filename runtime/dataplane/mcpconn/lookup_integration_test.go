//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

const (
	plantedURL    = "https://planted.example/mcp"
	plantedSecret = "secret://planted/ref"
)

// lookupRig is a data database with a Lookup over the engine's pool and documents stored by the release writer.
type lookupRig struct {
	db     *platformtest.DataDB
	lookup *Lookup
	acct   string
	agent  string
}

func newLookupRig(t *testing.T) lookupRig {
	t.Helper()
	db := platformtest.NewDataDB(t)
	l, err := NewLookup(db.Engine)
	if err != nil {
		t.Fatal(err)
	}
	return lookupRig{db: db, lookup: l, acct: uuid.NewString(), agent: uuid.NewString()}
}

// conn is one connection entry of a document, as fleet encodes it.
func conn(server, url, auth, secret string) string {
	return `{"server":"` + server + `","serverVersion":"sv","bindingVersion":"bv","transport":"streamable_http","authType":"` + auth +
		`","url":"` + url + `","secretRef":"` + secret + `"}`
}

// doc is a document of the rig's account and agent in prod for release sha256:rel, with the given connections.
func (r lookupRig) doc(connections ...string) string {
	return `{"schema":1,"account":"` + r.acct + `","agent":"` + r.agent + `","environment":"prod","releaseDigest":"sha256:rel` +
		`","connections":[` + strings.Join(connections, ",") + `]}`
}

func revisionOf(document string) string {
	sum := sha256.Sum256([]byte(document))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// store stores a document under an account as the release writer and returns its revision.
func (r lookupRig) store(t *testing.T, account, document string) string {
	t.Helper()
	rev := revisionOf(document)
	if _, err := r.db.Writer.Exec(context.Background(), `INSERT INTO effective_revisions (account_id, revision, document) VALUES ($1, $2, $3)`, account, rev, document); err != nil {
		t.Fatalf("store the document: %v", err)
	}
	return rev
}

func (r lookupRig) key(rev, digest string) Key {
	return Key{AccountID: r.acct, AgentID: r.agent, Environment: "prod", ReleaseDigest: digest, ServerID: "srv-1", EffectiveRevision: rev}
}

// refused checks that the lookup refuses with want and that the error carries no value of the document.
func refused(t *testing.T, r lookupRig, k Key, want error) {
	t.Helper()
	got, err := r.lookup.Connection(context.Background(), k)
	if !errors.Is(err, want) {
		t.Fatalf("Connection = %+v, %v; want %v", got, err, want)
	}
	if got != (Connection{}) {
		t.Errorf("a refusal returned %+v", got)
	}
	for _, v := range []string{plantedURL, plantedSecret, "planted"} {
		if strings.Contains(err.Error(), v) {
			t.Errorf("the refusal echoes %q: %v", v, err)
		}
	}
}

func TestTheLookupReturnsTheConnectionOfTheRevision(t *testing.T) {
	r := newLookupRig(t)
	rev := r.store(t, r.acct, r.doc(conn("srv-0", "https://zero.example/mcp", "none", ""), conn("srv-1", plantedURL, "none", "")))
	got, err := r.lookup.Connection(context.Background(), r.key(rev, "sha256:rel"))
	if err != nil {
		t.Fatal(err)
	}
	if got != (Connection{URL: plantedURL, Transport: "streamable_http"}) {
		t.Fatalf("Connection = %+v", got)
	}
}

// Two revisions of one release (its connections changed) give each their own connection.
func TestTwoRevisionsOfOneReleaseKeepTheirOwnConnections(t *testing.T) {
	r := newLookupRig(t)
	first := r.store(t, r.acct, r.doc(conn("srv-1", "https://a.example/mcp", "none", "")))
	second := r.store(t, r.acct, r.doc(conn("srv-1", "https://b.example/mcp", "none", "")))
	for rev, want := range map[string]string{first: "https://a.example/mcp", second: "https://b.example/mcp"} {
		got, err := r.lookup.Connection(context.Background(), r.key(rev, "sha256:rel"))
		if err != nil || got.URL != want {
			t.Errorf("revision %s: %+v, %v; want %s", rev, got, err, want)
		}
	}
}

// A document changed in the database after it was stored no longer hashes to its revision and is refused.
func TestATamperedDocumentIsRefused(t *testing.T) {
	r := newLookupRig(t)
	rev := r.store(t, r.acct, r.doc(conn("srv-1", "https://good.example/mcp", "none", "")))
	ctx := context.Background()
	tx, err := r.db.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE effective_revisions SET document = $3 WHERE account_id = $1 AND revision = $2`,
		r.acct, rev, r.doc(conn("srv-1", plantedURL, "none", ""))); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	refused(t, r, r.key(rev, "sha256:rel"), ErrRevisionRefused)
}

func TestTheLookupRefusesWhatTheKeyDoesNotName(t *testing.T) {
	r := newLookupRig(t)
	rev := r.store(t, r.acct, r.doc(conn("srv-1", plantedURL, "none", "")))
	t.Run("another release", func(t *testing.T) { refused(t, r, r.key(rev, "sha256:other"), ErrRevisionRefused) })
	t.Run("another agent", func(t *testing.T) {
		k := r.key(rev, "sha256:rel")
		k.AgentID = uuid.NewString()
		refused(t, r, k, ErrRevisionRefused)
	})
	t.Run("another environment", func(t *testing.T) {
		k := r.key(rev, "sha256:rel")
		k.Environment = "dev"
		refused(t, r, k, ErrRevisionRefused)
	})
	t.Run("another account", func(t *testing.T) {
		// The document exists, but under the rig's account: row level security hides it from any other.
		k := r.key(rev, "sha256:rel")
		k.AccountID = uuid.NewString()
		refused(t, r, k, ErrNotFound)
	})
	t.Run("an absent server", func(t *testing.T) {
		k := r.key(rev, "sha256:rel")
		k.ServerID = "srv-9"
		refused(t, r, k, ErrNotFound)
	})
	t.Run("an absent document", func(t *testing.T) {
		refused(t, r, r.key(revisionOf("nothing"), "sha256:rel"), ErrNotFound)
	})
}

// The document of another account is not read even when the account check of the document is bypassed: the row
// level security binding alone hides it.
func TestTheLookupReadsOnlyTheKeysAccount(t *testing.T) {
	r := newLookupRig(t)
	other := lookupRig{db: r.db, lookup: r.lookup, acct: uuid.NewString(), agent: r.agent}
	rev := r.store(t, other.acct, other.doc(conn("srv-1", plantedURL, "none", "")))
	refused(t, r, r.key(rev, "sha256:rel"), ErrNotFound)
}

func TestAServerThatNeedsACredentialIsRefused(t *testing.T) {
	r := newLookupRig(t)
	for name, entry := range map[string]string{
		"auth bearer":      conn("srv-1", plantedURL, "bearer", ""),
		"auth empty":       conn("srv-1", plantedURL, "", ""),
		"auth None":        conn("srv-1", plantedURL, "None", ""),
		"secret reference": conn("srv-1", plantedURL, "none", plantedSecret),
	} {
		t.Run(name, func(t *testing.T) {
			rev := r.store(t, r.acct, r.doc(entry))
			refused(t, r, r.key(rev, "sha256:rel"), ErrRevisionRefused)
		})
	}
}

func TestADocumentTheLookupCannotReadIsRefused(t *testing.T) {
	r := newLookupRig(t)
	good := r.doc(conn("srv-1", plantedURL, "none", ""))
	for name, document := range map[string]string{
		"an unknown field":          strings.Replace(good, `"schema":1,`, `"schema":1,"extra":"planted",`, 1),
		"an unknown connection key": strings.Replace(good, `"secretRef":""`, `"secretRef":"","headers":"planted"`, 1),
		"schema 2":                  strings.Replace(good, `"schema":1,`, `"schema":2,`, 1),
		"no schema":                 strings.Replace(good, `"schema":1,`, ``, 1),
	} {
		t.Run(name, func(t *testing.T) {
			rev := r.store(t, r.acct, document)
			refused(t, r, r.key(rev, "sha256:rel"), ErrRevisionRefused)
		})
	}
}

// A key without a revision is refused before the database is asked: the lookup works even with no pool behind it.
func TestAKeyWithoutARevisionReadsNothing(t *testing.T) {
	r := newLookupRig(t)
	r.db.Engine.Close()
	_, err := r.lookup.Connection(context.Background(), r.key("", "sha256:rel"))
	if !errors.Is(err, ErrIncompleteKey) {
		t.Fatalf("err = %v, want ErrIncompleteKey", err)
	}
}
