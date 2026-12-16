// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/dataplane/gateway"
	"github.com/robotelos/robotelos/runtime/internal/platform/config"
	"github.com/robotelos/robotelos/runtime/internal/platform/roles"
)

// ConfigError is a configuration problem found before any role started. The command ends with
// status 2 for it and 1 for a failure while running.
type ConfigError struct{ err error }

func (e *ConfigError) Error() string { return e.err.Error() }
func (e *ConfigError) Unwrap() error { return e.err }

// Run starts the roles that getenv asks for and runs them until ctx ends, then stops them all. All
// configuration is checked before the first role starts.
func Run(ctx context.Context, getenv func(string) string, logger *slog.Logger) error {
	rs, err := build(getenv, logger)
	if err != nil {
		return err
	}
	return roles.Run(ctx, rs)
}

// build turns the environment into the roles to run. It starts nothing.
func build(getenv func(string) string, logger *slog.Logger) ([]roles.Role, error) {
	names, err := ParseRoles(getenv(RolesVar))
	if err != nil {
		return nil, &ConfigError{err}
	}
	var rs []roles.Role
	for _, name := range names {
		switch name {
		case RoleGateway:
			cfg, err := gateway.LoadConfig(getenv)
			if err != nil {
				return nil, &ConfigError{err}
			}
			rs = append(rs, roles.Role{Name: name, Run: func(ctx context.Context) error { return gateway.Run(ctx, cfg, logger) }})
		case RoleDispatch:
			cfg, err := config.LoadFrom(getenv)
			if err == nil && cfg.DatabaseURL != "" && !cfg.Substrate.Enabled() {
				err = errors.New("ROBOTELOS_SUBSTRATE_ADDRESS is required when the data plane database is configured")
			}
			if err == nil {
				cfg.DatabaseURL, err = pgdsn.DSNFromEnv(getenv, cfg.DatabaseURL)
			}
			if err != nil {
				return nil, &ConfigError{fmt.Errorf("configure dispatch: %w", err)}
			}
			rs = append(rs, roles.Role{Name: name, Run: func(ctx context.Context) error { return runDispatch(ctx, cfg, logger) }})
		case RoleIntake:
			cfg, err := LoadIntakeConfig(getenv)
			if err != nil {
				return nil, &ConfigError{err}
			}
			rs = append(rs, roles.Role{Name: name, Run: func(ctx context.Context) error { return runIntake(ctx, cfg, logger) }})
		case RoleEngine:
			cfg, err := LoadEngineConfig(getenv)
			if err != nil {
				return nil, &ConfigError{err}
			}
			rs = append(rs, roles.Role{Name: name, Run: func(ctx context.Context) error { return runEngine(ctx, cfg, logger) }})
		}
	}
	return rs, nil
}
