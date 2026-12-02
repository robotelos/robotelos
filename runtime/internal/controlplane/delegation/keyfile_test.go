// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package delegation_test

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/delegation"
)

func writeKey(t *testing.T, blockType string, der []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "key.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheEnginesKeyIsReadFromAPKCS8PEMFileAndItsPublicHalfIsWhatTheControlAPIConfigures(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(priv)
	got, err := delegation.LoadPrivateKey(writeKey(t, "PRIVATE KEY", der))
	if err != nil || !got.Equal(priv) {
		t.Fatalf("LoadPrivateKey = %v, %v", got, err)
	}
	if want := base64.StdEncoding.EncodeToString(pub); delegation.PublicKeyBase64(got) != want {
		t.Fatalf("PublicKeyBase64 = %q, want %q: the value ROBOTELOS_API_DELEGATION_PUBLIC_KEY takes", delegation.PublicKeyBase64(got), want)
	}
}

func TestAKeyFileThatIsNotAnEd25519PrivateKeyIsRefused(t *testing.T) {
	p256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ecDER, _ := x509.MarshalPKCS8PrivateKey(p256)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	pubDER, _ := x509.MarshalPKIXPublicKey(pub)
	garbage := filepath.Join(t.TempDir(), "g.pem")
	_ = os.WriteFile(garbage, []byte("nope"), 0o600)
	for name, path := range map[string]string{
		"an ECDSA key":     writeKey(t, "PRIVATE KEY", ecDER),
		"a public key":     writeKey(t, "PUBLIC KEY", pubDER),
		"not PEM":          garbage,
		"a missing file":   filepath.Join(t.TempDir(), "none.pem"),
		"an unknown block": writeKey(t, "CERTIFICATE", ecDER),
	} {
		if _, err := delegation.LoadPrivateKey(path); err == nil {
			t.Errorf("%s was loaded", name)
		}
	}
}
