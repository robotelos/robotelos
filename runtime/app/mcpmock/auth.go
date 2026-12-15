// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
)

// realm is the realm a basic mode refusal names.
const realm = `Basic realm="robotelos-mcpmock"`

// requireAuth answers every request except /health with 401 unless it carries the credential of the mode. It runs
// before anything reads the request body, outside the handler that may lose an answer. The comparison is of
// keyed digests in constant time, so neither the content nor the length of the secret shows in the timing. The
// digest is HMAC-SHA-256 under a random key made at start: it only gives both sides the same length, it is not a
// stored password hash and nothing of it leaves the process. A refusal is logged with its method and path only: never a header, never what was sent.
func requireAuth(cfg config, logger *slog.Logger, next http.Handler) http.Handler {
	if cfg.auth == authNone {
		return next
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		// crypto/rand does not fail on a supported platform; refuse every request rather than compare unkeyed.
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		})
	}
	digest := func(b []byte) []byte {
		m := hmac.New(sha256.New, key)
		m.Write(b)
		return m.Sum(nil)
	}
	secretDigest := digest(cfg.secret)
	userDigest := digest([]byte(cfg.username))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			next.ServeHTTP(w, r)
			return
		}
		var ok bool
		switch cfg.auth {
		case authAPIKey:
			values := r.Header.Values(cfg.header)
			if len(values) == 1 {
				ok = subtle.ConstantTimeCompare(digest([]byte(values[0])), secretDigest) == 1
			}
		case authBasic:
			user, password, present := r.BasicAuth()
			if present {
				ok = subtle.ConstantTimeCompare(digest([]byte(user)), userDigest)&subtle.ConstantTimeCompare(digest([]byte(password)), secretDigest) == 1
			}
		}
		if ok {
			next.ServeHTTP(w, r)
			return
		}
		logger.Warn("request refused: missing or wrong credential", "method", r.Method, "path", r.URL.Path)
		if cfg.auth == authBasic {
			w.Header().Set("WWW-Authenticate", realm)
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("unauthorized\n"))
	})
}
