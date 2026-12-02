// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformadmin

import (
	"context"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// Status of an MCP client that registered itself with the authorization server.
const (
	// MCPClientPending is a client that may read (scope mcp:read) but not change anything.
	MCPClientPending = "pending"
	// MCPClientTrusted is a client an administrator allowed to change things (it also gets mcp:write).
	MCPClientTrusted = "trusted"
	// MCPClientBlocked is a client that is disabled: it gets no new tokens.
	MCPClientBlocked = "blocked"
)

// MCPClient is an MCP client (Claude, Codex, ...) that registered itself with the authorization server.
type MCPClient struct {
	// ID is the authorization server's id of the client; ClientID is the OAuth client id the client presents.
	ID, ClientID, Name string
	RedirectURIs       []string
	Status             string
	// Sessions is the number of sessions the client has open now.
	Sessions int
}

// MCPClientDirectory is where MCP clients are registered: the authorization server.
type MCPClientDirectory interface {
	ListMCPClients(ctx context.Context) ([]MCPClient, error)
	SetMCPClientStatus(ctx context.Context, id, status string) error
	DeleteMCPClient(ctx context.Context, id string) error
}

// WithMCPClients says where MCP clients are registered. Without it the administration of MCP clients is unavailable.
func (s *Service) WithMCPClients(d MCPClientDirectory) *Service {
	s.mcpClients = d
	return s
}

func (s *Service) requireMCPClients(userID string) (MCPClientDirectory, error) {
	if !s.IsAdmin(userID) {
		return nil, core.Errorf(core.ErrForbidden, "platform administration is for platform administrators")
	}
	if s.mcpClients == nil {
		return nil, core.Errorf(core.ErrFailedPrecondition, "MCP client administration is not configured: the control plane needs the MCP OAuth admin client (ROBOTELOS_MCP_ADMIN_CLIENT_ID and ROBOTELOS_MCP_ADMIN_CLIENT_SECRET_FILE)")
	}
	return s.mcpClients, nil
}

// ListMCPClients lists the registered MCP clients to a platform administrator.
func (s *Service) ListMCPClients(ctx context.Context, userID string) ([]MCPClient, error) {
	d, err := s.requireMCPClients(userID)
	if err != nil {
		return nil, err
	}
	return d.ListMCPClients(ctx)
}

// SetMCPClientStatus makes a registered client pending, trusted or blocked. The change is logged with the administrator
// who made it; the authorization server keeps the client itself.
func (s *Service) SetMCPClientStatus(ctx context.Context, userID, id, status string) error {
	d, err := s.requireMCPClients(userID)
	if err != nil {
		return err
	}
	return d.SetMCPClientStatus(ctx, id, status)
}

// DeleteMCPClient deletes a registered client.
func (s *Service) DeleteMCPClient(ctx context.Context, userID, id string) error {
	d, err := s.requireMCPClients(userID)
	if err != nil {
		return err
	}
	return d.DeleteMCPClient(ctx, id)
}
