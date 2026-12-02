// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package conversationaccess issues the short-lived credential a client uses
// to join conversations of one account. It is transport independent: the
// Control API, and later the CLI and MCP adapters, call the same operation.
package conversationaccess

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

// ErrNotConfigured means neither a signer nor a shared secret of at least 32 bytes is configured.
var ErrNotConfigured = errors.New("conversation access is not configured")

const tokenLifetime = 5 * time.Minute

// AccountSelector confirms that a user holds a persisted membership.
type AccountSelector interface {
	SelectableAccount(ctx context.Context, userID, accountID string) (accounts.Account, error)
}

// Signer signs the claims of a token as a compact JWT. signingkeys.Ring is the asymmetric signer: the gateway then needs
// only the published public keys.
type Signer interface {
	Sign(claims any) (string, error)
}

// Config holds the signing key and the claims the gateway verifies. A Signer is preferred; the shared Secret (HS256)
// remains for deployments that have not migrated, and is never used when a Signer is set.
type Config struct {
	Signer   Signer
	Secret   []byte
	Issuer   string
	Audience string
	// Now is replaceable in tests; it defaults to the wall clock.
	Now func() time.Time
}

// Token is the issued credential and the identity it carries.
type Token struct {
	AccessToken   string
	TokenType     string
	ExpiresAt     time.Time
	ParticipantID string
	AccountID     string
}

// Issuer signs conversation access tokens for members of an account.
type Issuer struct {
	selector AccountSelector
	config   Config
}

// New validates the dependencies. A missing or short key is not an error here:
// Issue reports ErrNotConfigured so a deployment without conversations still starts.
func New(selector AccountSelector, config Config) (*Issuer, error) {
	if selector == nil {
		return nil, errors.New("account selector is required")
	}
	if config.Issuer == "" {
		config.Issuer = "robotelos-web"
	}
	if config.Audience == "" {
		config.Audience = "robotelos-gateway"
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	return &Issuer{selector: selector, config: config}, nil
}

// Issue returns a token for the caller in the account, only when the caller is a member.
func (i *Issuer) Issue(ctx context.Context, principal apiidentity.Principal, accountID string) (Token, error) {
	if i.config.Signer == nil && len(i.config.Secret) < 32 {
		return Token{}, ErrNotConfigured
	}
	account, err := i.selector.SelectableAccount(ctx, principal.UserID, accountID)
	if err != nil {
		return Token{}, fmt.Errorf("authorize conversation access: %w", err)
	}
	participantID := principal.UserID
	if !strings.HasPrefix(participantID, "par_") {
		participantID = "par_" + participantID
	}
	displayName := principal.DisplayName
	if displayName == "" {
		displayName = principal.Email
	}
	now := i.config.Now().UTC()
	expiresAt := now.Add(tokenLifetime)
	claims := protocolTokenClaims{
		Issuer: i.config.Issuer, Audience: i.config.Audience, Subject: participantID,
		Account: account.ID, Name: displayName, Role: account.AccountRole, IssuedAt: now.Unix(), ExpiresAt: expiresAt.Unix(),
	}
	token, err := i.sign(claims)
	if err != nil {
		return Token{}, fmt.Errorf("issue conversation access token: %w", err)
	}
	return Token{AccessToken: token, TokenType: "Bearer", ExpiresAt: expiresAt, ParticipantID: participantID, AccountID: account.ID}, nil
}

func (i *Issuer) sign(claims protocolTokenClaims) (string, error) {
	if i.config.Signer != nil {
		if claims.Issuer == "" || claims.Audience == "" || claims.Subject == "" || claims.Account == "" || claims.ExpiresAt <= claims.IssuedAt {
			return "", errors.New("protocol token claims are incomplete or invalid")
		}
		return i.config.Signer.Sign(claims)
	}
	return signProtocolToken(i.config.Secret, claims)
}
