// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cliconfig

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func none(string) string { return "" }

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestSetUseResolveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	tokenFile := filepath.Join(t.TempDir(), "tok")
	if err := f.SetContext("local", Cluster{Server: "127.0.0.1:8788"}, User{TokenFile: tokenFile}, "acme"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetContext("prod", Cluster{Server: "https://robotelos.example.com"}, User{TokenEnv: "PROD_TOKEN"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.UseContext("prod"); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.CurrentContext != "prod" || strings.Join(loaded.ContextNames(), ",") != "local,prod" {
		t.Fatalf("loaded %+v", loaded)
	}
	r, err := loaded.Resolve("", none)
	if err != nil || r.Name != "prod" || r.Server != "https://robotelos.example.com" {
		t.Fatalf("current: %+v %v", r, err)
	}
	local, err := loaded.Resolve("local", none)
	if err != nil || local.Server != "127.0.0.1:8788" || local.Project != "acme" {
		t.Fatalf("explicit beats current: %+v %v", local, err)
	}
}

func TestResolvePrecedenceAndErrors(t *testing.T) {
	f := File{CurrentContext: "a"}
	_ = f.SetContext("a", Cluster{Server: "s-a"}, User{TokenEnv: "X"}, "")
	_ = f.SetContext("b", Cluster{Server: "s-b"}, User{TokenEnv: "X"}, "")
	if r, _ := f.Resolve("", envMap(map[string]string{"ROBOTELOS_CONTEXT": "b"})); r.Name != "b" {
		t.Fatalf("ROBOTELOS_CONTEXT must beat current-context, got %s", r.Name)
	}
	if r, _ := f.Resolve("b", envMap(map[string]string{"ROBOTELOS_CONTEXT": "a"})); r.Name != "b" {
		t.Fatalf("--context must beat ROBOTELOS_CONTEXT, got %s", r.Name)
	}
	if _, err := f.Resolve("gibtesnicht", none); err == nil || !strings.Contains(err.Error(), "known contexts: a, b") {
		t.Fatalf("an unknown named context must fail and list the known ones: %v", err)
	}
	empty := File{}
	if _, err := empty.Resolve("", none); !errors.Is(err, ErrNoContext) {
		t.Fatalf("no selection: %v", err)
	}
}

func TestTokenIsReadFromTheSourceNotStored(t *testing.T) {
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "tok")
	if err := os.WriteFile(tokenFile, []byte("  secret-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := File{}
	_ = f.SetContext("c", Cluster{Server: "s"}, User{TokenFile: tokenFile}, "")
	r, _ := f.Resolve("c", none)
	tok, err := r.Token(none)
	if err != nil || tok != "secret-1" {
		t.Fatalf("token: %q %v", tok, err)
	}
	// A rotated file is picked up on the next call.
	if err := os.WriteFile(tokenFile, []byte("secret-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if tok, _ := r.Token(none); tok != "secret-2" {
		t.Fatalf("rotated token: %q", tok)
	}

	e := File{}
	_ = e.SetContext("env", Cluster{Server: "s"}, User{TokenEnv: "ROBOTELOS_TOK"}, "")
	er, _ := e.Resolve("env", none)
	if tok, err := er.Token(envMap(map[string]string{"ROBOTELOS_TOK": "from-env"})); err != nil || tok != "from-env" {
		t.Fatalf("env token: %q %v", tok, err)
	}
	if _, err := er.Token(none); err == nil {
		t.Fatal("an unset token variable must be an error")
	}
}

func TestSetRequiresServerAndExactlyOneCredentialSource(t *testing.T) {
	f := File{}
	if err := f.SetContext("x", Cluster{}, User{TokenEnv: "T"}, ""); err == nil {
		t.Fatal("a server address is required")
	}
	if err := f.SetContext("x", Cluster{Server: "s"}, User{}, ""); err == nil {
		t.Fatal("a credential source is required")
	}
	if err := f.SetContext("x", Cluster{Server: "s"}, User{TokenEnv: "T", TokenFile: "/t"}, ""); err == nil {
		t.Fatal("token file and token variable together must be refused")
	}
	if err := f.SetContext("has space", Cluster{Server: "s"}, User{TokenEnv: "T"}, ""); err == nil {
		t.Fatal("names with spaces must be refused")
	}
}

func TestDeleteKeepsSharedEntriesAndClearsCurrent(t *testing.T) {
	f := File{}
	_ = f.SetContext("one", Cluster{Server: "s1"}, User{TokenEnv: "T"}, "")
	_ = f.UseContext("one")
	if err := f.DeleteContext("one"); err != nil {
		t.Fatal(err)
	}
	if f.CurrentContext != "" || len(f.Contexts) != 0 || len(f.Clusters) != 0 || len(f.Users) != 0 {
		t.Fatalf("delete must clear the context, its cluster and user, and current: %+v", f)
	}
	if err := f.DeleteContext("one"); err == nil {
		t.Fatal("deleting a missing context must fail")
	}
}

func TestMissingFileIsEmptyAndSaveIsOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ignores Unix permission bits; the file is protected by the user profile ACL instead")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config")
	f, err := Load(path)
	if err != nil || len(f.Contexts) != 0 {
		t.Fatalf("missing file: %+v %v", f, err)
	}
	_ = f.SetContext("c", Cluster{Server: "s"}, User{TokenEnv: "T"}, "")
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("config must not be readable by others: %v", info.Mode().Perm())
	}
}

func TestDefaultPathHonoursRobotelosConfig(t *testing.T) {
	p, err := DefaultPath(envMap(map[string]string{"ROBOTELOS_CONFIG": "/tmp/x"}))
	if err != nil || p != "/tmp/x" {
		t.Fatalf("%q %v", p, err)
	}
	p, err = DefaultPath(none)
	if err != nil || !strings.HasSuffix(p, filepath.Join(".robotelos", "config")) {
		t.Fatalf("default: %q %v", p, err)
	}
}

func TestAPIContextWithLoginCredentialsRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	f, _ := Load(path)
	cluster := Cluster{API: "api.robotelos.example:443", Issuer: "https://idp.example/realms/robotelos", CAFile: "/etc/robotelos/ca.pem"}
	if err := f.SetContext("prod", cluster, User{Login: true}, "acme"); err != nil {
		t.Fatalf("an API context that signs in with robotelos login needs no server address: %v", err)
	}
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := loaded.Resolve("prod", none)
	if err != nil {
		t.Fatal(err)
	}
	if r.API != cluster.API || r.Issuer != cluster.Issuer || r.CAFile != cluster.CAFile || !r.Login || r.Project != "acme" || r.Server != "" {
		t.Fatalf("resolved = %+v", r)
	}
	if r.ClientID != DefaultClientID {
		t.Fatalf("client id = %q, want the default %q", r.ClientID, DefaultClientID)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(strings.ToLower(string(raw)), "token") && !strings.Contains(string(raw), "login") {
		t.Fatalf("config stores credentials: %s", raw)
	}
	if _, err := r.Token(none); !errors.Is(err, ErrUsesLogin) {
		t.Fatalf("Token() for a login context = %v, want ErrUsesLogin", err)
	}
}

func TestCustomClientIDIsKept(t *testing.T) {
	f := File{}
	if err := f.SetContext("c", Cluster{API: "127.0.0.1:8787", Issuer: "http://127.0.0.1:8081/realms/robotelos", ClientID: "my-client"}, User{Login: true}, ""); err != nil {
		t.Fatal(err)
	}
	r, err := f.Resolve("c", none)
	if err != nil || r.ClientID != "my-client" {
		t.Fatalf("resolved = %+v, err = %v", r, err)
	}
}

func TestLoginContextValidation(t *testing.T) {
	good := Cluster{API: "127.0.0.1:8787", Issuer: "http://127.0.0.1:8081/realms/robotelos"}
	tests := map[string]struct {
		cluster Cluster
		user    User
	}{
		"login without an issuer":     {Cluster{API: "127.0.0.1:8787"}, User{Login: true}},
		"login with a token file":     {good, User{Login: true, TokenFile: "/tmp/t"}},
		"login with a token variable": {good, User{Login: true, TokenEnv: "T"}},
		"no server and no API":        {Cluster{Issuer: good.Issuer}, User{Login: true}},
		"no credentials at all":       {good, User{}},
	}
	for name, test := range tests {
		f := File{}
		if err := f.SetContext("c", test.cluster, test.user, ""); err == nil {
			t.Errorf("%s: accepted an invalid context", name)
		}
	}
	// A protocol-server-only context with a static token keeps working.
	f := File{}
	if err := f.SetContext("old", Cluster{Server: "127.0.0.1:8788"}, User{TokenEnv: "T"}, ""); err != nil {
		t.Fatalf("existing context shape rejected: %v", err)
	}
}

// The credential intake is an HTTP endpoint of the accounts server, which the Control API's gRPC address does not name.
func TestTheWebAddressOfAContextRoundTripsAndMustBeAnHTTPAddress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	f, _ := Load(path)
	cluster := Cluster{API: "127.0.0.1:8787", Web: "https://robotelos.example.com"}
	if err := f.SetContext("prod", cluster, User{TokenEnv: "T"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	loaded, _ := Load(path)
	r, err := loaded.Resolve("prod", none)
	if err != nil || r.Web != "https://robotelos.example.com" {
		t.Fatalf("resolved = %+v, %v", r, err)
	}
	for _, bad := range []string{"robotelos.example.com", "ftp://robotelos.example.com", "https://", "/credentials"} {
		g := File{}
		if err := g.SetContext("x", Cluster{API: "127.0.0.1:8787", Web: bad}, User{TokenEnv: "T"}, ""); err == nil {
			t.Errorf("the web address %q was accepted", bad)
		}
	}
}
