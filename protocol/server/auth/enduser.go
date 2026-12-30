// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol/principalid"
	"github.com/robotelos/robotelos/protocol/server"
)

// What only an end-user identity token of the control plane carries. The type keeps it apart from every other token the
// same keys sign, and the subject prefix keeps an end user apart from a member of the control plane.
const (
	endUserTokenType     = "robotelos-identity+jwt"
	endUserTokenVersion  = 1
	endUserSubjectPrefix = principalid.Prefix + "x"
)

// EndUser is what a verified identity token says: who the end user is, and which gateway may act for them.
type EndUser struct {
	Principal server.Principal
	Gateway   string // the principal ID of the gateway credential the token was issued to
}

// EndUserVerifier verifies the identity token that a gateway sends for its end user.
type EndUserVerifier interface {
	VerifyEndUser(ctx context.Context, token string) (EndUser, error)
}

// EndUserConfig configures EndUserTokens. JWKSURL, Issuer and Audience are the control plane's and are required.
type EndUserConfig struct {
	JWKSURL  string
	Issuer   string
	Audience string
	// RefusedAudience is the audience of the credentials. A token that also carries it is refused, so that no token
	// is valid both as a credential and as an identity.
	RefusedAudience string
	LabelClaims     []string // as JWTConfig.LabelClaims
	Leeway          time.Duration
	Now             func() time.Time
	HTTP            *http.Client
}

type endUserTokens struct {
	jwt   *jwtAuth
	count func(ctx context.Context, err error)
}

// EndUserTokens returns the verifier of the control plane's identity tokens. They are signed with ES256 and verified
// with published keys only, never with a shared secret: a holder of the secret could otherwise name any end user.
func EndUserTokens(cfg EndUserConfig) (EndUserVerifier, error) {
	if cfg.JWKSURL == "" || cfg.Issuer == "" || cfg.Audience == "" {
		return nil, errors.New("auth: end-user tokens need a JWKS URL, an issuer and an audience")
	}
	if cfg.Audience == cfg.RefusedAudience {
		return nil, errors.New("auth: the audience of end-user tokens must differ from the audience of the credentials")
	}
	j, err := newJWT(JWTConfig{
		JWKSURL: cfg.JWKSURL, Issuer: cfg.Issuer, Audience: cfg.Audience, RefusedAudience: cfg.RefusedAudience,
		LabelClaims: cfg.LabelClaims, Leeway: cfg.Leeway, Now: cfg.Now, HTTP: cfg.HTTP,
	})
	if err != nil {
		return nil, err
	}
	return &endUserTokens{jwt: j, count: counter("end_user")}, nil
}

// VerifyEndUser implements EndUserVerifier.
func (e *endUserTokens) VerifyEndUser(ctx context.Context, token string) (EndUser, error) {
	user, err := e.verify(ctx, token)
	e.count(ctx, err)
	return user, err
}

func (e *endUserTokens) verify(ctx context.Context, token string) (EndUser, error) {
	t, err := e.jwt.verified(ctx, token)
	if err != nil {
		return EndUser{}, err
	}
	deny := func(why string) (EndUser, error) {
		return EndUser{}, fmt.Errorf("%w: end-user token: %s", ErrUnauthenticated, why)
	}
	text := func(name string) string { v, _ := t.claims[name].(string); return v }
	_, bound := t.claims["cnf"]
	switch {
	case t.header.Typ != endUserTokenType:
		return deny("type")
	case t.header.Alg != "ES256":
		return deny("algorithm")
	case t.claims["ver"] != float64(endUserTokenVersion):
		return deny("version")
	case bound: // the proof of possession is not checked here, so a token that asks for it is not accepted
		return deny("bound to a key")
	case len(text("sub")) <= len(endUserSubjectPrefix) || !strings.HasPrefix(text("sub"), endUserSubjectPrefix):
		return deny("subject")
	case text("gateway") == "" || text("client_id") == "" || text("jti") == "":
		return deny("no gateway, client or token id")
	}
	p, err := e.jwt.principal(t)
	if err != nil {
		return EndUser{}, err
	}
	return EndUser{Principal: p, Gateway: text("gateway")}, nil
}

// isEndUserID reports whether id has the form the control plane gives an end user: the prefix and 128 random bits in
// base32. A name that only begins with the same letter is not one.
func isEndUserID(id string) bool {
	random, ok := strings.CutPrefix(id, endUserSubjectPrefix)
	return ok && len(random) == 26 && strings.Trim(strings.ToLower(random), "abcdefghijklmnopqrstuvwxyz234567") == ""
}
