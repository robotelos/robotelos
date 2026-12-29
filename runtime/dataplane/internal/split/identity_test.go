// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

var identityKey = []byte("0123456789abcdef0123456789abcdef")

// userToken signs the end user's token the way an identity provider would, with a test key.
func userToken(key []byte, claims map[string]any) string {
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	signed := enc(map[string]string{"alg": "HS256", "typ": "JWT"}) + "." + enc(claims)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func userClaims(extra map[string]any) map[string]any {
	c := map[string]any{"sub": "u1", "account": "acct_1", "iss": "https://idp", "aud": "robotelos", "exp": float64(time.Now().Add(time.Hour).Unix())}
	maps.Copy(c, extra)
	return c
}

// route is the path of the claims in miniature: a token arrives, is verified (who may send it is the business of
// auth.Admission), and the claims it carries become the labels the candidate's match is evaluated over.
func route(t *testing.T, header string, percent int, conversationID string) split.Variant {
	t.Helper()
	authn, err := auth.JWT(auth.JWTConfig{Secret: identityKey, Issuer: "https://idp", Audience: "robotelos", LabelClaims: []string{"tier"}})
	if err != nil {
		t.Fatal(err)
	}
	var got split.Variant
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attrs := split.Attributes{}
		if tok := strings.TrimSpace(r.Header.Get("X-Auth-Identity")); tok != "" {
			p, err := authn.Authenticate(r.Context(), strings.TrimPrefix(tok, "Bearer "))
			if err != nil {
				http.Error(w, "unauthenticated", http.StatusUnauthorized)
				return
			}
			attrs.Labels = p.Claims
		}
		c, err := split.Select(active(percent, "tier=beta"), split.Conversation{ID: conversationID, Attributes: attrs})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		got = c.Variant
	})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
	if header != "" {
		req.Header.Set("X-Auth-Identity", header)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == http.StatusUnauthorized {
		return "unauthenticated"
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	return got
}

func TestACanaryMatchesTheTierClaimOfTheEndUsersToken(t *testing.T) {
	beta := "Bearer " + userToken(identityKey, userClaims(map[string]any{"tier": "beta"}))
	free := "Bearer " + userToken(identityKey, userClaims(map[string]any{"tier": "free"}))
	none := userToken(identityKey, userClaims(nil))
	for name, tc := range map[string]struct {
		header string
		want   split.Variant
	}{
		"a beta user":            {beta, split.Candidate},
		"a free user":            {free, split.Stable},
		"a token without a tier": {none, split.Stable},
		"no token":               {"", split.Stable},
	} {
		if got := route(t, tc.header, 100, "c1"); got != tc.want {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestAForgedOrExpiredTokenNeverReachesTheCandidate(t *testing.T) {
	wrongKey := userToken([]byte("ffffffffffffffffffffffffffffffff"), userClaims(map[string]any{"tier": "beta"}))
	expired := userToken(identityKey, userClaims(map[string]any{"tier": "beta", "exp": float64(time.Now().Add(-time.Hour).Unix())}))
	valid := userToken(identityKey, userClaims(map[string]any{"tier": "free"}))
	parts := strings.Split(valid, ".")
	tampered := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"u1","account":"acct_1","iss":"https://idp","aud":"robotelos","tier":"beta","exp":9999999999}`)) + "." + parts[2]
	for name, tok := range map[string]string{"another key": wrongKey, "expired": expired, "tampered payload": tampered} {
		if got := route(t, tok, 100, "c1"); got != "unauthenticated" {
			t.Errorf("%s: got %v, want the request refused", name, got)
		}
	}
}

func TestThePercentageAppliesWithinTheUsersWhoseTokenMatches(t *testing.T) {
	beta := userToken(identityKey, userClaims(map[string]any{"tier": "beta"}))
	free := userToken(identityKey, userClaims(map[string]any{"tier": "free"}))
	candidates := 0
	for i := range 1000 {
		id := "conv-" + strconv.Itoa(i)
		if route(t, beta, 50, id) == split.Candidate {
			candidates++
		}
		if route(t, free, 50, id) != split.Stable {
			t.Fatal("a free user got the candidate")
		}
	}
	if candidates < 420 || candidates > 580 {
		t.Fatalf("candidate share among beta users: %d of 1000", candidates)
	}
}

func TestATokenClaimCannotSetAnAttributeTheServerOwns(t *testing.T) {
	authn, err := auth.JWT(auth.JWTConfig{Secret: identityKey, Issuer: "https://idp", Audience: "robotelos", LabelClaims: []string{"robotelos.io/channel"}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := authn.Authenticate(t.Context(), userToken(identityKey, userClaims(map[string]any{"robotelos.io/channel": "preview"})))
	if err != nil {
		t.Fatal(err)
	}
	_, err = split.Select(active(100, "robotelos.io/channel=preview"), split.Conversation{ID: "c", Attributes: split.Attributes{Channel: "web", Labels: p.Claims}})
	if err == nil {
		t.Fatal("a token claim set a server-owned attribute")
	}
}
