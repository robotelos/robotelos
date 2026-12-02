// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"encoding/json"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

// A token is checked when the connection opens. A connection that outlives it would keep
// access that the identity provider has withdrawn, so the session ends at the token's
// expiry plus a grace, unless the client sends refresh_auth with a new token first.
// Ending the session cancels its subscriptions and no agent work, like any disconnect.

// armExpiry (re)starts the timer for a credential that expires at exp. The zero time
// means no expiry.
func (se *session) armExpiry(exp time.Time) {
	se.expMu.Lock()
	defer se.expMu.Unlock()
	if se.expTimer != nil {
		se.expTimer.Stop()
		se.expTimer = nil
	}
	se.expiresAt = exp
	if exp.IsZero() {
		return
	}
	d := max(exp.Add(se.s.authGrace).Sub(se.s.now()), 0)
	se.expTimer = time.AfterFunc(d, func() {
		se.s.metrics.Count(se.ctx, se.s.metrics.SessionsExpired, 1, attr(telemetry.KeyTransport, se.transport))
		se.cancel()
	})
}

func (se *session) stopExpiry() {
	se.expMu.Lock()
	defer se.expMu.Unlock()
	if se.expTimer != nil {
		se.expTimer.Stop()
		se.expTimer = nil
	}
}

// expiryString is the end of the credential as RFC 3339, empty when it does not expire.
func (se *session) expiryString() string {
	se.expMu.Lock()
	defer se.expMu.Unlock()
	if se.expiresAt.IsZero() {
		return ""
	}
	return se.expiresAt.UTC().Format(time.RFC3339)
}

// refreshAuth replaces the token of the connection. A refused token leaves the connection
// as it was: it still ends at the old expiry.
func (se *session) refreshAuth(env protocol.Envelope) error {
	count := func(result string) {
		se.s.metrics.Count(se.ctx, se.s.metrics.AuthRefreshes, 1, attr(telemetry.KeyResult, result))
	}
	if se.s.reauth == nil {
		count("unsupported")
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "refresh_auth is not supported by this server"})
	}
	var in protocol.RefreshAuthRequest
	if err := json.Unmarshal(env.Body, &in); err != nil || in.Token == "" {
		count("malformed")
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "malformed refresh_auth"})
	}
	p, err := se.s.reauth(se.ctx, in.Token)
	if err != nil {
		count("refused")
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeNotAuthenticated, Message: "token refused"})
	}
	if p.ID != se.p.ID || p.Account != se.p.Account {
		count("other_principal")
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeNotAuthenticated, Message: "token is for another principal"})
	}
	se.armExpiry(p.ExpiresAt)
	count("ok")
	return se.reply(env.ID, protocol.RefreshAuthResult{SessionExpiresAt: se.expiryString()}, nil)
}
