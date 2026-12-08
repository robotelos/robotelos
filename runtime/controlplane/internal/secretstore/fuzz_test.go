// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package secretstore_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretstore"
)

// FuzzValidRef: a reference is a logical name. Whatever text is tried, an accepted reference starts with the scheme,
// has no empty, "." or ".." segment, no backslash, no control character and no space, is short, and names a file that
// stays inside the account's directory, because a reference never becomes a path.
func FuzzValidRef(f *testing.F) {
	f.Add("secret://models/11111111-1111-1111-1111-111111111111")
	f.Add("secret://a/../b")
	f.Add("secret://a//b")
	f.Add("secret://")
	f.Add("secret://" + strings.Repeat("a", 300))
	f.Add("SECRET://x")
	f.Add("secret://a\nb")
	f.Add("secret://é")
	f.Add("sk-live-123")
	f.Add("secret://a/./b")
	f.Add("secret://a\\b")
	f.Fuzz(func(t *testing.T, ref string) {
		valid := secretstore.ValidRef(ref)
		if valid != secretstore.ValidRef(ref) {
			t.Fatal("ValidRef is not deterministic")
		}
		store, dir := newStore(t)
		path, err := store.PathOf(accountA, ref)
		if !valid {
			if !errors.Is(err, secretstore.ErrInvalidRef) {
				t.Fatalf("an invalid reference must be refused with ErrInvalidRef: %v", err)
			}
			if _, gerr := store.Get(context.Background(), accountA, ref); !errors.Is(gerr, secretstore.ErrInvalidRef) {
				t.Fatalf("Get of an invalid reference = %v", gerr)
			}
			return
		}
		if err != nil {
			t.Fatalf("a valid reference has no path: %v", err)
		}
		if !strings.HasPrefix(ref, secretstore.RefPrefix) || len(ref) > len(secretstore.RefPrefix)+201 || strings.ContainsAny(ref, "\\ \t\r\n\x00") {
			t.Fatalf("accepted a reference that is not a plain logical name: %q", ref)
		}
		for seg := range strings.SplitSeq(strings.TrimPrefix(ref, secretstore.RefPrefix), "/") {
			if seg == "" || seg == "." || seg == ".." {
				t.Fatalf("accepted a reference with the segment %q: %q", seg, ref)
			}
		}
		rel, err := filepath.Rel(filepath.Join(dir, accountA), path)
		if err != nil || strings.HasPrefix(rel, "..") || strings.ContainsRune(rel, filepath.Separator) {
			t.Fatalf("the reference %q names a file outside the account's directory: %s", ref, path)
		}
	})
}

// FuzzPutGet: any value that is not empty and is put at a valid reference is read back whole, is not on disk in the clear, and is not in
// another account.
func FuzzPutGet(f *testing.F) {
	f.Add([]byte("sk-test-value"))
	f.Add([]byte(""))
	f.Add([]byte("\x00\xff\n"))
	f.Add([]byte(strings.Repeat("k", 5000)))
	store, dir := (*secretstore.File)(nil), ""
	f.Fuzz(func(t *testing.T, value []byte) {
		if store == nil {
			store, dir = newStore(t)
		}
		ctx := context.Background()
		if len(value) == 0 {
			if err := store.Put(ctx, accountA, refOne, value); err == nil {
				t.Fatal("an empty value was stored")
			}
			return
		}
		if err := store.Put(ctx, accountA, refOne, value); err != nil {
			t.Fatalf("Put: %v", err)
		}
		got, err := store.Get(ctx, accountA, refOne)
		if err != nil || !bytes.Equal(got, value) {
			t.Fatalf("Get = %q, %v, want what was put", got, err)
		}
		if _, err := store.Get(ctx, accountB, refOne); !errors.Is(err, secretstore.ErrNotFound) {
			t.Fatalf("another account sees the value: %v", err)
		}
		path, _ := store.PathOf(accountA, refOne)
		if len(value) >= 8 && fileContains(t, path, value) {
			t.Fatalf("the value is on disk in the clear (%s)", dir)
		}
	})
}

func fileContains(t *testing.T, path string, value []byte) bool {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(body), string(value))
}
