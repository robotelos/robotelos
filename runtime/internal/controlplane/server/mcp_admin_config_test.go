// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheMCPClientAdministrationNeedsAClientIDAndASecretFileTogether(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "admin.secret")
	if err := os.WriteFile(secret, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := accountsEnv(t)
	cfg, err := loadAccountsConfig(env(e))
	if err != nil || cfg.mcpAdminClientID != "" {
		t.Fatalf("without the setting: %+v, %v", cfg, err)
	}
	e["ROBOTELOS_MCP_ADMIN_CLIENT_ID"] = "robotelos-platform-admin"
	e["ROBOTELOS_MCP_ADMIN_CLIENT_SECRET_FILE"] = secret
	cfg, err = loadAccountsConfig(env(e))
	if err != nil || cfg.mcpAdminClientID != "robotelos-platform-admin" || cfg.mcpAdminSecret != "s3cret" {
		t.Fatalf("a complete setting: %+v, %v", cfg, err)
	}
	for name, change := range map[string]func(map[string]string){
		"a client without a secret": func(m map[string]string) { delete(m, "ROBOTELOS_MCP_ADMIN_CLIENT_SECRET_FILE") },
		"a secret without a client": func(m map[string]string) { delete(m, "ROBOTELOS_MCP_ADMIN_CLIENT_ID") },
		"a secret file that is missing": func(m map[string]string) {
			m["ROBOTELOS_MCP_ADMIN_CLIENT_SECRET_FILE"] = filepath.Join(t.TempDir(), "nope")
		},
	} {
		bad := accountsEnv(t)
		bad["ROBOTELOS_MCP_ADMIN_CLIENT_ID"] = "robotelos-platform-admin"
		bad["ROBOTELOS_MCP_ADMIN_CLIENT_SECRET_FILE"] = secret
		change(bad)
		if _, err := loadAccountsConfig(env(bad)); err == nil || !strings.Contains(err.Error(), "MCP_ADMIN_CLIENT") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
