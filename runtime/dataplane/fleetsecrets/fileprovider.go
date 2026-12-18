// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
)

const fileKEKVersion = 1

// FileKeyProvider is the development KeyProvider. One 32 byte master key from a file yields one key-encryption key
// per account (HKDF-SHA256, info "fleetsecrets-kek|"+account), and that key wraps the account's data keys with
// AES-GCM. It exists so that the store works on a laptop and in tests. It is built only for ROBOTELOS_ENVIRONMENT
// development or test; an unset value or production is refused, so a deployment that forgot the setting fails at
// start.
//
// The per-account key separates accounts from one another in use: a data key wrapped for one account does not
// unwrap for another. It does not allow shredding one account: every per-account key is derived from the one master
// key, so destroying a single account's key is not possible. That needs a key per account in a key service.
type FileKeyProvider struct {
	master      []byte
	fingerprint string
}

func checkDevelopment(environment string) error {
	switch strings.ToLower(strings.TrimSpace(environment)) {
	case "development", "test":
		return nil
	}
	return fmt.Errorf("the file key provider is for development only: set ROBOTELOS_ENVIRONMENT to development or test (it is %q), or configure a key service for production", environment)
}

// NewFileKeyProvider reads a base64 encoded 32 byte key from path.
func NewFileKeyProvider(path, environment string) (*FileKeyProvider, error) {
	if err := checkDevelopment(environment); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the key file: %w", err)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	clear(raw)
	if err != nil {
		return nil, errors.New("the key file is not base64")
	}
	defer clear(key)
	return NewFileKeyProviderFromKey(key, environment)
}

// NewFileKeyProviderFromKey builds the provider from a 32 byte key.
func NewFileKeyProviderFromKey(key []byte, environment string) (*FileKeyProvider, error) {
	if err := checkDevelopment(environment); err != nil {
		return nil, err
	}
	if len(key) != dekLength {
		return nil, fmt.Errorf("the key has %d bytes, want %d", len(key), dekLength)
	}
	// The fingerprint names the master key without revealing it: a hash of a domain label and the key.
	sum := sha256.Sum256(append([]byte("robotelos fleet secret kek id\x00"), key...))
	return &FileKeyProvider{master: bytes.Clone(key), fingerprint: hex.EncodeToString(sum[:6])}, nil
}

// KEKIDFor is the id of the account's key. It names the account and the master key, never key material.
func (p *FileKeyProvider) KEKIDFor(account string) string {
	return "file:" + account + ":" + p.fingerprint
}

// accountAEAD derives the account's key-encryption key.
func (p *FileKeyProvider) accountAEAD(account string) (cipher.AEAD, error) {
	kek, err := hkdf.Key(sha256.New, p.master, nil, "fleetsecrets-kek|"+account, dekLength)
	if err != nil {
		return nil, fmt.Errorf("derive the account key: %w", err)
	}
	defer clear(kek)
	return newGCM(kek)
}

// wrapAAD binds the wrapped key to the account, the key id and the key version.
func wrapAAD(account, kekID string, version int) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(account)))
	out = append(out, account...)
	out = binary.BigEndian.AppendUint32(out, uint32(len(kekID)))
	out = append(out, kekID...)
	return binary.BigEndian.AppendUint32(out, uint32(version))
}

// Wrap encrypts dek under the account's key, nonce first, and returns the key id and version it used.
func (p *FileKeyProvider) Wrap(ctx context.Context, account string, dek []byte) ([]byte, string, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", 0, fmt.Errorf("wrap a data key: %w", err)
	}
	if account == "" {
		return nil, "", 0, errors.New("wrap a data key: the account is empty")
	}
	aead, err := p.accountAEAD(account)
	if err != nil {
		return nil, "", 0, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, "", 0, fmt.Errorf("create a nonce: %w", err)
	}
	id := p.KEKIDFor(account)
	return aead.Seal(nonce, nonce, dek, wrapAAD(account, id, fileKEKVersion)), id, fileKEKVersion, nil
}

// Unwrap reverses Wrap. A key id or version that is not this account's, a short value and a value that does not
// authenticate are all ErrOpen.
func (p *FileKeyProvider) Unwrap(ctx context.Context, account, kekID string, kekVersion int, wrapped []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("unwrap a data key: %w", err)
	}
	if account == "" || kekID != p.KEKIDFor(account) || kekVersion != fileKEKVersion {
		return nil, fmt.Errorf("%w: the key id or version is not this account's", ErrOpen)
	}
	aead, err := p.accountAEAD(account)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrProvider, err)
	}
	n := aead.NonceSize()
	if len(wrapped) < n+aead.Overhead() {
		return nil, fmt.Errorf("%w: the wrapped data key is too short", ErrOpen)
	}
	dek, err := aead.Open(nil, wrapped[:n], wrapped[n:], wrapAAD(account, kekID, kekVersion))
	if err != nil {
		return nil, fmt.Errorf("%w: the wrapped data key does not open", ErrOpen)
	}
	return dek, nil
}
