// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/observeingress"
)

// observationRoute puts the signed observation ingress (ADR 0052 decision 3) in front of the gateway's routes. It is authenticated
// by the signature of the source, not by a bearer token, and puts a verified delivery in the engine's inbox on the application role,
// bound to the account of the secret. Everything else is passed on.
func observationRoute(db *sql.DB, keys observeingress.Keys, logger *slog.Logger) func(http.Handler) http.Handler {
	h := observeingress.Handler(keys, func(ctx context.Context, d engine.Delivery) (bool, error) {
		return engine.Receive(ctx, db, d)
	}, nil, logger)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, observeingress.Path) {
				h.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
