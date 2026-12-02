// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"golang.org/x/oauth2"

	"github.com/robotelos/robotelos/runtime/internal/cliauth"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
)

// loginEnv adds a context that signs in with robotelos login and records how the
// CLI used the sign-in package.
type loginEnv struct {
	*cliEnv
	loginConfig cliauth.Config
	loginCalls  int
	issued      *oauth2.Token
	sourceName  string
}

func newLoginEnv(t *testing.T) *loginEnv {
	t.Helper()
	e := newCLIEnv(t)
	file, _ := cliconfig.Load(e.config)
	if err := file.SetContext("prod", cliconfig.Cluster{API: e.address, Issuer: "https://idp.example/realms/robotelos"}, cliconfig.User{Login: true}, ""); err != nil {
		t.Fatal(err)
	}
	if err := cliconfig.Save(e.config, file); err != nil {
		t.Fatal(err)
	}
	l := &loginEnv{cliEnv: e, issued: &oauth2.Token{AccessToken: "at", RefreshToken: "rt-9"}}
	e.deps.login = func(_ context.Context, cfg cliauth.Config, out io.Writer) (*oauth2.Token, error) {
		l.loginCalls++
		l.loginConfig = cfg
		_, _ = io.WriteString(out, "open the browser\n")
		return l.issued, nil
	}
	e.deps.tokenSource = func(_ context.Context, _ cliauth.Config, store cliauth.Store, name string) (oauth2.TokenSource, error) {
		l.sourceName = name
		if _, err := store.Load(name); err != nil {
			return nil, err
		}
		return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: testToken, TokenType: "Bearer"}), nil
	}
	return l
}

func TestLoginStoresTheRefreshTokenUnderTheContextName(t *testing.T) {
	l := newLoginEnv(t)
	stdout, _, err := l.run("--context", "prod", "login")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := l.deps.store.Load("prod"); err != nil || got != "rt-9" {
		t.Fatalf("stored login = %q, %v", got, err)
	}
	if l.loginConfig.Issuer != "https://idp.example/realms/robotelos" || l.loginConfig.ClientID != cliconfig.DefaultClientID {
		t.Fatalf("login config = %+v", l.loginConfig)
	}
	if !strings.Contains(stdout, "open the browser") || !strings.Contains(stdout, "prod") {
		t.Fatalf("stdout = %q, want the instructions and the context name", stdout)
	}
	if strings.Contains(stdout, "rt-9") {
		t.Fatal("the refresh token was printed")
	}
}

func TestLoginRefusesWhatItCannotUse(t *testing.T) {
	l := newLoginEnv(t)
	l.issued = &oauth2.Token{AccessToken: "at"}
	if _, _, err := l.run("--context", "prod", "login"); err == nil || !strings.Contains(err.Error(), "refresh") {
		t.Fatalf("a provider that issues no refresh token: error = %v", err)
	}
	if _, err := l.deps.store.Load("prod"); !errors.Is(err, cliauth.ErrNotLoggedIn) {
		t.Fatal("a login without a refresh token was stored")
	}
	if _, _, err := l.run("--context", "local", "login"); err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("a context with a static token: error = %v, want an explanation", err)
	}
	if l.loginCalls != 1 {
		t.Fatalf("login ran %d times, want only the attempt for the login context", l.loginCalls)
	}
}

func TestCommandsUseTheStoredLoginAndAskForOneWhenMissing(t *testing.T) {
	l := newLoginEnv(t)
	if _, _, err := l.run("--context", "prod", "whoami"); err == nil || !strings.Contains(err.Error(), "robotelos login") {
		t.Fatalf("not logged in: error = %v, want a pointer to robotelos login", err)
	}
	if len(l.api.lastCalls()) != 0 {
		t.Fatal("the API was called without credentials")
	}
	if err := l.deps.store.Save("prod", "rt-9"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.run("--context", "prod", "whoami"); err != nil {
		t.Fatal(err)
	}
	if l.sourceName != "prod" || l.api.principal.UserID != "user-1" {
		t.Fatalf("token source for %q; server saw %+v", l.sourceName, l.api.principal)
	}
}

func TestLogoutForgetsTheLoginAndIsIdempotent(t *testing.T) {
	l := newLoginEnv(t)
	if err := l.deps.store.Save("prod", "rt-9"); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if _, _, err := l.run("--context", "prod", "logout"); err != nil {
			t.Fatalf("logout #%d: %v", i+1, err)
		}
	}
	if _, err := l.deps.store.Load("prod"); !errors.Is(err, cliauth.ErrNotLoggedIn) {
		t.Fatalf("after logout: %v", err)
	}
	if _, _, err := l.run("--context", "local", "logout"); err == nil {
		t.Fatal("logout of a context without a login was accepted")
	}
}

func TestContextSetAcceptsTheControlAPIAndLoginSettings(t *testing.T) {
	e := newCLIEnv(t)
	if _, _, err := e.run("context", "set", "staging",
		"--api", "api.robotelos.example:443", "--issuer", "https://idp.example/realms/robotelos",
		"--client-id", "my-cli", "--ca-file", "ca.pem", "--login", "--use"); err != nil {
		t.Fatal(err)
	}
	file, err := cliconfig.Load(e.config)
	if err != nil {
		t.Fatal(err)
	}
	r, err := file.Resolve("", e.getenv)
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "staging" || r.API != "api.robotelos.example:443" || r.Issuer != "https://idp.example/realms/robotelos" || r.ClientID != "my-cli" || !r.Login {
		t.Fatalf("resolved = %+v", r)
	}
	if !strings.HasSuffix(r.CAFile, "ca.pem") || r.CAFile == "ca.pem" {
		t.Fatalf("ca file = %q, want an absolute path", r.CAFile)
	}
	list, _, err := e.run("context", "list")
	if err != nil || !strings.Contains(list, "api.robotelos.example:443") {
		t.Fatalf("context list = %q, err = %v; an API-only context must show its address", list, err)
	}
	if _, _, err := e.run("context", "set", "bad", "--api", "x:1", "--login"); err == nil {
		t.Fatal("a login context without an issuer was accepted")
	}
}
