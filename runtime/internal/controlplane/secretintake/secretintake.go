// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package secretintake is where a credential value enters the platform (ADR 0016, decisions 11 to 13). The Control API
// carries only references: a model has a secret_ref and the question whether a value exists. The value is written
// here, over HTTP, by a signed-in member who may manage what the reference names, straight into the secret store.
// It is never returned, never logged, and never part of an audit event, an outbox event or a database row.
//
// Two ways in, one rule:
//
//	PUT    /api/v1/accounts/{account_id}/credentials/{reference}   write a value (a rotation is a second PUT)
//	DELETE /api/v1/accounts/{account_id}/credentials/{reference}   remove it
//	GET    /api/v1/credential-links/{token}                        the form of a one-time link
//	POST   /api/v1/credential-links/{token}                        the form's submission
//
// The one-time link exists for callers that must not handle the value, a language model behind an MCP tool above all:
// it asks for a link and hands the link to a person, who types the value into the form. A link is bound to one
// account and one reference, lives a few minutes, and is spent by the first value that is stored.
package secretintake

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/secretstore"
)

// maxValueBytes is the most a credential may weigh, as the models' check also says; one more byte is read to tell.
const maxValueBytes = 16 << 10

// DefaultLinkTTL is how long a one-time link lives.
const DefaultLinkTTL = 10 * time.Minute

const linkPathPrefix = "/api/v1/credential-links/"

// Kind is one kind of reference the intake serves. models.CredentialKind is the first; later slices add theirs.
type Kind interface {
	// Prefix is the start of every reference of the kind, for example secret://models/.
	Prefix() string
	// Permission is what writing or deleting such a credential needs from a member of the account.
	Permission() core.Permission
	// Check runs in the intake's transaction, after the permission: the reference must belong to the account's own
	// objects, and a value (nil when the credential is deleted) must suit the object it is for. It never repeats a value.
	Check(ctx context.Context, tx pgx.Tx, accountID, ref string, value []byte) error
}

// Describer is an optional part of a Kind: it says in words what a credential is for, which the form of a one-time link
// shows, so that a person who types it knows how far it reaches. It runs in a transaction of the account of the link.
type Describer interface {
	Describe(ctx context.Context, tx pgx.Tx, accountID, ref string) (string, error)
}

// Authenticator names the signed-in caller of a request, or says why there is none. The accounts server supplies the
// one that reads the browser session or the bearer token.
type Authenticator func(*http.Request) (apiidentity.Principal, error)

// Config assembles the intake.
type Config struct {
	Pool  *pgxpool.Pool
	Store secretstore.Store
	Kinds []Kind
	// PublicURL is the address people reach the accounts server at; the one-time link is built on it.
	PublicURL string
	LinkTTL   time.Duration
	Logger    *slog.Logger
	// Now is replaceable in tests.
	Now func() time.Time
}

// Intake serves the credential routes and issues the one-time links.
type Intake struct {
	pool   *pgxpool.Pool
	store  secretstore.Store
	kinds  []Kind
	public string
	ttl    time.Duration
	log    *slog.Logger
	now    func() time.Time
}

// New validates the configuration and builds the intake.
func New(cfg Config) (*Intake, error) {
	if cfg.Pool == nil || cfg.Store == nil || len(cfg.Kinds) == 0 {
		return nil, errors.New("the credential intake needs a database pool, a secret store and at least one kind of credential")
	}
	u, err := url.Parse(strings.TrimSpace(cfg.PublicURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("the credential intake needs the public address of the accounts server (an absolute http or https URL)")
	}
	i := &Intake{pool: cfg.Pool, store: cfg.Store, kinds: cfg.Kinds, public: strings.TrimRight(u.String(), "/"), ttl: cfg.LinkTTL, log: cfg.Logger, now: cfg.Now}
	if i.ttl <= 0 {
		i.ttl = DefaultLinkTTL
	}
	if i.log == nil {
		i.log = slog.Default()
	}
	if i.now == nil {
		i.now = time.Now
	}
	return i, nil
}

// Register adds the routes to mux. authenticate guards the PUT and the DELETE; the two routes of the link need no
// sign-in, because the token in the address is the credential.
func (i *Intake) Register(mux *http.ServeMux, authenticate Authenticator) {
	mux.HandleFunc("PUT /api/v1/accounts/{account_id}/credentials/{ref...}", i.guard(authenticate, i.put))
	mux.HandleFunc("DELETE /api/v1/accounts/{account_id}/credentials/{ref...}", i.guard(authenticate, i.remove))
	mux.HandleFunc("GET "+linkPathPrefix+"{token}", i.page)
	mux.HandleFunc("POST "+linkPathPrefix+"{token}", i.spend)
}

func (i *Intake) kindOf(ref string) Kind {
	for _, k := range i.kinds {
		if strings.HasPrefix(ref, k.Prefix()) {
			return k
		}
	}
	return nil
}

// ---- the signed-in routes ---------------------------------------------------------------------------------------

type handler func(w http.ResponseWriter, r *http.Request, actor core.Actor, ref string, kind Kind)

func (i *Intake) guard(authenticate Authenticator, next handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		principal, err := authenticate(r)
		if err != nil || principal.UserID == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="robotelos"`)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required"})
			return
		}
		accountID := r.PathValue("account_id")
		ref := secretstore.RefPrefix + r.PathValue("ref")
		kind := i.kindOf(ref)
		if !core.IsUUID(accountID) || kind == nil || !secretstore.ValidRef(ref) {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "no such credential"})
			return
		}
		next(w, r, core.Actor{UserID: principal.UserID, AccountID: accountID}, ref, kind)
	}
}

func (i *Intake) put(w http.ResponseWriter, r *http.Request, actor core.Actor, ref string, kind Kind) {
	body, err := readLimited(w, r, maxValueBytes)
	if err != nil {
		i.fail(w, r, "write a credential", err)
		return
	}
	value := []byte(strings.TrimSpace(string(body)))
	err = core.InTx(r.Context(), i.pool, actor, kind.Permission(), func(ctx context.Context, tx pgx.Tx) error {
		if err := kind.Check(ctx, tx, actor.AccountID, ref, value); err != nil {
			return err
		}
		if err := core.Audit(ctx, tx, actor, "credential.set", "credential", ref, map[string]any{"via": "api"}); err != nil {
			return err
		}
		// Last, so that a refusal or a failure before here has stored nothing; the commit follows at once.
		return i.store.Put(ctx, actor.AccountID, ref, value)
	})
	if err != nil {
		i.fail(w, r, "write a credential", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"secret_ref": ref, "has_credential": true})
}

func (i *Intake) remove(w http.ResponseWriter, r *http.Request, actor core.Actor, ref string, kind Kind) {
	err := core.InTx(r.Context(), i.pool, actor, kind.Permission(), func(ctx context.Context, tx pgx.Tx) error {
		if err := kind.Check(ctx, tx, actor.AccountID, ref, nil); err != nil {
			return err
		}
		if err := core.Audit(ctx, tx, actor, "credential.delete", "credential", ref, map[string]any{"via": "api"}); err != nil {
			return err
		}
		return i.store.Delete(ctx, actor.AccountID, ref)
	})
	if err != nil {
		i.fail(w, r, "delete a credential", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- the one-time link ------------------------------------------------------------------------------------------

// Link is a one-time address at which a person types a credential.
type Link struct {
	URL       string
	ExpiresAt time.Time
}

func hashOf(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Issue creates a link for the reference, in the name of actor, who must hold the permission the kind asks for and
// whose account must own the reference. The token appears in the returned address and nowhere else: the database keeps
// its hash.
func (i *Intake) Issue(ctx context.Context, actor core.Actor, ref string) (Link, error) {
	kind := i.kindOf(ref)
	if kind == nil || !secretstore.ValidRef(ref) {
		return Link{}, core.Errorf(core.ErrInvalid, "not a reference to a credential this server holds")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Link{}, fmt.Errorf("create a link token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := i.now().Add(i.ttl)
	err := core.InTx(ctx, i.pool, actor, kind.Permission(), func(ctx context.Context, tx pgx.Tx) error {
		if err := kind.Check(ctx, tx, actor.AccountID, ref, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO credential_links (account_id, secret_ref, token_hash, created_by, created_at, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6)`, actor.AccountID, ref, hashOf(token), actor.UserID, i.now(), expires); err != nil {
			return fmt.Errorf("store a credential link: %w", err)
		}
		return core.Audit(ctx, tx, actor, "credential.link.create", "credential", ref, map[string]any{"expiresAt": expires.UTC().Format(time.RFC3339)})
	})
	if err != nil {
		return Link{}, err
	}
	return Link{URL: i.public + linkPathPrefix + token, ExpiresAt: expires}, nil
}

type linkRow struct {
	accountID, ref, createdBy string
}

var errGone = errors.New("the link has expired or was already used")

func validToken(token string) bool {
	if len(token) != 43 {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil
}

// peek reads a link that can still be used. It states the token to the database, which shows that one row and no other.
func (i *Intake) peek(ctx context.Context, token string) (linkRow, error) {
	if !validToken(token) {
		return linkRow{}, errGone
	}
	var row linkRow
	err := pgx.BeginFunc(ctx, i.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.link_token_hash', $1, true)`, hex.EncodeToString(hashOf(token))); err != nil {
			return fmt.Errorf("state the link token: %w", err)
		}
		var by *string
		err := tx.QueryRow(ctx, `SELECT account_id::text, secret_ref, created_by::text FROM credential_links
			WHERE token_hash = $1 AND used_at IS NULL AND expires_at > $2`, hashOf(token), i.now()).Scan(&row.accountID, &row.ref, &by)
		if errors.Is(err, pgx.ErrNoRows) {
			return errGone
		}
		if err != nil {
			return fmt.Errorf("read a credential link: %w", err)
		}
		if by == nil {
			return errGone // the person who asked no longer exists
		}
		row.createdBy = *by
		return nil
	})
	if err != nil {
		if errors.Is(err, errGone) {
			return linkRow{}, errGone
		}
		return linkRow{}, fmt.Errorf("open a credential link: %w", err)
	}
	return row, nil
}

func (i *Intake) page(w http.ResponseWriter, r *http.Request) {
	pageHeaders(w)
	token := r.PathValue("token")
	link, err := i.peek(r.Context(), token)
	if err != nil {
		i.linkFailure(w, r, err)
		return
	}
	render(w, http.StatusOK, formPage, map[string]string{"Ref": link.ref, "Action": linkPathPrefix + token, "Scope": i.describe(r.Context(), link)})
}

func (i *Intake) spend(w http.ResponseWriter, r *http.Request) {
	pageHeaders(w)
	token := r.PathValue("token")
	link, err := i.peek(r.Context(), token)
	if err != nil {
		i.linkFailure(w, r, err)
		return
	}
	kind := i.kindOf(link.ref)
	if kind == nil {
		i.linkFailure(w, r, errGone)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxValueBytes+4<<10)
	if err := r.ParseForm(); err != nil {
		i.linkFailure(w, r, err)
		return
	}
	value := []byte(strings.TrimSpace(r.PostForm.Get("credential")))
	actor := core.Actor{UserID: link.createdBy, AccountID: link.accountID}
	hash := hashOf(token)
	err = core.InTx(r.Context(), i.pool, actor, kind.Permission(), func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.link_token_hash', $1, true)`, hex.EncodeToString(hash)); err != nil {
			return fmt.Errorf("state the link token: %w", err)
		}
		// The first value that is stored spends the link. Another submission at the same moment waits on this row and then finds it used.
		tag, err := tx.Exec(ctx, `UPDATE credential_links SET used_at = $2 WHERE token_hash = $1 AND used_at IS NULL AND expires_at > $2`, hash, i.now())
		if err != nil {
			return fmt.Errorf("spend a credential link: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return errGone
		}
		// A refusal rolls the spending back: a value that does not fit leaves the link as it was.
		if err := kind.Check(ctx, tx, actor.AccountID, link.ref, value); err != nil {
			return err
		}
		if err := core.Audit(ctx, tx, actor, "credential.set", "credential", link.ref, map[string]any{"via": "one-time link"}); err != nil {
			return err
		}
		return i.store.Put(ctx, actor.AccountID, link.ref, value)
	})
	if err != nil {
		i.linkFailure(w, r, err)
		return
	}
	render(w, http.StatusOK, donePage, map[string]string{"Ref": link.ref})
}

func (i *Intake) linkFailure(w http.ResponseWriter, r *http.Request, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, errGone):
		render(w, http.StatusGone, gonePage, nil)
	case errors.As(err, &tooLarge):
		render(w, http.StatusRequestEntityTooLarge, errorPage, map[string]string{"Message": "The credential is too long."})
	case errors.Is(err, core.ErrInvalid):
		// The message is the intake's own and never contains the value; the link is still good.
		render(w, http.StatusBadRequest, errorPage, map[string]string{"Message": messageOf(err)})
	case errors.Is(err, core.ErrForbidden):
		render(w, http.StatusForbidden, errorPage, map[string]string{"Message": "The person who created this link may no longer set this credential."})
	case errors.Is(err, core.ErrNotFound):
		render(w, http.StatusGone, gonePage, nil)
	case r.Context().Err() != nil:
		render(w, http.StatusServiceUnavailable, errorPage, map[string]string{"Message": "The request was cancelled."})
	default:
		i.log.ErrorContext(r.Context(), "credential link failed", "error", err)
		render(w, http.StatusInternalServerError, errorPage, map[string]string{"Message": "The credential could not be saved. Try again."})
	}
}

// ---- shared -----------------------------------------------------------------------------------------------------

func readLimited(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("read the credential: %w", err)
	}
	return body, nil
}

// fail answers a refused or failed request. What it says comes from the service error vocabulary, whose messages never
// contain a value; anything else is logged here and not shown.
func (i *Intake) fail(w http.ResponseWriter, r *http.Request, op string, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "the credential is too long"})
	case errors.Is(err, core.ErrForbidden):
		writeJSON(w, http.StatusForbidden, map[string]any{"error": messageOf(err)})
	case errors.Is(err, core.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "no such credential"})
	case errors.Is(err, core.ErrInvalid):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": messageOf(err)})
	case errors.Is(err, core.ErrConflict), errors.Is(err, core.ErrFailedPrecondition):
		writeJSON(w, http.StatusConflict, map[string]any{"error": messageOf(err)})
	case r.Context().Err() != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "the request was cancelled"})
	default:
		i.log.ErrorContext(r.Context(), "credential intake failed", "operation", op, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "the operation could not be completed"})
	}
}

// messageOf is the text of a service error without its kind: "invalid argument: the credential is empty" reads
// "the credential is empty".
func messageOf(err error) string {
	for _, kind := range []error{core.ErrInvalid, core.ErrForbidden, core.ErrConflict, core.ErrFailedPrecondition, core.ErrNotFound} {
		if errors.Is(err, kind) {
			return strings.TrimPrefix(err.Error(), kind.Error()+": ")
		}
	}
	return "the request was refused"
}

// describe says what the credential of a link is for, when its kind can say; the form works without it.
func (i *Intake) describe(ctx context.Context, link linkRow) string {
	d, ok := i.kindOf(link.ref).(Describer)
	if !ok {
		return ""
	}
	var text string
	_ = pgx.BeginFunc(ctx, i.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, link.accountID); err != nil {
			return fmt.Errorf("state the account of the link: %w", err)
		}
		var err error
		text, err = d.Describe(ctx, tx, link.accountID, link.ref)
		return err
	})
	return text
}
