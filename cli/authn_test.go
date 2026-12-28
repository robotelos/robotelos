// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"crypto/rand"
	"crypto/rsa"
	"strings"
	"testing"
	"time"
)

// The CLI's test API server authenticates with the real bearer authenticator, and it fails closed: a token with a forged
// signature, an expired token or a token for another audience reaches no RPC. Each case also runs the same claims with
// only the broken property fixed, which must pass, so a refusal is for that property and not for anything else.
func TestTheTestAPIServerRefusesTokensTheIdentityProviderWouldNotAccept(t *testing.T) {
	forger, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		bad, good func(e *cliEnv) string
	}{
		"forged signature": {
			bad:  func(e *cliEnv) string { return e.idp.sign(t, forger, e.idp.claims("user-1")) },
			good: func(e *cliEnv) string { return e.idp.sign(t, e.idp.key, e.idp.claims("user-1")) },
		},
		"expired": {
			bad: func(e *cliEnv) string {
				return e.idp.token(t, map[string]any{"exp": time.Now().Add(-time.Hour).Unix()})
			},
			good: func(e *cliEnv) string {
				return e.idp.token(t, map[string]any{"exp": time.Now().Add(time.Hour).Unix()})
			},
		},
		"wrong audience": {
			bad:  func(e *cliEnv) string { return e.idp.token(t, map[string]any{"aud": "another-api"}) },
			good: func(e *cliEnv) string { return e.idp.token(t, map[string]any{"aud": testAudience}) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			e.useToken(c.bad(e))
			_, _, err := e.run("whoami")
			if err == nil {
				t.Fatal("whoami with a refused token succeeded")
			}
			if !strings.Contains(err.Error(), "invalid bearer token") {
				t.Errorf("err = %v, want the authenticator's refusal", err)
			}
			if calls := e.api.lastCalls(); len(calls) != 0 {
				t.Errorf("a refused token reached %v", calls)
			}
			e.useToken(c.good(e))
			if _, stderr, err := e.run("whoami"); err != nil {
				t.Fatalf("the same token with only %s fixed was refused: %v (%s)", name, err, stderr)
			}
			if p := e.api.caller(); p.UserID != "user-1" {
				t.Errorf("caller = %+v, want the token's subject", p)
			}
		})
	}
}
