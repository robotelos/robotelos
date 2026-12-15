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

	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

// ErrNotConfigured means neither a signer nor a shared secret of at least 32 bytes is configured, or no fleet resolver.
var ErrNotConfigured = errors.New("conversation access is not configured")

var (
	// ErrInvalidRequest means the environment is not dev, stg or prod, or the fleet id is not a UUID.
	ErrInvalidRequest = errors.New("invalid conversation token request")
	// ErrEnvironmentUnavailable means the environment is not one of the account's enabled environments.
	ErrEnvironmentUnavailable = errors.New("the environment is not one of the account's enabled environments")
	// ErrFleetNotFound means no active fleet granted to the account serves the environment with this id. An unknown,
	// foreign, disabled or wrong-class fleet looks alike.
	ErrFleetNotFound = errors.New("no active fleet of this account serves the environment")
	// ErrFleetAmbiguous means no fleet was named and more than one fleet serves the environment.
	ErrFleetAmbiguous = errors.New("more than one fleet serves the environment; name the fleet")
	// ErrProductionNeedsSigner means the control plane signs with a shared secret only, which a production token never uses.
	ErrProductionNeedsSigner = errors.New("production conversation tokens need an asymmetric signing key")
)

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

// FleetResolver names the fleet a token is for. It returns the id of the active fleet granted to the account that serves the
// environment: the one named by fleetID, or, when fleetID is empty, the only such fleet. It returns ErrEnvironmentUnavailable,
// ErrFleetNotFound or ErrFleetAmbiguous when there is none or more than one.
type FleetResolver interface {
	ResolveFleet(ctx context.Context, accountID, environment, fleetID string) (string, error)
}

// Request names the account, the environment (dev, stg or prod) and optionally the fleet the token is for.
type Request struct {
	AccountID   string
	Environment string
	FleetID     string
}

// Audience is the audience of a token for one environment of one fleet: the base audience, the environment and the fleet
// id. A gateway composes the same value from its own settings, so a token is accepted only where it was meant to be.
func Audience(base, environment, fleetID string) string {
	return base + ":" + environment + ":" + fleetID
}

// Config holds the signing key and the claims the gateway verifies. A Signer is preferred; the shared Secret (HS256)
// remains for deployments that have not migrated, and is never used when a Signer is set.
type Config struct {
	Signer Signer
	Secret []byte
	// Fleets resolves the fleet of a token. Without it Issue reports ErrNotConfigured.
	Fleets FleetResolver
	Issuer string
	// Audience is the base audience; a token carries Audience(base, environment, fleet).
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

// Issue returns a token for the caller in the account, only when the caller is a member, for one environment of one fleet:
// the environment must be enabled for the account and the fleet active, granted to the account and of the class that serves
// the environment. The token's audience names both, so no other gateway accepts it.
func (i *Issuer) Issue(ctx context.Context, principal apiidentity.Principal, request Request) (Token, error) {
	if !validEnvironment(request.Environment) {
		return Token{}, fmt.Errorf("%w: the environment must be dev, stg or prod", ErrInvalidRequest)
	}
	if request.FleetID != "" && !core.IsUUID(request.FleetID) {
		return Token{}, fmt.Errorf("%w: the fleet must be given by its id", ErrInvalidRequest)
	}
	if (i.config.Signer == nil && len(i.config.Secret) < 32) || i.config.Fleets == nil {
		return Token{}, ErrNotConfigured
	}
	if request.Environment == "prod" && i.config.Signer == nil {
		return Token{}, ErrProductionNeedsSigner
	}
	account, err := i.selector.SelectableAccount(ctx, principal.UserID, request.AccountID)
	if err != nil {
		return Token{}, fmt.Errorf("authorize conversation access: %w", err)
	}
	fleetID, err := i.config.Fleets.ResolveFleet(ctx, account.ID, request.Environment, strings.ToLower(request.FleetID))
	if err != nil {
		return Token{}, fmt.Errorf("resolve the fleet of a conversation token: %w", err)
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
		Issuer: i.config.Issuer, Audience: Audience(i.config.Audience, request.Environment, fleetID), Subject: participantID,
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

func validEnvironment(environment string) bool {
	return environment == "dev" || environment == "stg" || environment == "prod"
}
