// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func noEnv(string) string { return "" }

func TestHelpAndUnknownCommands(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), nil, &out, &out, noEnv); err != nil || !strings.Contains(out.String(), "dev up") {
		t.Fatalf("no arguments must print usage: err=%v out=%q", err, out.String())
	}
	for _, args := range [][]string{{"bogus"}, {"db", "migrate", "up"}} {
		if err := run(context.Background(), args, &out, &out, noEnv); err == nil {
			t.Fatalf("%v must be an unknown command", args)
		}
	}
}

func TestNestedHelpAndCompletion(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"account", "profile", "set", "--help"}, "--picture-url"},
		{[]string{"help", "context", "set"}, "--token-file"},
		{[]string{"test", "run", "--help"}, "--job-dir"},
		{[]string{"test", "run", "--help"}, "Exit codes: 0 passed"},
		{[]string{"test", "run", "--help"}, "--env is an alias"},
		{[]string{"test", "resume", "--help"}, "--parallel"},
		{[]string{"test", "resume", "--help"}, "sandbox target"},
		{[]string{"completion", "powershell"}, "Register-ArgumentCompleter"},
	} {
		var out, stderr bytes.Buffer
		if err := run(context.Background(), tc.args, &out, &stderr, noEnv); err != nil || !strings.Contains(out.String(), tc.want) || stderr.Len() != 0 {
			t.Errorf("%v: want %q on stdout, got %q, stderr %q, error %v", tc.args, tc.want, &out, &stderr, err)
		}
	}
}

func TestContextCommandsAndGlobalFlag(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config")
	env := func(k string) string {
		if k == "ROBOTELOS_CONFIG" {
			return cfg
		}
		return ""
	}
	var out, errOut bytes.Buffer
	do := func(args ...string) error {
		out.Reset()
		return run(context.Background(), args, &out, &errOut, env)
	}
	if err := do("context", "set", "local", "--server", "127.0.0.1:8788", "--token-env", "LOCAL_TOKEN", "--use"); err != nil {
		t.Fatal(err)
	}
	if err := do("context", "set", "prod", "--server", "https://robotelos.example.com", "--token-file", "/secrets/prod", "--project", "acme"); err != nil {
		t.Fatal(err)
	}
	if err := do("context", "list"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "* ") || !strings.Contains(out.String(), "https://robotelos.example.com") {
		t.Fatalf("list: %q", out.String())
	}
	if err := do("context", "current"); err != nil || strings.TrimSpace(out.String()) != "local" {
		t.Fatalf("current should be local: %q %v", out.String(), err)
	}
	if err := do("--context", "prod", "context", "current"); err != nil || strings.TrimSpace(out.String()) != "prod" {
		t.Fatalf("--context must answer for prod: %q %v", out.String(), err)
	}
	if err := do("--context=prod", "context", "current"); err != nil || strings.TrimSpace(out.String()) != "prod" {
		t.Fatalf("--context=NAME form: %q %v", out.String(), err)
	}
	if err := do("context", "current", "--context", "prod"); err != nil || strings.TrimSpace(out.String()) != "prod" {
		t.Fatalf("trailing --context must select prod: %q %v", out.String(), err)
	}
	if err := do("--context", "gibtesnicht", "context", "current"); err == nil {
		t.Fatal("an unknown --context must be an error, not the current context")
	}
	if err := do("context", "use", "prod"); err != nil {
		t.Fatal(err)
	}
	if err := do("context", "delete", "local"); err != nil {
		t.Fatal(err)
	}
	if err := do("context", "current"); err != nil || strings.TrimSpace(out.String()) != "prod" {
		t.Fatalf("after delete: %q %v", out.String(), err)
	}
	if err := do("context", "use", "local"); err == nil {
		t.Fatal("a deleted context cannot become current")
	}
	if err := do("--context"); err == nil {
		t.Fatal("--context without a name must be refused")
	}
	if err := do("--context="); err == nil {
		t.Fatal("an empty context must be refused")
	}
	if err := do("--context", "local", "context", "current", "--context", "prod"); err == nil {
		t.Fatal("conflicting contexts must be refused")
	}
}
