// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationgrant_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
	"github.com/robotelos/robotelos/runtime/internal/domain/jwks"
	"github.com/robotelos/robotelos/runtime/internal/domain/participationgrant"
	"github.com/robotelos/robotelos/runtime/internal/domain/participationgrant/participationgranttest"
)

const (
	installation = "lab1"
	issuerName   = "robotelos-web"
	maxStay      = time.Hour
)

var now = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func config(i *participationgranttest.Issuer) participationgrant.Config {
	return participationgrant.Config{
		Keys:         func(context.Context) ([]byte, error) { return i.JWKS(), nil },
		Installation: installation, Issuer: issuerName, MaxStay: maxStay,
		Now: func() time.Time { return now },
	}
}

func verifier(t *testing.T, c participationgrant.Config) *participationgrant.Verifier {
	t.Helper()
	v, err := participationgrant.NewVerifier(c)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func invite() map[string]any {
	return participationgranttest.InviteClaims(installation, issuerName, now)
}

// change returns a copy of claims in which the entries of set are replaced; a nil value removes the claim.
func change(claims, set map[string]any) map[string]any {
	c := maps.Clone(claims)
	for k, v := range set {
		if v == nil {
			delete(c, k)
			continue
		}
		c[k] = v
	}
	return c
}

func refused(t *testing.T, v *participationgrant.Verifier, name, token string) {
	t.Helper()
	got, err := v.Verify(t.Context(), token)
	if !errors.Is(err, participationgrant.ErrInvalid) || errors.Is(err, participationgrant.ErrKeysUnavailable) {
		t.Errorf("%s: %v, want ErrInvalid", name, err)
	}
	if got != (participationgrant.Claims{}) {
		t.Errorf("%s: a refused grant gave claims %+v", name, got)
	}
}

func TestAValidInviteGrantPassesWithEveryClaim(t *testing.T) {
	i := participationgranttest.New(t)
	c := invite()
	got, err := verifier(t, config(i)).Verify(t.Context(), i.Sign(c))
	if err != nil {
		t.Fatal(err)
	}
	want := participationgrant.Claims{
		ID: c["jti"].(string), Holder: c["sub"].(string), Purpose: participationgrant.Invite, Account: c["account"].(string),
		Principal: c["principal"].(string), Other: c["other"].(string), Call: c["call"].(string), Generation: 1,
		Activation: c["activation"].(string), Agent: c["agent"].(string), Audience: c["audience"].(string), ConsentRevision: 2,
		StayUntil: now.Add(30 * time.Minute), IssuedAt: now, ExpiresAt: now.Add(5 * time.Minute),
	}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestEachWrongClaimAloneIsRefused(t *testing.T) {
	i := participationgranttest.New(t)
	v := verifier(t, config(i))
	valid := invite()
	long := strings.Repeat("a", 256)
	cases := map[string]map[string]any{
		"no jti": {"jti": nil}, "empty jti": {"jti": ""}, "long jti": {"jti": long}, "jti with a control character": {"jti": "a\x00"},
		"no iat": {"iat": nil}, "iat null": {"iat": json.RawMessage("null")}, "iat as text": {"iat": "now"},
		"iat zero": {"iat": 0}, "iat in the future": {"iat": now.Add(time.Minute).Unix(), "exp": now.Add(2 * time.Minute).Unix()},
		"no exp": {"exp": nil}, "exp before iat": {"exp": now.Add(-time.Second).Unix()}, "exp equal to iat": {"exp": now.Unix()},
		"lives 5 min and 1 s": {"exp": now.Add(5*time.Minute + time.Second).Unix()}, "exp out of range": {"exp": 1e300},
		"nbf as text": {"nbf": "now"}, "nbf negative": {"nbf": -1},
		"no sub": {"sub": nil}, "sub is not the principal": {"sub": "someone-else"}, "sub is the other person": {"sub": valid["other"]},
		"no purpose": {"purpose": nil}, "unknown purpose": {"purpose": "renew"}, "purpose in capitals": {"purpose": "Invite"},
		"no account": {"account": nil}, "account is no UUID": {"account": "account-one"},
		"account in capitals": {"account": strings.ToUpper(valid["account"].(string))},
		"account in braces":   {"account": "{" + valid["account"].(string) + "}"},
		"account as URN":      {"account": "urn:uuid:" + valid["account"].(string)},
		"no principal":        {"principal": nil}, "empty principal": {"principal": "", "sub": ""},
		"long principal": {"principal": long, "sub": long},
		"no other":       {"other": nil}, "empty other": {"other": ""}, "long other": {"other": long},
		"other is the principal": {"other": valid["principal"]}, "other with a control character": {"other": "a\n"},
		"no call": {"call": nil}, "short call": {"call": "call"}, "long call": {"call": strings.Repeat("c", 129)},
		"call of digits": {"call": "4915112345678901"}, "call with an at sign": {"call": "a84b4c76e66710@pc33"},
		"no generation": {"generation": nil}, "generation zero": {"generation": 0}, "generation negative": {"generation": -1},
		"generation with a fraction": {"generation": 1.5}, "generation as text": {"generation": "1"},
		"no activation": {"activation": nil}, "activation is no UUID": {"activation": "one"},
		"activation in capitals": {"activation": strings.ToUpper(uuid.NewString())},
		"no agent":               {"agent": nil}, "long agent": {"agent": long},
		"no audience": {"audience": nil}, "long audience": {"audience": long},
		"no consent revision": {"consent_revision": nil}, "consent revision negative": {"consent_revision": -1},
		"no stay_until": {"stay_until": nil}, "stay_until equal to iat": {"stay_until": now.Unix()},
		"stay_until before iat":       {"stay_until": now.Add(-time.Second).Unix()},
		"stay_until over the longest": {"stay_until": now.Add(maxStay + time.Second).Unix()},
		"no aud":                      {"aud": nil}, "another audience": {"aud": "robotelos-api"},
		"another installation": {"aud": participationgrant.AudiencePrefix + "lab2"},
		"two audiences":        {"aud": []string{participationgrant.Audience(installation), "robotelos-api"}},
		"no issuer":            {"iss": nil}, "another issuer": {"iss": "somebody"},
	}
	for name, set := range cases {
		refused(t, v, name, i.Sign(change(valid, set)))
	}
	if _, err := v.Verify(t.Context(), i.Sign(valid)); err != nil {
		t.Fatalf("the unchanged grant: %v", err)
	}
}

func TestTheBoundariesOfTheLifetimeAndTheStay(t *testing.T) {
	i := participationgranttest.New(t)
	v := verifier(t, config(i))
	for name, set := range map[string]map[string]any{
		"lives exactly 5 min":       {"exp": now.Add(participationgrant.MaxLifetime).Unix()},
		"stays exactly the longest": {"stay_until": now.Add(maxStay).Unix()},
		"255 letters of two bytes":  {"other": strings.Repeat("ä", 255)},
		"128 characters of call":    {"call": strings.Repeat("c", 128)},
		"with nbf":                  {"nbf": now.Unix()},
	} {
		if _, err := v.Verify(t.Context(), i.Sign(change(invite(), set))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyAParticipationTokenSignedWithES256Passes(t *testing.T) {
	i := participationgranttest.New(t)
	v := verifier(t, config(i))
	c := invite()
	kid, priv := i.Key()
	for name, typ := range map[string]string{"no typ": "", "a JWT": "JWT", "typ in capitals": "Robotelos-Participation+JWT"} {
		refused(t, v, name, i.SignTyped(typ, c))
		// A login token of the same key has another audience and no grant type.
		refused(t, v, "login token, "+name, i.SignTyped(typ, change(c, map[string]any{"aud": "robotelos-api"})))
	}
	body, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	header := func(alg string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"` + alg + `","kid":"` + kid + `","typ":"` + participationgrant.TokenType + `"}`))
	}
	payload := base64.RawURLEncoding.EncodeToString(body)
	refused(t, v, "alg none", header("none")+"."+payload+".")
	opts := (&jose.SignerOptions{}).WithType(participationgrant.TokenType)
	sign := func(s jose.Signer, err error) *jose.JSONWebSignature {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		signed, err := s.Sign(body)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	compact := func(s *jose.JSONWebSignature) string {
		t.Helper()
		out, err := s.CompactSerialize()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	refused(t, v, "HS256", compact(sign(jose.NewSigner(jose.SigningKey{
		Algorithm: jose.HS256, Key: jose.JSONWebKey{Key: []byte(strings.Repeat("s", 32)), KeyID: kid},
	}, opts))))
	refused(t, v, "no kid", compact(sign(jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: priv}, opts))))
	key := jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: priv, KeyID: kid}}
	two := sign(jose.NewMultiSigner([]jose.SigningKey{key, key}, opts))
	refused(t, v, "two signatures", two.FullSerialize())
	one := sign(jose.NewSigner(key, opts))
	refused(t, v, "JSON serialization", one.FullSerialize())
	token := i.Sign(c)
	refused(t, v, "a changed signature", token[:len(token)-8]+"AAAAAAAA")
	refused(t, v, "not a token", "a.b.c")
}

func TestAKeyEntryThatIsNotAPublicES256KeyIsRefused(t *testing.T) {
	i := participationgranttest.New(t)
	kid, priv := i.Key()
	token := i.Sign(invite())
	for name, entry := range map[string]jose.JSONWebKey{
		"another alg":   {Key: &priv.PublicKey, KeyID: kid, Algorithm: string(jose.ES384)},
		"a private key": {Key: priv, KeyID: kid, Algorithm: string(jose.ES256)},
	} {
		body, err := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{entry}})
		if err != nil {
			t.Fatal(err)
		}
		c := config(i)
		c.Keys = func(context.Context) ([]byte, error) { return body, nil }
		refused(t, verifier(t, c), name, token)
	}
}

func TestKeyRotation(t *testing.T) {
	i := participationgranttest.New(t)
	clock := now
	fetcher, err := jwks.NewFetcher(i.URL(), jwks.WithFetchClock(func() time.Time { return clock }),
		jwks.WithCacheTTL(time.Hour), jwks.WithMinRefresh(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	c := config(i)
	c.Keys, c.Refresh = fetcher.Keys, fetcher.Refresh
	v := verifier(t, c)
	old := i.Sign(invite())
	if _, err := v.Verify(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	i.Rotate()
	rotated := i.Sign(invite())
	refused(t, v, "a new key inside the refresh gap", rotated)
	clock = clock.Add(2 * time.Second)
	for name, token := range map[string]string{"the rotated key": rotated, "the old key": old} {
		if _, err := v.Verify(t.Context(), token); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	i.Retire()
	clock = clock.Add(2 * time.Hour)
	refused(t, v, "a removed key", old)
}

func TestKeysThatCannotBeReadAreNotAnInvalidGrant(t *testing.T) {
	i := participationgranttest.New(t)
	cause := errors.New("the endpoint is down")
	failing := jwks.KeySource(func(context.Context) ([]byte, error) { return nil, cause })
	unknown := participationgranttest.New(t).Sign(invite())
	for name, change := range map[string]func(*participationgrant.Config){
		"the keys":    func(c *participationgrant.Config) { c.Keys = failing },
		"the refresh": func(c *participationgrant.Config) { c.Refresh = failing },
	} {
		c := config(i)
		change(&c)
		_, err := verifier(t, c).Verify(t.Context(), unknown)
		if !errors.Is(err, participationgrant.ErrKeysUnavailable) || !errors.Is(err, cause) || errors.Is(err, participationgrant.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnIntakeGrantAndAParticipationGrantDoNotPassForEachOther(t *testing.T) {
	i := participationgranttest.New(t)
	fleet := uuid.NewString()
	clock := intakegrant.WithClock(func() time.Time { return now })
	issuer, err := intakegrant.NewIssuer(signerFunc(func(claims any) (string, error) { return i.SignTyped("JWT", claims), nil }), clock)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := issuer.Sign(intakegrant.Grant{
		Fleet: fleet, Account: uuid.NewString(), Environment: "dev", SecretRef: "secret://models/x", VersionID: uuid.NewString(), Actor: uuid.NewString(),
	})
	if err != nil {
		t.Fatal(err)
	}
	intake, err := intakegrant.NewVerifier(func(context.Context) ([]byte, error) { return i.JWKS(), nil }, fleet, clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := intake.Verify(t.Context(), grant.Value); err != nil {
		t.Fatalf("the intake grant is not valid at all: %v", err)
	}
	refused(t, verifier(t, config(i)), "an intake grant", grant.Value)
	if _, err := intake.Verify(t.Context(), i.Sign(invite())); !errors.Is(err, intakegrant.ErrInvalid) {
		t.Errorf("a participation grant at the intake: %v", err)
	}
}

type signerFunc func(any) (string, error)

func (f signerFunc) Sign(claims any) (string, error) { return f(claims) }

// A repeated invite is answered from the record also after it expired, so Verify does not look at the clock for the end.
func TestVerifyAcceptsAnExpiredGrantAndBothPurposes(t *testing.T) {
	i := participationgranttest.New(t)
	c := config(i)
	c.Now = func() time.Time { return now.Add(48 * time.Hour) }
	v := verifier(t, c)
	if _, err := v.Verify(t.Context(), i.Sign(invite())); err != nil {
		t.Errorf("an expired invite: %v", err)
	}
	valid := invite()
	for name, holder := range map[string]any{"the principal": valid["principal"], "the other person": valid["other"]} {
		claims := participationgranttest.DismissClaims(valid, holder.(string))
		got, err := v.Verify(t.Context(), i.Sign(claims))
		if err != nil || got.Purpose != participationgrant.Dismiss || got.Holder != holder || got.Agent != "" || !got.StayUntil.IsZero() {
			t.Errorf("a dismiss grant of %s: %+v, %v", name, got, err)
		}
	}
	claims := participationgranttest.DismissClaims(valid, "a-third-person")
	refused(t, v, "a dismiss grant of a third person", i.Sign(claims))
	claims = participationgranttest.DismissClaims(valid, valid["principal"].(string))
	refused(t, v, "a dismiss grant of one person alone", i.Sign(change(claims, map[string]any{"other": valid["principal"]})))
}

func TestInviteUsableAt(t *testing.T) {
	i := participationgranttest.New(t)
	v := verifier(t, config(i))
	get := func(claims map[string]any) participationgrant.Claims {
		t.Helper()
		c, err := v.Verify(t.Context(), i.Sign(claims))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	plain := get(invite())
	later := get(change(invite(), map[string]any{"nbf": now.Add(time.Minute).Unix()}))
	short := get(change(invite(), map[string]any{"stay_until": now.Add(time.Minute).Unix()}))
	dismiss := get(participationgranttest.DismissClaims(invite(), "person-one"))
	for name, at := range map[string]struct {
		c    participationgrant.Claims
		at   time.Time
		okay bool
	}{
		"valid":                     {plain, now, true},
		"at the end plus leeway":    {plain, now.Add(5*time.Minute + 5*time.Second), true},
		"past the end":              {plain, now.Add(5*time.Minute + 6*time.Second), false},
		"before nbf":                {later, now, false},
		"at nbf less the leeway":    {later, now.Add(55 * time.Second), true},
		"before the stay ends":      {short, now.Add(59 * time.Second), true},
		"when the stay has passed":  {short, now.Add(time.Minute), false},
		"a dismiss grant":           {dismiss, now, false},
		"the zero value of a grant": {participationgrant.Claims{}, now, false},
	} {
		err := at.c.InviteUsableAt(at.at)
		if at.okay != (err == nil) || err != nil && !errors.Is(err, participationgrant.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestForCallNeedsTheSameAccountCallAndGeneration(t *testing.T) {
	c := participationgrant.Claims{Account: "a", Call: "c", Generation: 3}
	if err := c.ForCall("a", "c", 3); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"account": c.ForCall("b", "c", 3), "call": c.ForCall("a", "d", 3),
		"the generation before": c.ForCall("a", "c", 2), "the generation after": c.ForCall("a", "c", 4),
	} {
		if !errors.Is(err, participationgrant.ErrInvalid) {
			t.Errorf("another %s: %v", name, err)
		}
	}
}

func TestNoErrorNamesTheTokenOrAClaim(t *testing.T) {
	i := participationgranttest.New(t)
	v := verifier(t, config(i))
	const sentinel = "sentinel-secret"
	marked := map[string]any{}
	for _, name := range []string{"jti", "principal", "other", "agent", "audience"} {
		marked[name] = sentinel + "-" + name
	}
	marked["sub"] = marked["principal"]
	for name, set := range map[string]map[string]any{
		"wrong sub": {"sub": sentinel}, "wrong call": {"call": sentinel + "@"}, "wrong account": {"account": sentinel},
		"wrong issuer": {"iss": sentinel}, "wrong audience": {"aud": sentinel}, "wrong purpose": {"purpose": sentinel},
		"wrong type": {"generation": sentinel},
	} {
		token := i.Sign(change(change(invite(), marked), set))
		_, err := v.Verify(t.Context(), token)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		for _, part := range append(strings.Split(token, "."), sentinel) {
			if strings.Contains(err.Error(), part) {
				t.Errorf("%s: the error holds a part of the grant: %v", name, err)
			}
		}
	}
}

func TestNewVerifierRefusesAnIncompleteConfiguration(t *testing.T) {
	i := participationgranttest.New(t)
	for name, change := range map[string]func(*participationgrant.Config){
		"no keys": func(c *participationgrant.Config) { c.Keys = nil }, "no installation": func(c *participationgrant.Config) { c.Installation = "" },
		"installation with a dash": func(c *participationgrant.Config) { c.Installation = "lab-1" },
		"long installation":        func(c *participationgrant.Config) { c.Installation = strings.Repeat("a", 33) },
		"no issuer":                func(c *participationgrant.Config) { c.Issuer = "  " }, "no stay": func(c *participationgrant.Config) { c.MaxStay = 0 },
		"negative stay": func(c *participationgrant.Config) { c.MaxStay = -time.Second },
	} {
		c := config(i)
		change(&c)
		if _, err := participationgrant.NewVerifier(c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	c := config(i)
	c.Now = nil // the wall clock
	if _, err := participationgrant.NewVerifier(c); err != nil {
		t.Errorf("without a clock: %v", err)
	}
}
