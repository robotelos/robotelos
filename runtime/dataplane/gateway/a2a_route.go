// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2abinding"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2adirectory"
)

// a2aRoute puts the A2A binding in front of the gateway's routes. The caller is authenticated by the same rules as
// every other transport; the account is the one of the token, and the public agents are read from the data database.
func a2aRoute(cfg Config, dataPool *pgxpool.Pool, who func(*http.Request) (server.Principal, bool), logger *slog.Logger) (func(http.Handler) http.Handler, error) {
	if dataPool == nil {
		return nil, errors.New("a2a: the data database is not open")
	}
	dir, err := a2adirectory.New(dataPool, cfg.Environment)
	if err != nil {
		return nil, fmt.Errorf("a2a directory: %w", err)
	}
	b, err := a2abinding.New(a2abinding.Config{
		Directory: a2abinding.NewCachedDirectory(dir, a2abinding.DefaultCardCacheTTL, nil), Authenticate: who, PublicURL: cfg.PublicURL, Logger: logger,
	})
	if err != nil {
		return nil, fmt.Errorf("a2a binding: %w", err)
	}
	return b.Middleware(), nil
}

// chain composes route middlewares, skipping the nil ones: the first is the outermost. It returns nil when there is none,
// so that serve.Config keeps its default.
func chain(ms ...func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	var live []func(http.Handler) http.Handler
	for _, m := range ms {
		if m != nil {
			live = append(live, m)
		}
	}
	if len(live) == 0 {
		return nil
	}
	return func(next http.Handler) http.Handler {
		for _, m := range slices.Backward(live) {
			next = m(next)
		}
		return next
	}
}
