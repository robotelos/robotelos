// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"strings"
	"testing"
)

const (
	devIssuer  = "http://127.0.0.1:18081/realms/robotelos"
	devSubject = "3f6b9a52-7c1d-4e8f-9a0b-1c2d3e4f5a6b"
	devUserID  = "8d7c6b5a-4e3f-4a1b-9c8d-7e6f5a4b3c2d"
	devEmail   = "dev@robotelos.localhost"
)

func devIdentityArgs(overrides ...string) []string {
	flags := map[string]string{"--issuer": devIssuer, "--subject": devSubject, "--user-id": devUserID, "--email": devEmail}
	for i := 0; i+1 < len(overrides); i += 2 {
		flags[overrides[i]] = overrides[i+1]
	}
	args := []string{"dev-identity"}
	for _, f := range []string{"--issuer", "--subject", "--user-id", "--email"} {
		if v, ok := flags[f]; ok && v != "-" {
			args = append(args, f, v)
		}
	}
	return args
}

// dev-identity runs only in development, before it reads the URL, and checks each argument before it connects.
func TestDevIdentityIsGatedAndChecksItsArguments(t *testing.T) {
	url := map[string]string{"ROBOTELOS_DATABASE_URL": badURL, "ROBOTELOS_ENVIRONMENT": "development"}
	for _, c := range []struct {
		vars    map[string]string
		args    []string
		message string
	}{
		{map[string]string{"ROBOTELOS_DATABASE_URL": badURL}, devIdentityArgs(), "ROBOTELOS_ENVIRONMENT=development"},
		{map[string]string{"ROBOTELOS_DATABASE_URL": badURL, "ROBOTELOS_ENVIRONMENT": "production"}, devIdentityArgs(), "ROBOTELOS_ENVIRONMENT=development"},
		{map[string]string{"ROBOTELOS_DATABASE_URL": badURL, "ROBOTELOS_ENVIRONMENT": "Development"}, devIdentityArgs(), "ROBOTELOS_ENVIRONMENT=development"},
		{map[string]string{"ROBOTELOS_ENVIRONMENT": "development"}, devIdentityArgs(), "ROBOTELOS_DATABASE_URL is required"},
		{url, devIdentityArgs("--issuer", "-"), "--issuer"},
		{url, devIdentityArgs("--issuer", "keycloak/realms/x"), "--issuer"},
		{url, devIdentityArgs("--subject", "-"), "--subject"},
		{url, devIdentityArgs("--user-id", "-"), "--user-id"},
		{url, devIdentityArgs("--user-id", "dev"), "--user-id"},
		{url, devIdentityArgs("--user-id", strings.ToUpper(devUserID)), "--user-id"},
		{url, devIdentityArgs("--email", "-"), "--email"},
		{url, devIdentityArgs("--email", "no-at-sign"), "--email"},
		{url, append(devIdentityArgs(), "extra"), "usage"},
	} {
		wantUsage(t, runCLI(t, c.vars, c.args...), c.args, c.message)
	}
}

func TestDevIdentityHelpNamesTheGateAndTheURL(t *testing.T) {
	r := runCLI(t, nil, "dev-identity", "--help")
	if r.code != 0 {
		t.Fatalf("help: exit %d", r.code)
	}
	for _, want := range []string{"ROBOTELOS_ENVIRONMENT", "development", "ROBOTELOS_DATABASE_URL", "--issuer", "--subject", "--user-id", "--email"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("dev-identity --help lacks %q:\n%s", want, r.stdout)
		}
	}
}
