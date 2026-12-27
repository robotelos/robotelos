// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package jwks_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/robotelos/robotelos/runtime/internal/domain/jwks"
)

var epoch = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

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

func set(entries ...jose.JSONWebKey) []byte {
	b, err := json.Marshal(jose.JSONWebKeySet{Keys: entries})
	if err != nil {
		panic(err)
	}
	return b
}

func jwksOf(keys ...testKey) []byte {
	entries := make([]jose.JSONWebKey, 0, len(keys))
	for _, k := range keys {
		entries = append(entries, k.jwk())
	}
	return set(entries...)
}

func source(body []byte, calls *int) jwks.KeySource {
	return func(context.Context) ([]byte, error) {
		if calls != nil {
			*calls++
		}
		return body, nil
	}
}

func TestKeyForReturnsThePublicKeyOfTheKeyID(t *testing.T) {
	one, two := newKey(t, "one"), newKey(t, "two")
	var refreshed int
	key, found, err := jwks.KeyFor(t.Context(), source(jwksOf(one, two), nil), source(nil, &refreshed), "two")
	pub, ok := key.(*ecdsa.PublicKey)
	if err != nil || !found || !ok || !pub.Equal(&two.priv.PublicKey) {
		t.Fatalf("key %T, found %v, %v", key, found, err)
	}
	if refreshed != 0 {
		t.Errorf("a known key asked for a refresh %d times", refreshed)
	}
}

func TestKeyForRefreshesOnceForAnUnknownKeyID(t *testing.T) {
	old, rotated := newKey(t, "old"), newKey(t, "new")
	var refreshed int
	if _, found, err := jwks.KeyFor(t.Context(), source(jwksOf(old), nil), source(jwksOf(old, rotated), &refreshed), "new"); err != nil || !found || refreshed != 1 {
		t.Fatalf("after a rotation: found %v, %v, %d refreshes", found, err, refreshed)
	}
	refreshed = 0
	if _, found, err := jwks.KeyFor(t.Context(), source(jwksOf(old), nil), source(jwksOf(old), &refreshed), "nobody"); err != nil || found || refreshed != 1 {
		t.Fatalf("an unknown key: found %v, %v, %d refreshes", found, err, refreshed)
	}
	if _, found, err := jwks.KeyFor(t.Context(), source(jwksOf(old), nil), nil, "nobody"); err != nil || found {
		t.Fatalf("without a refresh source: found %v, %v", found, err)
	}
}

// An entry that is not exactly one public ES256 key is as good as no entry.
func TestKeyForDoesNotTakeAnEntryThatIsNotAPublicES256Key(t *testing.T) {
	k := newKey(t, "k")
	wrongAlg, private := k.jwk(), k.jwk()
	wrongAlg.Algorithm = string(jose.ES384)
	private.Key = k.priv
	for name, body := range map[string][]byte{
		"another alg":           set(wrongAlg),
		"a private key":         set(private),
		"two keys with one kid": set(k.jwk(), k.jwk()),
		"no key with this kid":  jwksOf(newKey(t, "other")),
	} {
		if key, found, err := jwks.KeyFor(t.Context(), source(body, nil), nil, "k"); err != nil || found || key != nil {
			t.Errorf("%s: key %T, found %v, %v", name, key, found, err)
		}
	}
}

func TestKeyForSaysWhenTheKeysAreUnavailable(t *testing.T) {
	cause := errors.New("the endpoint is down")
	failing := func(context.Context) ([]byte, error) { return nil, cause }
	_, _, err := jwks.KeyFor(t.Context(), failing, nil, "k")
	if !errors.Is(err, jwks.ErrUnavailable) || !errors.Is(err, cause) {
		t.Errorf("a failing source: %v", err)
	}
	if _, _, err = jwks.KeyFor(t.Context(), source(jwksOf(), nil), failing, "k"); !errors.Is(err, jwks.ErrUnavailable) {
		t.Errorf("an empty set: %v", err)
	}
	for name, body := range map[string]string{"not JSON": "<html>", "no keys": `{"keys":[]}`} {
		if _, _, err := jwks.KeyFor(t.Context(), source([]byte(body), nil), nil, "k"); !errors.Is(err, jwks.ErrUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err = jwks.KeyFor(t.Context(), source(jwksOf(newKey(t, "a")), nil), failing, "k"); !errors.Is(err, jwks.ErrUnavailable) || !errors.Is(err, cause) {
		t.Errorf("a failing refresh: %v", err)
	}
}
