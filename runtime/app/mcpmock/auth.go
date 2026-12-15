// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
)

// realm is the realm a basic mode refusal names.
const realm = `Basic realm="robotelos-mcpmock"`

// requireAuth answers every request except /health with 401 unless it carries the credential of the mode. It runs
// before anything reads the request body, outside the handler that may lose an answer. The comparison is of
// SHA-256 digests in constant time, so neither the content nor the length of the secret shows in the timing. A
// refusal is logged with its method and path only: never a header, never what was sent.
func requireAuth(cfg config, logger *slog.Logger, next http.Handler) http.Handler {
	if cfg.auth == authNone {
		return next
	}
	secretDigest := sha256.Sum256(cfg.secret)
	userDigest := sha256.Sum256([]byte(cfg.username))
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
				got := sha256.Sum256([]byte(values[0]))
				ok = subtle.ConstantTimeCompare(got[:], secretDigest[:]) == 1
			}
		case authBasic:
			user, password, present := r.BasicAuth()
			if present {
				gotUser, gotPassword := sha256.Sum256([]byte(user)), sha256.Sum256([]byte(password))
				ok = subtle.ConstantTimeCompare(gotUser[:], userDigest[:])&subtle.ConstantTimeCompare(gotPassword[:], secretDigest[:]) == 1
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
