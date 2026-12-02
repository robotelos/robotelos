// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package conversationaccess

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

type protocolTokenClaims struct {
	Issuer   string `json:"iss"`
	Audience string `json:"aud"`
	Subject  string `json:"sub"`
	Account  string `json:"account"`
	Name     string `json:"name,omitempty"`
	// Role is the role the user holds in Account (membership as a claim, ADR-MA-009). Empty is omitted: a role is never asserted
	// unless the control plane read it.
	Role      string `json:"role,omitempty"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

func signProtocolToken(secret []byte, claims protocolTokenClaims) (string, error) {
	if len(secret) < 32 {
		return "", errors.New("protocol signing key must contain at least 32 bytes")
	}
	if claims.Issuer == "" || claims.Audience == "" || claims.Subject == "" || claims.Account == "" || claims.ExpiresAt <= claims.IssuedAt {
		return "", errors.New("protocol token claims are incomplete or invalid")
	}
	header, err := json.Marshal(struct {
		Algorithm string `json:"alg"`
		Type      string `json:"typ"`
	}{Algorithm: "HS256", Type: "JWT"})
	if err != nil {
		return "", fmt.Errorf("encode protocol token header: %w", err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("encode protocol token claims: %w", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, secret)
	if _, err := mac.Write([]byte(encoded)); err != nil {
		return "", fmt.Errorf("sign protocol token: %w", err)
	}
	return encoded + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}
