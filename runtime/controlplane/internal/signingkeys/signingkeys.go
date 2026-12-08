// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package signingkeys holds the control plane's asymmetric token signing key and publishes its public keys as a JWKS
// (ADR-MA-009). The control plane signs with ES256 (ECDSA on P-256), which the gateway's verifier already reads from a JWKS
// by key id, so a gateway or a fleet needs only the public keys and can never forge a token. During a rotation the ring
// keeps publishing the retired public keys until the tokens they signed have expired.
package signingkeys

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// cacheSeconds is how long a verifier may cache the JWKS. It stays well below the tokens' lifetime plus a rotation window.
const cacheSeconds = 300

// Ring is one signing key and the retired public keys still published.
type Ring struct {
	signer  jose.Signer
	current jose.JSONWebKey
	retired []jose.JSONWebKey
	jwks    []byte
}

// Option configures a Ring.
type Option func(*Ring) error

// WithRetired keeps publishing the public key of a key that no longer signs.
func WithRetired(keys ...*ecdsa.PublicKey) Option {
	return func(r *Ring) error {
		for _, k := range keys {
			if k == nil || k.Curve != elliptic.P256() {
				return errors.New("signingkeys: a retired key must be a P-256 public key")
			}
			public, err := publicJWK(k)
			if err != nil {
				return err
			}
			if public.KeyID == r.current.KeyID {
				return errors.New("signingkeys: the signing key cannot also be a retired key")
			}
			r.retired = append(r.retired, public)
		}
		return nil
	}
}

// New builds a ring that signs with key, which must be an ECDSA P-256 private key.
func New(key any, options ...Option) (*Ring, error) {
	private, ok := key.(*ecdsa.PrivateKey)
	if !ok || private == nil || private.Curve != elliptic.P256() {
		return nil, errors.New("signingkeys: the signing key must be an ECDSA P-256 private key")
	}
	public, err := publicJWK(&private.PublicKey)
	if err != nil {
		return nil, err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: private, KeyID: public.KeyID, Algorithm: string(jose.ES256), Use: "sig"}},
		(&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		return nil, fmt.Errorf("signingkeys: build signer: %w", err)
	}
	r := &Ring{signer: signer, current: public}
	for _, o := range options {
		if err := o(r); err != nil {
			return nil, err
		}
	}
	set := jose.JSONWebKeySet{Keys: append([]jose.JSONWebKey{r.current}, r.retired...)}
	if r.jwks, err = json.Marshal(set); err != nil {
		return nil, fmt.Errorf("signingkeys: encode the key set: %w", err)
	}
	return r, nil
}

// Load reads PEM files: the first is the signing key, the others are retired keys (private or public PEM). A file that
// is missing, is not PEM or holds anything but a P-256 key is an error, so a bad deployment does not start.
func Load(paths ...string) (*Ring, error) {
	if len(paths) == 0 {
		return nil, errors.New("signingkeys: a signing key file is required")
	}
	first, err := readKey(paths[0])
	if err != nil {
		return nil, err
	}
	signing, ok := first.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("signingkeys: %s must hold a private key", paths[0])
	}
	var retired []*ecdsa.PublicKey
	for _, path := range paths[1:] {
		k, err := readKey(path)
		if err != nil {
			return nil, err
		}
		switch v := k.(type) {
		case *ecdsa.PrivateKey:
			retired = append(retired, &v.PublicKey)
		case *ecdsa.PublicKey:
			retired = append(retired, v)
		}
	}
	return New(signing, WithRetired(retired...))
}

func readKey(path string) (any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("signingkeys: read %s: %w", path, err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("signingkeys: %s is not PEM", path)
	}
	var key any
	switch block.Type {
	case "PRIVATE KEY":
		key, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(block.Bytes)
	case "PUBLIC KEY":
		key, err = x509.ParsePKIXPublicKey(block.Bytes)
	default:
		return nil, fmt.Errorf("signingkeys: %s has an unsupported PEM type %q", path, block.Type)
	}
	if err != nil {
		return nil, fmt.Errorf("signingkeys: parse %s: %w", path, err)
	}
	switch k := key.(type) {
	case *ecdsa.PrivateKey:
		if k.Curve != elliptic.P256() {
			return nil, fmt.Errorf("signingkeys: %s is not a P-256 key", path)
		}
	case *ecdsa.PublicKey:
		if k.Curve != elliptic.P256() {
			return nil, fmt.Errorf("signingkeys: %s is not a P-256 key", path)
		}
	default:
		return nil, fmt.Errorf("signingkeys: %s is not an ECDSA key", path)
	}
	return key, nil
}

func publicJWK(k *ecdsa.PublicKey) (jose.JSONWebKey, error) {
	jwk := jose.JSONWebKey{Key: k, Algorithm: string(jose.ES256), Use: "sig"}
	thumb, err := jwk.Thumbprint(crypto.SHA256)
	if err != nil {
		return jose.JSONWebKey{}, fmt.Errorf("signingkeys: thumbprint: %w", err)
	}
	jwk.KeyID = base64.RawURLEncoding.EncodeToString(thumb)
	return jwk, nil
}

// KeyID is the key id of the signing key: the RFC 7638 thumbprint of its public key, so the same key always has the same id.
func (r *Ring) KeyID() string { return r.current.KeyID }

// Sign returns a compact JWT of the claims, signed with the signing key and carrying its key id.
func (r *Ring) Sign(claims any) (string, error) {
	token, err := jwt.Signed(r.signer).Claims(claims).Serialize()
	if err != nil {
		return "", fmt.Errorf("signingkeys: sign: %w", err)
	}
	return token, nil
}

// JWKS is the published key set: the signing key first, then the retired keys. It holds no private key.
func (r *Ring) JWKS() []byte { return append([]byte(nil), r.jwks...) }

// Handler serves the JWKS to anyone, read only and cacheable.
func (r *Ring) Handler() http.Handler { return ServeJWKS(r.JWKS) }

// Provider is what the rest of the control plane needs from a token signing key, wherever the key lives: a file (Ring), a
// self-hosted OpenBao Transit key, or a cloud KMS. The key may never leave its backend; only signatures and public keys do.
type Provider interface {
	// KeyID is the key id of the key that signs now.
	KeyID() string
	// Sign returns a compact ES256 JWT of the claims, carrying KeyID.
	Sign(claims any) (string, error)
	// JWKS is the published key set: the signing key and every key whose tokens may still be valid. It holds no private key.
	JWKS() []byte
	// Handler serves the JWKS, public and read only.
	Handler() http.Handler
}

var _ Provider = (*Ring)(nil)

// PublicJWK is the published form of a P-256 public key, with the thumbprint key id every provider uses, so the same key
// has the same id whichever backend signs with it.
func PublicJWK(k *ecdsa.PublicKey) (jose.JSONWebKey, error) {
	if k == nil || k.Curve != elliptic.P256() {
		return jose.JSONWebKey{}, errors.New("signingkeys: a P-256 public key is required")
	}
	return publicJWK(k)
}

// ServeJWKS is the handler every provider shares: read only, cacheable, no secret.
func ServeJWKS(jwks func() []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", cacheSeconds))
		_, _ = w.Write(jwks())
	})
}
