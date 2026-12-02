// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package credentialseal

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func keyFile(t *testing.T, key []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "seal.key")
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(key)+"\n"), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	return path
}

func newSealer(t *testing.T) *Sealer {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("random key: %v", err)
	}
	s, err := FromKeyFile(keyFile(t, key))
	if err != nil {
		t.Fatalf("FromKeyFile: %v", err)
	}
	return s
}

func TestSealThenOpenReturnsThePlaintext(t *testing.T) {
	s := newSealer(t)
	ct, keyID, err := s.Seal(context.Background(), "acct-1", []byte("sk-secret"))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if bytes.Contains(ct, []byte("sk-secret")) {
		t.Fatal("the ciphertext contains the plaintext")
	}
	got, err := s.Open(context.Background(), "acct-1", keyID, ct)
	if err != nil || string(got) != "sk-secret" {
		t.Fatalf("Open = %q, %v; want the plaintext", got, err)
	}
}

func TestSealTwiceGivesDifferentCiphertext(t *testing.T) {
	s := newSealer(t)
	a, _, _ := s.Seal(context.Background(), "acct-1", []byte("same"))
	b, _, _ := s.Seal(context.Background(), "acct-1", []byte("same"))
	if bytes.Equal(a, b) {
		t.Fatal("two seals of one value are identical: the nonce is reused")
	}
}

func TestOpenRefusesAnotherAccountsCiphertext(t *testing.T) {
	s := newSealer(t)
	ct, keyID, _ := s.Seal(context.Background(), "acct-1", []byte("sk-secret"))
	if _, err := s.Open(context.Background(), "acct-2", keyID, ct); err == nil {
		t.Fatal("a ciphertext copied to another account opened")
	}
}

func TestOpenRefusesTamperedAndTruncatedCiphertext(t *testing.T) {
	s := newSealer(t)
	ct, keyID, _ := s.Seal(context.Background(), "acct-1", []byte("sk-secret"))
	flipped := bytes.Clone(ct)
	flipped[len(flipped)-1] ^= 1
	if _, err := s.Open(context.Background(), "acct-1", keyID, flipped); err == nil {
		t.Fatal("a tampered ciphertext opened")
	}
	if _, err := s.Open(context.Background(), "acct-1", keyID, ct[:3]); err == nil {
		t.Fatal("a truncated ciphertext opened")
	}
}

func TestOpenRefusesAnUnknownKeyID(t *testing.T) {
	s := newSealer(t)
	ct, _, _ := s.Seal(context.Background(), "acct-1", []byte("sk-secret"))
	if _, err := s.Open(context.Background(), "acct-1", "other-key", ct); err == nil {
		t.Fatal("a ciphertext sealed under another key opened")
	}
}

func TestKeyIDIsStableAndDoesNotRevealTheKey(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	a, _ := FromKeyFile(keyFile(t, key))
	b, _ := FromKeyFile(keyFile(t, key))
	_, ida, _ := a.Seal(context.Background(), "x", []byte("v"))
	_, idb, _ := b.Seal(context.Background(), "x", []byte("v"))
	if ida != idb || ida == "" {
		t.Fatalf("key ids %q and %q differ for one key", ida, idb)
	}
	if strings.Contains(ida, base64.StdEncoding.EncodeToString(key)[:8]) {
		t.Fatal("the key id contains key material")
	}
}

func TestFromKeyFileRefusesAFileThatIsNotAKey(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for name, path := range map[string]string{
		"missing":      filepath.Join(dir, "nope"),
		"not base64":   write("a", "***"),
		"wrong length": write("b", base64.StdEncoding.EncodeToString([]byte("short"))),
		"empty":        write("c", ""),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := FromKeyFile(path); err == nil {
				t.Fatal("FromKeyFile accepted it")
			}
		})
	}
}

func TestSealRefusesAnEmptyAccount(t *testing.T) {
	if _, _, err := newSealer(t).Seal(context.Background(), "", []byte("v")); err == nil {
		t.Fatal("Seal accepted an empty account id")
	}
}
