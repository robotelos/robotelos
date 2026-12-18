// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileKeyProviderRefusesOutsideDevelopment(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	for _, env := range []string{"", " ", "production", "prod", "staging", "Production"} {
		if _, err := NewFileKeyProviderFromKey(key, env); err == nil {
			t.Errorf("environment %q must be refused", env)
		}
	}
	for _, env := range []string{"development", "test", " Development ", "TEST"} {
		if _, err := NewFileKeyProviderFromKey(key, env); err != nil {
			t.Errorf("environment %q must be accepted: %v", env, err)
		}
	}
}

func TestFileKeyProviderFromFile(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{3}, 32)
	path := filepath.Join(dir, "kek")
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(key)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := NewFileKeyProvider(path, "development")
	if err != nil {
		t.Fatal(err)
	}
	if id := p.KEKIDFor(acctA); !strings.HasPrefix(id, "file:") || !strings.Contains(id, acctA) || strings.Contains(id, base64.StdEncoding.EncodeToString(key)) {
		t.Fatalf("kek id %q", id)
	}
	if _, err := NewFileKeyProvider(path, "production"); err == nil {
		t.Fatal("production must be refused")
	}
	if _, err := NewFileKeyProvider(filepath.Join(dir, "missing"), "test"); err == nil {
		t.Fatal("a missing key file must fail")
	}
	bad := filepath.Join(dir, "bad")
	_ = os.WriteFile(bad, []byte("not base64 !!"), 0o600)
	_, err = NewFileKeyProvider(bad, "test")
	if err == nil || strings.Contains(err.Error(), "not base64 !!") {
		t.Fatalf("a bad key file must fail without echoing it: %v", err)
	}
	short := filepath.Join(dir, "short")
	_ = os.WriteFile(short, []byte(base64.StdEncoding.EncodeToString(key[:16])), 0o600)
	if _, err := NewFileKeyProvider(short, "test"); err == nil {
		t.Fatal("a 16 byte key must fail")
	}
}

func TestFileKeyProviderWrapUnwrap(t *testing.T) {
	ctx := context.Background()
	p := testProvider(t)
	dek := bytes.Repeat([]byte{5}, 32)
	w, id, ver, err := p.Wrap(ctx, acctA, dek)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(w, dek) {
		t.Fatal("the wrapped DEK holds the DEK")
	}
	got, err := p.Unwrap(ctx, acctA, id, ver, w)
	if err != nil || !bytes.Equal(got, dek) {
		t.Fatalf("unwrap: %v", err)
	}
	if _, err := p.Unwrap(ctx, acctA, id, ver+1, w); !errors.Is(err, ErrOpen) {
		t.Fatalf("another kek version must be ErrOpen, got %v", err)
	}
	if _, err := p.Unwrap(ctx, acctA, "file:other", ver, w); !errors.Is(err, ErrOpen) {
		t.Fatalf("another kek id must be ErrOpen, got %v", err)
	}
	if _, err := p.Unwrap(ctx, acctA, id, ver, w[:5]); !errors.Is(err, ErrOpen) {
		t.Fatalf("a short wrapped DEK must be ErrOpen, got %v", err)
	}
	if _, _, _, err := p.Wrap(ctx, "", dek); err == nil {
		t.Fatal("an empty account must be refused")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, _, err := p.Wrap(cancelled, acctA, dek); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if _, err := p.Unwrap(cancelled, acctA, id, ver, w); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}

// One master key, one KEK per account: a data key wrapped for account A does not open for account B, and another
// master key does not open it for the same account.
func TestFileKeyProviderKEKIsPerAccount(t *testing.T) {
	ctx := context.Background()
	p := testProvider(t)
	dek := bytes.Repeat([]byte{5}, 32)
	w, idA, ver, err := p.Wrap(ctx, acctA, dek)
	if err != nil {
		t.Fatal(err)
	}
	_, idB, _, err := p.Wrap(ctx, acctB, dek)
	if err != nil {
		t.Fatal(err)
	}
	if idA == idB || !strings.Contains(idA, acctA) || !strings.Contains(idB, acctB) {
		t.Fatalf("kek ids must name the account: %q %q", idA, idB)
	}
	if _, err := p.Unwrap(ctx, acctB, idA, ver, w); !errors.Is(err, ErrOpen) {
		t.Fatalf("account B with A's kek id: want ErrOpen, got %v", err)
	}
	if _, err := p.Unwrap(ctx, acctB, idB, ver, w); !errors.Is(err, ErrOpen) {
		t.Fatalf("account B with B's kek id and A's wrapped key: want ErrOpen, got %v", err)
	}
	other, err := NewFileKeyProviderFromKey(bytes.Repeat([]byte{9}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Unwrap(ctx, acctA, idA, ver, w); !errors.Is(err, ErrOpen) {
		t.Fatalf("another master key: want ErrOpen, got %v", err)
	}
	_, idOther, _, _ := other.Wrap(ctx, acctA, dek)
	if idOther == idA {
		t.Fatal("two master keys must not share a kek id")
	}
	if _, err := other.Unwrap(ctx, acctA, idOther, ver, w); !errors.Is(err, ErrOpen) {
		t.Fatalf("another master key with its own id: want ErrOpen, got %v", err)
	}
}
