// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"crypto/rand"
	"encoding/base64"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func credentialKeyFile(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheCredentialIntakeIsOffUntilItsStoreIsConfigured(t *testing.T) {
	cfg, err := loadAccountsConfig(env(accountsEnv(t)))
	if err != nil || cfg.secrets != nil {
		t.Fatalf("cfg.secrets = %v, %v; want none", cfg.secrets, err)
	}
	if cfg.publicURL != "https://app.example" {
		t.Fatalf("public URL = %q, want the origin of the OIDC redirect URL", cfg.publicURL)
	}
}

func TestTheCredentialIntakeNeedsAKeyAndADirectoryAndADevelopmentEnvironment(t *testing.T) {
	e := accountsEnv(t)
	e["ROBOTELOS_WEB_CREDENTIAL_KEY_FILE"] = credentialKeyFile(t)
	e["ROBOTELOS_WEB_SECRET_STORE_DIR"] = filepath.Join(t.TempDir(), "secrets")
	e["ROBOTELOS_ENVIRONMENT"] = "development"
	cfg, err := loadAccountsConfig(env(e))
	if err != nil || cfg.secrets == nil {
		t.Fatalf("a complete configuration: %v, %v", cfg.secrets, err)
	}
	for name, c := range map[string]struct {
		change func(map[string]string)
		want   string
	}{
		"production":              {func(m map[string]string) { m["ROBOTELOS_ENVIRONMENT"] = "production" }, "development"},
		"no environment":          {func(m map[string]string) { delete(m, "ROBOTELOS_ENVIRONMENT") }, "development"},
		"a key and no store":      {func(m map[string]string) { delete(m, "ROBOTELOS_WEB_SECRET_STORE_DIR") }, "together"},
		"a store and no key":      {func(m map[string]string) { delete(m, "ROBOTELOS_WEB_CREDENTIAL_KEY_FILE") }, "together"},
		"a key file that is none": {func(m map[string]string) { m["ROBOTELOS_WEB_CREDENTIAL_KEY_FILE"] = filepath.Join(t.TempDir(), "none") }, "credential"},
	} {
		m := map[string]string{}
		maps.Copy(m, e)
		c.change(m)
		if _, err := loadAccountsConfig(env(m)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestThePublicAddressOfTheServerIsTheOriginOfTheRedirectUnlessStated(t *testing.T) {
	e := accountsEnv(t)
	e["ROBOTELOS_WEB_PUBLIC_URL"] = "https://robotelos.example.com/"
	cfg, err := loadAccountsConfig(env(e))
	if err != nil || cfg.publicURL != "https://robotelos.example.com" {
		t.Fatalf("public URL = %q, %v", cfg.publicURL, err)
	}
	e["ROBOTELOS_WEB_PUBLIC_URL"] = "robotelos.example.com"
	if _, err := loadAccountsConfig(env(e)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_WEB_PUBLIC_URL") {
		t.Fatalf("a public URL without a scheme = %v", err)
	}
}
