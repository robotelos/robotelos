// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package substrate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDialValidatesConfig(t *testing.T) {
	dir := t.TempDir()
	ca := writeFile(t, dir, "ca.crt", "not a certificate")
	token := writeFile(t, dir, "token", "abc")

	cases := map[string]DialConfig{
		"missing address":     {ServerName: "api.ate-system.svc", CAFile: ca, TokenFile: token},
		"missing server name": {Address: "127.0.0.1:443", CAFile: ca, TokenFile: token},
		"missing CA":          {Address: "127.0.0.1:443", ServerName: "api.ate-system.svc", TokenFile: token},
		"missing credentials": {Address: "127.0.0.1:443", ServerName: "api.ate-system.svc", CAFile: ca},
	}
	for name, cfg := range cases {
		if _, err := Dial(cfg); err == nil {
			t.Fatalf("%s: Dial succeeded, want error", name)
		}
	}
}

func TestDialRejectsCAFileWithoutCertificates(t *testing.T) {
	dir := t.TempDir()
	ca := writeFile(t, dir, "ca.crt", "not a certificate")
	_, err := Dial(DialConfig{Address: "127.0.0.1:443", ServerName: "api.ate-system.svc", CAFile: ca, TokenFile: writeFile(t, dir, "token", "abc")})
	if err == nil || !strings.Contains(err.Error(), "no PEM certificates") {
		t.Fatalf("Dial error = %v, want no PEM certificates", err)
	}
}

func TestFileTokenCredentialsSendBearerToken(t *testing.T) {
	dir := t.TempDir()
	creds := fileTokenCredentials{path: writeFile(t, dir, "token", "  secret-token\n")}

	md, err := creds.GetRequestMetadata(context.TODO())
	if err != nil {
		t.Fatal(err)
	}
	if got := md["authorization"]; got != "Bearer secret-token" {
		t.Fatalf("authorization = %q", got)
	}
	if !creds.RequireTransportSecurity() {
		t.Fatal("token credentials must require transport security")
	}
}

func TestFileTokenCredentialsRejectEmptyToken(t *testing.T) {
	dir := t.TempDir()
	creds := fileTokenCredentials{path: writeFile(t, dir, "token", "\n")}
	if _, err := creds.GetRequestMetadata(context.TODO()); err == nil {
		t.Fatal("empty token file accepted")
	}
}

func writeFile(t *testing.T, dir, name, contents string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
