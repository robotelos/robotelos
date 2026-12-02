// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package openbao signs tokens with a key that lives in an OpenBao (or HashiCorp Vault compatible) Transit engine, so the
// private key never reaches Robotelos: it sends the signing input and gets a signature back, and publishes the public keys
// as a JWKS. It is the open-source stand-in for AWS KMS (ADR 0005, ADR 0016): the same Provider contract, the same ES256
// tokens, runnable in a container on a laptop or in CI. It speaks plain HTTP to /v1 and imports no OpenBao client, because
// that client is MPL-2.0 and not on the allowed licence list (ADR 0016 decision 4).
package openbao

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/signingkeys"
	"github.com/robotelos/robotelos/runtime/internal/platform/netaddr"
)

const (
	maxResponse    = 1 << 20
	requestTimeout = 10 * time.Second
	defaultMount   = "transit"
)

// Config says where the key is and how to reach it.
type Config struct {
	// Addr is the OpenBao address, for example https://bao.internal:8200. Cleartext HTTP is accepted only on a loopback address.
	Addr string
	// TokenFile holds the OpenBao token. It is read on every call, so a renewed or replaced token needs no restart, and it is
	// never an environment value.
	TokenFile string
	// Mount is the Transit mount; default "transit". Key is the name of an ecdsa-p256 Transit key.
	Mount, Key string
	// MinVersion is the oldest version of the key that is published and accepted; 0 means every version. Raise it to stop trusting a
	// version that was compromised, or whose tokens have all expired, without deleting it in OpenBao.
	MinVersion int
	// HTTP is replaceable in tests.
	HTTP *http.Client
}

type version struct {
	number int
	jwk    jose.JSONWebKey
}

// Signer is a signingkeys.Provider backed by a Transit key.
type Signer struct {
	cfg  Config
	base string

	mu       sync.RWMutex
	versions []version // ascending
	signing  version
	jwks     []byte
}

var _ signingkeys.Provider = (*Signer)(nil)

// Open connects, reads the public keys of every version of the key and picks the latest to sign with. An unreachable
// backend, a missing key, a key that is not ecdsa-p256 or a wrong token is an error, so a bad deployment does not start.
func Open(ctx context.Context, cfg Config) (*Signer, error) {
	if strings.TrimSpace(cfg.Addr) == "" || strings.TrimSpace(cfg.TokenFile) == "" || strings.TrimSpace(cfg.Key) == "" {
		return nil, errors.New("openbao: an address, a token file and a key name are required")
	}
	if cfg.Mount == "" {
		cfg.Mount = defaultMount
	}
	if cfg.MinVersion < 0 {
		return nil, errors.New("openbao: the minimum version cannot be negative")
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: requestTimeout}
	}
	// The token is sent in a header that Go forwards to the target of a redirect, which can be another host or plain http. A
	// redirect is therefore an answer, never followed, whatever client the caller gave.
	client := *cfg.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	cfg.HTTP = &client
	parsed, err := url.Parse(strings.TrimRight(cfg.Addr, "/"))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.RawQuery != "" || parsed.User != nil {
		return nil, errors.New("openbao: the address must be an http or https URL")
	}
	if parsed.Scheme == "http" {
		if loopback, err := netaddr.IsLoopback(parsed.Host); err != nil || !loopback {
			return nil, errors.New("openbao: the token travels in every request, so a remote address needs https")
		}
	}
	s := &Signer{cfg: cfg, base: parsed.String()}
	if err := s.Refresh(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Refresh reads the key again. After a rotation in OpenBao the new version signs from here on, and the older ones stay
// published until the tokens they signed have expired. The control plane calls it on a timer.
func (s *Signer) Refresh(ctx context.Context) error {
	var out struct {
		Data struct {
			Type            string `json:"type"`
			SupportsSigning bool   `json:"supports_signing"`
			Keys            map[string]struct {
				PublicKey string `json:"public_key"`
			} `json:"keys"`
		} `json:"data"`
	}
	if err := s.call(ctx, http.MethodGet, "/v1/"+s.cfg.Mount+"/keys/"+url.PathEscape(s.cfg.Key), nil, &out); err != nil {
		return fmt.Errorf("openbao: read key %q: %w", s.cfg.Key, err)
	}
	if out.Data.Type != "ecdsa-p256" || !out.Data.SupportsSigning {
		return fmt.Errorf("openbao: key %q must be an ecdsa-p256 signing key, it is %q", s.cfg.Key, out.Data.Type)
	}
	var versions []version
	for number, key := range out.Data.Keys {
		n, err := strconv.Atoi(number)
		if err != nil || n < 1 {
			return fmt.Errorf("openbao: key %q has an invalid version %q", s.cfg.Key, number)
		}
		block, _ := pem.Decode([]byte(key.PublicKey))
		if block == nil {
			return fmt.Errorf("openbao: version %d of key %q has no PEM public key", n, s.cfg.Key)
		}
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return fmt.Errorf("openbao: parse version %d: %w", n, err)
		}
		pub, ok := parsed.(*ecdsa.PublicKey)
		if !ok {
			return fmt.Errorf("openbao: version %d is not an ECDSA key", n)
		}
		if n < s.cfg.MinVersion {
			continue // no longer trusted
		}
		jwk, err := signingkeys.PublicJWK(pub)
		if err != nil {
			return fmt.Errorf("openbao: version %d: %w", n, err)
		}
		versions = append(versions, version{number: n, jwk: jwk})
	}
	if len(versions) == 0 {
		return fmt.Errorf("openbao: key %q has no version at or above the minimum %d", s.cfg.Key, s.cfg.MinVersion)
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i].number < versions[j].number })
	latest := versions[len(versions)-1]
	// The signing key first, then the older versions, newest first.
	set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{latest.jwk}}
	for i := len(versions) - 2; i >= 0; i-- {
		set.Keys = append(set.Keys, versions[i].jwk)
	}
	jwks, err := json.Marshal(set)
	if err != nil {
		return fmt.Errorf("openbao: encode the key set: %w", err)
	}
	s.mu.Lock()
	s.versions, s.signing, s.jwks = versions, latest, jwks
	s.mu.Unlock()
	return nil
}

// KeyID is the key id of the version that signs now.
func (s *Signer) KeyID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.signing.jwk.KeyID
}

// JWKS is the published key set: the signing version first, then the older versions. It holds no private key.
func (s *Signer) JWKS() []byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]byte(nil), s.jwks...)
}

// Handler serves the JWKS, public and read only.
func (s *Signer) Handler() http.Handler { return signingkeys.ServeJWKS(s.JWKS) }

// Sign builds the ES256 JWT, has OpenBao sign its signing input with the version this Signer is on, and assembles the
// result. If OpenBao fails, there is no token.
func (s *Signer) Sign(claims any) (string, error) {
	s.mu.RLock()
	signing := s.signing
	s.mu.RUnlock()
	header, err := json.Marshal(map[string]string{"alg": "ES256", "typ": "JWT", "kid": signing.jwk.KeyID})
	if err != nil {
		return "", fmt.Errorf("openbao: encode header: %w", err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("openbao: encode claims: %w", err)
	}
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	body, _ := json.Marshal(map[string]any{
		"input": base64.StdEncoding.EncodeToString([]byte(input)), "hash_algorithm": "sha2-256",
		"marshaling_algorithm": "jws", "key_version": signing.number,
	})
	var out struct {
		Data struct {
			Signature  string `json:"signature"`
			KeyVersion int    `json:"key_version"`
		} `json:"data"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	if err := s.call(ctx, http.MethodPost, "/v1/"+s.cfg.Mount+"/sign/"+url.PathEscape(s.cfg.Key)+"/sha2-256", body, &out); err != nil {
		return "", fmt.Errorf("openbao: sign: %w", err)
	}
	prefix := fmt.Sprintf("vault:v%d:", signing.number)
	signature, ok := strings.CutPrefix(out.Data.Signature, prefix)
	if !ok || out.Data.KeyVersion != signing.number {
		return "", errors.New("openbao: the signature is not of the requested key version")
	}
	if raw, err := base64.RawURLEncoding.DecodeString(signature); err != nil || len(raw) != 64 {
		return "", errors.New("openbao: the signature is not a 64 byte R||S value")
	}
	return input + "." + signature, nil
}

// call sends one request. The token is read from its file for this call; it is never part of an error.
func (s *Signer) call(ctx context.Context, method, path string, body []byte, into any) error {
	token, err := os.ReadFile(s.cfg.TokenFile)
	if err != nil {
		return errors.New("the token file cannot be read")
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("X-Vault-Token", strings.TrimSpace(string(token)))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.cfg.HTTP.Do(req)
	if err != nil {
		return errors.New("the backend cannot be reached")
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse {
		return errors.New("the response cannot be read or is too large")
	}
	if resp.StatusCode != http.StatusOK {
		// The backend's own message is not repeated: it can echo what was sent.
		return fmt.Errorf("the backend answered HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(data, into); err != nil {
		return errors.New("the response is not valid JSON")
	}
	return nil
}
