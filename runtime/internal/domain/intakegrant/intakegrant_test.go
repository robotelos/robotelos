// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package intakegrant_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
)

var epoch = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// testKey is a signer that wraps go-jose, so that the tests can forge tokens the Issuer never would.
type testKey struct {
	priv *ecdsa.PrivateKey
	kid  string
}

func newKey(t *testing.T, kid string) testKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return testKey{priv: priv, kid: kid}
}

func (k testKey) jwk() jose.JSONWebKey {
	return jose.JSONWebKey{Key: &k.priv.PublicKey, KeyID: k.kid, Algorithm: string(jose.ES256), Use: "sig"}
}

func (k testKey) signer(t *testing.T, alg jose.SignatureAlgorithm, withKid bool) jose.Signer {
	t.Helper()
	key := jose.JSONWebKey{Key: k.priv}
	if withKid {
		key.KeyID = k.kid
	}
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: key}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Sign makes testKey an intakegrant.Signer with the signature of signingkeys.Provider.Sign.
func (k testKey) Sign(claims any) (string, error) {
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: k.priv, KeyID: k.kid}}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		return "", fmt.Errorf("test signer: %w", err)
	}
	out, err := jwt.Signed(s).Claims(claims).Serialize()
	if err != nil {
		return "", fmt.Errorf("test signer: %w", err)
	}
	return out, nil
}

func jwks(keys ...testKey) []byte {
	set := jose.JSONWebKeySet{}
	for _, k := range keys {
		set.Keys = append(set.Keys, k.jwk())
	}
	b, _ := json.Marshal(set)
	return b
}

func staticKeys(keys ...testKey) intakegrant.KeySource {
	b := jwks(keys...)
	return func(context.Context) ([]byte, error) { return b, nil }
}

type ids struct{ fleet, account, actor, version string }

func newIDs() ids {
	return ids{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()}
}

func (i ids) grant() intakegrant.Grant {
	return intakegrant.Grant{Fleet: i.fleet, Account: i.account, Environment: "prod", SecretRef: "secret://models/" + uuid.NewString(), VersionID: i.version, Actor: i.actor}
}

// wire is a valid set of claims as the Issuer writes them; a test changes one entry and signs it with a key it picks.
func (i ids) wire() map[string]any {
	return map[string]any{
		"iss": intakegrant.DefaultIssuer, "aud": intakegrant.AudiencePrefix + i.fleet, "sub": i.actor, "jti": uuid.NewString(),
		"account": i.account, "environment": "prod", "secret_ref": "secret://models/x", "version_id": i.version,
		"iat": epoch.Unix(), "nbf": epoch.Unix(), "exp": epoch.Add(5 * time.Minute).Unix(),
	}
}

func verifier(t *testing.T, i ids, src intakegrant.KeySource, opts ...intakegrant.Option) *intakegrant.Verifier {
	t.Helper()
	v, err := intakegrant.NewVerifier(src, i.fleet, append([]intakegrant.Option{intakegrant.WithClock(func() time.Time { return epoch })}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func issuer(t *testing.T, s intakegrant.Signer) *intakegrant.Issuer {
	t.Helper()
	is, err := intakegrant.NewIssuer(s, intakegrant.WithClock(func() time.Time { return epoch }))
	if err != nil {
		t.Fatal(err)
	}
	return is
}

func TestAGrantRoundTripsAndBindsEveryClaim(t *testing.T) {
	i, key := newIDs(), newKey(t, "k1")
	g := i.grant()
	tok, err := issuer(t, key).Sign(g)
	if err != nil {
		t.Fatal(err)
	}
	got, err := verifier(t, i, staticKeys(key)).Verify(t.Context(), tok.Value)
	if err != nil {
		t.Fatalf("a fresh grant is refused: %v", err)
	}
	if got.Issuer != intakegrant.DefaultIssuer || got.Fleet != i.fleet || got.Account != i.account || got.Environment != "prod" ||
		got.SecretRef != g.SecretRef || got.VersionID != i.version || got.Actor != i.actor || got.JTI == "" || !uuidLike(got.JTI) {
		t.Errorf("claims = %+v, want the grant %+v", got, g)
	}
	if !got.IssuedAt.Equal(epoch) || !got.ExpiresAt.Equal(epoch.Add(intakegrant.MaxLifetime)) {
		t.Errorf("issued %v expires %v, want %v and 10 minutes later", got.IssuedAt, got.ExpiresAt, epoch)
	}
	if tok.Claims.JTI != got.JTI {
		t.Errorf("the token's claims say jti %q, the verified ones %q", tok.Claims.JTI, got.JTI)
	}
}

func uuidLike(s string) bool { _, err := uuid.Parse(s); return err == nil }

func TestEveryGrantHasItsOwnJTI(t *testing.T) {
	i, key := newIDs(), newKey(t, "k1")
	is := issuer(t, key)
	seen := map[string]bool{}
	for range 20 {
		tok, err := is.Sign(i.grant())
		if err != nil {
			t.Fatal(err)
		}
		if seen[tok.Claims.JTI] {
			t.Fatalf("jti %s issued twice", tok.Claims.JTI)
		}
		seen[tok.Claims.JTI] = true
	}
}

func TestTheTokenDoesNotPrintItsValue(t *testing.T) {
	i, key := newIDs(), newKey(t, "k1")
	tok, err := issuer(t, key).Sign(i.grant())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{tok.String(), fmt.Sprintf("%+v", tok), fmt.Sprintf("%#v", tok), fmt.Sprintf("%v %s", &tok, tok)} {
		if strings.Contains(s, tok.Value) || strings.Contains(s, i.account) {
			t.Errorf("formatting a token prints its value or claims: %s", s)
		}
	}
}

func TestTheIssuerRefusesWhatItWillNeverIssue(t *testing.T) {
	i, key := newIDs(), newKey(t, "k1")
	is := issuer(t, key)
	for name, mutate := range map[string]func(*intakegrant.Grant){
		"no fleet":            func(g *intakegrant.Grant) { g.Fleet = "" },
		"fleet not a uuid":    func(g *intakegrant.Grant) { g.Fleet = "fleet-1" },
		"no account":          func(g *intakegrant.Grant) { g.Account = "" },
		"account not a uuid":  func(g *intakegrant.Grant) { g.Account = "acct" },
		"no environment":      func(g *intakegrant.Grant) { g.Environment = "" },
		"no secret reference": func(g *intakegrant.Grant) { g.SecretRef = "" },
		"no version":          func(g *intakegrant.Grant) { g.VersionID = "" },
		"version not a uuid":  func(g *intakegrant.Grant) { g.VersionID = "v1" },
		"no actor":            func(g *intakegrant.Grant) { g.Actor = "" },
	} {
		g := i.grant()
		mutate(&g)
		if _, err := is.Sign(g); !errors.Is(err, intakegrant.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	for _, d := range []time.Duration{0, -time.Minute, intakegrant.MaxLifetime + time.Second} {
		if _, err := intakegrant.NewIssuer(key, intakegrant.WithLifetime(d)); err == nil {
			t.Errorf("a lifetime of %v is accepted", d)
		}
	}
	if _, err := intakegrant.NewIssuer(nil); err == nil {
		t.Error("an issuer without a signer is accepted")
	}
}

type failingSigner struct{ err error }

func (f failingSigner) Sign(any) (string, error) { return "", f.err }

func TestASigningFailureReturnsNoTokenAndNoClaimsInTheMessage(t *testing.T) {
	i := newIDs()
	g := i.grant()
	cause := errors.New("backend refused to sign " + g.SecretRef + " for " + g.Account + " with key material QUJD")
	tok, err := issuer(t, failingSigner{cause}).Sign(g)
	if !errors.Is(err, intakegrant.ErrSigning) {
		t.Fatalf("err = %v, want ErrSigning", err)
	}
	if tok.Value != "" {
		t.Error("a token came back with an error")
	}
	for _, leak := range []string{g.Account, g.SecretRef, g.Fleet, g.VersionID, g.Actor, "QUJD"} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("the error message holds %q: %v", leak, err)
		}
	}
	if !errors.Is(err, cause) {
		t.Error("the cause is not reachable with errors.Is for the one who logs it")
	}
}

func TestASignerThatReturnsNothingIsAFailure(t *testing.T) {
	i := newIDs()
	if _, err := issuer(t, failingSigner{nil}).Sign(i.grant()); !errors.Is(err, intakegrant.ErrSigning) {
		t.Fatalf("err = %v, want ErrSigning", err)
	}
}

func TestVerifyRefusesWhatIsNotAValidGrant(t *testing.T) {
	i, key := newIDs(), newKey(t, "k1")
	other := newKey(t, "k1") // the same key id, another key
	sign := func(c map[string]any) string {
		s, err := key.Sign(c)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	valid := sign(i.wire())
	parts := strings.Split(valid, ".")
	b64 := base64.RawURLEncoding

	tamperedPayload := func() string {
		var c map[string]any
		raw, _ := b64.DecodeString(parts[1])
		_ = json.Unmarshal(raw, &c)
		c["account"] = uuid.NewString()
		out, _ := json.Marshal(c)
		return parts[0] + "." + b64.EncodeToString(out) + "." + parts[2]
	}()
	tamperedSignature := func() string {
		sig := []byte(parts[2])
		if sig[0] == 'A' {
			sig[0] = 'B'
		} else {
			sig[0] = 'A'
		}
		return parts[0] + "." + parts[1] + "." + string(sig)
	}()
	algNone := func() string {
		h := b64.EncodeToString([]byte(`{"alg":"none","typ":"JWT","kid":"k1"}`))
		raw, _ := b64.DecodeString(parts[1])
		return h + "." + b64.EncodeToString(raw) + "."
	}()
	signedWith := func(alg jose.SignatureAlgorithm, kid bool, c map[string]any) string {
		var signer jose.Signer
		if alg == jose.HS256 {
			s, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: jose.JSONWebKey{Key: []byte("0123456789abcdef0123456789abcdef"), KeyID: "k1"}}, (&jose.SignerOptions{}).WithType("JWT"))
			if err != nil {
				t.Fatal(err)
			}
			signer = s
		} else {
			signer = key.signer(t, alg, kid)
		}
		out, err := jwt.Signed(signer).Claims(c).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	with := func(mutate func(map[string]any)) string {
		c := i.wire()
		mutate(c)
		return sign(c)
	}
	otherFleet := newIDs().fleet

	cases := map[string]string{
		"empty":                       "",
		"not a jwt":                   "abc",
		"alg none":                    algNone,
		"alg HS256":                   signedWith(jose.HS256, true, i.wire()),
		"missing kid":                 signedWith(jose.ES256, false, i.wire()),
		"tampered payload":            tamperedPayload,
		"tampered signature":          tamperedSignature,
		"another key, same kid":       func() string { s, _ := other.Sign(i.wire()); return s }(),
		"unknown kid":                 func() string { s, _ := newKey(t, "k9").Sign(i.wire()); return s }(),
		"wrong issuer":                with(func(c map[string]any) { c["iss"] = "someone-else" }),
		"audience is the API":         with(func(c map[string]any) { c["aud"] = "robotelos-api" }),
		"audience is the gateway":     with(func(c map[string]any) { c["aud"] = "robotelos-gateway" }),
		"audience without the prefix": with(func(c map[string]any) { c["aud"] = i.fleet }),
		"another fleet":               with(func(c map[string]any) { c["aud"] = intakegrant.AudiencePrefix + otherFleet }),
		"two audiences":               with(func(c map[string]any) { c["aud"] = []string{intakegrant.AudiencePrefix + i.fleet, "robotelos-api"} }),
		"expired": with(func(c map[string]any) {
			c["exp"] = epoch.Add(-time.Minute).Unix()
			c["iat"] = epoch.Add(-6 * time.Minute).Unix()
		}),
		"not yet valid (nbf)": with(func(c map[string]any) { c["nbf"] = epoch.Add(time.Minute).Unix() }),
		"issued in the future": with(func(c map[string]any) {
			c["iat"] = epoch.Add(time.Minute).Unix()
			c["exp"] = epoch.Add(5 * time.Minute).Unix()
		}),
		"lives over ten minutes":      with(func(c map[string]any) { c["exp"] = epoch.Add(intakegrant.MaxLifetime + time.Second).Unix() }),
		"expires before it is issued": with(func(c map[string]any) { c["exp"] = epoch.Add(-time.Hour).Unix() }),
		"no expiry":                   with(func(c map[string]any) { delete(c, "exp") }),
		"no issued-at":                with(func(c map[string]any) { delete(c, "iat") }),
		"no jti":                      with(func(c map[string]any) { delete(c, "jti") }),
		"no actor":                    with(func(c map[string]any) { delete(c, "sub") }),
		"no account":                  with(func(c map[string]any) { delete(c, "account") }),
		"no environment":              with(func(c map[string]any) { delete(c, "environment") }),
		"no secret reference":         with(func(c map[string]any) { delete(c, "secret_ref") }),
		"no version id":               with(func(c map[string]any) { delete(c, "version_id") }),
		"version id not a uuid":       with(func(c map[string]any) { c["version_id"] = "7" }),
		"account not a uuid":          with(func(c map[string]any) { c["account"] = "acct-1" }),
	}
	v := verifier(t, i, staticKeys(key))
	if _, err := v.Verify(t.Context(), valid); err != nil {
		t.Fatalf("the control grant is refused: %v", err)
	}
	for name, raw := range cases {
		_, err := v.Verify(t.Context(), raw)
		if !errors.Is(err, intakegrant.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
		if errors.Is(err, intakegrant.ErrKeysUnavailable) {
			t.Errorf("%s: an invalid token must not look like an outage", name)
		}
	}
}

func TestVerifyTakesAGrantAtTheEdgesOfItsLifetime(t *testing.T) {
	i, key := newIDs(), newKey(t, "k1")
	sign := func(c map[string]any) string {
		s, err := key.Sign(c)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	v := verifier(t, i, staticKeys(key))
	exact := i.wire()
	exact["exp"] = epoch.Add(intakegrant.MaxLifetime).Unix()
	if _, err := v.Verify(t.Context(), sign(exact)); err != nil {
		t.Errorf("a grant of exactly ten minutes is refused: %v", err)
	}
	late := verifier(t, i, staticKeys(key), intakegrant.WithClock(func() time.Time { return epoch.Add(5*time.Minute + 3*time.Second) }))
	if _, err := late.Verify(t.Context(), sign(i.wire())); err != nil {
		t.Errorf("a grant 3s after its expiry is refused, the leeway is 5s: %v", err)
	}
	later := verifier(t, i, staticKeys(key), intakegrant.WithClock(func() time.Time { return epoch.Add(5*time.Minute + 6*time.Second) }))
	if _, err := later.Verify(t.Context(), sign(i.wire())); !errors.Is(err, intakegrant.ErrInvalid) {
		t.Errorf("a grant 6s after its expiry: err = %v, want ErrInvalid", err)
	}
}

func TestVerifyNeverPutsClaimsOrTokenInAnError(t *testing.T) {
	i, key := newIDs(), newKey(t, "k1")
	c := i.wire()
	c["iss"] = "someone-else"
	raw, _ := key.Sign(c)
	_, err := verifier(t, i, staticKeys(key)).Verify(t.Context(), raw)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, leak := range []string{raw, i.account, i.actor, i.version, "secret://"} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("the error holds %q: %v", leak, err)
		}
	}
}

func TestKeyRotationByKid(t *testing.T) {
	i := newIDs()
	oldKey, newK := newKey(t, "old"), newKey(t, "new")
	oldTok, _ := oldKey.Sign(i.wire())
	newTok, _ := newK.Sign(i.wire())
	rotating := verifier(t, i, staticKeys(newK, oldKey))
	for name, tok := range map[string]string{"retired key still published": oldTok, "current key": newTok} {
		if _, err := rotating.Verify(t.Context(), tok); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	retired := verifier(t, i, staticKeys(newK))
	if _, err := retired.Verify(t.Context(), oldTok); !errors.Is(err, intakegrant.ErrInvalid) {
		t.Errorf("a key that is no longer published: err = %v, want ErrInvalid", err)
	}
	if _, err := retired.Verify(t.Context(), newTok); err != nil {
		t.Errorf("the new key: %v", err)
	}
}

func TestAnUnknownKidAsksForTheKeysOnceMore(t *testing.T) {
	i := newIDs()
	oldKey, newK := newKey(t, "old"), newKey(t, "new")
	tok, _ := newK.Sign(i.wire())
	refreshed := 0
	v := verifier(t, i, staticKeys(oldKey), intakegrant.WithRefresh(func(context.Context) ([]byte, error) { refreshed++; return jwks(oldKey, newK), nil }))
	if _, err := v.Verify(t.Context(), tok); err != nil {
		t.Fatalf("a rotation published after the cache was filled is refused: %v", err)
	}
	if refreshed != 1 {
		t.Errorf("refreshed %d times, want 1", refreshed)
	}
	stranger, _ := newKey(t, "stranger").Sign(i.wire())
	if _, err := v.Verify(t.Context(), stranger); !errors.Is(err, intakegrant.ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
	if refreshed != 2 {
		t.Errorf("one refresh per unknown kid, got %d in total", refreshed)
	}
	broken := verifier(t, i, staticKeys(oldKey), intakegrant.WithRefresh(func(context.Context) ([]byte, error) { return nil, errors.New("down") }))
	if _, err := broken.Verify(t.Context(), tok); !errors.Is(err, intakegrant.ErrKeysUnavailable) {
		t.Errorf("a refresh that fails: err = %v, want ErrKeysUnavailable", err)
	}
}

func TestAnErrorFromTheKeySourceFailsClosedAndIsNotAnInvalidToken(t *testing.T) {
	i, key := newIDs(), newKey(t, "k1")
	raw, _ := key.Sign(i.wire())
	cause := errors.New("jwks endpoint down")
	for name, src := range map[string]intakegrant.KeySource{
		"error":         func(context.Context) ([]byte, error) { return nil, cause },
		"not a key set": func(context.Context) ([]byte, error) { return []byte("<html>"), nil },
		"empty body":    func(context.Context) ([]byte, error) { return nil, nil },
		"empty key set": func(context.Context) ([]byte, error) { return []byte(`{"keys":[]}`), nil },
	} {
		_, err := verifier(t, i, src).Verify(t.Context(), raw)
		if !errors.Is(err, intakegrant.ErrKeysUnavailable) {
			t.Errorf("%s: err = %v, want ErrKeysUnavailable", name, err)
		}
		if errors.Is(err, intakegrant.ErrInvalid) {
			t.Errorf("%s: an outage must not look like an invalid token", name)
		}
	}
	_, err := verifier(t, i, func(context.Context) ([]byte, error) { return nil, cause }).Verify(t.Context(), raw)
	if !errors.Is(err, cause) {
		t.Error("the cause of an outage is not reachable")
	}
	// A token that is not even a JWT is judged before the keys are asked for.
	if _, err := verifier(t, i, func(context.Context) ([]byte, error) { return nil, cause }).Verify(t.Context(), "abc"); !errors.Is(err, intakegrant.ErrInvalid) {
		t.Errorf("garbage with the keys down: err = %v, want ErrInvalid", err)
	}
}

func TestACancelledContextIsPassedToTheKeySource(t *testing.T) {
	i, key := newIDs(), newKey(t, "k1")
	raw, _ := key.Sign(i.wire())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := verifier(t, i, func(ctx context.Context) ([]byte, error) { return nil, ctx.Err() }).Verify(ctx, raw)
	if !errors.Is(err, intakegrant.ErrKeysUnavailable) || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want ErrKeysUnavailable wrapping context.Canceled", err)
	}
}

func TestNewVerifierValidatesItsArguments(t *testing.T) {
	i := newIDs()
	if _, err := intakegrant.NewVerifier(nil, i.fleet); err == nil {
		t.Error("a verifier without a key source is accepted")
	}
	if _, err := intakegrant.NewVerifier(staticKeys(), "not-a-uuid"); err == nil {
		t.Error("a verifier for a fleet that is not a uuid is accepted")
	}
	if _, err := intakegrant.NewVerifier(staticKeys(), i.fleet, intakegrant.WithIssuer("")); err == nil {
		t.Error("an empty issuer is accepted")
	}
}

func TestAudienceIsTheFixedPrefixAndTheFleet(t *testing.T) {
	i := newIDs()
	if got, want := intakegrant.Audience(i.fleet), "robotelos-intake:"+i.fleet; got != want {
		t.Errorf("Audience = %q, want %q", got, want)
	}
}

// A token must not reach a log or a response through a logger or an encoder either, not only through fmt.
func TestTheTokenIsRedactedInEveryLoggerAndEncoder(t *testing.T) {
	i, key := newIDs(), newKey(t, "k1")
	tok, err := issuer(t, key).Sign(i.grant())
	if err != nil {
		t.Fatal(err)
	}
	secrets := []string{tok.Value, strings.Split(tok.Value, ".")[2], i.account, i.version, tok.Claims.JTI}
	check := func(what, out string) {
		t.Helper()
		for _, s := range secrets {
			if strings.Contains(out, s) {
				t.Errorf("%s leaks %q: %s", what, s, out)
			}
		}
		if out == "" {
			t.Errorf("%s printed nothing", what)
		}
	}
	for name, newHandler := range map[string]func(*bytes.Buffer) slog.Handler{
		"slog json": func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
		"slog text": func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
	} {
		var buf bytes.Buffer
		l := slog.New(newHandler(&buf))
		l.Info("issued", "token", tok, "ptr", &tok, slog.Any("grant", tok))
		l.Info("issued", slog.Group("g", slog.Any("token", tok)))
		check(name, buf.String())
	}
	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
		check("fmt "+format, fmt.Sprintf(format, tok)+fmt.Sprintf(format, &tok))
	}
	js, err := json.Marshal(map[string]any{"t": tok, "p": &tok})
	if err != nil {
		t.Fatal(err)
	}
	check("json", string(js))
	m, ok := any(tok).(encoding.TextMarshaler)
	if !ok {
		t.Fatal("Token is no encoding.TextMarshaler")
	}
	txt, err := m.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	check("text", string(txt))
}

// A token without a key id must be refused even when the key set holds a key that has none: without the explicit check the
// empty id would select that key and the token would verify.
func TestATokenWithoutAKeyIDIsRefusedEvenIfTheKeySetHoldsAKeyWithoutOne(t *testing.T) {
	i := newIDs()
	noKid := newKey(t, "")
	raw, err := jwt.Signed(noKid.signer(t, jose.ES256, false)).Claims(i.wire()).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	other := newKey(t, "k1")
	for name, src := range map[string]intakegrant.KeySource{"only the key without a kid": staticKeys(noKid), "next to a key with one": staticKeys(noKid, other)} {
		// Control: the signature is good for that key, so only the kid check can refuse it.
		var std map[string]any
		if parsed, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256}); err != nil || parsed.Claims(&noKid.priv.PublicKey, &std) != nil {
			t.Fatalf("%s: the control: the token does not verify against its own key", name)
		}
		if _, err := verifier(t, i, src).Verify(t.Context(), raw); !errors.Is(err, intakegrant.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}
