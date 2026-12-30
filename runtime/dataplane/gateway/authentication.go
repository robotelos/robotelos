// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/principalid"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
)

// loadGatewayCredentials reads which JWT credentials act for end users and checks the settings of their identity tokens.
// A credential marked in the tokens file is checked by Admission, which reads that file.
func loadGatewayCredentials(getenv func(string) string, cfg *Config, problems []string) []string {
	if v := strings.TrimSpace(getenv("ROBOTELOS_GATEWAY_CREDENTIALS")); v != "" {
		for entry := range strings.SplitSeq(v, ",") {
			account, id, ok := strings.Cut(strings.TrimSpace(entry), "/")
			if !ok || account == "" || !principalid.Valid(id) || strings.ContainsAny(account+id, "/ \t\r\n") {
				problems = append(problems, fmt.Sprintf("ROBOTELOS_GATEWAY_CREDENTIALS: %q is not account/id, for example acct_1/par_gw-shop", entry))
				continue
			}
			cfg.GatewayCredentials = append(cfg.GatewayCredentials, auth.CredentialID{Account: account, ID: id})
		}
		if cfg.JWTSecretFile == "" && cfg.JWTJWKSURL == "" {
			problems = append(problems, "ROBOTELOS_GATEWAY_CREDENTIALS needs JWT authentication (ROBOTELOS_GATEWAY_JWT_SECRET_FILE or ROBOTELOS_GATEWAY_JWT_JWKS_URL); a development token is marked in the tokens file")
		}
	}
	if err := cfg.checkIdentity(len(cfg.GatewayCredentials) > 0); err != nil {
		problems = append(problems, err.Error())
	}
	return problems
}

// checkIdentity reports settings of the identity tokens that are missing or that would let one token serve both as a
// credential and as an identity.
func (c Config) checkIdentity(marked bool) error {
	set := 0
	for _, v := range []string{c.IdentityJWKSURL, c.IdentityIssuer, c.IdentityAudience} {
		if v != "" {
			set++
		}
	}
	const names = "ROBOTELOS_GATEWAY_IDENTITY_JWT_JWKS_URL, ROBOTELOS_GATEWAY_IDENTITY_JWT_ISSUER and ROBOTELOS_GATEWAY_IDENTITY_JWT_AUDIENCE"
	switch {
	case set == 0 && marked:
		return errors.New("a credential is marked as a gateway that acts for end users, so their identity tokens must be verified: set " + names)
	case set != 0 && set != 3:
		return errors.New("set all of " + names + ", or none")
	case set == 3 && c.IdentityAudience == c.JWTAudience:
		return errors.New("ROBOTELOS_GATEWAY_IDENTITY_JWT_AUDIENCE must differ from ROBOTELOS_GATEWAY_JWT_AUDIENCE: an identity token must not be a credential")
	}
	return nil
}

// devTokens is the content of the tokens file.
type devTokens struct {
	principals map[string]server.Principal // by token
	gateways   []auth.CredentialID         // those marked with "gateway": true
}

// loadTokens reads the development tokens file:
//
//	{"tokens": {
//	  "a-long-random-token":  {"id": "par_alice", "account": "acct_1", "display": "Alice"},
//	  "another-random-token": {"id": "par_gw-shop", "account": "acct_1", "gateway": true}}}
//
// Every principal needs an id and an account, because conversations belong to the account of the principal that creates
// them. "gateway" marks a credential that acts for end users.
func loadTokens(path string) (devTokens, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return devTokens{}, fmt.Errorf("read tokens file: %w", err)
	}
	var f struct {
		Tokens map[string]struct {
			ID      string `json:"id"`
			Account string `json:"account"`
			Display string `json:"display"`
			Gateway bool   `json:"gateway"`
		} `json:"tokens"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return devTokens{}, fmt.Errorf("parse tokens file %s: %w", path, err)
	}
	if len(f.Tokens) == 0 {
		return devTokens{}, fmt.Errorf("tokens file %s lists no tokens", path)
	}
	out := devTokens{principals: make(map[string]server.Principal, len(f.Tokens))}
	marks := map[auth.CredentialID]bool{}
	for tok, p := range f.Tokens {
		id := auth.CredentialID{Account: p.Account, ID: p.ID}
		before, seen := marks[id]
		switch {
		case len(tok) < 8:
			return devTokens{}, fmt.Errorf("tokens file %s: a token is shorter than 8 characters", path)
		case p.ID == "" || p.Account == "":
			return devTokens{}, fmt.Errorf("tokens file %s: every token needs an id and an account", path)
		case seen && before != p.Gateway: // the mark is on the principal, so it cannot hold for one of its tokens only
			return devTokens{}, fmt.Errorf("tokens file %s: %s/%s is marked as a gateway on one token and not on another", path, p.Account, p.ID)
		}
		marks[id] = p.Gateway
		if p.Gateway && !seen {
			out.gateways = append(out.gateways, id)
		}
		out.principals[tok] = server.Principal{ID: p.ID, Account: p.Account, Display: p.Display}
	}
	return out, nil
}

// Admission builds the authentication the configuration asks for: the credentials are JWTs, development tokens or both
// (tried in that order), and those marked as gateways must bring the identity token of their end user.
func (c Config) Admission() (*auth.Admission, error) {
	var (
		providers []auth.Authenticator
		out       = auth.AdmissionConfig{Gateways: c.GatewayCredentials}
	)
	if c.JWTSecretFile != "" || c.JWTJWKSURL != "" {
		j, err := c.jwt()
		if err != nil {
			return nil, err
		}
		providers = append(providers, j)
	}
	if c.TokensFile != "" {
		tokens, err := loadTokens(c.TokensFile)
		if err != nil {
			return nil, err
		}
		providers = append(providers, auth.Static(tokens.principals))
		out.Gateways = append(append([]auth.CredentialID{}, out.Gateways...), tokens.gateways...)
		for _, p := range tokens.principals {
			out.Reserved = append(out.Reserved, p.ID)
		}
	}
	if len(providers) == 0 {
		return nil, errors.New("gateway: no authentication configured")
	}
	out.Credentials = auth.Chain(providers...)
	if err := c.checkIdentity(len(out.Gateways) > 0); err != nil {
		return nil, fmt.Errorf("gateway: %w", err)
	}
	if c.IdentityAudience != "" {
		users, err := c.endUsers()
		if err != nil {
			return nil, err
		}
		out.EndUsers = users
	}
	admission, err := auth.NewAdmission(out)
	if err != nil {
		return nil, fmt.Errorf("gateway: %w", err)
	}
	return admission, nil
}

// audience composes the audience a token must carry from a base audience. It names the environment and the fleet of this
// gateway; without either there is none, so no gateway falls back to the bare base audience.
func (c Config) audience(base string) (string, error) {
	if !jwtEnvironment(c.Environment) {
		return "", errors.New("gateway: JWT authentication needs the environment dev, stg or prod")
	}
	fleetID, err := canonicalFleetID(c.FleetID)
	if err != nil || fleetID != c.FleetID {
		return "", errors.New("gateway: JWT authentication needs the fleet id (a UUID in canonical form)")
	}
	return base + ":" + c.Environment + ":" + fleetID, nil
}

// jwt builds the verifier of the JWT credentials.
func (c Config) jwt() (auth.Authenticator, error) {
	audience, err := c.audience(c.JWTAudience)
	if err != nil {
		return nil, err
	}
	if c.Environment == protocol.EnvironmentProd && c.JWTSecretFile != "" {
		return nil, errors.New("gateway: a prod gateway verifies only published keys, not a shared secret")
	}
	jc := auth.JWTConfig{JWKSURL: c.JWTJWKSURL, Issuer: c.JWTIssuer, Audience: audience, LabelClaims: c.JWTLabelClaims}
	if c.IdentityAudience != "" {
		if jc.RefusedAudience, err = c.audience(c.IdentityAudience); err != nil {
			return nil, err
		}
	}
	if c.JWTSecretFile != "" {
		secret, err := os.ReadFile(c.JWTSecretFile)
		if err != nil {
			return nil, fmt.Errorf("read the JWT secret: %w", err)
		}
		jc.Secret = bytes.TrimSpace(secret)
	}
	return auth.JWT(jc)
}

// endUsers builds the verifier of the end users' identity tokens.
func (c Config) endUsers() (auth.EndUserVerifier, error) {
	audience, err := c.audience(c.IdentityAudience)
	if err != nil {
		return nil, err
	}
	ec := auth.EndUserConfig{JWKSURL: c.IdentityJWKSURL, Issuer: c.IdentityIssuer, Audience: audience, LabelClaims: c.JWTLabelClaims}
	if c.JWTAudience != "" {
		if ec.RefusedAudience, err = c.audience(c.JWTAudience); err != nil {
			return nil, err
		}
	}
	return auth.EndUserTokens(ec)
}
