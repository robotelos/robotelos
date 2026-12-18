// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package intake is the fleet's own credential intake (design-secrets.md, section 4 "Write", slice 1b; issue 181). A person
// who holds a grant that the control plane signed sends the raw value to the fleet, which checks the grant, stores the
// value encrypted and answers only that it now holds a credential and which version. The control plane never sees the value.
//
// Request. POST with "Authorization: Bearer <grant>", Content-Type application/octet-stream or text/plain, and the value as
// the body (1 byte to MaxValueBytes). Account, environment, secret and version come only from the verified claims of the
// grant. Nothing in the request can change them.
//
// Answers. 200 {"has_credential":true,"version_id":"..."} is the only answer that says has_credential. A grant that is
// invalid, expired, for another fleet, for another fleet class or too long-lived is 401 with one identical body, so the
// answer does not say which. 503 when the control plane's keys cannot be read, or the key provider or the database fails
// before the write. 409 when the version already exists or is revoked (one body for both). 422 when the secret reference or id is not storable. 413, 415, 400
// and 405 for the request's shape. 503 with outcome "unknown" and the version id when the commit's result was not learned.
//
// Single use is the insert under the granted version id (fleetsecrets.Store.Put): the first submission wins, the second is
// 409. There is no spent-grant table. A failed write is not retried with the same grant: the person asks for a new grant,
// which names a new version id.
//
// Revoked versions. A version whose revocation is committed (fleet_secret_revocations) is refused at the write with the same 409
// and body as a version that exists, so the answer is no oracle for a revocation; the log says "version revoked". The check is
// best effort, and the reads of the store are the guard.
//
// UNKNOWN. When the answer to the commit is lost, the version may or may not be stored. The intake says so (503, "unknown",
// the version id) and logs UNKNOWN with the version id and the kind of the error. A client that retries with the same grant
// gets 409 when the first write landed. That 409 does not say whether the first write was the client's own or a competing
// submitter's, so it is not a confirmation. A client that gets UNKNOWN does not retry the same grant: it asks for a new grant
// (a new version id) and checks the credential's state before it relies on either version. The package does not claim
// exactly-once.
//
// Secret reference. A grant's reference is "secret://kind/id". The SecretID of the store is the reference without the
// "secret://" prefix, "kind/id", mapped by secretrevoke.StoreKey (the mapping a revocation uses), and it must be 1 to 255
// bytes in the reference alphabet without empty or relative segments. Anything else is 422.
//
// Fleet class. A fleet serves one class: prod serves environment prod, nonprod serves dev and stg. A grant for an
// environment outside the fleet's class is refused like any invalid grant.
//
// Plaintext in memory. The value is read into one buffer and the buffer is cleared after Put. Clearing is best effort: the
// sealing path (fleetsecrets.Seal, the key provider and the database driver) may copy the plaintext, and those copies are not
// cleared by this package.
//
// Never in a response or a log line: the value, the token, a claim. Logs carry fixed fields (event, status, reason, kind,
// version id for UNKNOWN). The handler sets no CORS header and limits no rate; both are later slices.
package intake

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
	"github.com/robotelos/robotelos/secretrevoke"
)

const (
	// MaxValueBytes is the largest value the intake accepts.
	MaxValueBytes = 64 << 10
	// DefaultPutTimeout bounds the write.
	DefaultPutTimeout = 10 * time.Second

	verifyTimeout = 10 * time.Second

	maxTokenBytes = 8 << 10
	// ClassProd and ClassNonprod are the fleet classes.
	ClassProd    = "prod"
	ClassNonprod = "nonprod"
)

// Store is what the intake needs of the encrypted store: one insert.
type Store interface {
	Put(ctx context.Context, b fleetsecrets.Binding, value []byte) error
}

// Verifier checks a grant for the intake's fleet.
type Verifier interface {
	Verify(ctx context.Context, raw string) (intakegrant.Claims, error)
}

// ClassOf is the fleet class that serves an environment, and false for an environment that no class serves. It copies the rule
// of controlplane/deploy.FleetClass (prod is served by prod fleets, dev and stg by nonprod fleets): the data plane may not import
// that package, and a test pins this copy to the same truth table.
func ClassOf(environment string) (string, bool) {
	switch environment {
	case "prod":
		return ClassProd, true
	case "dev", "stg":
		return ClassNonprod, true
	}
	return "", false
}

// SecretID maps a grant's secret reference "secret://kind/id" to the store's SecretID "kind/id" with secretrevoke.StoreKey,
// the one mapping a revocation uses too. A reference StoreKey refuses (no scheme, no kind or id, a path trick, a character
// outside the reference alphabet, a key longer than 255 bytes) is ErrInvalidBinding and secretrevoke.ErrInvalid.
func SecretID(ref string) (string, error) {
	id, err := secretrevoke.StoreKey(ref)
	if err != nil {
		return "", fmt.Errorf("%w: %w", fleetsecrets.ErrInvalidBinding, err)
	}
	return id, nil
}

// Handler serves the intake's POST.
type Handler struct {
	verifier   Verifier
	store      Store
	class      string
	log        *slog.Logger
	putTimeout time.Duration
}

// New builds the handler of a fleet of the given class (ClassProd or ClassNonprod).
func New(v Verifier, s Store, class string, logger *slog.Logger) (*Handler, error) {
	if v == nil || s == nil || logger == nil {
		return nil, errors.New("intake: a verifier, a store and a logger are required")
	}
	if class != ClassProd && class != ClassNonprod {
		return nil, fmt.Errorf("intake: the fleet class must be %s or %s", ClassProd, ClassNonprod)
	}
	return &Handler{verifier: v, store: s, class: class, log: logger, putTimeout: DefaultPutTimeout}, nil
}

// Fixed bodies. The 401 body is one value for every refused grant.
const (
	bodyUnauthorized = `{"error":"unauthorized"}`
	bodyUnavailable  = `{"error":"unavailable"}`
	bodyExists       = `{"error":"version_exists"}`
	bodyUnprocess    = `{"error":"invalid_secret"}`
	bodyTooLarge     = `{"error":"value_too_large"}`
	bodyMediaType    = `{"error":"unsupported_media_type"}`
	bodyEmpty        = `{"error":"empty_value"}`
	bodyMethod       = `{"error":"method_not_allowed"}`
)

func respond(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, body+"\n")
}

func (h *Handler) refuse(w http.ResponseWriter, code int, body, reason string) {
	h.log.Info("intake refused", "event", "refused", "status", code, "reason", reason)
	respond(w, code, body)
}

func bearer(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || len(token) > maxTokenBytes || strings.ContainsAny(token, " \t") {
		return "", false
	}
	return token, true
}

func mediaTypeAllowed(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && (mt == "application/octet-stream" || mt == "text/plain")
}

// readValue reads the body into one buffer: sized from the declared length (plus one byte, to see the end) when it is known and
// within the limit, and to the limit plus one otherwise. The caller clears the buffer, also after an error. A body longer than
// it declared (a server does not deliver one) grows the buffer once, and the old one is cleared.
func readValue(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	size := MaxValueBytes + 1
	if r.ContentLength > 0 && r.ContentLength <= MaxValueBytes {
		size = int(r.ContentLength) + 1
	}
	buf := make([]byte, 0, size)
	body := http.MaxBytesReader(w, r.Body, MaxValueBytes)
	for {
		if len(buf) == cap(buf) {
			if cap(buf) > MaxValueBytes {
				return buf, &http.MaxBytesError{Limit: MaxValueBytes}
			}
			grown := make([]byte, len(buf), MaxValueBytes+1)
			copy(grown, buf)
			clear(buf)
			buf = grown
		}
		n, err := body.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if errors.Is(err, io.EOF) {
			return buf, nil
		}
		if err != nil {
			return buf, fmt.Errorf("read the value: %w", err)
		}
	}
}

// ServeHTTP handles one submission.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		h.refuse(w, http.StatusMethodNotAllowed, bodyMethod, "method")
		return
	}
	token, ok := bearer(r)
	if !ok {
		h.unauthorized(w, "no bearer token")
		return
	}
	// The verification may fetch the control plane's keys, which every request shares. It is not tied to the client: a client
	// that disconnects must not fail a fetch that later requests wait for. The deadline exceeds the fetcher's own timeout (five
	// seconds) because it also counts the wait for the fetcher's lock and the parsing of the token.
	vctx, vcancel := context.WithTimeout(context.WithoutCancel(r.Context()), verifyTimeout)
	defer vcancel()
	claims, err := h.verifier.Verify(vctx, token)
	switch {
	case errors.Is(err, intakegrant.ErrKeysUnavailable):
		h.refuse(w, http.StatusServiceUnavailable, bodyUnavailable, "keys unavailable")
		return
	case errors.Is(err, intakegrant.ErrInvalid):
		h.unauthorized(w, "invalid grant")
		return
	case err != nil:
		h.refuse(w, http.StatusServiceUnavailable, bodyUnavailable, "verification failed")
		return
	}
	if class, ok := ClassOf(claims.Environment); !ok || class != h.class {
		h.unauthorized(w, "environment outside the fleet class")
		return
	}
	if !mediaTypeAllowed(r) {
		h.refuse(w, http.StatusUnsupportedMediaType, bodyMediaType, "content type")
		return
	}
	if r.ContentLength > MaxValueBytes {
		h.refuse(w, http.StatusRequestEntityTooLarge, bodyTooLarge, "declared length")
		return
	}
	value, err := readValue(w, r)
	defer clear(value)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		h.refuse(w, http.StatusRequestEntityTooLarge, bodyTooLarge, "body length")
		return
	case err != nil:
		h.refuse(w, http.StatusBadRequest, bodyEmpty, "body unreadable")
		return
	case len(value) == 0:
		h.refuse(w, http.StatusBadRequest, bodyEmpty, "empty body")
		return
	}
	secretID, err := SecretID(claims.SecretRef)
	if err != nil {
		h.refuse(w, http.StatusUnprocessableEntity, bodyUnprocess, "secret reference")
		return
	}
	binding := fleetsecrets.Binding{AccountID: claims.Account, Environment: claims.Environment, SecretID: secretID, VersionID: claims.VersionID}
	if err := binding.Validate(); err != nil {
		h.refuse(w, http.StatusUnprocessableEntity, bodyUnprocess, "binding")
		return
	}
	// The write is not tied to the client: a client that leaves must not turn a commit into a lost answer.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), h.putTimeout)
	defer cancel()
	h.answerPut(w, binding, h.store.Put(ctx, binding, value))
}

func (h *Handler) unauthorized(w http.ResponseWriter, reason string) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	h.refuse(w, http.StatusUnauthorized, bodyUnauthorized, reason)
}

func (h *Handler) answerPut(w http.ResponseWriter, b fleetsecrets.Binding, err error) {
	switch {
	case err == nil:
		h.log.Info("secret version stored", "event", "stored", "status", http.StatusOK)
		respond(w, http.StatusOK, fmt.Sprintf(`{"has_credential":true,"version_id":%q}`, b.VersionID))
	case errors.Is(err, fleetsecrets.ErrRevoked):
		// The same status and body as a version that exists: the answer is no oracle for a revocation. Only the log differs.
		h.refuse(w, http.StatusConflict, bodyExists, "version revoked")
	case errors.Is(err, fleetsecrets.ErrVersionExists):
		h.refuse(w, http.StatusConflict, bodyExists, "version exists")
	case errors.Is(err, fleetsecrets.ErrInvalidBinding):
		h.refuse(w, http.StatusUnprocessableEntity, bodyUnprocess, "binding")
	case errors.Is(err, fleetsecrets.ErrOutcomeUnknown):
		h.log.Error("secret version outcome UNKNOWN", "event", "outcome", "outcome", "UNKNOWN", "status", http.StatusServiceUnavailable,
			"version_id", b.VersionID, "kind", errorKind(err))
		respond(w, http.StatusServiceUnavailable, fmt.Sprintf(`{"error":"outcome_unknown","outcome":"unknown","version_id":%q}`, b.VersionID))
	default:
		h.log.Error("secret version not stored", "event", "failed", "status", http.StatusServiceUnavailable, "kind", errorKind(err))
		respond(w, http.StatusServiceUnavailable, bodyUnavailable)
	}
}

// errorKind names the kind of an error without its text: a driver error can quote a row.
func errorKind(err error) string {
	var pg *pgconn.PgError
	var ne net.Error
	switch {
	case errors.Is(err, fleetsecrets.ErrProvider):
		return "key provider"
	case errors.As(err, &pg):
		return "sqlstate " + pg.Code
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &ne):
		return "network"
	case errors.Is(err, fleetsecrets.ErrOutcomeUnknown):
		return "commit"
	}
	return "other"
}
