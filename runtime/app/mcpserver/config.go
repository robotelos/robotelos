// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/internal/serviceconfig"
	"github.com/robotelos/robotelos/runtime/internal/platform/netaddr"
)

// config is read once at startup and validated before anything listens.
type config struct {
	listenAddress string
	certFile      string
	keyFile       string
	publicURL     string
	apiAddress    string
	apiTLS        bool
	apiCAFile     string
	issuer        string
	audience      string
}

func (c config) listenTLS() bool { return c.certFile != "" }

func loadConfig(getenv func(string) string) (config, error) {
	return serviceconfig.Load("ROBOTELOS_MCP_", getenv, os.ReadFile, parseConfig)
}

func parseConfig(getenv func(string) string) (config, error) {
	value := func(key string) string { return strings.TrimSpace(getenv(key)) }
	apiTLS := value("ROBOTELOS_MCP_API_TLS")
	cfg := config{
		listenAddress: value("ROBOTELOS_MCP_HTTP_ADDR"),
		certFile:      value("ROBOTELOS_MCP_TLS_CERT_FILE"),
		keyFile:       value("ROBOTELOS_MCP_TLS_KEY_FILE"),
		publicURL:     value("ROBOTELOS_MCP_PUBLIC_URL"),
		apiAddress:    value("ROBOTELOS_MCP_API_ADDR"),
		apiCAFile:     value("ROBOTELOS_MCP_API_CA_FILE"),
		issuer:        value("ROBOTELOS_MCP_OIDC_ISSUER"),
		audience:      value("ROBOTELOS_MCP_OIDC_AUDIENCE"),
	}
	var missing []string
	for key, field := range map[string]string{
		"ROBOTELOS_MCP_PUBLIC_URL":    cfg.publicURL,
		"ROBOTELOS_MCP_API_ADDR":      cfg.apiAddress,
		"ROBOTELOS_MCP_OIDC_ISSUER":   cfg.issuer,
		"ROBOTELOS_MCP_OIDC_AUDIENCE": cfg.audience,
	} {
		if field == "" {
			missing = append(missing, key)
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 {
		return config{}, fmt.Errorf("missing required MCP server configuration: %s", strings.Join(missing, ", "))
	}
	if public, err := url.Parse(cfg.publicURL); err != nil || (public.Scheme != "https" && public.Scheme != "http") || public.Host == "" {
		return config{}, errors.New("ROBOTELOS_MCP_PUBLIC_URL must be an absolute http(s) URL")
	}
	if cfg.listenAddress == "" {
		cfg.listenAddress = "127.0.0.1:8791"
	}
	if (cfg.certFile == "") != (cfg.keyFile == "") {
		return config{}, errors.New("ROBOTELOS_MCP_TLS_CERT_FILE and ROBOTELOS_MCP_TLS_KEY_FILE must be set together")
	}
	// The endpoint receives bearer tokens: cleartext is for the local machine
	// only. A TLS-terminating proxy should reach it over loopback.
	listenLoopback, err := netaddr.IsLoopback(cfg.listenAddress)
	if err != nil {
		return config{}, fmt.Errorf("ROBOTELOS_MCP_HTTP_ADDR: %w", err)
	}
	if !listenLoopback && !cfg.listenTLS() {
		return config{}, errors.New("the MCP endpoint receives bearer tokens: TLS (ROBOTELOS_MCP_TLS_CERT_FILE and _KEY_FILE) is required unless it listens on a loopback address")
	}
	// The forwarded token must not cross a network in cleartext either.
	apiLoopback, err := netaddr.IsLoopback(cfg.apiAddress)
	if err != nil {
		return config{}, fmt.Errorf("ROBOTELOS_MCP_API_ADDR: %w", err)
	}
	cfg.apiTLS = !apiLoopback
	if apiTLS != "" {
		forced, err := strconv.ParseBool(apiTLS)
		if err != nil {
			return config{}, errors.New("ROBOTELOS_MCP_API_TLS must be true or false")
		}
		if !forced && !apiLoopback {
			return config{}, errors.New("the Control API receives the forwarded bearer token: TLS cannot be disabled for a non-loopback ROBOTELOS_MCP_API_ADDR")
		}
		cfg.apiTLS = forced
	}
	return cfg, nil
}
