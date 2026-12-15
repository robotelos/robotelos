// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	mock "github.com/robotelos/robotelos/runtime/internal/mcpmock"
	"github.com/robotelos/robotelos/runtime/internal/platform/netaddr"
)

// The settings, all from the environment. There is no configuration file and no setting that carries a secret: the
// secret is read from the file CREDENTIAL_FILE names.
const (
	envAddr          = "ROBOTELOS_MCPMOCK_ADDR"
	envAuth          = "ROBOTELOS_MCPMOCK_AUTH"
	envAPIKeyHeader  = "ROBOTELOS_MCPMOCK_API_KEY_HEADER"
	envBasicUsername = "ROBOTELOS_MCPMOCK_BASIC_USERNAME"
	envCredential    = "ROBOTELOS_MCPMOCK_CREDENTIAL_FILE"
	envTLSCert       = "ROBOTELOS_MCPMOCK_TLS_CERT_FILE"
	envTLSKey        = "ROBOTELOS_MCPMOCK_TLS_KEY_FILE"
	envFixtures      = "ROBOTELOS_MCPMOCK_FIXTURES_FILE"
)

const (
	defaultAddress = "127.0.0.1:3030"
	defaultHeader  = "X-API-Key"
	// maxCredentialBytes is the limit the platform puts on the credential of a binding (mcpservers.CheckCredential).
	maxCredentialBytes = 4096
	// maxCredentialFileBytes bounds what is read of the credential file, whitespace around the secret included.
	maxCredentialFileBytes = 64 << 10
)

// headerName is the rule the platform applies to the header of an api_key binding (mcpservers spec.go).
var headerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

// authMode is how a caller of /mcp and /sse authenticates.
type authMode string

const (
	authNone   authMode = "none"
	authAPIKey authMode = "api_key"
	authBasic  authMode = "basic"
)

// secret holds the credential. It prints as a fixed text in every verb, so a configuration logged or wrapped into
// an error by mistake does not show it.
type secret []byte

func (secret) String() string   { return "[redacted]" }
func (secret) GoString() string { return "[redacted]" }

// Format implements fmt.Formatter, so %x and %q do not print the bytes either.
func (secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[redacted]") }

// config is read once at startup and validated before anything listens.
type config struct {
	address  string
	auth     authMode
	header   string
	username string
	secret   secret
	tls      *tls.Config
	fixtures string
	tools    []mock.ToolSpec
	table    *mock.MemoryFixtures
}

// Format implements fmt.Formatter. fmt does not call the methods of an unexported field, so without this a config
// printed in any verb would show the bytes of its secret.
func (c config) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "{address:%s auth:%s header:%s username:%s secret:[redacted] tls:%t fixtures:%s}",
		c.address, c.auth, c.header, c.username, c.tls != nil, c.fixtures)
}

func loadConfig(getenv func(string) string) (config, error) {
	value := func(key string) string { return strings.TrimSpace(getenv(key)) }
	cfg := config{
		address:  value(envAddr),
		auth:     authMode(value(envAuth)),
		header:   value(envAPIKeyHeader),
		username: value(envBasicUsername),
		fixtures: value(envFixtures),
	}
	if cfg.address == "" {
		cfg.address = defaultAddress
	}
	if cfg.auth == "" {
		cfg.auth = authAPIKey
	}
	loopback, err := netaddr.IsLoopback(cfg.address)
	if err != nil {
		return config{}, fmt.Errorf("%s: %w", envAddr, err)
	}
	if err := cfg.checkAuth(loopback, value(envCredential)); err != nil {
		return config{}, err
	}
	if cfg.tls, err = loadTLS(value(envTLSCert), value(envTLSKey), loopback); err != nil {
		return config{}, err
	}
	if cfg.fixtures != "" {
		if cfg.table, cfg.tools, err = loadFixtureFile(cfg.fixtures); err != nil {
			return config{}, fmt.Errorf("%s: %w", envFixtures, err)
		}
	}
	return cfg, nil
}

// checkAuth checks the mode and its settings and reads the credential. A setting of another mode is refused, so a
// typo in the mode cannot leave a server that a person believes protected open.
func (c *config) checkAuth(loopback bool, credentialFile string) error {
	switch c.auth {
	case authNone, authAPIKey, authBasic:
	default:
		return fmt.Errorf("%s must be none, api_key or basic, not %q", envAuth, c.auth)
	}
	if c.header != "" && c.auth != authAPIKey {
		return fmt.Errorf("%s is set, but %s is %s, not api_key", envAPIKeyHeader, envAuth, c.auth)
	}
	if c.username != "" && c.auth != authBasic {
		return fmt.Errorf("%s is set, but %s is %s, not basic", envBasicUsername, envAuth, c.auth)
	}
	switch c.auth {
	case authNone:
		if !loopback {
			return fmt.Errorf("%s is none, which is accepted only on a loopback address, and %s is not one: choose api_key or basic", envAuth, envAddr)
		}
		if credentialFile != "" {
			return fmt.Errorf("%s is set, but %s is none", envCredential, envAuth)
		}
		return nil
	case authAPIKey:
		if c.header == "" {
			c.header = defaultHeader
		}
		if !headerName.MatchString(c.header) {
			return fmt.Errorf("%s must be a header name of 1 to 64 letters, digits and hyphens that starts with a letter or digit", envAPIKeyHeader)
		}
	case authBasic:
		if c.username == "" {
			return fmt.Errorf("%s needs %s", envAuth+"=basic", envBasicUsername)
		}
		if strings.Contains(c.username, ":") {
			return fmt.Errorf("%s must not contain a colon (RFC 7617)", envBasicUsername)
		}
	}
	if credentialFile == "" {
		return fmt.Errorf("%s is %s, which needs %s: the file that holds the secret", envAuth, c.auth, envCredential)
	}
	s, err := readCredential(credentialFile)
	if err != nil {
		return fmt.Errorf("%s: %w", envCredential, err)
	}
	c.secret = s
	return nil
}

// readCredential reads the secret from its file: one line of text, whitespace around it trimmed as the platform
// trims a credential. No error repeats the content.
func readCredential(path string) (secret, error) {
	f, err := os.Open(path) //nolint:gosec // the operator names the file
	if err != nil {
		return nil, fmt.Errorf("open the credential file: %w", err)
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxCredentialFileBytes+1))
	if err != nil {
		return nil, errors.New("read the credential file: it cannot be read")
	}
	value := bytes.TrimSpace(raw)
	switch {
	case len(value) == 0:
		return nil, errors.New("the credential file is empty")
	case len(raw) > maxCredentialFileBytes || len(value) > maxCredentialBytes:
		return nil, fmt.Errorf("the credential is longer than %d bytes", maxCredentialBytes)
	case !utf8.Valid(value) || bytes.IndexByte(value, 0) >= 0:
		return nil, errors.New("the credential is not text")
	case bytes.ContainsAny(value, "\r\n"):
		return nil, errors.New("the credential file must hold one line: the api key or the password alone")
	}
	return secret(value), nil
}

// loadTLS loads the certificate and key, which are set together. Off loopback they are required, as for
// robotelos-mcp-server: the server receives credentials.
func loadTLS(certFile, keyFile string, loopback bool) (*tls.Config, error) {
	if (certFile == "") != (keyFile == "") {
		return nil, fmt.Errorf("%s and %s must be set together", envTLSCert, envTLSKey)
	}
	if certFile == "" {
		if !loopback {
			return nil, fmt.Errorf("the mock receives credentials: TLS (%s and %s) is required unless %s is a loopback address", envTLSCert, envTLSKey, envAddr)
		}
		return nil, nil //nolint:nilnil // no TLS on loopback is a valid choice
	}
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("%s and %s: load the certificate and key: %w", envTLSCert, envTLSKey, err)
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}, nil
}
