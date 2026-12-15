// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/dataplane/inspect"
)

// inspectPath is the route of the inspection; it is under /v1 like the rest of the work.
const inspectPath = "/v1/inspect/"

// inspectRoute adds GET /v1/inspect/conversations/{id} in front of the gateway's routes. The caller
// is authenticated with the same tokens as every other transport, and the account and participant
// are the ones of the token: the database binds the count to the account (row level security), and
// only a participant who has joined the conversation is answered (robotelos/robotelos#410).
// Everything else is passed on.
func inspectRoute(db *sql.DB, authn auth.Authenticator, ids []string) func(http.Handler) http.Handler {
	who := auth.HTTP(authn)
	h := inspect.Handler(inspect.Reader{DB: db, Capabilities: ids}, func(r *http.Request) (inspect.Caller, bool) {
		p, ok := who(r)
		return inspect.Caller{Account: p.Account, Participant: p.ID}, ok
	})
	mux := http.NewServeMux()
	mux.Handle("GET "+inspectPath+"conversations/{id}", h)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, inspectPath) {
				mux.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
