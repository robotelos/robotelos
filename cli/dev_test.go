// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/cli/internal/devstack"
)

func TestDoctorTextMarksEachCheck(t *testing.T) {
	var out bytes.Buffer
	writeDoctorText(&out, []devstack.CheckResult{
		{Name: "docker", OK: true, Detail: "server 27.0.1"},
		{Name: "gateway http port", OK: false, Detail: "127.0.0.1:8787 is in use"},
	})
	got := out.String()
	for _, want := range []string{"ok    docker", "FAIL  gateway http port", "127.0.0.1:8787 is in use"} {
		if !strings.Contains(got, want) {
			t.Fatalf("report lacks %q:\n%s", want, got)
		}
	}
}

func TestDevDoctorRejectsExtraArguments(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"dev", "doctor", "surprise"}, &out, &errOut, func(string) string { return "" })
	if err == nil {
		t.Fatal("doctor takes no positional arguments")
	}
}

func TestDevHelpTellsWhichBinariesRunAndThatNothingIsLinked(t *testing.T) {
	var out strings.Builder
	if err := run(t.Context(), []string{"help", "dev"}, &out, &out, func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"robotelos-data-plane", "robotelos-migrate", "--database-url-file", "ROBOTELOS_DEV_DATABASE_URL", "NOBYPASSRLS",
		"robotelos-control-plane", "--issuer-url", "--oidc-client-secret-file", "ROBOTELOS_DEV_OIDC_CLIENT_SECRET",
		"--web", "--fleet-grpc", "--control-api", "--platform-admin",
		"--control-database-url-file", "ROBOTELOS_DEV_CONTROL_DATABASE_URL", "--control-postgres-port",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the help of dev lacks %q:\n%s", want, out.String())
		}
	}
}

// fakeOwnerSecret is a recognisable canary: no output of a refused command may contain it.
const fakeOwnerSecret = "postgres://owner:CANARY-s3cr3t-417@db.example/robotelos"

// mentionsDatabaseURLFlag reports whether text names --database-url itself, not only --database-url-file.
func mentionsDatabaseURLFlag(text string) bool {
	return strings.Contains(strings.ReplaceAll(text, "--database-url-file", ""), "--database-url")
}

// TestTheHelpOfDevNamesOnlyTheSafeWaysToGiveTheDatabaseURL checks that no help text offers --database-url (issue 417): only the
// file and the environment remain.
func TestTheHelpOfDevNamesOnlyTheSafeWaysToGiveTheDatabaseURL(t *testing.T) {
	invocations := [][]string{{"help", "dev"}, {"dev", "--help"}}
	for _, sub := range []string{"up", "down", "status", "doctor"} {
		invocations = append(invocations, []string{"dev", sub, "--help"}, []string{"help", "dev", sub})
	}
	for _, args := range invocations {
		var out strings.Builder
		if err := run(t.Context(), args, &out, &out, func(string) string { return "" }); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if mentionsDatabaseURLFlag(out.String()) {
			t.Errorf("%v still mentions --database-url:\n%s", args, out.String())
		}
	}
	for _, sub := range []string{"up", "status"} {
		var out strings.Builder
		if err := run(t.Context(), []string{"dev", sub, "--help"}, &out, &out, func(string) string { return "" }); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "--database-url-file") {
			t.Errorf("dev %s --help lacks --database-url-file:\n%s", sub, out.String())
		}
	}
}

// TestTheDatabaseURLFlagIsRefusedWithoutRepeatingTheValue covers issue 417: --database-url put the owner URL into process lists and
// shell history. It is refused on every dev subcommand before anything starts, whatever its value and whatever else is given.
func TestTheDatabaseURLFlagIsRefusedWithoutRepeatingTheValue(t *testing.T) {
	file := filepath.Join(t.TempDir(), "url")
	if err := os.WriteFile(file, []byte("postgres://owner:fromfile@h/db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	variants := [][]string{
		{"--database-url", fakeOwnerSecret},
		{"--database-url=" + fakeOwnerSecret},
		{"--database-url="},
		{"--database-url", fakeOwnerSecret, "--database-url-file", file},
	}
	for _, sub := range []string{"up", "down", "status", "doctor"} {
		cases := variants
		if sub == "down" {
			cases = append(cases, []string{"--volumes", "--database-url", fakeOwnerSecret})
		}
		for _, extra := range cases {
			configDir := t.TempDir()
			env := func(k string) string {
				switch k {
				case "ROBOTELOS_CONFIG":
					return filepath.Join(configDir, "config")
				case "ROBOTELOS_DEV_DATABASE_URL":
					return "postgres://owner:fromenv@h/db"
				}
				return ""
			}
			args := append([]string{"dev", sub}, extra...)
			var out, errOut bytes.Buffer
			err := run(t.Context(), args, &out, &errOut, env)
			if err == nil {
				t.Fatalf("%v: the flag must be refused", args)
			}
			if code := exitStatus(err, &errOut); code != 2 {
				t.Errorf("%v: exit %d, want 2 (%v)", args, code, err)
			}
			msg := errOut.String()
			for _, want := range []string{"--database-url-file", "ROBOTELOS_DEV_DATABASE_URL"} {
				if !strings.Contains(msg, want) {
					t.Errorf("%v: the refusal does not name %s: %q", args, want, msg)
				}
			}
			for name, text := range map[string]string{"stdout": out.String(), "stderr": msg, "error": err.Error()} {
				if strings.Contains(text, "CANARY") {
					t.Errorf("%v: %s repeats the value: %q", args, name, text)
				}
			}
			if out.Len() != 0 {
				t.Errorf("%v: nothing may run, but stdout holds %q", args, out.String())
			}
			entries, readErr := os.ReadDir(configDir)
			if readErr != nil || len(entries) != 0 {
				t.Errorf("%v: nothing may start, but the config directory holds %v (%v)", args, entries, readErr)
			}
		}
	}
}

// TestDevStatusTakesTheDatabaseURLFromAFile needs no Docker: an external database is reported without a container.
func TestDevStatusTakesTheDatabaseURLFromAFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "url")
	if err := os.WriteFile(file, []byte(fakeOwnerSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(t.TempDir(), "config")
	env := func(k string) string {
		if k == "ROBOTELOS_CONFIG" {
			return config
		}
		return ""
	}
	var out, errOut bytes.Buffer
	if err := run(t.Context(), []string{"dev", "status", "--database-url-file", file}, &out, &errOut, env); err != nil {
		t.Fatalf("%v; stderr %s", err, &errOut)
	}
	if !strings.Contains(out.String(), "external") {
		t.Errorf("status must report the external database:\n%s", &out)
	}
	if strings.Contains(out.String()+errOut.String(), "CANARY") {
		t.Errorf("status repeats the owner URL:\n%s%s", &out, &errOut)
	}
	if mentionsDatabaseURLFlag(out.String()) {
		t.Errorf("status names the removed flag:\n%s", &out)
	}
}

func TestTheClientSecretComesFromTheFileOrTheEnvironment(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(file, []byte("  from-file\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(k string) string {
		if k == "ROBOTELOS_DEV_OIDC_CLIENT_SECRET" {
			return "from-env"
		}
		return ""
	}
	if got, err := resolveClientSecret(file, env); err != nil || got != "from-file" {
		t.Errorf("the file wins and is trimmed: %q %v", got, err)
	}
	if got, err := resolveClientSecret("", env); err != nil || got != "from-env" {
		t.Errorf("without a file the environment: %q %v", got, err)
	}
	if got, err := resolveClientSecret("", func(string) string { return "" }); err != nil || got != "" {
		t.Errorf("neither: %q %v", got, err)
	}
	_, err := resolveClientSecret(filepath.Join(t.TempDir(), "missing"), env)
	if err == nil || !strings.Contains(err.Error(), "--oidc-client-secret-file") || strings.Contains(err.Error(), "from-env") {
		t.Errorf("an unreadable file is an error that names the flag and no secret: %v", err)
	}
}

func TestNoFlagTakesTheClientSecretValue(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"dev", "doctor", "--oidc-client-secret", "x"}, &out, &errOut, func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error()+errOut.String(), "oidc-client-secret") {
		t.Fatalf("a flag with the secret value must not exist: %v %s", err, errOut.String())
	}
}

// dev up reads the secret file and refuses an unreadable one before anything starts.
func TestUpReadsTheClientSecretFile(t *testing.T) {
	dir := t.TempDir()
	env := func(k string) string {
		if k == "ROBOTELOS_CONFIG" {
			return filepath.Join(dir, "config")
		}
		return ""
	}
	missing := filepath.Join(dir, "no-such-secret")
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"dev", "up", "--oidc-client-secret-file", missing, "--issuer-url", "http://127.0.0.1:1/realms/x"}, &out, &errOut, env)
	if err == nil || !strings.Contains(err.Error(), "--oidc-client-secret-file") {
		t.Fatalf("up must read the secret file: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "dev")); !os.IsNotExist(statErr) {
		t.Fatalf("a refused up must not create the state directory: %v", statErr)
	}
}

func TestTheDatabaseURLComesFromTheFileOrTheEnvironment(t *testing.T) {
	file := filepath.Join(t.TempDir(), "url")
	if err := os.WriteFile(file, []byte("postgres://owner:fromfile@h/db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(k string) string {
		switch k {
		case "ROBOTELOS_DEV_DATABASE_URL":
			return "postgres://owner:fromenv@h/db"
		case "ROBOTELOS_DATABASE_URL":
			return "postgres://real:production@prod/db" // set for other tools: dev up must never use it
		}
		return ""
	}
	for _, tc := range []struct{ file, want string }{
		{file, "postgres://owner:fromfile@h/db"}, // the file takes precedence over the environment
		{"", "postgres://owner:fromenv@h/db"},
	} {
		got, err := resolveDatabaseURL(tc.file, env)
		if err != nil || got != tc.want {
			t.Errorf("%+v: got %q, %v", tc, got, err)
		}
	}
	if _, err := resolveDatabaseURL(filepath.Join(t.TempDir(), "missing"), env); err == nil {
		t.Error("an unreadable file is an error")
	}
	onlyOther := func(k string) string {
		if k == "ROBOTELOS_DATABASE_URL" {
			return "postgres://real:production@prod/db"
		}
		return ""
	}
	if got, err := resolveDatabaseURL("", onlyOther); err != nil || got != "" {
		t.Errorf("ROBOTELOS_DATABASE_URL belongs to other tools; dev up must use the container: %q %v", got, err)
	}
	if got, err := resolveDatabaseURL("", func(string) string { return "" }); err != nil || got != "" {
		t.Errorf("no URL at all means the container: %q %v", got, err)
	}
}

// TestAStrayArgumentOfDevIsNotRepeated covers a mistyped command line: a string flag given without its value takes
// "--database-url" as its value, so the owner URL becomes a positional argument, which must not be echoed.
func TestAStrayArgumentOfDevIsNotRepeated(t *testing.T) {
	configDir := t.TempDir()
	env := func(k string) string {
		if k == "ROBOTELOS_CONFIG" {
			return filepath.Join(configDir, "config")
		}
		return ""
	}
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"dev", "up", "--context-name", "--database-url", fakeOwnerSecret}, &out, &errOut, env)
	if err == nil {
		t.Fatal("a stray argument must be refused")
	}
	exitStatus(err, &errOut)
	if !strings.Contains(err.Error(), "takes no positional arguments, got 1") {
		t.Errorf("unexpected error: %v", err)
	}
	for name, text := range map[string]string{"stdout": out.String(), "stderr": errOut.String(), "error": err.Error()} {
		if strings.Contains(text, "CANARY") {
			t.Errorf("%s repeats the value: %q", name, text)
		}
	}
}

// A control plane file flag without --issuer-url is refused unread, and nothing starts.
func TestControlPlaneFilesWithoutAnIssuerAreRefusedUnread(t *testing.T) {
	for _, sub := range []string{"up", "doctor"} {
		// The client secret belongs to --issuer-url; the control database file is read without an issuer (built-in Keycloak) but
		// refused unread with --no-control-plane.
		for _, c := range []struct{ flag, extra, want string }{
			{"--oidc-client-secret-file", "", "--issuer-url"},
			{"--control-database-url-file", "--no-control-plane", "--no-control-plane"},
		} {
			flag := c.flag
			dir := t.TempDir()
			env := func(k string) string {
				if k == "ROBOTELOS_CONFIG" {
					return filepath.Join(dir, "config")
				}
				return ""
			}
			var out, errOut bytes.Buffer
			args := []string{"dev", sub, flag, filepath.Join(dir, "missing")}
			if c.extra != "" {
				args = append(args, c.extra)
			}
			err := run(t.Context(), args, &out, &errOut, env)
			if err == nil || !strings.Contains(err.Error()+errOut.String(), c.want) || strings.Contains(err.Error(), "read ") {
				t.Errorf("dev %s %s: must be refused naming %s without reading the file: %v %s", sub, flag, c.want, err, errOut.String())
			}
			if _, statErr := os.Stat(filepath.Join(dir, "dev")); !os.IsNotExist(statErr) {
				t.Errorf("dev %s %s: nothing may be created: %v", sub, flag, statErr)
			}
		}
	}
}

func TestTheControlDatabaseURLComesFromTheFileOrTheEnvironment(t *testing.T) {
	file := filepath.Join(t.TempDir(), "url")
	if err := os.WriteFile(file, []byte("postgres://owner:fromfile@h:5434/c\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(k string) string {
		if k == "ROBOTELOS_DEV_CONTROL_DATABASE_URL" {
			return "postgres://owner:fromenv@h:5434/c"
		}
		return ""
	}
	if got, err := resolveControlDatabaseURL(file, env); err != nil || got != "postgres://owner:fromfile@h:5434/c" {
		t.Errorf("the file wins: %q %v", got, err)
	}
	if got, err := resolveControlDatabaseURL("", env); err != nil || got != "postgres://owner:fromenv@h:5434/c" {
		t.Errorf("else the environment: %q %v", got, err)
	}
	if _, err := resolveControlDatabaseURL(filepath.Join(t.TempDir(), "missing"), env); err == nil || !strings.Contains(err.Error(), "--control-database-url-file") {
		t.Errorf("an unreadable file names the flag: %v", err)
	}
}

// --adopt-database exists for dev up only, and has no use with an external database. No case here reaches Docker: the external database
// of the environment keeps down, status and doctor away from it, should one of them take the flag.
func TestAdoptDatabaseBelongsToDevUpWithItsOwnDatabase(t *testing.T) {
	dir := t.TempDir()
	env := func(k string) string {
		switch k {
		case "ROBOTELOS_CONFIG":
			return filepath.Join(dir, "config")
		case "ROBOTELOS_DEV_DATABASE_URL":
			return "postgres://owner@127.0.0.1:1/db"
		}
		return ""
	}
	for _, sub := range []string{"down", "status"} {
		var out, errOut bytes.Buffer
		err := run(t.Context(), []string{"dev", sub, "--adopt-database"}, &out, &errOut, env)
		if err == nil || !strings.Contains(err.Error()+errOut.String(), "adopt-database") {
			t.Errorf("dev %s must refuse --adopt-database: %v", sub, err)
		}
	}
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"dev", "up", "--adopt-database"}, &out, &errOut, env)
	if err == nil || !strings.Contains(err.Error(), "--adopt-database") || !strings.Contains(err.Error(), "external") {
		t.Errorf("dev up refuses it with an external database: %v", err)
	}
	if entries, readErr := os.ReadDir(dir); readErr != nil || len(entries) != 0 {
		t.Errorf("nothing may be written: %v %v", entries, readErr)
	}
	out.Reset()
	if err := run(t.Context(), []string{"help", "dev"}, &out, &errOut, env); err != nil || !strings.Contains(out.String(), "--adopt-database") {
		t.Errorf("the help names the flag: %v", err)
	}
}
