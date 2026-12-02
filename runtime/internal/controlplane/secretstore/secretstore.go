// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package secretstore keeps the value behind a secret reference, per account (ADR 0005 and 0016). The control
// database holds the reference only, a release carries the reference only, and a value reaches the store through
// the credential intake, never through the Control API. A store is the seam between that intake and the backend
// that holds the values: a file for development, a managed secret store later.
package secretstore

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

var (
	// ErrNotFound means the store holds no value for the reference in that account.
	ErrNotFound = errors.New("no secret is stored for this reference")
	// ErrInvalidRef means the text is not a reference to a secret.
	ErrInvalidRef = errors.New("not a secret reference")
)

// Store keeps values by reference, one namespace per account. The same reference in two accounts names two secrets.
type Store interface {
	// Put stores a value at the reference, replacing the value a rotation replaces.
	Put(ctx context.Context, accountID, ref string, value []byte) error
	// Get returns the value, or ErrNotFound.
	Get(ctx context.Context, accountID, ref string) ([]byte, error)
	// Has reports whether a value is stored, without opening it.
	Has(ctx context.Context, accountID, ref string) (bool, error)
	// Delete removes the value. Deleting what is not there succeeds.
	Delete(ctx context.Context, accountID, ref string) error
}

// RefPrefix starts every reference to a secret; a release carries nothing else of a credential.
const RefPrefix = "secret://"

var refFormat = regexp.MustCompile(`^secret://[a-z0-9][a-z0-9._/-]{0,200}$`)

// ValidRef reports whether s is a reference: a logical name, never a value and never a path.
func ValidRef(s string) bool {
	if !refFormat.MatchString(s) {
		return false
	}
	for segment := range strings.SplitSeq(strings.TrimPrefix(s, RefPrefix), "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func check(accountID, ref string) error {
	if !core.IsUUID(accountID) {
		return fmt.Errorf("%w: the account is not an id", ErrInvalidRef)
	}
	if !ValidRef(ref) {
		return ErrInvalidRef
	}
	return nil
}

// Sealer encrypts a value for an account, with the account as authenticated data. credentialseal.Sealer is one.
type Sealer interface {
	Seal(ctx context.Context, accountID string, plaintext []byte) (ciphertext []byte, keyID string, err error)
	Open(ctx context.Context, accountID, keyID string, ciphertext []byte) ([]byte, error)
}

// File is the development store: one encrypted file per secret under a directory, sealed with AES-GCM under a key from
// a key file (ADR 0005, decision 11). It exists so that the intake works on a laptop and in the end-to-end tests.
// NewFile refuses any environment but development and test, so it cannot be mistaken for a production store.
type File struct {
	dir    string
	sealer Sealer
}

// NewFile opens the store in dir, creating it. environment is the deployment's own statement of what it is
// (ROBOTELOS_ENVIRONMENT): only "development" and "test" are accepted. An unset or other value is refused, so a
// production deployment that forgot the setting fails at start instead of keeping secrets in a directory.
func NewFile(dir string, sealer Sealer, environment string) (*File, error) {
	switch strings.ToLower(strings.TrimSpace(environment)) {
	case "development", "test":
	default:
		return nil, fmt.Errorf("the file secret store is for development only: set ROBOTELOS_ENVIRONMENT to development or test (it is %q), or configure a secret store for production", environment)
	}
	if sealer == nil || strings.TrimSpace(dir) == "" {
		return nil, errors.New("the file secret store needs a directory and a sealing key")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create the secret store directory: %w", err)
	}
	return &File{dir: dir, sealer: sealer}, nil
}

// aad binds a ciphertext to its account and its reference, so a file copied to another name does not open.
func aad(accountID, ref string) string { return accountID + "\x00" + ref }

// PathOf returns the file that holds the secret. The name is a hash of the reference, so a reference never becomes
// a path.
func (f *File) PathOf(accountID, ref string) (string, error) {
	if err := check(accountID, ref); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(ref))
	return filepath.Join(f.dir, accountID, hex.EncodeToString(sum[:])+".secret"), nil
}

type fileBody struct {
	KeyID      string `json:"key_id"`
	Ciphertext string `json:"ciphertext"`
}

// Put writes the secret through a temporary file and a rename, so a reader sees the old value or the new one.
func (f *File) Put(ctx context.Context, accountID, ref string, value []byte) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("store a secret: %w", err)
	}
	path, err := f.PathOf(accountID, ref)
	if err != nil {
		return err
	}
	if len(value) == 0 {
		return errors.New("an empty value is not a secret")
	}
	ct, keyID, err := f.sealer.Seal(ctx, aad(accountID, ref), value)
	if err != nil {
		return fmt.Errorf("seal a secret: %w", err)
	}
	body, err := json.Marshal(fileBody{KeyID: keyID, Ciphertext: base64.StdEncoding.EncodeToString(ct)})
	if err != nil {
		return fmt.Errorf("encode a secret: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create the account directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".put-*")
	if err != nil {
		return fmt.Errorf("create a temporary secret file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("restrict the secret file: %w", err)
	}
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write the secret file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close the secret file: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("store a secret: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace the secret file: %w", err)
	}
	return nil
}

// Get opens the secret.
func (f *File) Get(ctx context.Context, accountID, ref string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read a secret: %w", err)
	}
	path, err := f.PathOf(accountID, ref)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read the secret file: %w", err)
	}
	var body fileBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("the secret file is damaged: %w", err)
	}
	ct, err := base64.StdEncoding.DecodeString(body.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("the secret file is damaged: %w", err)
	}
	value, err := f.sealer.Open(ctx, aad(accountID, ref), body.KeyID, ct)
	if err != nil {
		return nil, fmt.Errorf("open a secret: %w", err)
	}
	return value, nil
}

// Has reports whether the secret's file exists.
func (f *File) Has(ctx context.Context, accountID, ref string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("look up a secret: %w", err)
	}
	path, err := f.PathOf(accountID, ref)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up a secret: %w", err)
	}
	return true, nil
}

// Delete removes the secret's file.
func (f *File) Delete(ctx context.Context, accountID, ref string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("delete a secret: %w", err)
	}
	path, err := f.PathOf(accountID, ref)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete the secret file: %w", err)
	}
	return nil
}
