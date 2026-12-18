// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package keyprovidertest is the contract suite every fleetsecrets.KeyProvider must pass: the development file
// provider today, a key service (OpenBao Transit, a cloud KMS) later. It imports testing, so call it only from test
// files, and from an external test package (package fleetsecrets_test) so the import does not cycle.
package keyprovidertest

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
)

const (
	accountA = "00000000-0000-0000-0000-00000000aaa1"
	accountB = "00000000-0000-0000-0000-00000000aaa2"
)

// Outage switches the provider's backend between reachable and unreachable. While it is on, every call must fail
// with an error that is not an authentication failure.
type Outage func(on bool)

// Factory returns a fresh provider for one test, and the hook that injects an outage. The hook may be nil when the
// provider has no backend to lose; the outage case is then skipped.
type Factory func(t *testing.T) (fleetsecrets.KeyProvider, Outage)

func dek() []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = byte(0xA0 + i)
	}
	return out
}

// Run runs every contract case against the provider the factory returns.
func Run(t *testing.T, factory Factory) {
	t.Helper()
	ctx := context.Background()
	fresh := func(t *testing.T) (fleetsecrets.KeyProvider, Outage) {
		t.Helper()
		kp, outage := factory(t)
		if kp == nil {
			t.Fatal("the factory returned no provider")
		}
		return kp, outage
	}
	wrap := func(t *testing.T, kp fleetsecrets.KeyProvider, account string) (wrapped []byte, id string, ver int) {
		t.Helper()
		wrapped, id, ver, err := kp.Wrap(ctx, account, dek())
		if err != nil {
			t.Fatalf("wrap: %v", err)
		}
		return wrapped, id, ver
	}

	t.Run("wrap and unwrap round trip per account", func(t *testing.T) {
		kp, _ := fresh(t)
		for _, account := range []string{accountA, accountB} {
			wrapped, id, ver := wrap(t, kp, account)
			got, err := kp.Unwrap(ctx, account, id, ver, wrapped)
			if err != nil || !bytes.Equal(got, dek()) {
				t.Fatalf("account %s: unwrap = %v, %v", account, got, err)
			}
		}
	})

	t.Run("wrap returns an id, a version and a wrapped key that is not the data key", func(t *testing.T) {
		kp, _ := fresh(t)
		wrapped, id, ver := wrap(t, kp, accountA)
		if id == "" || ver < 1 || len(wrapped) == 0 {
			t.Fatalf("id %q, version %d, %d wrapped bytes", id, ver, len(wrapped))
		}
		if bytes.Equal(wrapped, dek()) || bytes.Contains(wrapped, dek()) {
			t.Fatal("the wrapped key holds the data key in clear")
		}
	})

	t.Run("two wraps of one data key differ", func(t *testing.T) {
		kp, _ := fresh(t)
		a, _, _ := wrap(t, kp, accountA)
		b, _, _ := wrap(t, kp, accountA)
		if bytes.Equal(a, b) {
			t.Fatal("two wraps of one data key are identical")
		}
	})

	t.Run("one account does not open another account's wrapped key", func(t *testing.T) {
		kp, _ := fresh(t)
		wrapped, id, ver := wrap(t, kp, accountA)
		if _, err := kp.Unwrap(ctx, accountB, id, ver, wrapped); !errors.Is(err, fleetsecrets.ErrOpen) {
			t.Fatalf("want ErrOpen, got %v", err)
		}
		idB, verB := func() (string, int) { _, i, v := wrap(t, kp, accountB); return i, v }()
		if _, err := kp.Unwrap(ctx, accountB, idB, verB, wrapped); !errors.Is(err, fleetsecrets.ErrOpen) {
			t.Fatalf("with the other account's own key id: want ErrOpen, got %v", err)
		}
	})

	t.Run("an unknown key id or version is ErrOpen", func(t *testing.T) {
		kp, _ := fresh(t)
		wrapped, id, ver := wrap(t, kp, accountA)
		if _, err := kp.Unwrap(ctx, accountA, "unknown-kek-id", ver, wrapped); !errors.Is(err, fleetsecrets.ErrOpen) {
			t.Fatalf("unknown id: want ErrOpen, got %v", err)
		}
		if _, err := kp.Unwrap(ctx, accountA, id, ver+1000, wrapped); !errors.Is(err, fleetsecrets.ErrOpen) {
			t.Fatalf("unknown version: want ErrOpen, got %v", err)
		}
	})

	t.Run("a tampered wrapped key is ErrOpen", func(t *testing.T) {
		kp, _ := fresh(t)
		wrapped, id, ver := wrap(t, kp, accountA)
		for _, i := range []int{0, len(wrapped) / 2, len(wrapped) - 1} {
			bad := bytes.Clone(wrapped)
			bad[i] ^= 1
			if _, err := kp.Unwrap(ctx, accountA, id, ver, bad); !errors.Is(err, fleetsecrets.ErrOpen) {
				t.Fatalf("byte %d flipped: want ErrOpen, got %v", i, err)
			}
		}
		if _, err := kp.Unwrap(ctx, accountA, id, ver, wrapped[:len(wrapped)-1]); !errors.Is(err, fleetsecrets.ErrOpen) {
			t.Fatalf("truncated: want ErrOpen, got %v", err)
		}
	})

	t.Run("the caller owns the returned data key", func(t *testing.T) {
		kp, _ := fresh(t)
		wrapped, id, ver := wrap(t, kp, accountA)
		first, err := kp.Unwrap(ctx, accountA, id, ver, wrapped)
		if err != nil {
			t.Fatal(err)
		}
		clear(first)
		second, err := kp.Unwrap(ctx, accountA, id, ver, wrapped)
		if err != nil || !bytes.Equal(second, dek()) {
			t.Fatalf("after the caller cleared the first result, unwrap = %v, %v", second, err)
		}
	})

	t.Run("a provider outage is not ErrOpen", func(t *testing.T) {
		kp, outage := fresh(t)
		if outage == nil {
			t.Skip("the provider has no outage hook")
		}
		wrapped, id, ver := wrap(t, kp, accountA)
		outage(true)
		_, _, _, wrapErr := kp.Wrap(ctx, accountA, dek())
		_, unwrapErr := kp.Unwrap(ctx, accountA, id, ver, wrapped)
		outage(false)
		for name, err := range map[string]error{"wrap": wrapErr, "unwrap": unwrapErr} {
			if err == nil {
				t.Fatalf("%s succeeded during an outage", name)
			}
			if errors.Is(err, fleetsecrets.ErrOpen) {
				t.Fatalf("%s: an outage must not match ErrOpen: %v", name, err)
			}
		}
		if got, err := kp.Unwrap(ctx, accountA, id, ver, wrapped); err != nil || !bytes.Equal(got, dek()) {
			t.Fatalf("after the outage: %v, %v", got, err)
		}
	})

	t.Run("a cancelled context is a context error", func(t *testing.T) {
		kp, _ := fresh(t)
		wrapped, id, ver := wrap(t, kp, accountA)
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		if _, _, _, err := kp.Wrap(cctx, accountA, dek()); !errors.Is(err, context.Canceled) || errors.Is(err, fleetsecrets.ErrOpen) {
			t.Fatalf("wrap: want context.Canceled, got %v", err)
		}
		if _, err := kp.Unwrap(cctx, accountA, id, ver, wrapped); !errors.Is(err, context.Canceled) || errors.Is(err, fleetsecrets.ErrOpen) {
			t.Fatalf("unwrap: want context.Canceled, got %v", err)
		}
	})

	t.Run("errors do not contain key bytes", func(t *testing.T) {
		kp, outage := fresh(t)
		wrapped, id, ver := wrap(t, kp, accountA)
		bad := bytes.Clone(wrapped)
		bad[0] ^= 1
		var errs []error
		_, err := kp.Unwrap(ctx, accountB, id, ver, wrapped)
		errs = append(errs, err)
		_, err = kp.Unwrap(ctx, accountA, id, ver, bad)
		errs = append(errs, err)
		_, err = kp.Unwrap(ctx, accountA, "unknown-kek-id", ver, wrapped)
		errs = append(errs, err)
		if outage != nil {
			outage(true)
			_, _, _, err = kp.Wrap(ctx, accountA, dek())
			errs = append(errs, err)
			_, err = kp.Unwrap(ctx, accountA, id, ver, wrapped)
			errs = append(errs, err)
			outage(false)
		}
		secrets := [][]byte{dek(), wrapped, bad}
		for _, e := range errs {
			if e == nil {
				t.Fatal("an expected failure did not happen")
			}
			text := e.Error()
			for _, s := range secrets {
				for _, enc := range []string{string(s), hex.EncodeToString(s), base64.StdEncoding.EncodeToString(s), base64.RawStdEncoding.EncodeToString(s), base64.URLEncoding.EncodeToString(s)} {
					if strings.Contains(text, enc) {
						t.Fatalf("an error holds key material: %q", text)
					}
				}
			}
		}
	})
}
