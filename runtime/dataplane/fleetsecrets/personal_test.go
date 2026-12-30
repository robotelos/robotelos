// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

const (
	connA = "00000000-0000-0000-0000-0000000000c1"
	connB = "00000000-0000-0000-0000-0000000000c2"
)

func personalBinding() PersonalBinding {
	return PersonalBinding{AccountID: acctA, Environment: "dev", SecretID: "calendar", VersionID: verA, Principal: "par_anna", ConnectionID: connA}
}

func TestAPersonalCredentialOpensOnlyForItsPersonAndConnection(t *testing.T) {
	ctx, p := context.Background(), testProvider(t)
	env, err := SealPersonal(ctx, p, personalBinding(), testValue)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := OpenPersonal(ctx, p, personalBinding(), env); err != nil || !bytes.Equal(got, testValue) {
		t.Fatalf("the person's own credential did not open: %v", err)
	}
	for name, change := range map[string]func(*PersonalBinding){
		"person":      func(b *PersonalBinding) { b.Principal = "par_ben" },
		"connection":  func(b *PersonalBinding) { b.ConnectionID = connB },
		"account":     func(b *PersonalBinding) { b.AccountID = acctB },
		"environment": func(b *PersonalBinding) { b.Environment = "prod" },
		"kind":        func(b *PersonalBinding) { b.SecretID = "mail" },
		"version":     func(b *PersonalBinding) { b.VersionID = verB },
	} {
		b := personalBinding()
		change(&b)
		if _, err := OpenPersonal(ctx, p, b, env); !errors.Is(err, ErrOpen) {
			t.Errorf("another %s: %v, want ErrOpen", name, err)
		}
	}
}

// The two formats never open each other, also when the format of the stored row is changed.
func TestThePersonalFormatAndTheAccountFormatDoNotMix(t *testing.T) {
	ctx, p, b := context.Background(), testProvider(t), personalBinding()
	personal, err := SealPersonal(ctx, p, b, testValue)
	if err != nil {
		t.Fatal(err)
	}
	account, err := Seal(ctx, p, b.Binding, testValue)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, p, b.Binding, personal); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("Open of a personal envelope: %v", err)
	}
	if _, err := OpenPersonal(ctx, p, b, account); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("OpenPersonal of an account envelope: %v", err)
	}
	personal.Format, account.Format = formatV1, formatPersonal
	if _, err := Open(ctx, p, b.Binding, personal); !errors.Is(err, ErrOpen) {
		t.Errorf("Open of a relabelled personal envelope: %v", err)
	}
	if _, err := OpenPersonal(ctx, p, b, account); !errors.Is(err, ErrOpen) {
		t.Errorf("OpenPersonal of a relabelled account envelope: %v", err)
	}
}

func TestAPersonalBindingNamesAPersonAndAConnection(t *testing.T) {
	for name, change := range map[string]func(*PersonalBinding){
		"no person":      func(b *PersonalBinding) { b.Principal = "" },
		"a long person":  func(b *PersonalBinding) { b.Principal = strings.Repeat("p", maxPrincipal+1) },
		"no connection":  func(b *PersonalBinding) { b.ConnectionID = "" },
		"no environment": func(b *PersonalBinding) { b.Environment = "" },
	} {
		b := personalBinding()
		change(&b)
		if _, err := SealPersonal(context.Background(), testProvider(t), b, testValue); !errors.Is(err, ErrInvalidBinding) {
			t.Errorf("%s: seal: %v", name, err)
		}
		if _, err := OpenPersonal(context.Background(), testProvider(t), b, Envelope{Format: formatPersonal}); !errors.Is(err, ErrInvalidBinding) {
			t.Errorf("%s: open: %v", name, err)
		}
	}
}
