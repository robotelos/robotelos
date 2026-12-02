// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package conversationaccess

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	protocolauth "github.com/robotelos/robotelos/protocol/server/auth"
)

func TestSignProtocolToken(t *testing.T) {
	secret := []byte(strings.Repeat("k", 32))
	now := time.Now().Unix()
	claims := protocolTokenClaims{
		Issuer: "robotelos-web", Audience: "robotelos-gateway", Subject: "par_user",
		Account: "account", Name: "Ada", IssuedAt: now, ExpiresAt: now + 300,
	}
	token, err := signProtocolToken(secret, claims)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d parts, want 3", len(parts))
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	var header map[string]string
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		t.Fatal(err)
	}
	if header["alg"] != "HS256" || header["typ"] != "JWT" {
		t.Fatalf("unexpected JWT header: %v", header)
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var got protocolTokenClaims
	if err := json.Unmarshal(payloadBytes, &got); err != nil {
		t.Fatal(err)
	}
	if got != claims {
		t.Fatalf("claims = %+v, want %+v", got, claims)
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(signature, mac.Sum(nil)) {
		t.Fatal("token signature does not verify")
	}
	verifier, err := protocolauth.JWT(protocolauth.JWTConfig{Secret: secret, Issuer: claims.Issuer, Audience: claims.Audience})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := verifier.Authenticate(context.Background(), token)
	if err != nil {
		t.Fatalf("gateway JWT verifier rejected issued token: %v", err)
	}
	if principal.ID != claims.Subject || principal.Account != claims.Account || principal.Display != claims.Name {
		t.Fatalf("principal = %+v, want subject/account/display from claims", principal)
	}
}

func TestSignProtocolTokenRejectsInvalidInput(t *testing.T) {
	valid := protocolTokenClaims{Issuer: "iss", Audience: "aud", Subject: "sub", Account: "account", IssuedAt: 1, ExpiresAt: 2}
	tests := []struct {
		name   string
		secret []byte
		claims protocolTokenClaims
	}{
		{name: "short key", secret: []byte("short"), claims: valid},
		{name: "missing account", secret: []byte(strings.Repeat("k", 32)), claims: protocolTokenClaims{Issuer: "iss", Audience: "aud", Subject: "sub", IssuedAt: 1, ExpiresAt: 2}},
		{name: "invalid expiry", secret: []byte(strings.Repeat("k", 32)), claims: protocolTokenClaims{Issuer: "iss", Audience: "aud", Subject: "sub", Account: "account", IssuedAt: 2, ExpiresAt: 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := signProtocolToken(tt.secret, tt.claims); err == nil {
				t.Fatal("expected invalid input error")
			}
		})
	}
}
