// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetagent

import (
	"bytes"
	"errors"
	"fmt"
	neturl "net/url"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/internal/serviceconfig"
	"github.com/robotelos/robotelos/protocol/server/diag"
)

// config is the fleet agent's configuration, read from ROBOTELOS_FLEET_* variables and checked
// before anything starts.
type config struct {
	address string // the coordinator's gRPC endpoint, host:port
	// url is the base URL of the coordinator's HTTP endpoint (the grpc-gateway mapping of the
	// fleet services), for networks where gRPC does not work; transport is grpc, http or auto.
	url        string
	transport  string
	credential string // the fleet's enrollment credential
	caFile     string // CA that signed the coordinator's certificate; empty uses the system roots
	certFile   string // the fleet's client certificate, for a coordinator that requires mutual TLS
	keyFile    string // its private key
	insecure   bool   // plain text, for a loopback coordinator only
	releaseDir string // where activated releases are written for the data plane (a directory runtime)
	// dataDatabaseURL, read from a file, is a data database that receives the releases instead of a
	// directory (ADR 0013). Its login must be able to act as robotelos_release_writer.
	dataDatabaseURL string
	// usageDatabaseURL, read from a file, is the data database as robotelos_usage_reader. When set, the agent reports the usage rows
	// of the model calls to the control plane (ADR 0041); when empty it reports none.
	usageDatabaseURL string
	// revokerDatabaseURL, read from ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE, is the fleet's data database as a login
	// that is a member of robotelos_secret_revoker and nothing more (plan-secrets-3b.md, D5 and D8). It is independent of
	// the release writer's. Empty: the agent writes no revocation and reports every one UNRESOLVED.
	revokerDatabaseURL string
	cacheDir           string // where the last accepted snapshot is kept
	namespace          string // the namespace AgentRuntimePools are projected into
	skipPools          bool   // do not project pools (a fleet without Kubernetes)
	diagAddr           string // the loopback address of the Go profiler (pprof); empty switches it off
}

func loadConfig(getenv func(string) string, readFile func(string) ([]byte, error)) (config, error) {
	return serviceconfig.Load("ROBOTELOS_FLEET_", getenv, readFile, func(value func(string) string) (config, error) {
		return parseConfig(value, readFile)
	})
}

func parseConfig(getenv func(string) string, readFile func(string) ([]byte, error)) (config, error) {
	value := func(key string) string { return strings.TrimSpace(getenv(key)) }
	cfg := config{
		address: value("ROBOTELOS_FLEET_ADDR"), caFile: value("ROBOTELOS_FLEET_CA_FILE"), certFile: value("ROBOTELOS_FLEET_CERT_FILE"), keyFile: value("ROBOTELOS_FLEET_KEY_FILE"), releaseDir: value("ROBOTELOS_FLEET_RELEASE_DIR"),
		cacheDir: value("ROBOTELOS_FLEET_CACHE_DIR"), namespace: value("ROBOTELOS_FLEET_NAMESPACE"), diagAddr: value("ROBOTELOS_FLEET_DIAG_ADDR"),
	}
	var err error
	if cfg.insecure, err = boolSetting(value, "ROBOTELOS_FLEET_INSECURE", false); err != nil {
		return config{}, err
	}
	projectPools, err := boolSetting(value, "ROBOTELOS_FLEET_PROJECT_POOLS", true)
	if err != nil {
		return config{}, err
	}
	cfg.skipPools = !projectPools
	if cfg.namespace == "" {
		cfg.namespace = "robotelos-system"
	}
	cfg.url, cfg.transport = value("ROBOTELOS_FLEET_URL"), strings.ToLower(value("ROBOTELOS_FLEET_TRANSPORT"))
	var missing []string
	if cfg.address == "" && cfg.url == "" {
		missing = append(missing, "ROBOTELOS_FLEET_ADDR or ROBOTELOS_FLEET_URL")
	}
	for key, v := range map[string]string{"ROBOTELOS_FLEET_CACHE_DIR": cfg.cacheDir} {
		if v == "" {
			missing = append(missing, key)
		}
	}
	file := value("ROBOTELOS_FLEET_CREDENTIAL_FILE")
	dbFile := value("ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE")
	if file == "" {
		missing = append(missing, "ROBOTELOS_FLEET_CREDENTIAL_FILE")
	}
	if len(missing) > 0 {
		return config{}, fmt.Errorf("missing required configuration: %s", strings.Join(missing, ", "))
	}
	if err := checkTransport(&cfg); err != nil {
		return config{}, err
	}
	if cfg.diagAddr != "" {
		if err := diag.CheckAddr(cfg.diagAddr, false); err != nil {
			return config{}, fmt.Errorf("ROBOTELOS_FLEET_DIAG_ADDR takes a loopback address only: %w", err)
		}
	}
	switch {
	case cfg.releaseDir != "" && dbFile != "":
		return config{}, errors.New("set only one of ROBOTELOS_FLEET_RELEASE_DIR and ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE: releases go to a directory or to a data database")
	case cfg.releaseDir == "" && dbFile == "":
		return config{}, errors.New("missing required configuration: ROBOTELOS_FLEET_RELEASE_DIR or ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE")
	}
	if dbFile != "" {
		raw, err := readFile(dbFile)
		if err != nil {
			return config{}, fmt.Errorf("read ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE: %w", err)
		}
		cfg.dataDatabaseURL = string(bytes.TrimSpace(raw))
		if cfg.dataDatabaseURL == "" {
			return config{}, errors.New("ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE is empty")
		}
		if !strings.HasPrefix(cfg.dataDatabaseURL, "postgres://") && !strings.HasPrefix(cfg.dataDatabaseURL, "postgresql://") {
			return config{}, errors.New("ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE must hold a postgres:// URL")
		}
		bounded, err := pgdsn.DSNFromEnv(getenv, cfg.dataDatabaseURL)
		if err != nil {
			return config{}, err
		}
		cfg.dataDatabaseURL = bounded
	}
	if revokerFile := value("ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE"); revokerFile != "" {
		raw, err := readFile(revokerFile)
		if err != nil {
			return config{}, fmt.Errorf("read ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE: %w", err)
		}
		cfg.revokerDatabaseURL = string(bytes.TrimSpace(raw))
		if cfg.revokerDatabaseURL == "" {
			return config{}, errors.New("ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE is empty")
		}
		if !strings.HasPrefix(cfg.revokerDatabaseURL, "postgres://") && !strings.HasPrefix(cfg.revokerDatabaseURL, "postgresql://") {
			return config{}, errors.New("ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE must hold a postgres:// URL")
		}
	}
	if usageFile := value("ROBOTELOS_FLEET_USAGE_DATABASE_URL_FILE"); usageFile != "" {
		raw, err := readFile(usageFile)
		if err != nil {
			return config{}, fmt.Errorf("read ROBOTELOS_FLEET_USAGE_DATABASE_URL_FILE: %w", err)
		}
		cfg.usageDatabaseURL = string(bytes.TrimSpace(raw))
		if !strings.HasPrefix(cfg.usageDatabaseURL, "postgres://") && !strings.HasPrefix(cfg.usageDatabaseURL, "postgresql://") {
			return config{}, errors.New("ROBOTELOS_FLEET_USAGE_DATABASE_URL_FILE must hold a postgres:// URL")
		}
	}
	raw, err := readFile(file)
	if err != nil {
		return config{}, fmt.Errorf("read ROBOTELOS_FLEET_CREDENTIAL_FILE: %w", err)
	}
	cfg.credential = string(bytes.TrimSpace(raw))
	if cfg.credential == "" {
		return config{}, errors.New("ROBOTELOS_FLEET_CREDENTIAL_FILE is empty")
	}
	if cfg.insecure && cfg.caFile != "" {
		return config{}, errors.New("ROBOTELOS_FLEET_INSECURE and ROBOTELOS_FLEET_CA_FILE cannot both be set")
	}
	if (cfg.certFile == "") != (cfg.keyFile == "") {
		return config{}, errors.New("ROBOTELOS_FLEET_CERT_FILE and ROBOTELOS_FLEET_KEY_FILE must be set together")
	}
	if cfg.insecure && cfg.certFile != "" {
		return config{}, errors.New("ROBOTELOS_FLEET_INSECURE cannot be combined with a client certificate: a certificate is presented in a TLS handshake")
	}
	host := cfg.address
	if i := strings.LastIndex(host, ":"); i >= 0 {
		host = host[:i]
	}
	loopback := host == "localhost" || host == "127.0.0.1" || host == "[::1]"
	if cfg.address != "" && cfg.insecure && !loopback {
		return config{}, errors.New("the credential travels on every call: ROBOTELOS_FLEET_INSECURE is allowed only for a loopback coordinator")
	}
	return cfg, nil
}

// boolSetting reads a boolean setting (ADR 0047, decision 1). value has already trimmed the surrounding spaces; empty
// is def; anything else goes through strconv.ParseBool, and a value it refuses is an error that names the setting.
func boolSetting(value func(string) string, key string, def bool) (bool, error) {
	v := value(key)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false (1, t, T, TRUE, true, True or 0, f, F, FALSE, false, False), got %q", key, v)
	}
	return b, nil
}

// checkTransport settles which transport the agent uses and what that transport needs.
func checkTransport(cfg *config) error {
	if cfg.transport == "" {
		cfg.transport = "grpc"
		if cfg.url != "" {
			cfg.transport = "auto"
		}
	}
	switch cfg.transport {
	case "auto":
	case "grpc":
		if cfg.address == "" {
			return errors.New("ROBOTELOS_FLEET_TRANSPORT=grpc needs ROBOTELOS_FLEET_ADDR")
		}
	case "http":
		if cfg.url == "" {
			return fmt.Errorf("ROBOTELOS_FLEET_TRANSPORT=%s needs ROBOTELOS_FLEET_URL", cfg.transport)
		}
	default:
		return fmt.Errorf("ROBOTELOS_FLEET_TRANSPORT %q is unknown: use auto, grpc or http", cfg.transport)
	}
	if cfg.url == "" {
		return nil
	}
	u, err := neturl.Parse(cfg.url)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("ROBOTELOS_FLEET_URL must be a base URL such as https://control.example.com:8444")
	}
	host := u.Hostname()
	if u.Scheme == "http" && host != "localhost" && host != "127.0.0.1" && host != "::1" {
		return errors.New("the credential travels on every request: a plain http ROBOTELOS_FLEET_URL is allowed only for a loopback coordinator")
	}
	return nil
}
