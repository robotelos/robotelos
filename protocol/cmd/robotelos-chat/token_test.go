// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeDevToken writes the token file of robotelos dev up under home.
func writeDevToken(t *testing.T, home, token string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(home, ".robotelos", "dev"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".robotelos", "dev", "token"), []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
}

// tokenEnv returns a getenv that knows only ROBOTELOS_TOKEN.
func tokenEnv(v string) func(string) string {
	return func(k string) string {
		if k == "ROBOTELOS_TOKEN" {
			return v
		}
		return ""
	}
}

func TestTokenComesFromEnvironmentThenDevFile(t *testing.T) {
	home := t.TempDir()
	writeDevToken(t, home, "from-file\n")
	for _, c := range []struct{ name, env, want string }{
		{"environment first", "from-env", "from-env"},
		{"dev file next, newline trimmed", "", "from-file"},
	} {
		got, err := resolveToken(tokenEnv(c.env), home)
		if err != nil || got != c.want {
			t.Fatalf("%s: got %q %v, want %q", c.name, got, err, c.want)
		}
	}
}

func TestMissingTokenSaysWhereToGetOne(t *testing.T) {
	_, err := resolveToken(tokenEnv(""), t.TempDir())
	for _, want := range []string{"ROBOTELOS_TOKEN", "~/.robotelos/dev/token", "robotelos dev up"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("got %v, want an error that names %s", err, want)
		}
	}
}
