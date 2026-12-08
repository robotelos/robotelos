// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"maps"
	"net/netip"
	"strings"
	"testing"
)

func TestTheEgressOfTheMCPClientIsClosedUntilTheOperatorOpensIt(t *testing.T) {
	cfg, err := loadAccountsConfig(env(accountsEnv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.mcpEgress.AllowHTTP || len(cfg.mcpEgress.Allow) != 0 {
		t.Fatalf("egress policy = %+v, want https to public addresses only", cfg.mcpEgress)
	}
	if err := cfg.mcpEgress.CheckURL("https://example.com/mcp"); err != nil {
		t.Fatalf("a public https address = %v", err)
	}
	if err := cfg.mcpEgress.CheckURL("http://example.com/mcp"); err == nil {
		t.Fatal("plain http was allowed by default")
	}
	if err := cfg.mcpEgress.CheckIP(netip.MustParseAddr("10.0.0.7")); err == nil {
		t.Fatal("a private address was allowed by default")
	}
}

func TestTheOperatorOpensTheEgressOfTheMCPClientBySettings(t *testing.T) {
	e := accountsEnv(t)
	e["ROBOTELOS_MCP_EGRESS_ALLOW"] = "localhost, 10.0.0.0/8"
	e["ROBOTELOS_MCP_EGRESS_ALLOW_HTTP"] = "true"
	cfg, err := loadAccountsConfig(env(e))
	if err != nil || !cfg.mcpEgress.AllowHTTP {
		t.Fatalf("cfg = %+v, %v", cfg.mcpEgress, err)
	}
	if err := cfg.mcpEgress.CheckIP(netip.MustParseAddr("10.1.2.3")); err != nil {
		t.Fatalf("an allowed range = %v", err)
	}
	if err := cfg.mcpEgress.CheckIP(netip.MustParseAddr("192.168.1.1")); err == nil {
		t.Fatal("a range that is not allowed was allowed")
	}
}

func TestAMistakeInTheEgressSettingsFailsAtStartup(t *testing.T) {
	for name, change := range map[string]map[string]string{
		"a bad entry":    {"ROBOTELOS_MCP_EGRESS_ALLOW": "not-an-address"},
		"an empty entry": {"ROBOTELOS_MCP_EGRESS_ALLOW": "10.0.0.0/8,,"},
		"a bad boolean":  {"ROBOTELOS_MCP_EGRESS_ALLOW_HTTP": "maybe"},
	} {
		e := accountsEnv(t)
		maps.Copy(e, change)
		if _, err := loadAccountsConfig(env(e)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MCP_EGRESS_ALLOW") {
			t.Errorf("%s: err = %v, want one that names the setting", name, err)
		}
	}
}
