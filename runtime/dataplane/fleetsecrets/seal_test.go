// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
)

const (
	acctA = "00000000-0000-0000-0000-00000000aaa1"
	acctB = "00000000-0000-0000-0000-00000000aaa2"
	verA  = "00000000-0000-0000-0000-0000000000b1"
	verB  = "00000000-0000-0000-0000-0000000000b2"
)

var testValue = []byte("sk-live-TOP-SECRET-value-0123456789")

func testProvider(t *testing.T) *FileKeyProvider {
	t.Helper()
	p, err := NewFileKeyProviderFromKey(bytes.Repeat([]byte{7}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func testBinding() Binding {
	return Binding{AccountID: acctA, Environment: "dev", SecretID: "models/openai", VersionID: verA}
}

func mustSeal(t *testing.T) (*FileKeyProvider, Envelope) {
	t.Helper()
	p := testProvider(t)
	env, err := Seal(context.Background(), p, testBinding(), testValue)
	if err != nil {
		t.Fatal(err)
	}
	return p, env
}

func TestSealOpenRoundTrip(t *testing.T) {
	p, env := mustSeal(t)
	if bytes.Contains(env.Ciphertext, testValue) {
		t.Fatal("the ciphertext holds the plaintext")
	}
	got, err := Open(context.Background(), p, testBinding(), env)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, testValue) {
		t.Fatal("round trip changed the value")
	}
}

func TestSealUsesFreshDEKAndNonce(t *testing.T) {
	p := testProvider(t)
	a, _ := Seal(context.Background(), p, testBinding(), testValue)
	b, _ := Seal(context.Background(), p, testBinding(), testValue)
	if bytes.Equal(a.WrappedDEK, b.WrappedDEK) || bytes.Equal(a.Nonce, b.Nonce) || bytes.Equal(a.Ciphertext, b.Ciphertext) {
		t.Fatal("two seals of one value share a DEK, a nonce or a ciphertext")
	}
}

func TestOpenBindsAccountEnvironmentSecretVersion(t *testing.T) {
	p, env := mustSeal(t)
	for name, mutate := range map[string]func(*Binding){
		"account":     func(b *Binding) { b.AccountID = acctB },
		"environment": func(b *Binding) { b.Environment = "prod" },
		"secret":      func(b *Binding) { b.SecretID = "models/other" },
		"version":     func(b *Binding) { b.VersionID = verB },
	} {
		b := testBinding()
		mutate(&b)
		if _, err := Open(context.Background(), p, b, env); !errors.Is(err, ErrOpen) {
			t.Errorf("a wrong %s must fail with ErrOpen, got %v", name, err)
		}
	}
}

func TestOpenRefusesTampering(t *testing.T) {
	p, env := mustSeal(t)
	flip := func(b []byte) []byte { c := bytes.Clone(b); c[0] ^= 1; return c }
	for name, e := range map[string]Envelope{
		"ciphertext":  {Format: 1, KEKID: env.KEKID, KEKVersion: env.KEKVersion, WrappedDEK: env.WrappedDEK, Nonce: env.Nonce, Ciphertext: flip(env.Ciphertext)},
		"nonce":       {Format: 1, KEKID: env.KEKID, KEKVersion: env.KEKVersion, WrappedDEK: env.WrappedDEK, Nonce: flip(env.Nonce), Ciphertext: env.Ciphertext},
		"wrapped":     {Format: 1, KEKID: env.KEKID, KEKVersion: env.KEKVersion, WrappedDEK: flip(env.WrappedDEK), Nonce: env.Nonce, Ciphertext: env.Ciphertext},
		"short nonce": {Format: 1, KEKID: env.KEKID, KEKVersion: env.KEKVersion, WrappedDEK: env.WrappedDEK, Nonce: env.Nonce[:3], Ciphertext: env.Ciphertext},
		"empty":       {Format: 1},
	} {
		if _, err := Open(context.Background(), p, testBinding(), e); !errors.Is(err, ErrOpen) {
			t.Errorf("tampered %s must fail with ErrOpen, got %v", name, err)
		}
	}
}

func TestErrorsNeverHoldValueOrKey(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	p, env := mustSeal(t)
	var errs []error
	b := testBinding()
	b.AccountID = acctB
	_, err := Open(context.Background(), p, b, env)
	errs = append(errs, err)
	_, err = Open(context.Background(), failingProvider{}, testBinding(), env)
	errs = append(errs, err)
	_, err = Seal(context.Background(), failingProvider{}, testBinding(), testValue)
	errs = append(errs, err)
	_, err = Seal(context.Background(), p, Binding{}, testValue)
	errs = append(errs, err)
	env.Ciphertext[0] ^= 1
	_, err = Open(context.Background(), p, testBinding(), env)
	errs = append(errs, err)
	for _, e := range errs {
		if e == nil {
			t.Fatal("expected an error")
		}
		s := e.Error()
		for _, secret := range []string{string(testValue), "TOP-SECRET", string(key), "BwcHBwcH"} {
			if strings.Contains(s, secret) {
				t.Errorf("error %q holds a value or key", s)
			}
		}
	}
}

func TestSealValidatesBinding(t *testing.T) {
	p := testProvider(t)
	for name, mutate := range map[string]func(*Binding){
		"empty account":      func(b *Binding) { b.AccountID = "" },
		"account not a uuid": func(b *Binding) { b.AccountID = "acct" },
		"bad environment":    func(b *Binding) { b.Environment = "production" },
		"empty secret":       func(b *Binding) { b.SecretID = "" },
		"long secret":        func(b *Binding) { b.SecretID = strings.Repeat("a", 300) },
		"version not a uuid": func(b *Binding) { b.VersionID = "v1" },
	} {
		b := testBinding()
		mutate(&b)
		if _, err := Seal(context.Background(), p, b, testValue); !errors.Is(err, ErrInvalidBinding) {
			t.Errorf("%s: want ErrInvalidBinding, got %v", name, err)
		}
	}
	if _, err := Seal(context.Background(), p, testBinding(), nil); err == nil {
		t.Error("an empty value is not a secret")
	}
}

// Two different tuples must never give the same authenticated data.
func TestAADIsUnambiguous(t *testing.T) {
	a := aad(Binding{AccountID: "x", Environment: "dev", SecretID: "a|b", VersionID: "c"})
	b := aad(Binding{AccountID: "x", Environment: "dev", SecretID: "a", VersionID: "b|c"})
	if bytes.Equal(a, b) {
		t.Fatal("two tuples share one AAD")
	}
	c := aad(Binding{AccountID: "ab", Environment: "dev", SecretID: "c", VersionID: "d"})
	d := aad(Binding{AccountID: "a", Environment: "dev", SecretID: "bc", VersionID: "d"})
	if bytes.Equal(c, d) {
		t.Fatal("two tuples share one AAD")
	}
}

func TestOpenWithWrongKEK(t *testing.T) {
	_, env := mustSeal(t)
	other, err := NewFileKeyProviderFromKey(bytes.Repeat([]byte{9}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), other, testBinding(), env); !errors.Is(err, ErrOpen) {
		t.Fatalf("want ErrOpen, got %v", err)
	}
}

func TestSealHonoursCancelledContext(t *testing.T) {
	p := testProvider(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Seal(ctx, p, testBinding(), testValue); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}

// failingProvider fails like a key service that is down: an I/O error, not an authentication failure.
type failingProvider struct{ err error }

func (f failingProvider) Wrap(context.Context, string, []byte) ([]byte, string, int, error) {
	return nil, "", 0, f.fail()
}

func (f failingProvider) Unwrap(context.Context, string, string, int, []byte) ([]byte, error) {
	return nil, f.fail()
}

func (f failingProvider) fail() error {
	if f.err != nil {
		return f.err
	}
	return &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
}

func TestProviderFailureIsNotErrOpen(t *testing.T) {
	_, env := mustSeal(t)
	_, err := Open(context.Background(), failingProvider{}, testBinding(), env)
	if !errors.Is(err, ErrProvider) || errors.Is(err, ErrOpen) {
		t.Fatalf("an outage on Unwrap must be ErrProvider and not ErrOpen, got %v", err)
	}
	_, err = Seal(context.Background(), failingProvider{}, testBinding(), testValue)
	if !errors.Is(err, ErrProvider) || errors.Is(err, ErrOpen) {
		t.Fatalf("an outage on Wrap must be ErrProvider and not ErrOpen, got %v", err)
	}
	// A provider that reports an authentication failure is ErrOpen.
	_, err = Open(context.Background(), failingProvider{err: fmt.Errorf("kms: invalid ciphertext: %w", ErrOpen)}, testBinding(), env)
	if !errors.Is(err, ErrOpen) || errors.Is(err, ErrProvider) {
		t.Fatalf("an authentication failure must be ErrOpen, got %v", err)
	}
}

type cancellingProvider struct{ cancel func() }

func (c cancellingProvider) Wrap(context.Context, string, []byte) ([]byte, string, int, error) {
	c.cancel()
	return nil, "", 0, errors.New("interrupted")
}

func (c cancellingProvider) Unwrap(context.Context, string, string, int, []byte) ([]byte, error) {
	c.cancel()
	return nil, errors.New("interrupted")
}

// A cancelled context wins over a provider failure.
func TestProviderFailureWithCancelledContextReportsCancellation(t *testing.T) {
	_, env := mustSeal(t)
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := Open(ctx, cancellingProvider{cancel: cancel}, testBinding(), env); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	if _, err := Seal(ctx2, cancellingProvider{cancel: cancel2}, testBinding(), testValue); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}

type badWrapProvider struct{}

func (badWrapProvider) Wrap(context.Context, string, []byte) ([]byte, string, int, error) {
	return []byte{1}, "", 0, nil
}

func (badWrapProvider) Unwrap(context.Context, string, string, int, []byte) ([]byte, error) {
	return nil, errors.New("unused")
}

// A provider that returns an empty key id or version would write a row that no key opens.
func TestSealRefusesAnIncompleteWrap(t *testing.T) {
	if _, err := Seal(context.Background(), badWrapProvider{}, testBinding(), testValue); !errors.Is(err, ErrProvider) {
		t.Fatalf("want ErrProvider, got %v", err)
	}
}

// The envelope names the key that wrapped the data key, per account, as the provider returned it.
func TestSealRecordsTheKEKTheProviderReturned(t *testing.T) {
	p := testProvider(t)
	a, err := Seal(context.Background(), p, testBinding(), testValue)
	if err != nil {
		t.Fatal(err)
	}
	b := testBinding()
	b.AccountID = acctB
	bEnv, err := Seal(context.Background(), p, b, testValue)
	if err != nil {
		t.Fatal(err)
	}
	if a.KEKID != p.KEKIDFor(acctA) || bEnv.KEKID != p.KEKIDFor(acctB) || a.KEKID == bEnv.KEKID || a.KEKVersion < 1 {
		t.Fatalf("kek ids: %q %q version %d", a.KEKID, bEnv.KEKID, a.KEKVersion)
	}
	if _, err := Open(context.Background(), p, b, a); !errors.Is(err, ErrOpen) {
		t.Fatalf("a row moved to another account must be ErrOpen, got %v", err)
	}
}

// countingProvider counts Unwrap calls on top of a real provider.
type countingProvider struct {
	KeyProvider
	unwraps int
}

func (c *countingProvider) Unwrap(ctx context.Context, account, kekID string, ver int, wrapped []byte) ([]byte, error) {
	c.unwraps++
	return c.KeyProvider.Unwrap(ctx, account, kekID, ver, wrapped)
}

func TestSealSetsFormatOne(t *testing.T) {
	_, env := mustSeal(t)
	if env.Format != 1 {
		t.Fatalf("format = %d, want 1", env.Format)
	}
}

// An envelope in a format this code does not know is refused before any provider call.
func TestOpenRefusesAnUnknownFormatWithoutCallingTheProvider(t *testing.T) {
	p, env := mustSeal(t)
	for _, format := range []int{0, 2, -1} {
		cp := &countingProvider{KeyProvider: p}
		bad := env
		bad.Format = format
		_, err := Open(context.Background(), cp, testBinding(), bad)
		if !errors.Is(err, ErrUnsupportedFormat) || errors.Is(err, ErrProvider) || errors.Is(err, ErrOpen) {
			t.Fatalf("format %d: want ErrUnsupportedFormat only, got %v", format, err)
		}
		if cp.unwraps != 0 {
			t.Fatalf("format %d: Unwrap was called %d times", format, cp.unwraps)
		}
	}
	cp := &countingProvider{KeyProvider: p}
	if _, err := Open(context.Background(), cp, testBinding(), env); err != nil || cp.unwraps != 1 {
		t.Fatalf("format 1 must open with one Unwrap: err %v, unwraps %d", err, cp.unwraps)
	}
}

// A change of the AAD layout makes every stored secret unreadable, so the bytes are pinned.
func TestAADTestVector(t *testing.T) {
	b := Binding{AccountID: acctA, Environment: "dev", SecretID: "models/openai", VersionID: verA}
	want := []byte("robotelos-fleet-secret\x00" + "\x01" +
		"\x00\x00\x00\x24" + acctA +
		"\x00\x00\x00\x03" + "dev" +
		"\x00\x00\x00\x0d" + "models/openai" +
		"\x00\x00\x00\x24" + verA)
	if got := aad(b); !bytes.Equal(got, want) {
		t.Fatalf("aad layout changed:\n got %q\nwant %q", got, want)
	}
}

// The format is part of the authenticated data: a different format byte does not authenticate.
func TestAADBindsTheFormat(t *testing.T) {
	b := testBinding()
	if bytes.Equal(aadFor(1, b), aadFor(2, b)) {
		t.Fatal("the format is not in the AAD")
	}
}
