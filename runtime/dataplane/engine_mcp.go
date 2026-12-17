// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpconn"
	"github.com/robotelos/robotelos/runtime/dataplane/mcptools"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// mcpPoolName is the application_name of the pool of the MCP calls when the URL names none.
const mcpPoolName = "robotelos-engine-mcp"

// engineMCPClientName is the clientInfo name of the engine's MCP client; a server tells it apart from the control plane.
const engineMCPClientName = "robotelos-engine"

// engineMCP is what the engine needs for MCP tool calls: the provider under steps.ToolKindMCP and the release checker.
// It exists only when MCP targets are configured.
type engineMCP struct {
	pool     *pgxpool.Pool
	provider engine.Provider
	releases engine.ReleaseChecker
}

// openEngineMCP opens the pool of the MCP calls on the engine's database (robotelos_engine), checks that the serving
// pointers and the effective revisions can be read on it, and builds the client, gated on every request by the egress
// rules, the lookup, the provider and the release checker. Without targets it builds nothing and returns nil.
func openEngineMCP(ctx context.Context, cfg EngineConfig) (*engineMCP, error) {
	if cfg.MCPEgress.Empty() {
		return nil, nil
	}
	pcfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("the pool of the MCP calls: %w", err)
	}
	if pcfg.ConnConfig.RuntimeParams["application_name"] == "" {
		pcfg.ConnConfig.RuntimeParams["application_name"] = mcpPoolName
	}
	pcfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("the pool of the MCP calls: %w", err)
	}
	if err := checkMCPTables(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	policy, err := mcpclient.ParsePolicy(cfg.MCPEgress.AllowHTTP(), cfg.MCPEgress.Ranges())
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("the egress ranges of the MCP calls: %w", err)
	}
	client := mcpclient.New(policy, mcpclient.DefaultLimits()).WithName(engineMCPClientName).WithRequestGate(cfg.MCPEgress.Gate)
	lookup, err := mcpconn.NewLookup(pool)
	if err != nil {
		pool.Close()
		return nil, err
	}
	provider, err := mcptools.NewProvider(mcpconn.NewRunner(lookup, client), cfg.Environment, obs.Providers{})
	if err != nil {
		pool.Close()
		return nil, err
	}
	releases, err := mcpconn.NewReleases(pool)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &engineMCP{pool: pool, provider: provider, releases: releases}, nil
}

// checkMCPTables refuses a pool on which the serving pointers or the effective revisions cannot be read: the release
// checker and the lookup would fail on every call. It grants nothing.
func checkMCPTables(ctx context.Context, pool *pgxpool.Pool) error {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, table := range []string{"serving_releases", "effective_revisions"} {
		rows, err := pool.Query(cctx, "SELECT 1 FROM "+table+" WHERE false")
		if err == nil {
			rows.Close()
			err = rows.Err()
		}
		if err != nil {
			return fmt.Errorf("MCP targets are set, but the engine database cannot read %s (the data database with the data chain, as robotelos_engine): %w", table, err)
		}
	}
	return nil
}
