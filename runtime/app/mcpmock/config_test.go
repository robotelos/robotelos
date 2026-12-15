// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/testpki"
)

// Obviously fake credentials: no test here uses a real one.
const (
	fakeKey      = "fake-api-key-for-tests-0001"
	fakePassword = "fake-password-for-tests-0002"
	fakeUser     = "tester"
)

// env turns a map into a getenv function.
func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

// writeFile writes content to a new file in a temporary directory and returns its path.
func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// tlsFiles writes a server certificate for the loopback addresses and returns the file paths.
func tlsFiles(t *testing.T) (certFile, keyFile string, ca *testpki.CA) {
	t.Helper()
	ca = testpki.NewCA(t)
	certFile, keyFile = ca.Server(t, "127.0.0.1", "localhost").WriteFiles(t, t.TempDir(), "server")
	return certFile, keyFile, ca
}

func wantConfigError(t *testing.T, values map[string]string, wants ...string) {
	t.Helper()
	_ = refusal(t, values, wants...)
}

// refusal is wantConfigError that returns the error, for a test that checks more of it.
func refusal(t *testing.T, values map[string]string, wants ...string) error {
	t.Helper()
	_, err := loadConfig(env(values))
	if err == nil {
		t.Fatalf("loadConfig(%v) = nil error, want one naming %q", values, wants)
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	return err
}

func TestTheDefaultsAreLoopbackAndAnAPIKeyFromTheCredentialFile(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": writeFile(t, "key", fakeKey+"\n")}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.address != "127.0.0.1:3030" || cfg.auth != authAPIKey || cfg.header != "X-API-Key" || string(cfg.secret) != fakeKey || cfg.tls != nil {
		t.Fatalf("config = %+v", cfg)
	}
}

// Authentication is required by default: without a credential file the default mode cannot start, on any address.
func TestTheDefaultModeWithoutACredentialFileIsRefused(t *testing.T) {
	wantConfigError(t, map[string]string{}, "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE", "api_key")
	cert, key, _ := tlsFiles(t)
	wantConfigError(t, map[string]string{
		"ROBOTELOS_MCPMOCK_ADDR": "0.0.0.0:3030", "ROBOTELOS_MCPMOCK_TLS_CERT_FILE": cert, "ROBOTELOS_MCPMOCK_TLS_KEY_FILE": key,
	}, "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE")
	wantConfigError(t, map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "basic", "ROBOTELOS_MCPMOCK_BASIC_USERNAME": fakeUser}, "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE")
}

func TestNoAuthenticationIsAcceptedOnlyOnLoopback(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:0", "localhost:3030", "[::1]:3030"} {
		cfg, err := loadConfig(env(map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "none", "ROBOTELOS_MCPMOCK_ADDR": addr}))
		if err != nil || cfg.auth != authNone {
			t.Fatalf("%s: config = %+v, %v; want none accepted on loopback", addr, cfg, err)
		}
	}
	cert, key, _ := tlsFiles(t)
	for _, addr := range []string{"0.0.0.0:3030", ":3030", "10.0.0.5:3030"} {
		wantConfigError(t, map[string]string{
			"ROBOTELOS_MCPMOCK_AUTH": "none", "ROBOTELOS_MCPMOCK_ADDR": addr,
			"ROBOTELOS_MCPMOCK_TLS_CERT_FILE": cert, "ROBOTELOS_MCPMOCK_TLS_KEY_FILE": key,
		}, "ROBOTELOS_MCPMOCK_AUTH", "loopback")
	}
}

func TestTLSIsRequiredOffLoopback(t *testing.T) {
	keyFile := writeFile(t, "key", fakeKey)
	wantConfigError(t, map[string]string{"ROBOTELOS_MCPMOCK_ADDR": "0.0.0.0:3030", "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": keyFile},
		"ROBOTELOS_MCPMOCK_TLS_CERT_FILE", "loopback")
	cert, key, _ := tlsFiles(t)
	cfg, err := loadConfig(env(map[string]string{
		"ROBOTELOS_MCPMOCK_ADDR": "0.0.0.0:3030", "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": keyFile,
		"ROBOTELOS_MCPMOCK_TLS_CERT_FILE": cert, "ROBOTELOS_MCPMOCK_TLS_KEY_FILE": key,
	}))
	if err != nil || cfg.tls == nil {
		t.Fatalf("config = %+v, %v; want TLS accepted off loopback", cfg, err)
	}
	wantConfigError(t, map[string]string{"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": keyFile, "ROBOTELOS_MCPMOCK_TLS_CERT_FILE": cert},
		"ROBOTELOS_MCPMOCK_TLS_CERT_FILE", "ROBOTELOS_MCPMOCK_TLS_KEY_FILE")
	wantConfigError(t, map[string]string{
		"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": keyFile, "ROBOTELOS_MCPMOCK_TLS_CERT_FILE": cert,
		"ROBOTELOS_MCPMOCK_TLS_KEY_FILE": filepath.Join(t.TempDir(), "missing.key"),
	}, "ROBOTELOS_MCPMOCK_TLS_")
}

func TestEachSettingIsCheckedAndNamedInItsError(t *testing.T) {
	keyFile := writeFile(t, "key", fakeKey)
	cases := []struct {
		name   string
		values map[string]string
		want   string
	}{
		{"address without port", map[string]string{"ROBOTELOS_MCPMOCK_ADDR": "127.0.0.1"}, "ROBOTELOS_MCPMOCK_ADDR"},
		{"unknown mode", map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "bearer"}, "ROBOTELOS_MCPMOCK_AUTH"},
		{"header with a space", map[string]string{"ROBOTELOS_MCPMOCK_API_KEY_HEADER": "X API"}, "ROBOTELOS_MCPMOCK_API_KEY_HEADER"},
		{"header starting with a hyphen", map[string]string{"ROBOTELOS_MCPMOCK_API_KEY_HEADER": "-Key"}, "ROBOTELOS_MCPMOCK_API_KEY_HEADER"},
		{"header too long", map[string]string{"ROBOTELOS_MCPMOCK_API_KEY_HEADER": "X" + strings.Repeat("a", 64)}, "ROBOTELOS_MCPMOCK_API_KEY_HEADER"},
		{"header for basic", map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "basic", "ROBOTELOS_MCPMOCK_BASIC_USERNAME": fakeUser, "ROBOTELOS_MCPMOCK_API_KEY_HEADER": "X-Key"}, "ROBOTELOS_MCPMOCK_API_KEY_HEADER"},
		{"basic without user", map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "basic"}, "ROBOTELOS_MCPMOCK_BASIC_USERNAME"},
		{"user with a colon", map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "basic", "ROBOTELOS_MCPMOCK_BASIC_USERNAME": "a:b"}, "ROBOTELOS_MCPMOCK_BASIC_USERNAME"},
		{"user for api_key", map[string]string{"ROBOTELOS_MCPMOCK_BASIC_USERNAME": fakeUser}, "ROBOTELOS_MCPMOCK_BASIC_USERNAME"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			values := map[string]string{"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": keyFile}
			maps.Copy(values, c.values)
			wantConfigError(t, values, c.want)
		})
	}
	wantConfigError(t, map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "none", "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": keyFile}, "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE", "none")
	cfg, err := loadConfig(env(map[string]string{"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": keyFile, "ROBOTELOS_MCPMOCK_API_KEY_HEADER": "Api-Key-2"}))
	if err != nil || cfg.header != "Api-Key-2" {
		t.Fatalf("config = %+v, %v; want the named header", cfg, err)
	}
	cfg, err = loadConfig(env(map[string]string{"ROBOTELOS_MCPMOCK_AUTH": "basic", "ROBOTELOS_MCPMOCK_BASIC_USERNAME": fakeUser, "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": writeFile(t, "pw", fakePassword)}))
	if err != nil || cfg.auth != authBasic || cfg.username != fakeUser || string(cfg.secret) != fakePassword {
		t.Fatalf("config = %+v, %v; want basic", cfg, err)
	}
}

// The credential file holds the secret alone, on one line; a trailing newline is trimmed as the platform trims a
// credential. A refusal names the setting and never repeats the content.
func TestTheCredentialFileHoldsOneLineOfSecret(t *testing.T) {
	for name, content := range map[string]string{"newline": fakeKey + "\n", "crlf": fakeKey + "\r\n", "bare": fakeKey} {
		cfg, err := loadConfig(env(map[string]string{"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": writeFile(t, "key", content)}))
		if err != nil || string(cfg.secret) != fakeKey {
			t.Fatalf("%s: secret = %q, %v; want the key without the newline", name, cfg.secret, err)
		}
	}
	long := strings.Repeat("k", 4097)
	cases := map[string]struct{ content, want string }{
		"empty":      {"", "empty"},
		"blank":      {" \n", "empty"},
		"multi-line": {fakeKey + "\nfake-second-line", "one line"},
		"too long":   {long, "4096"},
		"not text":   {"fake\x00key", "not text"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := refusal(t, map[string]string{"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": writeFile(t, "key", c.content)}, "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE", c.want)
			for _, secret := range []string{fakeKey, "fake-second-line", long} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("the error %q repeats the content of the credential file", err)
				}
			}
		})
	}
	wantConfigError(t, map[string]string{"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": filepath.Join(t.TempDir(), "missing")}, "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE")
	wantConfigError(t, map[string]string{"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": t.TempDir()}, "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE")
}

// A configuration printed by mistake, in any verb, does not show the secret.
func TestAPrintedConfigurationHidesTheSecret(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{"ROBOTELOS_MCPMOCK_CREDENTIAL_FILE": writeFile(t, "key", fakeKey)}))
	if err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
		if out := fmt.Sprintf(verb, cfg); strings.Contains(out, fakeKey) || strings.Contains(out, fmt.Sprintf("%x", fakeKey)) {
			t.Errorf("%s prints the secret: %s", verb, out)
		}
	}
	if out := fmt.Sprintf("%v %s %x", cfg.secret, cfg.secret, cfg.secret); strings.Contains(out, fakeKey) || strings.Contains(out, fmt.Sprintf("%x", fakeKey)) {
		t.Errorf("the secret prints itself: %s", out)
	}
}
