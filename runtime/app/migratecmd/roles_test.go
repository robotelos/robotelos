// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/clikit"
)

func TestCreateStatementCreatesTheLoginOnlyIfMissingAndSurvivesARace(t *testing.T) {
	stmt, err := createStatement("robotelos_dev_app")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"WHERE rolname = 'robotelos_dev_app'",
		"CREATE ROLE robotelos_dev_app;",
		"EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL",
	} {
		if !strings.Contains(stmt, want) {
			t.Fatalf("statement lacks %q:\n%s", want, stmt)
		}
	}
	grant, err := grantStatement(roleSpec{Login: "robotelos_dev_app", Group: "robotelos_app", Password: "p"})
	if err != nil || grant != "GRANT robotelos_app TO robotelos_dev_app" {
		t.Fatalf("grant = %q, %v", grant, err)
	}
}

// NOSUPERUSER and NOBYPASSRLS are sent only for a login that has the attribute: PostgreSQL refuses either clause
// from an owner without that attribute, even when it would change nothing.
func TestAlterStatementSendsNoSuperuserAndNoBypassRLSOnlyWhenTheLoginHasThem(t *testing.T) {
	r := roleSpec{Login: "robotelos_dev_app", Group: "robotelos_app", Password: "it's-secret"}
	for _, c := range []struct {
		super, bypass bool
		want          string
		not           []string
	}{
		{false, false, "ALTER ROLE robotelos_dev_app LOGIN PASSWORD 'SCRAM-SHA-256$4096:", []string{"SUPERUSER", "BYPASSRLS"}},
		{true, false, "ALTER ROLE robotelos_dev_app LOGIN NOSUPERUSER PASSWORD 'SCRAM-SHA-256$4096:", []string{"BYPASSRLS"}},
		{false, true, "ALTER ROLE robotelos_dev_app LOGIN NOBYPASSRLS PASSWORD 'SCRAM-SHA-256$4096:", []string{"SUPERUSER"}},
		{true, true, "ALTER ROLE robotelos_dev_app LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD 'SCRAM-SHA-256$4096:", nil},
	} {
		stmt, err := alterStatement(r, c.super, c.bypass)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(stmt, c.want) {
			t.Fatalf("super=%v bypass=%v: %q lacks %q", c.super, c.bypass, stmt, c.want)
		}
		for _, n := range c.not {
			if strings.Contains(stmt, n) {
				t.Fatalf("super=%v bypass=%v: %q holds %q", c.super, c.bypass, stmt, n)
			}
		}
	}
}

func TestRoleStatementsRefuseWhatCouldInjectSQL(t *testing.T) {
	for _, r := range []roleSpec{
		{Login: "x; DROP TABLE y", Group: "g", Password: "p"},
		{Login: "ok", Group: "g'--", Password: "p"},
		{Login: "Upper", Group: "g", Password: "p"},
	} {
		if _, err := alterStatement(r, false, false); err == nil && r.Group == "g" {
			t.Fatalf("alter accepted %+v", r)
		}
		if _, err := grantStatement(r); err == nil {
			t.Fatalf("grant accepted %+v", r)
		}
	}
	if _, err := alterStatement(roleSpec{Login: "ok", Group: "g", Password: ""}, false, false); err == nil {
		t.Fatal("alter accepted an empty password")
	}
	if _, err := createStatement("x; DROP TABLE y"); err == nil {
		t.Fatal("create accepted an injected name")
	}
}

func TestParseRolesReadsPasswordsFromTheEnvironmentOrAFileNeverTheCommandLine(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "robotelos_dev_worker"), []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{"ROBOTELOS_ROLE_PASSWORD_ROBOTELOS_DEV_APP": "from-env"}
	got, err := parseRoles([]string{"robotelos_dev_app=robotelos_app", "robotelos_dev_worker=robotelos_worker"}, dir, func(k string) string { return vars[k] })
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Password != "from-env" || got[1].Password != "from-file" {
		t.Fatalf("passwords = %q, %q", got[0].Password, got[1].Password)
	}
	// The environment wins over the directory.
	vars["ROBOTELOS_ROLE_PASSWORD_ROBOTELOS_DEV_WORKER"] = "env-wins"
	got, _ = parseRoles([]string{"robotelos_dev_worker=robotelos_worker"}, dir, func(k string) string { return vars[k] })
	if got[0].Password != "env-wins" {
		t.Fatalf("password = %q", got[0].Password)
	}
}

func TestParseRolesErrorsNameTheSourceAndNeverThePassword(t *testing.T) {
	_, err := parseRoles([]string{"robotelos_dev_app=robotelos_app"}, "", func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ROLE_PASSWORD_ROBOTELOS_DEV_APP") {
		t.Fatalf("missing password: err = %v", err)
	}
	if _, err := parseRoles([]string{"no-equals-sign"}, "", func(string) string { return "p" }); err == nil {
		t.Fatal("a role without =GROUP was accepted")
	}
}

func TestThereIsNoPasswordFlag(t *testing.T) {
	_, err := runErr(t, map[string]string{"ROBOTELOS_DATABASE_URL": "postgres://127.0.0.1:1/x"}, "roles", "--role", "a=b", "--password", "hunter2")
	if err == nil || !strings.Contains(err.Error(), "unknown flag") {
		t.Fatalf("--password must be an unknown flag: %v", err)
	}
}

func TestRolesNeedARoleAndTheDatabaseURL(t *testing.T) {
	if _, err := runErr(t, map[string]string{"ROBOTELOS_DATABASE_URL": "postgres://x"}, "roles"); err == nil || !strings.Contains(err.Error(), "--role") {
		t.Fatalf("roles without --role: err = %v", err)
	}
	vars := map[string]string{"ROBOTELOS_ROLE_PASSWORD_A": "p"}
	if _, err := runErr(t, vars, "roles", "--role", "a=b"); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DATABASE_URL is required") {
		t.Fatalf("roles without URL: err = %v", err)
	}
}

func TestWaitRetriesUntilTheDatabaseAnswers(t *testing.T) {
	calls := 0
	err := waitFor(context.Background(), func(context.Context) error {
		calls++
		if calls < 3 {
			return errors.New("connection refused")
		}
		return nil
	}, time.Minute, time.Millisecond)
	if err != nil || calls != 3 {
		t.Fatalf("calls = %d, err = %v", calls, err)
	}
}

func TestWaitGivesUpAfterTheTimeoutAndNamesTheLastError(t *testing.T) {
	err := waitFor(context.Background(), func(context.Context) error { return errors.New("connection refused") }, 20*time.Millisecond, 5*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "did not become ready") || !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("err = %v", err)
	}
}

func TestWaitStopsWhenTheContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := waitFor(ctx, func(context.Context) error { return errors.New("down") }, time.Minute, time.Hour)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestThePasswordIsSentAsAScramVerifierNeverInPlainText(t *testing.T) {
	for _, pw := range []string{"it's-secret", `back\slash`, "plain", "ärger"} {
		stmt, err := alterStatement(roleSpec{Login: "ok", Group: "g", Password: pw}, true, true)
		if err != nil {
			t.Fatalf("%q: %v", pw, err)
		}
		if strings.Contains(stmt, pw) {
			t.Fatalf("the plain password %q is in the statement:\n%s", pw, stmt)
		}
		if !strings.Contains(stmt, "PASSWORD 'SCRAM-SHA-256$4096:") {
			t.Fatalf("no SCRAM verifier in:\n%s", stmt)
		}
	}
	a, _ := alterStatement(roleSpec{Login: "ok", Group: "g", Password: "p"}, false, false)
	b, _ := alterStatement(roleSpec{Login: "ok", Group: "g", Password: "p"}, false, false)
	if a == b {
		t.Fatal("two verifiers of one password are equal: the salt is not random")
	}
}

// A client normalizes a password (SASLprep) before it derives its SCRAM proof, while the verifier is made from the
// raw bytes. A password that normalization would change could never log in: it is refused, without its text.
func TestParseRolesRefusesAPasswordThatNormalizationWouldChange(t *testing.T) {
	for _, pw := range []string{"äbc", "ª-secret", "Ⅳ-four", "tab\tinside", "\xff\xfe"} {
		vars := map[string]string{"ROBOTELOS_ROLE_PASSWORD_ROBOTELOS_DEV_APP": pw}
		_, err := parseRoles([]string{"robotelos_dev_app=robotelos_app"}, "", func(k string) string { return vars[k] })
		var exit *clikit.ExitError
		if err == nil || !errors.As(err, &exit) || exit.Code != clikit.ExitUsage {
			t.Fatalf("%q: err = %v, want a usage error", pw, err)
		}
		if strings.Contains(err.Error(), pw) || !strings.Contains(err.Error(), "robotelos_dev_app") || !strings.Contains(err.Error(), "normaliz") {
			t.Fatalf("%q: err = %v, want the login and the normalization named and no password", pw, err)
		}
	}
	for _, pw := range []string{"ärger", "plain ASCII with space", "日本"} {
		vars := map[string]string{"ROBOTELOS_ROLE_PASSWORD_ROBOTELOS_DEV_APP": pw}
		if _, err := parseRoles([]string{"robotelos_dev_app=robotelos_app"}, "", func(k string) string { return vars[k] }); err != nil {
			t.Fatalf("%q was refused: %v", pw, err)
		}
	}
}

// The verifier hashes the password's bytes as they are; it never normalizes them itself.
func TestScramVerifierHashesTheRawBytes(t *testing.T) {
	salt := []byte("0123456789abcdef")
	if scramVerifier("ä", salt) == scramVerifier("ä", salt) {
		t.Fatal("the verifier normalized the password")
	}
}

func TestScramVerifierMatchesTheRFC5802Derivation(t *testing.T) {
	salt := []byte("0123456789abcdef")
	got := scramVerifier("pencil", salt)
	salted, err := pbkdf2.Key(sha256.New, "pencil", salt, 4096, 32)
	if err != nil {
		t.Fatal(err)
	}
	mac := func(key []byte, msg string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(msg))
		return h.Sum(nil)
	}
	ck := sha256.Sum256(mac(salted, "Client Key"))
	want := "SCRAM-SHA-256$4096:" + base64.StdEncoding.EncodeToString(salt) + "$" +
		base64.StdEncoding.EncodeToString(ck[:]) + ":" + base64.StdEncoding.EncodeToString(mac(salted, "Server Key"))
	if got != want {
		t.Fatalf("verifier = %s, want %s", got, want)
	}
}
