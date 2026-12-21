// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetagent

import (
	"errors"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func reader(files map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if v, ok := files[p]; ok {
			return []byte(v), nil
		}
		return nil, errors.New("no such file")
	}
}

func valid() map[string]string {
	return map[string]string{
		"ROBOTELOS_FLEET_ADDR": "control.example.com:8443", "ROBOTELOS_FLEET_CREDENTIAL_FILE": "/run/cred",
		"ROBOTELOS_FLEET_RELEASE_DIR": "/var/robotelos/releases", "ROBOTELOS_FLEET_CACHE_DIR": "/var/robotelos/cache",
	}
}

func TestLoadConfig(t *testing.T) {
	files := map[string]string{"/run/cred": "mfl_secret\n"}
	cfg, err := loadConfig(env(valid()), reader(files))
	if err != nil || cfg.credential != "mfl_secret" || cfg.namespace != "robotelos-system" || cfg.insecure {
		t.Fatalf("cfg = %+v, %v", cfg, err)
	}
	cases := map[string]struct {
		mutate func(map[string]string)
		files  map[string]string
		want   string
	}{
		"nothing set":           {func(m map[string]string) { clear(m) }, files, "ROBOTELOS_FLEET_ADDR"},
		"unreadable credential": {func(map[string]string) {}, nil, "read ROBOTELOS_FLEET_CREDENTIAL_FILE"},
		"empty credential":      {func(map[string]string) {}, map[string]string{"/run/cred": "  \n"}, "is empty"},
		"insecure and remote":   {func(m map[string]string) { m["ROBOTELOS_FLEET_INSECURE"] = "true" }, files, "loopback"},
		"insecure and a CA file": {func(m map[string]string) {
			m["ROBOTELOS_FLEET_INSECURE"] = "true"
			m["ROBOTELOS_FLEET_ADDR"] = "127.0.0.1:8443"
			m["ROBOTELOS_FLEET_CA_FILE"] = "/ca"
		}, files, "cannot both"},
	}
	for name, c := range cases {
		m := valid()
		c.mutate(m)
		if _, err := loadConfig(env(m), reader(c.files)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to contain %q", name, err, c.want)
		}
	}
	m := valid()
	m["ROBOTELOS_FLEET_INSECURE"], m["ROBOTELOS_FLEET_ADDR"] = "true", "127.0.0.1:8443"
	if cfg, err := loadConfig(env(m), reader(files)); err != nil || !cfg.insecure {
		t.Fatalf("an insecure loopback coordinator = %+v, %v", cfg, err)
	}
}

func TestLoadConfigFile(t *testing.T) {
	settings := map[string]string{
		"ROBOTELOS_FLEET_CONFIG_FILE": "fleet.yaml",
		"ROBOTELOS_FLEET_NAMESPACE":   "override",
	}
	files := map[string]string{"credential": "test-credential\n", "fleet.yaml": `ROBOTELOS_FLEET_ADDR: control.example.com:8443
ROBOTELOS_FLEET_CREDENTIAL_FILE: credential
ROBOTELOS_FLEET_RELEASE_DIR: releases
ROBOTELOS_FLEET_CACHE_DIR: cache
ROBOTELOS_FLEET_NAMESPACE: from-file
ROBOTELOS_FLEET_PROJECT_POOLS: false
`}
	cfg, err := loadConfig(env(settings), reader(files))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.namespace != "override" || cfg.cacheDir != "cache" || cfg.transport != "grpc" || !cfg.skipPools || cfg.credential != "test-credential" {
		t.Fatal("expected typed fleet settings and a separately read credential")
	}
	settings["ROBOTELOS_FLEET_INSECURE"] = "true"
	if _, err := loadConfig(env(settings), reader(files)); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("expected remote plaintext refusal, got %v", err)
	}
}

func TestConfigFileErrorsDoNotExposeACredential(t *testing.T) {
	settings := valid()
	settings["ROBOTELOS_FLEET_CONFIG_FILE"] = settings["ROBOTELOS_FLEET_CREDENTIAL_FILE"]
	_, err := loadConfig(env(settings), reader(map[string]string{"/run/cred": "mfl_fixture_credential\n"}))
	if err == nil || !strings.Contains(err.Error(), "expected a YAML mapping") || strings.Contains(err.Error(), "mfl_") {
		t.Fatalf("expected a value-free mapping error, got %v", err)
	}
}

func TestLoadConfigClientCertificate(t *testing.T) {
	files := map[string]string{"/run/cred": "mfl_secret\n"}
	m := valid()
	m["ROBOTELOS_FLEET_CA_FILE"], m["ROBOTELOS_FLEET_CERT_FILE"], m["ROBOTELOS_FLEET_KEY_FILE"] = "/ca", "/tls/crt", "/tls/key"
	cfg, err := loadConfig(env(m), reader(files))
	if err != nil || cfg.certFile != "/tls/crt" || cfg.keyFile != "/tls/key" {
		t.Fatalf("mutual TLS = %+v, %v", cfg, err)
	}
	for name, mutate := range map[string]func(map[string]string){
		"a certificate without a key": func(m map[string]string) { delete(m, "ROBOTELOS_FLEET_KEY_FILE") },
		"a key without a certificate": func(m map[string]string) { delete(m, "ROBOTELOS_FLEET_CERT_FILE") },
		"a certificate and plain text": func(m map[string]string) {
			m["ROBOTELOS_FLEET_INSECURE"], m["ROBOTELOS_FLEET_ADDR"] = "true", "127.0.0.1:8443"
			delete(m, "ROBOTELOS_FLEET_CA_FILE")
		},
	} {
		m := valid()
		m["ROBOTELOS_FLEET_CERT_FILE"], m["ROBOTELOS_FLEET_KEY_FILE"] = "/tls/crt", "/tls/key"
		mutate(m)
		if _, err := loadConfig(env(m), reader(files)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLoadConfigUsageDatabase(t *testing.T) {
	files := map[string]string{"/run/cred": "mfl_secret\n", "/run/usage": "postgres://usage_reader@db.example:5432/robotelos_data?sslmode=require\n", "/run/bad": "mysql://x\n"}
	m := valid()
	if cfg, err := loadConfig(env(m), reader(files)); err != nil || cfg.usageDatabaseURL != "" {
		t.Fatalf("no usage file: %+v, %v; reporting must be off", cfg, err)
	}
	m["ROBOTELOS_FLEET_USAGE_DATABASE_URL_FILE"] = "/run/usage"
	cfg, err := loadConfig(env(m), reader(files))
	if err != nil || cfg.usageDatabaseURL != "postgres://usage_reader@db.example:5432/robotelos_data?sslmode=require" {
		t.Fatalf("a usage database = %+v, %v", cfg, err)
	}
	for name, path := range map[string]string{"an unreadable file": "/run/missing", "not a PostgreSQL URL": "/run/bad"} {
		m["ROBOTELOS_FLEET_USAGE_DATABASE_URL_FILE"] = path
		if _, err := loadConfig(env(m), reader(files)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLoadConfigDataDatabase(t *testing.T) {
	files := map[string]string{"/run/cred": "mfl_secret\n", "/run/dburl": "postgres://robotelos_release_writer@db.example:5432/robotelos_data?sslmode=require\n"}
	m := valid()
	delete(m, "ROBOTELOS_FLEET_RELEASE_DIR")
	m["ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE"] = "/run/dburl"
	cfg, err := loadConfig(env(m), reader(files))
	if err != nil || cfg.dataDatabaseURL != "postgres://robotelos_release_writer@db.example:5432/robotelos_data?sslmode=require&idle_in_transaction_session_timeout=10000&lock_timeout=10000" || cfg.releaseDir != "" {
		t.Fatalf("a data database in place of a directory = %+v, %v", cfg, err)
	}
	m["ROBOTELOS_DB_LOCK_TIMEOUT"] = "2s"
	if cfg, err := loadConfig(env(m), reader(files)); err != nil || !strings.HasSuffix(cfg.dataDatabaseURL, "lock_timeout=2000") {
		t.Fatalf("a set bound = %q, %v", cfg.dataDatabaseURL, err)
	}
	for _, bad := range []string{"0", "500us", "garbage"} {
		m["ROBOTELOS_DB_LOCK_TIMEOUT"] = bad
		if _, err := loadConfig(env(m), reader(files)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DB_LOCK_TIMEOUT") {
			t.Errorf("bound %q: %v", bad, err)
		}
	}
	m["ROBOTELOS_DB_LOCK_TIMEOUT"] = ""
	m["ROBOTELOS_DB_IDLE_IN_TRANSACTION_TIMEOUT"] = "3s"
	if cfg, err := loadConfig(env(m), reader(files)); err != nil || !strings.Contains(cfg.dataDatabaseURL, "idle_in_transaction_session_timeout=3000&") {
		t.Fatalf("a set idle bound = %q, %v", cfg.dataDatabaseURL, err)
	}
	for _, bad := range []string{"0", "500ms", "2h", "garbage"} {
		m["ROBOTELOS_DB_IDLE_IN_TRANSACTION_TIMEOUT"] = bad
		if _, err := loadConfig(env(m), reader(files)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DB_IDLE_IN_TRANSACTION_TIMEOUT") {
			t.Errorf("idle bound %q: %v", bad, err)
		}
	}
	delete(m, "ROBOTELOS_DB_IDLE_IN_TRANSACTION_TIMEOUT")
	cases := map[string]struct {
		mutate func(map[string]string)
		files  map[string]string
		want   string
	}{
		"both a directory and a database": {func(m map[string]string) { m["ROBOTELOS_FLEET_RELEASE_DIR"] = "/var/robotelos/releases" }, files, "only one"},
		"neither": {func(m map[string]string) {
			delete(m, "ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE")
			delete(m, "ROBOTELOS_FLEET_RELEASE_DIR")
		}, files, "ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE"},
		"an unreadable file":  {func(m map[string]string) { m["ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE"] = "/run/missing" }, files, "read ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE"},
		"an empty file":       {func(map[string]string) {}, map[string]string{"/run/cred": "x", "/run/dburl": " \n"}, "is empty"},
		"another kind of URL": {func(map[string]string) {}, map[string]string{"/run/cred": "x", "/run/dburl": "mysql://u@h/db"}, "postgres"},
	}
	for name, c := range cases {
		m := valid()
		delete(m, "ROBOTELOS_FLEET_RELEASE_DIR")
		m["ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE"] = "/run/dburl"
		c.mutate(m)
		_, err := loadConfig(env(m), reader(c.files))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to contain %q", name, err, c.want)
		}
	}
}

func TestLoadConfigTransports(t *testing.T) {
	files := map[string]string{"/run/cred": "mfl_secret\n"}
	with := func(mutate func(map[string]string)) (config, error) {
		m := valid()
		mutate(m)
		return loadConfig(env(m), reader(files))
	}
	cfg, err := with(func(map[string]string) {})
	if err != nil || cfg.transport != "grpc" {
		t.Fatalf("an address only is gRPC: %+v, %v", cfg, err)
	}
	cfg, err = with(func(m map[string]string) { m["ROBOTELOS_FLEET_URL"] = "https://control.example.com:8444" })
	if err != nil || cfg.transport != "auto" || cfg.url != "https://control.example.com:8444" {
		t.Fatalf("a URL next to the address makes the choice automatic: %+v, %v", cfg, err)
	}
	cfg, err = with(func(m map[string]string) {
		delete(m, "ROBOTELOS_FLEET_ADDR")
		m["ROBOTELOS_FLEET_URL"], m["ROBOTELOS_FLEET_TRANSPORT"] = "https://control.example.com:8444", "http"
	})
	if err != nil || cfg.transport != "http" || cfg.address != "" {
		t.Fatalf("The HTTP transport needs no gRPC address: %+v, %v", cfg, err)
	}
	for name, mutate := range map[string]func(map[string]string){
		"an unknown transport":        func(m map[string]string) { m["ROBOTELOS_FLEET_TRANSPORT"] = "pigeon" },
		"http without a URL":          func(m map[string]string) { m["ROBOTELOS_FLEET_TRANSPORT"] = "http" },
		"ws is no longer a transport": func(m map[string]string) { m["ROBOTELOS_FLEET_TRANSPORT"] = "ws" },
		"grpc without an address": func(m map[string]string) {
			delete(m, "ROBOTELOS_FLEET_ADDR")
			m["ROBOTELOS_FLEET_URL"], m["ROBOTELOS_FLEET_TRANSPORT"] = "https://h:1", "grpc"
		},
		"neither an address nor a URL": func(m map[string]string) { delete(m, "ROBOTELOS_FLEET_ADDR") },
		"a URL that is not a URL":      func(m map[string]string) { m["ROBOTELOS_FLEET_URL"] = "control.example.com" },
		"a plain http URL beyond loopback": func(m map[string]string) {
			m["ROBOTELOS_FLEET_URL"] = "http://control.example.com:8444"
		},
	} {
		if _, err := with(mutate); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A plain http URL on loopback is the one cleartext case, as for gRPC.
	if _, err := with(func(m map[string]string) {
		m["ROBOTELOS_FLEET_URL"] = "http://127.0.0.1:8444"
		m["ROBOTELOS_FLEET_INSECURE"] = "true"
		m["ROBOTELOS_FLEET_ADDR"] = "127.0.0.1:8443"
	}); err != nil {
		t.Errorf("a loopback plain text coordinator: %v", err)
	}
}

// ADR 0047, decision 1 (issue #482): ROBOTELOS_FLEET_INSECURE and ROBOTELOS_FLEET_PROJECT_POOLS are parsed with
// strconv.ParseBool after the surrounding spaces are trimmed. Unset, empty or only spaces is the default (insecure off,
// pools projected); any other value that does not parse stops the start and names the variable.
func TestFleetBooleansFollowParseBool(t *testing.T) {
	files := map[string]string{"/run/cred": "mfl_secret\n"}
	load := func(kv ...string) (config, error) {
		m := valid()
		m["ROBOTELOS_FLEET_ADDR"] = "127.0.0.1:8443"
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return loadConfig(env(m), reader(files))
	}
	for _, v := range []string{"true", "TRUE", "True", "t", "T", "1", " 1 ", "\tTRUE\n"} {
		if cfg, err := load("ROBOTELOS_FLEET_INSECURE", v); err != nil || !cfg.insecure {
			t.Errorf("ROBOTELOS_FLEET_INSECURE=%q: insecure = %v, %v; want on", v, cfg.insecure, err)
		}
	}
	for _, v := range []string{"", "  ", "false", "0", " F "} {
		if cfg, err := load("ROBOTELOS_FLEET_INSECURE", v); err != nil || cfg.insecure {
			t.Errorf("ROBOTELOS_FLEET_INSECURE=%q: insecure = %v, %v; want off", v, cfg.insecure, err)
		}
	}
	for _, v := range []string{"0", " 0 ", "false", "FALSE", "f", "F"} {
		if cfg, err := load("ROBOTELOS_FLEET_PROJECT_POOLS", v); err != nil || !cfg.skipPools {
			t.Errorf("ROBOTELOS_FLEET_PROJECT_POOLS=%q: skipPools = %v, %v; want the pools skipped", v, cfg.skipPools, err)
		}
	}
	for _, v := range []string{"", "   ", "true", "1", " T "} {
		if cfg, err := load("ROBOTELOS_FLEET_PROJECT_POOLS", v); err != nil || cfg.skipPools {
			t.Errorf("ROBOTELOS_FLEET_PROJECT_POOLS=%q: skipPools = %v, %v; want the pools projected", v, cfg.skipPools, err)
		}
	}
	for _, name := range []string{"ROBOTELOS_FLEET_INSECURE", "ROBOTELOS_FLEET_PROJECT_POOLS"} {
		for _, v := range []string{"yes", "on", "TRUE1", "maybe", "no"} {
			if _, err := load(name, v); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%q: err = %v; want a refusal that names the variable", name, v, err)
			}
		}
	}
	// The loopback guard holds for every spelling that switches plaintext on.
	m := valid()
	m["ROBOTELOS_FLEET_INSECURE"] = "TRUE"
	if _, err := loadConfig(env(m), reader(files)); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Errorf("ROBOTELOS_FLEET_INSECURE=TRUE for a remote coordinator: err = %v; want the loopback refusal", err)
	}
}
