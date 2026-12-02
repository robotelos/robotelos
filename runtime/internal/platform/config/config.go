// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package config loads and validates the process configuration at startup.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config contains process-level settings shared by the control and data plane.
type Config struct {
	HTTPAddress        string
	RuntimeGRPCAddress string
	DatabaseURL        string
	Substrate          Substrate
}

// Substrate configures the connection to Agent Substrate's ate-api-server and
// the atespace/template that Robotelos execution actors are created from. The
// connection is optional: when Address is empty the control plane runs without
// an execution host.
type Substrate struct {
	// Address is the host:port of ate-api-server, for example
	// api.ate-system.svc:443 from inside the cluster or 127.0.0.1:<port> after a
	// port-forward.
	Address string
	// ServerName is the DNS name on ate-api-server's serving certificate.
	ServerName string
	// CAFile is a PEM file with the CA that signs ate-api-server's certificate.
	CAFile string
	// ClientCredentialsFile is a PEM bundle (private key followed by the
	// certificate chain) for mutual TLS. Optional when TokenFile is set.
	ClientCredentialsFile string
	// TokenFile holds a bearer token (for example a projected ServiceAccount
	// token). It is re-read on every RPC. Optional when ClientCredentialsFile is set.
	TokenFile string
	// Atespace is where Robotelos creates its execution actors.
	Atespace string
	// TemplateAtespace and TemplateName reference the immutable ActorTemplate
	// that execution actors are created from.
	TemplateAtespace string
	TemplateName     string
	// IngressAddress is the atenet gRPC ingress that routes calls to actors.
	IngressAddress string
	// IngressServerName verifies atenet-router's service certificate.
	IngressServerName string
	// IngressClientCredentialsFile is the podidentity-issued client key/certificate bundle.
	IngressClientCredentialsFile string
	// HarnessPort selects the port where the Harness listens inside its actor.
	HarnessPort int
}

// Enabled reports whether a Substrate address was configured.
func (s Substrate) Enabled() bool {
	return s.Address != ""
}

// Load reads configuration from the process environment and applies local defaults.
func Load() (Config, error) { return LoadFrom(os.Getenv) }

// LoadFrom reads the same settings from getenv, so a program that runs roles can check its
// configuration from the environment it was given.
func LoadFrom(getenv func(string) string) (Config, error) {
	address := getenv("ROBOTELOS_HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}
	grpcAddress := envOr(getenv, "ROBOTELOS_RUNTIME_GRPC_ADDR", "127.0.0.1:8082")
	harnessPort, err := intEnv(getenv, "ROBOTELOS_SUBSTRATE_HARNESS_PORT", 9090)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		HTTPAddress:        address,
		RuntimeGRPCAddress: grpcAddress,
		DatabaseURL:        getenv("ROBOTELOS_DATABASE_URL"),
		Substrate: Substrate{
			Address:                      getenv("ROBOTELOS_SUBSTRATE_ADDRESS"),
			ServerName:                   envOr(getenv, "ROBOTELOS_SUBSTRATE_SERVER_NAME", "api.ate-system.svc"),
			CAFile:                       getenv("ROBOTELOS_SUBSTRATE_CA_FILE"),
			ClientCredentialsFile:        getenv("ROBOTELOS_SUBSTRATE_CLIENT_CREDENTIALS_FILE"),
			TokenFile:                    getenv("ROBOTELOS_SUBSTRATE_TOKEN_FILE"),
			Atespace:                     getenv("ROBOTELOS_SUBSTRATE_ATESPACE"),
			TemplateAtespace:             getenv("ROBOTELOS_SUBSTRATE_TEMPLATE_ATESPACE"),
			TemplateName:                 getenv("ROBOTELOS_SUBSTRATE_TEMPLATE_NAME"),
			IngressAddress:               getenv("ROBOTELOS_SUBSTRATE_INGRESS_ADDRESS"),
			IngressServerName:            envOr(getenv, "ROBOTELOS_SUBSTRATE_INGRESS_SERVER_NAME", "atenet-router.ate-system.svc"),
			IngressClientCredentialsFile: getenv("ROBOTELOS_SUBSTRATE_INGRESS_CLIENT_CREDENTIALS_FILE"),
			HarnessPort:                  harnessPort,
		},
	}
	if err := cfg.Substrate.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func intEnv(getenv func(string) string, key string, fallback int) (int, error) {
	raw := getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > 65535 {
		return 0, fmt.Errorf("%s must be a TCP port from 1 through 65535", key)
	}
	return value, nil
}

func (s Substrate) validate() error {
	if !s.Enabled() {
		return nil
	}
	var missing []string
	require := func(name, value string) {
		if strings.TrimSpace(value) == "" {
			missing = append(missing, name)
		}
	}
	require("ROBOTELOS_SUBSTRATE_CA_FILE", s.CAFile)
	require("ROBOTELOS_SUBSTRATE_ATESPACE", s.Atespace)
	require("ROBOTELOS_SUBSTRATE_TEMPLATE_ATESPACE", s.TemplateAtespace)
	require("ROBOTELOS_SUBSTRATE_TEMPLATE_NAME", s.TemplateName)
	require("ROBOTELOS_SUBSTRATE_INGRESS_ADDRESS", s.IngressAddress)
	if s.ClientCredentialsFile == "" && s.TokenFile == "" {
		missing = append(missing, "ROBOTELOS_SUBSTRATE_CLIENT_CREDENTIALS_FILE or ROBOTELOS_SUBSTRATE_TOKEN_FILE")
	}
	if len(missing) > 0 {
		return fmt.Errorf("substrate is configured by ROBOTELOS_SUBSTRATE_ADDRESS but is missing: %s", strings.Join(missing, ", "))
	}
	return nil
}

func envOr(getenv func(string) string, key, fallback string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return fallback
}
