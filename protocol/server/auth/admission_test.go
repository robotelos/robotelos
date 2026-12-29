// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth_test

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
)

const (
	credentialAudience = "robotelos:dev:fleet"
	identityAudience   = "robotelos-identity:dev:fleet"
	controlPlane       = "https://control"
	endUserType        = "robotelos-identity+jwt"
)

// door is a server's admission with two gateways of one account, one of another, and a person who signs in directly.
type door struct {
	admission *auth.Admission
	key       *ecdsa.PrivateKey
	rsaKey    *rsa.PrivateKey
}

func newDoor(t *testing.T) door {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	point, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{
			{"kty": "EC", "crv": "P-256", "kid": "k1", "x": base64.RawURLEncoding.EncodeToString(point[1:33]), "y": base64.RawURLEncoding.EncodeToString(point[33:])},
			jwkRSA("r1", &rsaKey.PublicKey),
		}})
	}))
	t.Cleanup(keys.Close)
	users, err := auth.EndUserTokens(auth.EndUserConfig{
		JWKSURL: keys.URL, Issuer: controlPlane, Audience: identityAudience, RefusedAudience: credentialAudience, LabelClaims: []string{"tier"},
	})
	if err != nil {
		t.Fatal(err)
	}
	jwt, err := auth.JWT(auth.JWTConfig{JWKSURL: keys.URL, Issuer: controlPlane, Audience: credentialAudience, RefusedAudience: identityAudience})
	if err != nil {
		t.Fatal(err)
	}
	static := map[string]server.Principal{
		"shop-token":  {ID: "par_gw-shop", Account: "acct_1"},
		"bank-token":  {ID: "par_gw-bank", Account: "acct_1"},
		"other-token": {ID: "par_gw-shop", Account: "acct_2"},
		"alice-token": {ID: "par_alice", Account: "acct_1"},
		"xeno-token":  {ID: "par_xeno", Account: "acct_1"},
	}
	a, err := auth.NewAdmission(auth.AdmissionConfig{
		Credentials: auth.Chain(jwt, auth.Static(static)),
		Gateways: []auth.CredentialID{
			{Account: "acct_1", ID: "par_gw-shop"},
			{Account: "acct_1", ID: "par_gw-bank"},
			{Account: "acct_2", ID: "par_gw-shop"},
			{Account: "acct_1", ID: "par_xgateway"},
		},
		Reserved: []string{"par_alice", "par_xeno"},
		EndUsers: users,
	})
	if err != nil {
		t.Fatal(err)
	}
	return door{admission: a, key: key, rsaKey: rsaKey}
}

type noEndUsers struct{ err error }

func (n noEndUsers) VerifyEndUser(context.Context, string) (auth.EndUser, error) {
	return auth.EndUser{}, n.err
}

type anyEndUser auth.EndUser

func (u anyEndUser) VerifyEndUser(context.Context, string) (auth.EndUser, error) {
	return auth.EndUser(u), nil
}

func signRSA(key *rsa.PrivateKey, signed string) string {
	sum := sha256.Sum256([]byte(signed))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func identityClaims(kv ...any) map[string]any {
	return with(map[string]any{
		"iss": controlPlane, "aud": identityAudience, "sub": "par_xuna", "account": "acct_1", "gateway": "par_gw-shop",
		"client_id": "shop-web", "jti": "t1", "ver": 1, "exp": time.Now().Add(5 * time.Minute).Unix(),
	}, kv...)
}

// sign signs with ES256 and the given type header.
func (d door) sign(typ string, claims map[string]any) string {
	signed := enc(map[string]string{"alg": "ES256", "kid": "k1", "typ": typ}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(signed))
	r, s, _ := ecdsa.Sign(rand.Reader, d.key, sum[:])
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (d door) admit(t *testing.T, credential string, identity ...string) (server.Principal, error) {
	t.Helper()
	for i := range identity {
		identity[i] = "Bearer " + identity[i]
	}
	return d.admission.Admit(t.Context(), []string{"Bearer " + credential}, identity)
}

func TestAGatewayIsAdmittedAsTheEndUserOfTheIdentityTokenIssuedToIt(t *testing.T) {
	d := newDoor(t)
	p, err := d.admit(t, "shop-token", d.sign(endUserType, identityClaims("tier", "beta")))
	if err != nil || p.CallerClass != auth.CallerGateway || p.Account != "acct_1" || p.Claims["tier"] != "beta" ||
		p.ID != "par_xuna" || p.Display != "par_xuna" || p.Via != "gateway:par_gw-shop" {
		t.Fatalf("principal = %+v, err = %v", p, err)
	}
}

func TestAPersonWhoSignsInDirectlyIsAdmittedWithoutAnIdentityToken(t *testing.T) {
	d := newDoor(t)
	p, err := d.admit(t, "alice-token")
	if err != nil || p.ID != "par_alice" || p.CallerClass != "" || p.Via != server.ViaDirect {
		t.Fatalf("principal = %+v, err = %v", p, err)
	}
	token := d.sign("JWT", with(identityClaims(), "aud", credentialAudience, "sub", "par_bob"))
	if p, err = d.admit(t, token); err != nil || p.ID != "par_bob" {
		t.Fatalf("with a JWT: principal = %+v, err = %v", p, err)
	}
}

// Conversations belong to an id. The issuer of the credentials may choose ids freely, so where gateways act for end users it
// cannot hand out one of theirs. A name that only begins with the same letters stays usable.
func TestADirectCredentialWithTheIDOfAnEndUserIsRefused(t *testing.T) {
	d := newDoor(t)
	const endUser = "par_xabcdefghijklmnopqrstuvwx27"
	direct := func(sub string) string {
		return d.sign("JWT", with(identityClaims(), "aud", credentialAudience, "sub", sub))
	}
	for _, sub := range []string{endUser, "par_x" + strings.ToUpper(endUser[len("par_x"):])} {
		if _, err := d.admit(t, direct(sub)); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%s: err = %v, want refused", sub, err)
		}
	}
	for _, sub := range []string{"par_xavier", endUser + "a", "par_xabcdefghijklmnopqrstuvwx-7"} {
		if p, err := d.admit(t, direct(sub)); err != nil || p.ID != sub {
			t.Errorf("%s: principal = %+v, err = %v", sub, p, err)
		}
	}
	if p, err := d.admit(t, "shop-token", d.sign(endUserType, identityClaims("sub", endUser))); err != nil || p.ID != endUser {
		t.Errorf("through the gateway: principal = %+v, err = %v", p, err)
	}
	withoutGateways, err := auth.NewAdmission(auth.AdmissionConfig{Credentials: auth.Static(map[string]server.Principal{"t": {ID: endUser, Account: "acct_1"}})})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := withoutGateways.Admit(t.Context(), []string{"Bearer t"}, nil); err != nil {
		t.Errorf("without gateways: %v", err)
	}
}

func TestAnIdentityTokenIsRefused(t *testing.T) {
	d := newDoor(t)
	for name, token := range map[string]string{
		"not a token":                        "garbage",
		"the credential itself":              "shop-token",
		"another gateway's credential":       "bank-token",
		"another account":                    d.sign(endUserType, identityClaims("account", "acct_2")),
		"issued to another gateway":          d.sign(endUserType, identityClaims("gateway", "par_gw-bank")),
		"no gateway":                         d.sign(endUserType, identityClaims("gateway", nil)),
		"no client":                          d.sign(endUserType, identityClaims("client_id", nil)),
		"no token id":                        d.sign(endUserType, identityClaims("jti", nil)),
		"no version":                         d.sign(endUserType, identityClaims("ver", nil)),
		"another version":                    d.sign(endUserType, identityClaims("ver", 2)),
		"bound to a key":                     d.sign(endUserType, identityClaims("cnf", map[string]string{"jkt": "x"})),
		"bound to a key, empty":              d.sign(endUserType, with(identityClaims(), "cnf", json.RawMessage("null"))),
		"expired":                            d.sign(endUserType, identityClaims("exp", time.Now().Add(-time.Hour).Unix())),
		"another issuer":                     d.sign(endUserType, identityClaims("iss", "https://idp")),
		"another audience":                   d.sign(endUserType, identityClaims("aud", "robotelos-identity:stg:fleet")),
		"both audiences":                     d.sign(endUserType, identityClaims("aud", []string{identityAudience, credentialAudience})),
		"a member, not an end user":          d.sign(endUserType, identityClaims("sub", "par_6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f")),
		"a subject without the prefix":       d.sign(endUserType, identityClaims("sub", "xuna")),
		"only the prefix as subject":         d.sign(endUserType, identityClaims("sub", "par_x")),
		"the id of a static token":           d.sign(endUserType, identityClaims("sub", "par_xeno")),
		"the id of a gateway credential":     d.sign(endUserType, identityClaims("sub", "par_xgateway")),
		"a conversation token":               d.sign("JWT", identityClaims("aud", credentialAudience)),
		"the type of a conversation token":   d.sign("JWT", identityClaims()),
		"signed with a shared secret":        hs256(identityClaims()),
		"signed with RSA by the same issuer": rs256(d.rsaKey, "r1", identityClaims()),
	} {
		if _, err := d.admit(t, "shop-token", token); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%s: err = %v, want refused", name, err)
		}
	}
}

// An RSA key in the published set verifies a credential, but never an identity token, whatever its type header says.
func TestAnIdentityTokenIsSignedWithES256Only(t *testing.T) {
	d := newDoor(t)
	signed := enc(map[string]string{"alg": "RS256", "kid": "r1", "typ": endUserType}) + "." + enc(identityClaims())
	if _, err := d.admit(t, "shop-token", signRSA(d.rsaKey, signed)); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("err = %v, want refused", err)
	}
}

func TestAGatewayNeedsExactlyOneIdentityToken(t *testing.T) {
	d := newDoor(t)
	good := d.sign(endUserType, identityClaims())
	if _, err := d.admit(t, "shop-token"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("without one: %v", err)
	}
	if _, err := d.admit(t, "shop-token", good, good); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("with two: %v", err)
	}
	if _, err := d.admission.Admit(t.Context(), []string{"Bearer shop-token"}, []string{good}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("without the Bearer scheme: %v", err)
	}
	if _, err := d.admission.Admit(t.Context(), []string{"Bearer alice-token", "Bearer shop-token"}, nil); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("with two credentials: %v", err)
	}
	if _, err := d.admission.Admit(t.Context(), []string{"Basic eA==", "Bearer alice-token"}, nil); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("with two credentials of different schemes: %v", err)
	}
	if _, err := d.admission.Admit(t.Context(), nil, []string{"Bearer " + good}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("without a credential: %v", err)
	}
}

// A gateway that nobody marked must not go unnoticed: any identity header refuses the request, also a malformed one.
func TestAnIdentityWithAnUnmarkedCredentialIsRefusedNotIgnored(t *testing.T) {
	d := newDoor(t)
	for _, identity := range []string{"Bearer " + d.sign(endUserType, identityClaims()), "garbage", ""} {
		if _, err := d.admission.Admit(t.Context(), []string{"Bearer alice-token"}, []string{identity}); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("identity %q: err = %v, want refused", identity, err)
		}
	}
}

func TestAnIdentityTokenIsNotACredential(t *testing.T) {
	d := newDoor(t)
	for name, aud := range map[string]any{"its own audience": identityAudience, "both audiences": []string{credentialAudience, identityAudience}} {
		if _, err := d.admit(t, d.sign(endUserType, identityClaims("aud", aud))); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%s: err = %v, want refused", name, err)
		}
	}
}

// One credential marked in one account says nothing about the same id in another.
func TestAMarkHoldsInItsAccountOnly(t *testing.T) {
	a, err := auth.NewAdmission(auth.AdmissionConfig{
		Credentials: auth.Static(map[string]server.Principal{"t1-token": {ID: "par_gw", Account: "acct_1"}, "t2-token": {ID: "par_gw", Account: "acct_2"}}),
		Gateways:    []auth.CredentialID{{Account: "acct_1", ID: "par_gw"}},
		EndUsers:    noEndUsers{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Admit(t.Context(), []string{"Bearer t1-token"}, nil); err == nil {
		t.Error("the marked credential was admitted alone")
	}
	if _, err := a.Admit(t.Context(), []string{"Bearer t2-token"}, nil); err != nil {
		t.Errorf("the credential of the other account: %v", err)
	}
}

func TestTheOutageOfTheKeyServerIsReportedAsItself(t *testing.T) {
	outage := errors.New("key server away")
	a, err := auth.NewAdmission(auth.AdmissionConfig{
		Credentials: auth.Static(map[string]server.Principal{"shop-token": {ID: "par_gw", Account: "acct_1"}}),
		Gateways:    []auth.CredentialID{{Account: "acct_1", ID: "par_gw"}},
		EndUsers:    noEndUsers{err: outage},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Admit(t.Context(), []string{"Bearer shop-token"}, []string{"Bearer x"}); !errors.Is(err, outage) || errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("err = %v, want the outage", err)
	}
}

// A refresh carries one token, so a gateway cannot say with it for whom it goes on.
func TestARefreshIsRefusedForAGatewayAndWorksForAPerson(t *testing.T) {
	d := newDoor(t)
	if _, err := d.admission.Reauthenticate(t.Context(), "shop-token"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("gateway: %v, want refused", err)
	}
	if p, err := d.admission.Reauthenticate(t.Context(), "alice-token"); err != nil || p.ID != "par_alice" || p.Via != server.ViaDirect {
		t.Errorf("person: %+v, %v", p, err)
	}
}

func TestAnAdmissionThatCannotCheckItsGatewaysIsNotBuilt(t *testing.T) {
	static := auth.Static(nil)
	for name, cfg := range map[string]auth.AdmissionConfig{
		"no credentials":           {},
		"gateway without verifier": {Credentials: static, Gateways: []auth.CredentialID{{Account: "a", ID: "b"}}},
		"gateway without account":  {Credentials: static, Gateways: []auth.CredentialID{{ID: "b"}}, EndUsers: noEndUsers{}},
	} {
		if _, err := auth.NewAdmission(cfg); err == nil {
			t.Errorf("%s: built", name)
		}
	}
	ok := auth.EndUserConfig{JWKSURL: "u", Issuer: "i", Audience: "a", RefusedAudience: "b"}
	for name, change := range map[string]func(*auth.EndUserConfig){
		"no keys":       func(c *auth.EndUserConfig) { c.JWKSURL = "" },
		"no issuer":     func(c *auth.EndUserConfig) { c.Issuer = "" },
		"no audience":   func(c *auth.EndUserConfig) { c.Audience = "" },
		"same audience": func(c *auth.EndUserConfig) { c.RefusedAudience = c.Audience },
	} {
		cfg := ok
		change(&cfg)
		if _, err := auth.EndUserTokens(cfg); err == nil {
			t.Errorf("%s: built", name)
		}
	}
}

// Whichever token ends first ends the connection: a static credential has no end of its own.
func TestAGatewayConnectionEndsWithTheTokenThatExpiresFirst(t *testing.T) {
	early, late := time.Now().Add(time.Minute), time.Now().Add(time.Hour)
	for name, c := range map[string]struct{ credential, user, want time.Time }{
		"static credential":   {time.Time{}, early, early},
		"identity is first":   {late, early, early},
		"credential is first": {early, late, early},
	} {
		a, err := auth.NewAdmission(auth.AdmissionConfig{
			Credentials: auth.Static(map[string]server.Principal{"shop-token": {ID: "par_gw", Account: "acct_1", ExpiresAt: c.credential}}),
			Gateways:    []auth.CredentialID{{Account: "acct_1", ID: "par_gw"}},
			EndUsers:    anyEndUser{Principal: server.Principal{ID: "par_xuna", Account: "acct_1", ExpiresAt: c.user}, Gateway: "par_gw"},
		})
		if err != nil {
			t.Fatal(err)
		}
		p, err := a.Admit(t.Context(), []string{"Bearer shop-token"}, []string{"Bearer una"})
		if err != nil || !p.ExpiresAt.Equal(c.want) {
			t.Errorf("%s: ends at %v (%v), want %v", name, p.ExpiresAt, err, c.want)
		}
		if _, err := a.Admit(t.Context(), []string{"Bearer shop-token"}, []string{"Bearer shop-token"}); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%s: the credential was accepted as its own end user: %v", name, err)
		}
	}
}

// What an authenticator says about how the person came is not believed.
func TestThePathIsNotTheAuthenticatorsToSay(t *testing.T) {
	a, err := auth.NewAdmission(auth.AdmissionConfig{Credentials: auth.Static(map[string]server.Principal{
		"alice-token": {ID: "par_alice", Account: "acct_1", CallerClass: auth.CallerGateway, Channel: "ws", Via: "gateway:forged"},
	})})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := a.Admit(t.Context(), []string{"Bearer alice-token"}, nil); err != nil || p.CallerClass != "" || p.Channel != "" || p.Via != server.ViaDirect {
		t.Fatalf("principal = %+v, err = %v", p, err)
	}
}
