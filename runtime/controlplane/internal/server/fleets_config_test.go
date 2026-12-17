// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/testpki"
	"github.com/robotelos/robotelos/runtime/internal/platform/config"
)

func getenvOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestTheFleetAndReconcilerRolesAreKnown(t *testing.T) {
	got, err := ParseRoles("accounts, reconciler,fleets")
	if err != nil || len(got) != 3 || got[1] != RoleReconciler || got[2] != RoleFleets {
		t.Fatalf("ParseRoles = %v, %v", got, err)
	}
	if _, err := ParseRoles("fleet"); err == nil || !strings.Contains(err.Error(), "fleets") {
		t.Fatalf("a misspelt role = %v, want the valid roles named", err)
	}
}

func TestReconcilerConfig(t *testing.T) {
	cfg, err := loadReconcilerConfig(getenvOf(map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": "postgres://c@h/db"}))
	if err != nil || cfg.interval != 2*time.Second || cfg.databaseURL == "" {
		t.Fatalf("defaults = %+v, %v", cfg, err)
	}
	cfg, err = loadReconcilerConfig(getenvOf(map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": "x", "ROBOTELOS_RECONCILE_INTERVAL": "500ms"}))
	if err != nil || cfg.interval != 500*time.Millisecond {
		t.Fatalf("interval = %+v, %v", cfg, err)
	}
	for name, m := range map[string]map[string]string{
		"no database":     {},
		"a bad interval":  {"ROBOTELOS_CONTROL_DATABASE_URL": "x", "ROBOTELOS_RECONCILE_INTERVAL": "soon"},
		"a too short one": {"ROBOTELOS_CONTROL_DATABASE_URL": "x", "ROBOTELOS_RECONCILE_INTERVAL": "1ms"},
	} {
		if _, err := loadReconcilerConfig(getenvOf(m)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFleetsConfigRequiresTransportSecurityBeyondLoopback(t *testing.T) {
	base := map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": "c", "ROBOTELOS_FLEET_DATABASE_URL": "f"}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		maps.Copy(m, base)
		maps.Copy(m, extra)
		return m
	}
	if cfg, err := loadFleetsConfig(getenvOf(with(map[string]string{"ROBOTELOS_FLEET_GRPC_ADDR": "127.0.0.1:8443"}))); err != nil || cfg.certFile != "" {
		t.Fatalf("a loopback coordinator without TLS = %+v, %v", cfg, err)
	}
	if _, err := loadFleetsConfig(getenvOf(with(map[string]string{"ROBOTELOS_FLEET_GRPC_ADDR": "0.0.0.0:8443"}))); err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Fatalf("a public coordinator without TLS = %v: the bearer credential must not travel in the clear", err)
	}
	if _, err := loadFleetsConfig(getenvOf(with(nil))); err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Fatalf("the default address without TLS = %v, want TLS required", err)
	}
	if cfg, err := loadFleetsConfig(getenvOf(with(map[string]string{"ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE": "c.pem", "ROBOTELOS_FLEET_GRPC_TLS_KEY_FILE": "k.pem"}))); err != nil || cfg.certFile != "c.pem" {
		t.Fatalf("with TLS = %+v, %v", cfg, err)
	}
	for name, m := range map[string]map[string]string{
		"no databases":  {},
		"only a cert":   with(map[string]string{"ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE": "c.pem"}),
		"a bad address": with(map[string]string{"ROBOTELOS_FLEET_GRPC_ADDR": "nonsense"}),
		"no fleet role": {"ROBOTELOS_CONTROL_DATABASE_URL": "c"},
	} {
		if _, err := loadFleetsConfig(getenvOf(m)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPlatformAdministratorsAndTheControlDatabaseGoTogether(t *testing.T) {
	base := map[string]string{
		"ROBOTELOS_WEB_DATABASE_URL": "x", "ROBOTELOS_WEB_OIDC_ISSUER": "https://idp", "ROBOTELOS_WEB_OIDC_CLIENT_ID": "c",
		"ROBOTELOS_WEB_OIDC_CLIENT_SECRET": "s", "ROBOTELOS_WEB_OIDC_REDIRECT_URL": "https://app/auth/callback",
	}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		maps.Copy(m, base)
		maps.Copy(m, extra)
		return m
	}
	cfg, err := loadAccountsConfig(getenvOf(with(map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": "c", "ROBOTELOS_PLATFORM_ADMINS": "u1, u2,,"})))
	if err != nil || len(cfg.platformAdmins) != 2 || cfg.platformAdmins[1] != "u2" {
		t.Fatalf("admins = %+v, %v", cfg.platformAdmins, err)
	}
	if cfg, err := loadAccountsConfig(getenvOf(with(nil))); err != nil || cfg.controlDatabaseURL != "" {
		t.Fatalf("without fleet administration = %+v, %v", cfg, err)
	}
	for name, extra := range map[string]map[string]string{
		"admins without a database": {"ROBOTELOS_PLATFORM_ADMINS": "u1"},
		"a database without admins": {"ROBOTELOS_CONTROL_DATABASE_URL": "c"},
	} {
		if _, err := loadAccountsConfig(getenvOf(with(extra))); err == nil || !strings.Contains(err.Error(), "together") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestBuildRunsTheFleetAndReconcilerRolesTogether(t *testing.T) {
	m := map[string]string{
		RolesVar: "reconciler,fleets", "ROBOTELOS_CONTROL_DATABASE_URL": "postgres://c@h/db", "ROBOTELOS_FLEET_DATABASE_URL": "postgres://f@h/db",
		"ROBOTELOS_FLEET_GRPC_ADDR": "127.0.0.1:0",
	}
	rs, _, err := build(getenvOf(m), nil)
	if err != nil || len(rs) != 2 || rs[0].Name != RoleReconciler || rs[1].Name != RoleFleets {
		t.Fatalf("build = %v, %v", rs, err)
	}
	for name, mutate := range map[string]func(map[string]string){
		"the reconciler without a database": func(m map[string]string) { delete(m, "ROBOTELOS_CONTROL_DATABASE_URL") },
		"the fleets role in the clear":      func(m map[string]string) { m["ROBOTELOS_FLEET_GRPC_ADDR"] = "0.0.0.0:8443" },
	} {
		broken := map[string]string{}
		maps.Copy(broken, m)
		mutate(broken)
		_, _, err := build(getenvOf(broken), nil)
		var ce *ConfigError
		if err == nil || !errorsAs(err, &ce) {
			t.Errorf("%s: err = %v, want a ConfigError (exit status 2) before any role starts", name, err)
		}
	}
}

func errorsAs(err error, target **ConfigError) bool {
	for err != nil {
		ce := &ConfigError{}
		if errors.As(err, &ce) {
			*target = ce
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func TestTheRolesFailAtStartupWhenTheirDatabaseIsUnreachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dead := "postgres://nobody@127.0.0.1:1/none?connect_timeout=1"
	if err := runReconciler(ctx, reconcilerConfig{databaseURL: dead, interval: time.Second}, ShutdownBounds{Close: time.Second}, slog.Default()); err == nil || !strings.Contains(err.Error(), "connect control database") {
		t.Fatalf("runReconciler = %v", err)
	}
	if err := runFleets(ctx, fleetsConfig{address: "127.0.0.1:0", controlURL: dead, fleetURL: dead}, ShutdownBounds{Close: time.Second}, slog.Default()); err == nil || !strings.Contains(err.Error(), "connect") {
		t.Fatalf("runFleets = %v", err)
	}
}

func TestFleetsClientCertificatesNeedServerTLSAndTheirOwnCA(t *testing.T) {
	base := map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": "c", "ROBOTELOS_FLEET_DATABASE_URL": "f"}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		maps.Copy(m, base)
		maps.Copy(m, extra)
		return m
	}
	tls := map[string]string{"ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE": "c.pem", "ROBOTELOS_FLEET_GRPC_TLS_KEY_FILE": "k.pem"}
	cfg, err := loadFleetsConfig(getenvOf(with(map[string]string{
		"ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE": "c.pem", "ROBOTELOS_FLEET_GRPC_TLS_KEY_FILE": "k.pem", "ROBOTELOS_FLEET_GRPC_CLIENT_CA_FILE": "fleets-ca.pem",
	})))
	if err != nil || cfg.clientCAFile != "fleets-ca.pem" {
		t.Fatalf("mutual TLS = %+v, %v", cfg, err)
	}
	if cfg, err := loadFleetsConfig(getenvOf(with(tls))); err != nil || cfg.clientCAFile != "" {
		t.Fatalf("server TLS only = %+v, %v: client certificates are opt-in", cfg, err)
	}
	// Client certificates travel in a TLS handshake that this server does not offer.
	if _, err := loadFleetsConfig(getenvOf(with(map[string]string{"ROBOTELOS_FLEET_GRPC_ADDR": "127.0.0.1:8443", "ROBOTELOS_FLEET_GRPC_CLIENT_CA_FILE": "fleets-ca.pem"}))); err == nil ||
		!strings.Contains(err.Error(), "CLIENT_CA_FILE") {
		t.Fatalf("a client CA without server TLS = %v, want a refusal that names it", err)
	}
}

func TestFleetsTLSConfigVerifiesClientCertificatesOnlyWhenAClientCAIsGiven(t *testing.T) {
	ca := testpki.NewCA(t)
	dir := t.TempDir()
	certFile, keyFile := ca.Server(t, "127.0.0.1").WriteFiles(t, dir, "server")
	caFile := ca.WriteCA(t, dir, "ca")

	plain, err := fleetsTLSConfig(fleetsConfig{certFile: certFile, keyFile: keyFile})
	if err != nil || plain.ClientAuth != tls.NoClientCert || plain.MinVersion < tls.VersionTLS12 || len(plain.Certificates) != 1 {
		t.Fatalf("server TLS = %+v, %v", plain, err)
	}
	mutual, err := fleetsTLSConfig(fleetsConfig{certFile: certFile, keyFile: keyFile, clientCAFile: caFile})
	if err != nil || mutual.ClientAuth != tls.RequireAndVerifyClientCert || mutual.ClientCAs == nil {
		t.Fatalf("mutual TLS = %+v, %v", mutual, err)
	}
	junk := filepath.Join(dir, "junk")
	if err := os.WriteFile(junk, []byte("not pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, cfg := range map[string]fleetsConfig{
		"a client CA that is not PEM": {certFile: certFile, keyFile: keyFile, clientCAFile: junk},
		"a missing client CA":         {certFile: certFile, keyFile: keyFile, clientCAFile: filepath.Join(dir, "absent")},
		"a missing server key":        {certFile: certFile, keyFile: filepath.Join(dir, "absent")},
	} {
		if _, err := fleetsTLSConfig(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFleetsFallbackEndpointsAreOptInAndNeedTLSBeyondLoopback(t *testing.T) {
	base := map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": "c", "ROBOTELOS_FLEET_DATABASE_URL": "f", "ROBOTELOS_FLEET_GRPC_ADDR": "127.0.0.1:8443"}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		maps.Copy(m, base)
		maps.Copy(m, extra)
		return m
	}
	cfg, err := loadFleetsConfig(getenvOf(with(nil)))
	if err != nil || cfg.httpAddr != "" {
		t.Fatalf("by default the fallbacks are off: %+v, %v", cfg, err)
	}
	cfg, err = loadFleetsConfig(getenvOf(with(map[string]string{"ROBOTELOS_FLEET_HTTP_ADDR": "127.0.0.1:8444"})))
	if err != nil || cfg.httpAddr != "127.0.0.1:8444" {
		t.Fatalf("a loopback fallback without TLS = %+v, %v", cfg, err)
	}
	// The credential travels in every request: beyond loopback TLS is required, as for gRPC.
	if _, err := loadFleetsConfig(getenvOf(with(map[string]string{"ROBOTELOS_FLEET_HTTP_ADDR": "0.0.0.0:8444"}))); err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Fatalf("a public fallback without TLS = %v, want TLS required", err)
	}
	tls := map[string]string{"ROBOTELOS_FLEET_HTTP_ADDR": "0.0.0.0:8444", "ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE": "c.pem", "ROBOTELOS_FLEET_GRPC_TLS_KEY_FILE": "k.pem"}
	if cfg, err := loadFleetsConfig(getenvOf(with(tls))); err != nil || cfg.httpAddr != "0.0.0.0:8444" {
		t.Fatalf("a public fallback with TLS = %+v, %v", cfg, err)
	}
	if _, err := loadFleetsConfig(getenvOf(with(map[string]string{"ROBOTELOS_FLEET_HTTP_ADDR": "nonsense"}))); err == nil {
		t.Fatal("a fallback address that is not host:port was accepted")
	}
}

func TestDatabaseURLsCarryTheLockBoundOfTheEnvironment(t *testing.T) {
	base := func(set string) map[string]string {
		env := map[string]string{
			"ROBOTELOS_CONTROL_DATABASE_URL": "postgres://c@h/db", "ROBOTELOS_FLEET_DATABASE_URL": "postgres://f@h/db",
			"ROBOTELOS_FLEET_GRPC_ADDR": "127.0.0.1:8443", "ROBOTELOS_PLATFORM_ADMINS": "u1",
		}
		if set != "" {
			env["ROBOTELOS_DB_LOCK_TIMEOUT"] = set
		}
		return env
	}
	loaders := map[string]func(map[string]string) ([]string, error){
		"reconciler": func(m map[string]string) ([]string, error) {
			c, err := loadReconcilerConfig(getenvOf(m))
			return []string{c.databaseURL}, err
		},
		"fleets": func(m map[string]string) ([]string, error) {
			c, err := loadFleetsConfig(getenvOf(m))
			return []string{c.controlURL, c.fleetURL}, err
		},
		"accounts": func(m map[string]string) ([]string, error) {
			maps.Copy(m, accountsEnv(t))
			c, err := loadAccountsConfig(getenvOf(m))
			return []string{c.databaseURL, c.controlDatabaseURL}, err
		},
	}
	for name, load := range loaders {
		for _, c := range []struct{ set, want string }{{"2s", "2000"}, {"", "10000"}} {
			urls, err := load(base(c.set))
			if err != nil || len(urls) == 0 {
				t.Fatalf("%s set %q: %v", name, c.set, err)
			}
			for i, u := range urls {
				if !strings.HasSuffix(u, "lock_timeout="+c.want) {
					t.Errorf("%s set %q: url %d = %q, want lock_timeout=%s", name, c.set, i, u, c.want)
				}
			}
		}
		for _, bad := range []string{"0", "500us", "garbage"} {
			if _, err := load(base(bad)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DB_LOCK_TIMEOUT") {
				t.Errorf("%s accepted bound %q: %v", name, bad, err)
			}
		}
	}
}

// The executions role has no loader: it reads the bound when it runs. A bad value is still refused,
// before the store is opened (nothing listens at the URL, so opening would fail differently).
func TestExecutionsRefusesABadLockBoundBeforeOpeningTheDatabase(t *testing.T) {
	for _, bad := range []string{"0", "500us", "garbage"} {
		t.Run(bad, func(t *testing.T) {
			t.Setenv("ROBOTELOS_DB_LOCK_TIMEOUT", bad)
			cfg := config.Config{DatabaseURL: "postgres://u@127.0.0.1:1/db"}
			err := runExecutions(t.Context(), cfg, ShutdownBounds{Close: time.Second}, slog.New(slog.DiscardHandler))
			if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DB_LOCK_TIMEOUT") {
				t.Fatalf("got %v, want the bound refused", err)
			}
		})
	}
}
