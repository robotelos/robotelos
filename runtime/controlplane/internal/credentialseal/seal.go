// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package credentialseal encrypts tenant credentials before they are stored, with
// AES-256-GCM under a key from a file. The account id is bound to every
// ciphertext as additional authenticated data, so a ciphertext copied into
// another account does not open. It is the development key provider of ADR 0005
// (decision 11); a KMS provider replaces it behind the same two methods.
package credentialseal

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
)

const keyLength = 32

// Sealer seals and opens credentials under one key.
type Sealer struct {
	aead  cipher.AEAD
	keyID string
}

// FromKeyFile reads a base64 encoded 32 byte key from path.
func FromKeyFile(path string) (*Sealer, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read credential sealing key: %w", err)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("credential sealing key is not base64: %w", err)
	}
	if len(key) != keyLength {
		return nil, fmt.Errorf("credential sealing key has %d bytes, want %d", len(key), keyLength)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}
	// The id names the key without revealing it: a hash of a hash-domain label and the key.
	sum := sha256.Sum256(append([]byte("robotelos credential key id\x00"), key...))
	return &Sealer{aead: aead, keyID: "file:" + hex.EncodeToString(sum[:6])}, nil
}

// Seal encrypts plaintext for accountID and returns the ciphertext, nonce first,
// and the id of the key.
func (s *Sealer) Seal(_ context.Context, accountID string, plaintext []byte) ([]byte, string, error) {
	if accountID == "" {
		return nil, "", errors.New("account id is required to seal a credential")
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, "", fmt.Errorf("create nonce: %w", err)
	}
	return s.aead.Seal(nonce, nonce, plaintext, []byte(accountID)), s.keyID, nil
}

// Open decrypts a ciphertext sealed for accountID under the key named keyID.
func (s *Sealer) Open(_ context.Context, accountID, keyID string, ciphertext []byte) ([]byte, error) {
	if keyID != s.keyID {
		return nil, fmt.Errorf("credential was sealed under key %q, this sealer holds %q", keyID, s.keyID)
	}
	n := s.aead.NonceSize()
	if len(ciphertext) < n+s.aead.Overhead() {
		return nil, errors.New("sealed credential is too short")
	}
	plaintext, err := s.aead.Open(nil, ciphertext[:n], ciphertext[n:], []byte(accountID))
	if err != nil {
		return nil, errors.New("sealed credential does not open for this account")
	}
	return plaintext, nil
}
