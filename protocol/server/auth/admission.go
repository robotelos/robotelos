// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/robotelos/robotelos/protocol/server"
)

// CredentialID names the principal of a credential within its account.
type CredentialID struct{ Account, ID string }

// AdmissionConfig configures an Admission.
type AdmissionConfig struct {
	// Credentials verifies the token in Authorization.
	Credentials Authenticator
	// Gateways are the credentials that act for end users. The operator names them; nothing in a token does.
	Gateways []CredentialID
	// Reserved are further participant IDs that no end user may have, for example those of static tokens.
	Reserved []string
	// EndUsers verifies the token in IdentityHeader. It is required when Gateways is not empty.
	EndUsers EndUserVerifier
}

// Admission decides who a request acts for, by the same rules on every transport and route:
//
//   - a gateway credential is accepted only with a verified identity token that was issued to it, in its account;
//   - any other credential is accepted only without an identity token. Ignoring the token would hide a gateway that
//     nobody marked, whose end users would then all be one participant. Where gateways are named, it may not have the id
//     of an end user either: conversations belong to an id, and an issuer of credentials could otherwise take one over.
type Admission struct {
	credentials Authenticator
	gateways    map[CredentialID]bool
	reserved    map[string]bool
	endUsers    EndUserVerifier
	count       func(ctx context.Context, err error)
}

// NewAdmission checks the configuration and returns the Admission.
func NewAdmission(cfg AdmissionConfig) (*Admission, error) {
	if cfg.Credentials == nil {
		return nil, errors.New("auth: admission needs an authenticator for the credentials")
	}
	if len(cfg.Gateways) > 0 && cfg.EndUsers == nil {
		return nil, errors.New("auth: a credential is marked as a gateway, but nothing verifies the identity tokens of its end users")
	}
	a := &Admission{credentials: cfg.Credentials, endUsers: cfg.EndUsers, gateways: map[CredentialID]bool{}, reserved: map[string]bool{}, count: counter("admission")}
	for _, id := range cfg.Reserved {
		a.reserved[id] = true
	}
	for _, g := range cfg.Gateways {
		if g.Account == "" || g.ID == "" {
			return nil, errors.New("auth: a gateway credential needs an account and an id")
		}
		a.gateways[g] = true
		a.reserved[g.ID] = true
	}
	return a, nil
}

// Admit returns the principal of a request from the values of its Authorization and IdentityHeader headers (or the gRPC
// metadata of the same names). Every refusal wraps ErrUnauthenticated, except the failure of a provider.
func (a *Admission) Admit(ctx context.Context, authorization, identity []string) (server.Principal, error) {
	p, err := a.admit(ctx, authorization, identity)
	a.count(ctx, err)
	return p, err
}

func (a *Admission) admit(ctx context.Context, authorization, identity []string) (server.Principal, error) {
	// More than one value is refused: a proxy in front may have checked another one than the first.
	if len(authorization) != 1 || Bearer(authorization[0]) == "" {
		return server.Principal{}, fmt.Errorf("%w: needs exactly one bearer credential", ErrUnauthenticated)
	}
	credential := Bearer(authorization[0])
	p, err := a.credentials.Authenticate(ctx, credential)
	if err != nil {
		return server.Principal{}, fmt.Errorf("credential: %w", err)
	}
	p = Direct(p)
	if !a.isGateway(p) {
		if len(identity) > 0 {
			return server.Principal{}, fmt.Errorf("%w: an identity token came with a credential that is not a gateway", ErrUnauthenticated)
		}
		if len(a.gateways) > 0 && isEndUserID(p.ID) {
			return server.Principal{}, fmt.Errorf("%w: a credential with the id of a gateway's end user", ErrUnauthenticated)
		}
		return p, nil
	}
	if len(identity) != 1 {
		return server.Principal{}, fmt.Errorf("%w: a gateway credential needs exactly one identity token", ErrUnauthenticated)
	}
	return a.actFor(ctx, p, credential, Bearer(identity[0]))
}

// actFor returns the end user the identity token names, as the person who acts through this gateway. It lasts as long as
// the token that ends first.
func (a *Admission) actFor(ctx context.Context, gateway server.Principal, credential, identity string) (server.Principal, error) {
	deny := func(why string) (server.Principal, error) {
		return server.Principal{}, fmt.Errorf("%w: identity token: %s", ErrUnauthenticated, why)
	}
	if identity == "" {
		return deny("not a bearer token")
	}
	if identity == credential {
		return deny("it is the credential itself")
	}
	user, err := a.endUsers.VerifyEndUser(ctx, identity)
	switch {
	case err != nil:
		return server.Principal{}, fmt.Errorf("identity token: %w", err)
	case user.Principal.Account != gateway.Account:
		return deny("for another account")
	case user.Gateway != gateway.ID:
		return deny("issued to another gateway")
	case a.reserved[user.Principal.ID]:
		return deny("names a configured credential")
	}
	p := user.Principal
	p.Channel, p.CallerClass, p.Via = "", CallerGateway, server.ViaGateway(gateway.ID)
	if !gateway.ExpiresAt.IsZero() && gateway.ExpiresAt.Before(p.ExpiresAt) {
		p.ExpiresAt = gateway.ExpiresAt
	}
	return p, nil
}

func (a *Admission) isGateway(p server.Principal) bool {
	return a.gateways[CredentialID{Account: p.Account, ID: p.ID}]
}

// HTTP is the form the HTTP-based bindings and routes take.
func (a *Admission) HTTP(r *http.Request) (server.Principal, bool) {
	p, err := a.Admit(r.Context(), r.Header.Values("Authorization"), r.Header.Values(IdentityHeader))
	return p, err == nil
}

// Reauthenticate checks the token of a refresh_auth request (server.Config.Reauthenticate). The request carries one
// token, so it cannot say for which end user a gateway goes on: a gateway credential is refused, and its connection ends
// when the first of its two tokens expires.
func (a *Admission) Reauthenticate(ctx context.Context, token string) (server.Principal, error) {
	return a.Admit(ctx, []string{"Bearer " + token}, nil)
}
