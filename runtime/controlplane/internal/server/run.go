// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/robotelos/robotelos/internal/serviceconfig"
	"github.com/robotelos/robotelos/protocol/server/diag"
	"github.com/robotelos/robotelos/runtime/internal/platform/config"
	"github.com/robotelos/robotelos/runtime/internal/platform/roles"
)

// ConfigError is a configuration problem found before any role started. The command ends with
// status 2 for it and 1 for a failure while running.
type ConfigError struct{ err error }

func (e *ConfigError) Error() string { return e.err.Error() }
func (e *ConfigError) Unwrap() error { return e.err }

// DiagAddrVar names the loopback address on which the process serves the Go profiler (pprof), for example
// 127.0.0.1:6060. Empty switches it off. There is no way to allow another than a loopback address.
const DiagAddrVar = "ROBOTELOS_CONTROLPLANE_DIAG_ADDR"

// Run starts the roles that getenv asks for and runs them until ctx ends, then stops them all. All
// configuration is checked before the first role starts. It returns the bound of the telemetry flush that follows
// the stop: the configured one, or DefaultTelemetryFlush when the configuration could not be read.
func Run(ctx context.Context, getenv func(string) string, logger *slog.Logger) (time.Duration, error) {
	rs, bounds, err := build(getenv, logger)
	if err != nil {
		return DefaultTelemetryFlush, err
	}
	return bounds.Telemetry, runProfiled(ctx, getenv(DiagAddrVar), rs, logger)
}

// runProfiled runs the roles and, with a diagnostics address, serves the Go profiler on it for as long as they run.
func runProfiled(ctx context.Context, diagAddr string, rs []roles.Role, logger *slog.Logger) error {
	if diagAddr != "" {
		l, err := diag.Start(diagAddr)
		if err != nil {
			return fmt.Errorf("start diagnostics: %w", err)
		}
		defer func() {
			if err := l.Close(); err != nil {
				logger.Warn("the diagnostics listener did not close cleanly", "error", err)
			}
		}()
		logger.Info("diagnostics listening", "address", l.Addr())
	}
	return roles.Run(ctx, rs)
}

// build turns the environment into the roles to run and the shutdown bounds, read once for all roles. It starts
// nothing.
func build(getenv func(string) string, logger *slog.Logger) ([]roles.Role, ShutdownBounds, error) {
	names, err := ParseRoles(getenv(RolesVar))
	if err != nil {
		return nil, ShutdownBounds{}, &ConfigError{err}
	}
	if addr := getenv(DiagAddrVar); addr != "" {
		if err := diag.CheckAddr(addr, false); err != nil {
			return nil, ShutdownBounds{}, &ConfigError{fmt.Errorf("%s takes a loopback address only: %w", DiagAddrVar, err)}
		}
	}
	type built struct {
		roles  []roles.Role
		bounds ShutdownBounds
	}
	b, err := serviceconfig.LoadFile("ROBOTELOS_CONTROLPLANE_CONFIG_FILE", "ROBOTELOS_", getenv, os.ReadFile,
		func(value func(string) string) (built, error) {
			// The bounds first and whatever the roles: the file check accepts only the keys a parse read.
			bounds, err := loadShutdownBounds(value, names)
			if err != nil {
				return built{}, err
			}
			rs, err := buildRoles(names, value, bounds, logger)
			return built{rs, bounds}, err
		})
	if err != nil {
		return nil, ShutdownBounds{}, &ConfigError{err}
	}
	return b.roles, b.bounds, nil
}

func buildRoles(names []string, getenv func(string) string, bounds ShutdownBounds, logger *slog.Logger) ([]roles.Role, error) {
	var (
		rs        []roles.Role
		addresses = map[string]string{} // HTTP listen address -> the role that uses it
	)
	claim := func(role, address string) error {
		if other, taken := addresses[address]; taken {
			return errors.New(other + " and " + role + " would listen on the same HTTP address " + address + "; give each role its own")
		}
		addresses[address] = role
		return nil
	}
	for _, name := range names {
		switch name {
		case RoleAccounts:
			cfg, err := loadAccountsConfig(getenv)
			if err == nil {
				err = claim(name, cfg.address)
			}
			if err != nil {
				return nil, err
			}
			rs = append(rs, roles.Role{Name: name, Run: func(ctx context.Context) error { return runAccounts(ctx, cfg, bounds, logger) }})
		case RoleReconciler:
			cfg, err := loadReconcilerConfig(getenv)
			if err != nil {
				return nil, err
			}
			rs = append(rs, roles.Role{Name: name, Run: func(ctx context.Context) error { return runReconciler(ctx, cfg, bounds, logger) }})
		case RoleUsage:
			cfg, err := loadUsageConfig(getenv)
			if err != nil {
				return nil, err
			}
			rs = append(rs, roles.Role{Name: name, Run: func(ctx context.Context) error { return runUsage(ctx, cfg, bounds, logger) }})
		case RoleFleets:
			cfg, err := loadFleetsConfig(getenv)
			if err != nil {
				return nil, err
			}
			rs = append(rs, roles.Role{Name: name, Run: func(ctx context.Context) error { return runFleets(ctx, cfg, bounds, logger) }})
		case RoleExecutions:
			cfg, err := config.LoadFrom(getenv)
			if err == nil {
				err = claim(name, cfg.HTTPAddress)
			}
			if err != nil {
				return nil, err
			}
			rs = append(rs, roles.Role{Name: name, Run: func(ctx context.Context) error { return runExecutions(ctx, cfg, bounds, logger) }})
		}
	}
	return rs, nil
}
