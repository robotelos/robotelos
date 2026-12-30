// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/cli/internal/cliconfig"
)

func TestStateIsCreatedOnceAndReused(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dev")
	first, err := LoadOrCreateState(dir)
	if err != nil {
		t.Fatal(err)
	}
	second, err := LoadOrCreateState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("a restart must keep the same secrets, or the data and the token stop matching")
	}
	if first.PostgresPassword == first.AppPassword || len(first.Token) < 32 {
		t.Fatalf("secrets must be distinct and long: %+v", first)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("state must not be readable by others: %v", info.Mode().Perm())
		}
	}
}

func TestStateRefusesNonHexPasswords(t *testing.T) {
	st := State{PostgresPassword: "x'; DROP ROLE robotelos_app; --", AppPassword: "aa", WorkerPassword: "bb", Token: "cc"}
	if err := st.validate(); err == nil {
		t.Fatal("a password that is not hex must be refused, because it is written into SQL")
	}
	missing := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc"}
	if err := missing.validate(); err == nil {
		t.Fatal("a missing token must be refused")
	}
}

func TestDockerRunPublishesOnLoopbackWithPersistentVolume(t *testing.T) {
	o := Options{StateDir: "/state/dev"}.withDefaults()
	args := strings.Join(dockerRunArgs(o.dataContainer(), otherInstallation), " ")
	for _, want := range []string{
		"--env-file", "-p 127.0.0.1:5433:5432", "-v robotelos-dev-pgdata:/var/lib/postgresql/data", "postgres:16-alpine",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("docker run lacks %q: %s", want, args)
		}
	}
	if strings.Contains(args, "POSTGRES_PASSWORD") {
		t.Fatal("the password must come from the env file, not the command line")
	}
}

func TestParsePublishedPort(t *testing.T) {
	for in, want := range map[string]int{
		"127.0.0.1:5433":             5433,
		"127.0.0.1:5433\n[::1]:5433": 5433,
		"[::1]:6000":                 6000,
	} {
		got, err := parsePublishedPort(in)
		if err != nil || got != want {
			t.Fatalf("%q: got %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := parsePublishedPort("nonsense"); err == nil {
		t.Fatal("garbage must be an error")
	}
}

func TestRegisterContextMakesTheLocalInstanceCurrent(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev")}.withDefaults()
	if err := writeSecret(o.tokenFile(), []byte("token-value-1\n")); err != nil {
		t.Fatal(err)
	}
	if err := registerContext(o); err != nil {
		t.Fatal(err)
	}
	f, err := cliconfig.Load(o.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	r, err := f.Resolve("", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "dev" || r.Server != "http://127.0.0.1:8787" {
		t.Fatalf("resolved: %+v", r)
	}
	tok, err := r.Token(func(string) string { return "" })
	if err != nil || tok != "token-value-1" {
		t.Fatalf("token: %q %v", tok, err)
	}
}

func TestDefaultStateDirSitsNextToTheConfig(t *testing.T) {
	got := DefaultStateDir(filepath.Join("home", ".robotelos", "config"))
	if got != filepath.Join("home", ".robotelos", "dev") {
		t.Fatalf("state dir: %s", got)
	}
}

func TestTheStackKnowsAliceAndBobAsSeparateAccounts(t *testing.T) {
	token := strings.Repeat("a1", 16)
	users := devUsers(token)
	if len(users) != 2 || users[0].Name != "Alice" || users[1].Name != "Bob" {
		t.Fatalf("users: %+v", users)
	}
	if users[0].Token == users[1].Token || users[0].Token == token || users[1].Token == token {
		t.Fatal("each user needs a token of their own")
	}
	if again := devUsers(token); again[0].Token != users[0].Token {
		t.Fatal("the tokens must be the same on every start, or a running console breaks on restart")
	}
	if other := devUsers(strings.Repeat("b2", 16)); other[0].Token == users[0].Token {
		t.Fatal("the tokens must depend on the stack's secret")
	}

	path := filepath.Join(t.TempDir(), "gateway-tokens.json")
	if err := writeSecret(path, tokensDocument(token)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Tokens map[string]struct{ ID, Account string } `json:"tokens"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	tokens := doc.Tokens
	a, b := tokens[users[0].Token], tokens[users[1].Token]
	if a.Account == "" || a.Account == b.Account || a.ID == b.ID {
		t.Fatalf("Alice %+v and Bob %+v must not share an account or a participant", a, b)
	}
	if tokens[token].ID != devPrincipalID {
		t.Fatal("the developer token must keep working")
	}
}

func TestUsersFileHoldsTheTokensForTheConsole(t *testing.T) {
	token := strings.Repeat("a1", 16)
	var got []DevUser
	if err := json.Unmarshal(usersDocument(token), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Token != devUsers(token)[0].Token {
		t.Fatalf("users file: %+v", got)
	}
}
