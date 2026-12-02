// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package apiidentity carries authenticated caller data between API adapters
// and transport-independent control-plane operations.
package apiidentity

import "context"

type principalKey struct{}

// Principal is established by a trusted authentication adapter. Resource
// request fields must never be used to construct it.
type Principal struct {
	UserID      string
	Email       string
	DisplayName string
	// Account, Role and Scope are set only for a token the control plane signed for this API and this server verified
	// (ADR-MA-009): the account the token is for, the role the user holds in it, and what the token may call. For any other
	// caller they are empty and the database looks the membership up.
	Account string
	Role    string
	Scope   string // space delimited, as an OAuth 2.0 token carries it; a string so a Principal stays comparable
}

// Claimed reports whether the membership of this caller comes from a verified token.
func (p Principal) Claimed() bool { return p.Account != "" && p.Role != "" }

// WithPrincipal attaches a verified caller to an API request context.
func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// FromContext returns the caller attached by a trusted transport adapter.
func FromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(Principal)
	return principal, ok && principal.UserID != ""
}
