// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTokenComesFromFlagThenEnvironmentThenDevFile(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".robotelos", "dev"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".robotelos", "dev", "token"), []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "ROBOTELOS_TOKEN" {
				return v
			}
			return ""
		}
	}
	for _, c := range []struct{ name, flag, env, want string }{
		{"flag wins", "from-flag", "from-env", "from-flag"},
		{"environment next", "", "from-env", "from-env"},
		{"dev file last, newline trimmed", "", "", "from-file"},
	} {
		got, err := resolveToken(c.flag, env(c.env), home)
		if err != nil || got != c.want {
			t.Fatalf("%s: got %q %v, want %q", c.name, got, err, c.want)
		}
	}
}

func TestMissingTokenSaysWhereToGetOne(t *testing.T) {
	_, err := resolveToken("", func(string) string { return "" }, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "robotelos dev up") {
		t.Fatalf("got %v, want an error that names robotelos dev up", err)
	}
}
