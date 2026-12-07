// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package secretstore_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/internal/credentialseal"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretstore"
)

const (
	accountA = "00000000-0000-0000-0000-00000000000a"
	accountB = "00000000-0000-0000-0000-00000000000b"
	refOne   = "secret://models/11111111-1111-1111-1111-111111111111"
	refTwo   = "secret://models/22222222-2222-2222-2222-222222222222"
)

// newStore builds the development store over a key generated for the test: no key is ever committed.
func newStore(t *testing.T) (*secretstore.File, string) {
	t.Helper()
	dir := t.TempDir()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyPath, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	sealer, err := credentialseal.FromKeyFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	store, err := secretstore.NewFile(dir, sealer, "development")
	if err != nil {
		t.Fatalf("NewFile: %v", err)
	}
	return store, dir
}

func TestPutThenGetReturnsTheValueForTheSameAccountAndReference(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	if err := store.Put(ctx, accountA, refOne, []byte("sk-test-value")); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, accountA, refOne)
	if err != nil || string(got) != "sk-test-value" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if ok, err := store.Has(ctx, accountA, refOne); err != nil || !ok {
		t.Fatalf("Has = %v, %v", ok, err)
	}
	if ok, _ := store.Has(ctx, accountA, refTwo); ok {
		t.Fatal("Has answers true for a reference that was never written")
	}
}

func TestTheValueIsNotOnDiskInTheClear(t *testing.T) {
	store, dir := newStore(t)
	if err := store.Put(context.Background(), accountA, refOne, []byte("sk-test-value")); err != nil {
		t.Fatal(err)
	}
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return fmt.Errorf("read %s: %w", path, rerr)
		}
		if bytes.Contains(b, []byte("sk-test-value")) {
			t.Errorf("%s holds the value in the clear", path)
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no on-disk secret found")
	}
	t.Run("unix_mode", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Go file modes on Windows do not report ACL permissions")
		}
		for _, path := range files {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm()&0o077 != 0 {
				t.Errorf("%s grants group or other permissions: %04o", path, info.Mode().Perm())
			}
		}
	})
}

func TestAnotherAccountNeverSeesTheValue(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	if err := store.Put(ctx, accountA, refOne, []byte("a-secret")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, accountB, refOne); !errors.Is(err, secretstore.ErrNotFound) {
		t.Fatalf("Get of another account = %v, want ErrNotFound", err)
	}
	if ok, _ := store.Has(ctx, accountB, refOne); ok {
		t.Fatal("Has leaks across accounts")
	}
	// The same reference in another account is another secret.
	if err := store.Put(ctx, accountB, refOne, []byte("b-secret")); err != nil {
		t.Fatal(err)
	}
	a, _ := store.Get(ctx, accountA, refOne)
	b, _ := store.Get(ctx, accountB, refOne)
	if string(a) != "a-secret" || string(b) != "b-secret" {
		t.Fatalf("values = %q and %q", a, b)
	}
}

func TestRotationReplacesTheValueAtTheSameReference(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	_ = store.Put(ctx, accountA, refOne, []byte("old"))
	if err := store.Put(ctx, accountA, refOne, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Get(ctx, accountA, refOne); string(got) != "new" {
		t.Fatalf("after rotation = %q", got)
	}
}

func TestDeleteRemovesTheValueAndIsIdempotent(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	_ = store.Put(ctx, accountA, refOne, []byte("v"))
	if err := store.Delete(ctx, accountA, refOne); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, accountA, refOne); !errors.Is(err, secretstore.ErrNotFound) {
		t.Fatalf("Get after Delete = %v", err)
	}
	if err := store.Delete(ctx, accountA, refOne); err != nil {
		t.Fatalf("a second Delete must succeed: %v", err)
	}
}

func TestAReferenceThatIsNotOneIsRefused(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	for _, ref := range []string{"", "sk-a-real-key", "secret://", "secret://../../etc/passwd", "secret://models/../x", "secret://models/a b", "secret://MODELS/x", "http://models/x", "secret://" + strings.Repeat("a", 300)} {
		if secretstore.ValidRef(ref) {
			t.Errorf("ValidRef(%q) = true", ref)
		}
		if err := store.Put(ctx, accountA, ref, []byte("v")); !errors.Is(err, secretstore.ErrInvalidRef) {
			t.Errorf("Put(%q) = %v, want ErrInvalidRef", ref, err)
		}
		if _, err := store.Get(ctx, accountA, ref); !errors.Is(err, secretstore.ErrInvalidRef) {
			t.Errorf("Get(%q) = %v, want ErrInvalidRef", ref, err)
		}
	}
	if !secretstore.ValidRef(refOne) {
		t.Fatalf("ValidRef(%q) = false", refOne)
	}
	if err := store.Put(ctx, "not-a-uuid", refOne, []byte("v")); err == nil {
		t.Fatal("a store accepted an account that is not an id")
	}
	if err := store.Put(ctx, accountA, refOne, nil); err == nil {
		t.Fatal("an empty value was stored")
	}
}

func TestACopiedFileDoesNotOpenForAnotherAccountOrReference(t *testing.T) {
	store, dir := newStore(t)
	ctx := context.Background()
	_ = store.Put(ctx, accountA, refOne, []byte("a-secret"))
	var file string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			file = path
		}
		return nil
	})
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// Plant the file where the store looks for another account's and another reference's secret.
	for _, c := range []struct{ account, ref string }{{accountB, refOne}, {accountA, refTwo}} {
		dest, err := store.PathOf(c.account, c.ref)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Get(ctx, c.account, c.ref); err == nil {
			t.Errorf("a copied file opened for %s %s: %q", c.account, c.ref, got)
		}
	}
}

func TestACancelledContextWritesNothing(t *testing.T) {
	store, _ := newStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.Put(ctx, accountA, refOne, []byte("v")); !errors.Is(err, context.Canceled) {
		t.Fatalf("Put on a cancelled context = %v", err)
	}
	if ok, _ := store.Has(context.Background(), accountA, refOne); ok {
		t.Fatal("a cancelled Put left a value behind")
	}
	if _, err := store.Get(ctx, accountA, refOne); !errors.Is(err, context.Canceled) {
		t.Fatalf("Get on a cancelled context = %v", err)
	}
}

func TestConcurrentRotationsLeaveOneWholeValue(t *testing.T) {
	store, _ := newStore(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			_ = store.Put(ctx, accountA, refOne, []byte(strings.Repeat(string(rune('a'+i)), 64)))
		})
	}
	wg.Wait()
	got, err := store.Get(ctx, accountA, refOne)
	if err != nil || len(got) != 64 || strings.Trim(string(got), string(got[:1])) != "" {
		t.Fatalf("Get = %q, %v: not one whole value", got, err)
	}
}

func TestTheFileStoreRefusesToRunInProduction(t *testing.T) {
	sealer := newSealer(t)
	for _, env := range []string{"production", "prod", "Production", "", "staging"} {
		if _, err := secretstore.NewFile(t.TempDir(), sealer, env); err == nil {
			t.Errorf("NewFile accepted the environment %q", env)
		} else if !strings.Contains(err.Error(), "development") {
			t.Errorf("the refusal for %q does not say what is allowed: %v", env, err)
		}
	}
	for _, env := range []string{"development", "test"} {
		if _, err := secretstore.NewFile(t.TempDir(), sealer, env); err != nil {
			t.Errorf("NewFile refused the environment %q: %v", env, err)
		}
	}
}

func newSealer(t *testing.T) *credentialseal.Sealer {
	t.Helper()
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	p := filepath.Join(t.TempDir(), "k")
	if err := os.WriteFile(p, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := credentialseal.FromKeyFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
