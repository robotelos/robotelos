// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"os"
)

// LoadPrivateKey reads the engine's signing key from a PKCS#8 PEM file ("-----BEGIN PRIVATE KEY-----"), for example one
// made with `openssl genpkey -algorithm ed25519`. The key is a file and never an environment value, so it does not leak
// through a process listing, and replacing the file is how it rotates. Anything but an Ed25519 private key is an error.
func LoadPrivateKey(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("delegation: read %s: %w", path, err)
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("delegation: %s is not a PKCS#8 PEM private key", path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("delegation: parse %s: %w", path, err)
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("delegation: %s is not an Ed25519 key", path)
	}
	return key, nil
}

// PublicKeyBase64 is the public half in the form ROBOTELOS_API_DELEGATION_PUBLIC_KEY takes (raw 32 bytes, standard base64),
// so an operator can configure the Control API from the key file the engine holds.
func PublicKeyBase64(key ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
}
