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
)

func TestRoleStatementsCreateANoBypassRLSLoginInAGroup(t *testing.T) {
	stmts, err := roleStatements([]roleSpec{{Login: "robotelos_dev_app", Group: "robotelos_app", Password: "it's-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(stmts, "\n")
	for _, want := range []string{
		"WHERE rolname = 'robotelos_dev_app'",
		"CREATE ROLE robotelos_dev_app",
		"ALTER ROLE robotelos_dev_app LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD 'SCRAM-SHA-256$4096:",
		"GRANT robotelos_app TO robotelos_dev_app",
	} {
		if !strings.Contains(all, want) {
			t.Fatalf("statements lack %q:\n%s", want, all)
		}
	}
}

func TestRoleStatementsRefuseWhatCouldInjectSQL(t *testing.T) {
	for _, r := range []roleSpec{
		{Login: "x; DROP TABLE y", Group: "g", Password: "p"},
		{Login: "ok", Group: "g'--", Password: "p"},
		{Login: "Upper", Group: "g", Password: "p"},
		{Login: "ok", Group: "g", Password: ""},
	} {
		if _, err := roleStatements([]roleSpec{r}); err == nil {
			t.Fatalf("accepted %+v", r)
		}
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
	for _, pw := range []string{"it's-secret", `back\slash`, "plain"} {
		stmts, err := roleStatements([]roleSpec{{Login: "ok", Group: "g", Password: pw}})
		if err != nil {
			t.Fatalf("%q: %v", pw, err)
		}
		all := strings.Join(stmts, "\n")
		if strings.Contains(all, pw) {
			t.Fatalf("the plain password %q is in the statements:\n%s", pw, all)
		}
		if !strings.Contains(all, "PASSWORD 'SCRAM-SHA-256$4096:") {
			t.Fatalf("no SCRAM verifier in:\n%s", all)
		}
	}
	a, _ := roleStatements([]roleSpec{{Login: "ok", Group: "g", Password: "p"}})
	b, _ := roleStatements([]roleSpec{{Login: "ok", Group: "g", Password: "p"}})
	if a[1] == b[1] {
		t.Fatal("two verifiers of one password are equal: the salt is not random")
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
