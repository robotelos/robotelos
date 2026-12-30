// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
)

var (
	// ErrInvalidBinding means the account, environment, secret or version is not valid.
	ErrInvalidBinding = errors.New("invalid secret binding")
	// ErrOpen means an envelope did not open for this binding and key. It does not say which part is wrong.
	ErrOpen = errors.New("the secret does not open")
	// ErrProvider means the key provider failed for a reason that is not an authentication failure: an outage, an
	// unreadable key, a refused call. The secret may well open once the provider works again.
	ErrProvider = errors.New("the key provider failed")
	// ErrUnsupportedFormat means the envelope is in a format this code does not know. It is returned before any
	// call to the key provider.
	ErrUnsupportedFormat = errors.New("the secret envelope format is not supported")
)

const (
	dekLength   = 32
	maxSecretID = 255
	// formatV1 is the envelope of a secret of an account: AES-256-GCM, a 12 byte nonce, the AAD of aadFor.
	formatV1 = 1
	aadLabel = "robotelos-fleet-secret\x00"
)

var uuidFormat = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Binding names one version of one secret. It is the authenticated data of the ciphertext.
type Binding struct {
	AccountID   string // uuid
	Environment string // dev, stg or prod
	SecretID    string // 1 to 255 bytes
	VersionID   string // uuid
}

func validEnvironment(e string) bool { return e == "dev" || e == "stg" || e == "prod" }

func validSecretID(s string) bool { return s != "" && len(s) <= maxSecretID }

// Validate returns ErrInvalidBinding when a field is missing or malformed.
func (b Binding) Validate() error {
	switch {
	case !uuidFormat.MatchString(b.AccountID):
		return fmt.Errorf("%w: the account is not a uuid", ErrInvalidBinding)
	case !validEnvironment(b.Environment):
		return fmt.Errorf("%w: the environment is not dev, stg or prod", ErrInvalidBinding)
	case !validSecretID(b.SecretID):
		return fmt.Errorf("%w: the secret id is empty or longer than %d bytes", ErrInvalidBinding, maxSecretID)
	case !uuidFormat.MatchString(b.VersionID):
		return fmt.Errorf("%w: the version is not a uuid", ErrInvalidBinding)
	}
	return nil
}

// aad is the authenticated data of format 1.
func aad(b Binding) []byte { return aadFor(formatV1, b) }

// aadFor is the authenticated data: a fixed domain label, the format byte, then every field behind a four byte
// length, so two different tuples never give the same bytes, whatever characters a field holds.
func aadFor(format byte, b Binding, more ...string) []byte {
	out := append([]byte(aadLabel), format)
	for _, f := range append([]string{b.AccountID, b.Environment, b.SecretID, b.VersionID}, more...) {
		out = binary.BigEndian.AppendUint32(out, uint32(len(f)))
		out = append(out, f...)
	}
	return out
}

// Envelope is what the database holds for one version.
type Envelope struct {
	Format     int // 1 for Seal, 2 for SealPersonal
	KEKID      string
	KEKVersion int
	WrappedDEK []byte
	Nonce      []byte
	Ciphertext []byte
}

// KeyProvider wraps and unwraps a data key under the account's key-encryption key. The file provider is the
// development one; a key service (OpenBao Transit, a cloud KMS) implements the same two methods.
//
// Error contract: Unwrap returns an error that matches ErrOpen when authentication fails (the ciphertext does not
// open, the key id is not this account's, a KMS reports an invalid ciphertext). It returns anything else (an outage,
// an unreadable key, a refused call) as a plain error, which Open reports as ErrProvider. A provider must not put a
// key or a data key into an error.
type KeyProvider interface {
	// Wrap encrypts dek for the account and returns the wrapped key with the id and the version of the key it used.
	// The caller stores both, so the id never disagrees with the key that wrapped the data key.
	Wrap(ctx context.Context, account string, dek []byte) (wrapped []byte, kekID string, kekVersion int, err error)
	// Unwrap returns the data key that Wrap wrapped for the account under that key id and version.
	Unwrap(ctx context.Context, account, kekID string, kekVersion int, wrapped []byte) ([]byte, error)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return gcm, nil
}

// Seal encrypts value for the binding under a fresh data key, which kp wraps for the binding's account. The key id
// and version in the envelope are the ones kp returned.
func Seal(ctx context.Context, kp KeyProvider, b Binding, value []byte) (Envelope, error) {
	return seal(ctx, kp, b, formatV1, aad(b), value)
}

// seal is Seal for one format, with the authenticated data of that format.
func seal(ctx context.Context, kp KeyProvider, b Binding, format int, aad, value []byte) (Envelope, error) {
	if err := ctx.Err(); err != nil {
		return Envelope{}, fmt.Errorf("seal a secret: %w", err)
	}
	if err := b.Validate(); err != nil {
		return Envelope{}, err
	}
	if len(value) == 0 {
		return Envelope{}, errors.New("an empty value is not a secret")
	}
	dek := make([]byte, dekLength)
	defer clear(dek)
	if _, err := rand.Read(dek); err != nil {
		return Envelope{}, fmt.Errorf("create a data key: %w", err)
	}
	gcm, err := newGCM(dek)
	if err != nil {
		return Envelope{}, fmt.Errorf("seal a secret: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return Envelope{}, fmt.Errorf("create a nonce: %w", err)
	}
	wrapped, kekID, ver, err := kp.Wrap(ctx, b.AccountID, dek)
	if err != nil {
		if ctx.Err() != nil {
			return Envelope{}, fmt.Errorf("seal a secret: %w", ctx.Err())
		}
		return Envelope{}, fmt.Errorf("%w: wrap the data key: %w", ErrProvider, err)
	}
	if kekID == "" || ver < 1 || len(wrapped) == 0 {
		return Envelope{}, fmt.Errorf("%w: wrap the data key: the provider returned no key id, version or wrapped key", ErrProvider)
	}
	return Envelope{Format: format, KEKID: kekID, KEKVersion: ver, WrappedDEK: wrapped, Nonce: nonce, Ciphertext: gcm.Seal(nil, nonce, value, aad)}, nil
}

// Open decrypts an envelope for the binding. A key or ciphertext that does not authenticate is ErrOpen: the caller
// learns that it did not open, not which part was wrong. A provider failure that is not an authentication failure
// (an outage) is ErrProvider, so the caller can retry it. A cancelled context is reported as such.
func Open(ctx context.Context, kp KeyProvider, b Binding, e Envelope) ([]byte, error) {
	return open(ctx, kp, b, formatV1, aad(b), e)
}

// open is Open for one format: an envelope of any other format is refused, whatever it holds.
func open(ctx context.Context, kp KeyProvider, b Binding, format int, aad []byte, e Envelope) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("open a secret: %w", err)
	}
	if err := b.Validate(); err != nil {
		return nil, err
	}
	if e.Format != format {
		return nil, fmt.Errorf("%w: format %d", ErrUnsupportedFormat, e.Format)
	}
	dek, err := kp.Unwrap(ctx, b.AccountID, e.KEKID, e.KEKVersion, e.WrappedDEK)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("open a secret: %w", ctx.Err())
		}
		if errors.Is(err, ErrOpen) {
			return nil, ErrOpen
		}
		return nil, fmt.Errorf("%w: unwrap the data key: %w", ErrProvider, err)
	}
	defer clear(dek)
	if len(dek) != dekLength {
		return nil, ErrOpen
	}
	gcm, err := newGCM(dek)
	if err != nil || len(e.Nonce) != gcm.NonceSize() {
		return nil, ErrOpen
	}
	value, err := gcm.Open(nil, e.Nonce, e.Ciphertext, aad)
	if err != nil {
		return nil, ErrOpen
	}
	return value, nil
}
