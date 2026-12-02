// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package keycloakadmin is the adapter to the Keycloak admin REST API that the platform administration of MCP OAuth
// clients needs. MCP clients (Claude, Codex) register themselves with Keycloak by Dynamic Client Registration; this
// package lists those clients, trusts or blocks them and deletes them. Keycloak stays the authorization server: what a
// client may do is the scopes of its tokens (mcp:read for every client, mcp:write for a trusted one), and blocking a
// client disables it there.
package keycloakadmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformadmin"
)

const (
	StatusPending = platformadmin.MCPClientPending
	StatusTrusted = platformadmin.MCPClientTrusted
	StatusBlocked = platformadmin.MCPClientBlocked

	writeScope = "mcp:write"
	maxBody    = 4 << 20
)

// Config says where Keycloak is and which client administers it: a confidential client with a service account that has
// the realm-management roles view-clients, manage-clients and query-clients (scripts/keycloak-mcp-clients.ps1 makes it).
type Config struct {
	// Issuer is the realm's issuer URL, such as http://keycloak:8080/realms/robotelos.
	Issuer                 string
	ClientID, ClientSecret string
	HTTPClient             *http.Client
}

// MCPClient is a client that registered itself with Keycloak.
type MCPClient = platformadmin.MCPClient

// Client calls the Keycloak admin API.
type Client struct {
	cfg        Config
	adminBase  string
	tokenURL   string
	httpClient *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
}

// New validates the configuration and returns a client. It makes no request.
func New(cfg Config) (*Client, error) {
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, errors.New("keycloak admin: a client id and a client secret are required")
	}
	u, err := url.Parse(strings.TrimRight(cfg.Issuer, "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("keycloak admin: the issuer %q is not a URL", cfg.Issuer)
	}
	realmAt := strings.LastIndex(u.Path, "/realms/")
	if realmAt < 0 || strings.Contains(u.Path[realmAt+len("/realms/"):], "/") || u.Path[realmAt+len("/realms/"):] == "" {
		return nil, fmt.Errorf("keycloak admin: the issuer %q does not end in /realms/<realm>", cfg.Issuer)
	}
	prefix, realm := u.Path[:realmAt], u.Path[realmAt+len("/realms/"):]
	base := u.Scheme + "://" + u.Host + prefix
	c := &Client{cfg: cfg, adminBase: base + "/admin/realms/" + realm, tokenURL: base + "/realms/" + realm + "/protocol/openid-connect/token", httpClient: cfg.HTTPClient}
	if c.httpClient == nil {
		c.httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return c, nil
}

// bearer returns a service-account token, reusing it until shortly before it expires.
func (c *Client) bearer(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expires) {
		return c.token, nil
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {c.cfg.ClientID}, "client_secret": {c.cfg.ClientSecret}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("keycloak admin token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("keycloak admin token request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("keycloak admin token request: %s", resp.Status)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&out); err != nil || out.AccessToken == "" {
		return "", fmt.Errorf("keycloak admin token response: %w", err)
	}
	c.token = out.AccessToken
	c.expires = time.Now().Add(time.Duration(max(out.ExpiresIn-30, 1)) * time.Second)
	return c.token, nil
}

// do calls the admin API and decodes a JSON answer into out when it is not nil.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	token, err := c.bearer(ctx)
	if err != nil {
		return err
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode the keycloak request: %w", err)
		}
		reader = strings.NewReader(string(raw))
	}
	req, err := http.NewRequestWithContext(ctx, method, c.adminBase+path, reader)
	if err != nil {
		return fmt.Errorf("keycloak admin request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("keycloak admin %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return core.Errorf(core.ErrNotFound, "client not found")
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("keycloak admin %s %s: %s", method, path, resp.Status)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out); err != nil {
		return fmt.Errorf("decode keycloak %s %s: %w", method, path, err)
	}
	return nil
}

type rawClient struct {
	ID                     string          `json:"id"`
	ClientID               string          `json:"clientId"`
	Name                   string          `json:"name"`
	Enabled                bool            `json:"enabled"`
	PublicClient           bool            `json:"publicClient"`
	ConsentRequired        bool            `json:"consentRequired"`
	BearerOnly             bool            `json:"bearerOnly"`
	ServiceAccountsEnabled bool            `json:"serviceAccountsEnabled"`
	RedirectURIs           []string        `json:"redirectUris"`
	DefaultClientScopes    []string        `json:"defaultClientScopes"`
	Attributes             json.RawMessage `json:"attributes"`
}

// selfRegistered says whether Keycloak holds the client because an MCP client registered itself. Registered clients are
// public clients that need the person's consent (the registration policy forces both); the first-party clients, the
// built-in ones and the administration client are none of that.
func (r rawClient) selfRegistered() bool {
	return r.PublicClient && r.ConsentRequired && !r.BearerOnly && !r.ServiceAccountsEnabled
}

func (r rawClient) status() string {
	switch {
	case !r.Enabled:
		return StatusBlocked
	case slices.Contains(r.DefaultClientScopes, writeScope):
		return StatusTrusted
	default:
		return StatusPending
	}
}

// ListMCPClients lists the clients that registered themselves, each with its status and the sessions it has open.
func (c *Client) ListMCPClients(ctx context.Context) ([]MCPClient, error) {
	var all []rawClient
	if err := c.do(ctx, http.MethodGet, "/clients?max=1000", nil, &all); err != nil {
		return nil, err
	}
	out := []MCPClient{}
	for _, r := range all {
		if !r.selfRegistered() {
			continue
		}
		m := MCPClient{ID: r.ID, ClientID: r.ClientID, Name: r.Name, RedirectURIs: r.RedirectURIs, Status: r.status()}
		var count struct {
			Count int `json:"count"`
		}
		if err := c.do(ctx, http.MethodGet, "/clients/"+url.PathEscape(r.ID)+"/session-count", nil, &count); err != nil {
			return nil, err
		}
		m.Sessions = count.Count
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b MCPClient) int {
		return strings.Compare(strings.ToLower(a.Name+a.ClientID), strings.ToLower(b.Name+b.ClientID))
	})
	return out, nil
}

// registered fetches one client and refuses one that did not register itself, so that this API never changes a
// first-party client or a built-in one.
func (c *Client) registered(ctx context.Context, id string) (rawClient, error) {
	var r rawClient
	if err := c.do(ctx, http.MethodGet, "/clients/"+url.PathEscape(id), nil, &r); err != nil {
		return rawClient{}, err
	}
	if !r.selfRegistered() {
		return rawClient{}, core.Errorf(core.ErrNotFound, "client not found")
	}
	return r, nil
}

func (c *Client) scopeID(ctx context.Context, name string) (string, error) {
	var scopes []struct{ ID, Name string }
	if err := c.do(ctx, http.MethodGet, "/client-scopes", nil, &scopes); err != nil {
		return "", err
	}
	for _, s := range scopes {
		if s.Name == name {
			return s.ID, nil
		}
	}
	return "", core.Errorf(core.ErrFailedPrecondition, "the realm has no client scope %s; run scripts/keycloak-mcp-clients.ps1", name)
}

// SetMCPClientStatus makes a registered client pending (reads only), trusted (may also write) or blocked (disabled).
// A client that is not blocked is enabled; a client that is not trusted loses mcp:write.
func (c *Client) SetMCPClientStatus(ctx context.Context, id, status string) error {
	if status != StatusPending && status != StatusTrusted && status != StatusBlocked {
		return core.Errorf(core.ErrInvalid, "status must be pending, trusted or blocked")
	}
	r, err := c.registered(ctx, id)
	if err != nil {
		return err
	}
	wasTrusted := slices.Contains(r.DefaultClientScopes, writeScope)
	switch {
	case status == StatusTrusted && !wasTrusted:
		scope, err := c.scopeID(ctx, writeScope)
		if err != nil {
			return err
		}
		if err := c.do(ctx, http.MethodPut, "/clients/"+url.PathEscape(r.ID)+"/default-client-scopes/"+url.PathEscape(scope), nil, nil); err != nil {
			return err
		}
	case status != StatusTrusted && wasTrusted:
		scope, err := c.scopeID(ctx, writeScope)
		if err != nil {
			return err
		}
		if err := c.do(ctx, http.MethodDelete, "/clients/"+url.PathEscape(r.ID)+"/default-client-scopes/"+url.PathEscape(scope), nil, nil); err != nil {
			return err
		}
	}
	if enabled := status != StatusBlocked; enabled != r.Enabled {
		// The full representation is not needed: Keycloak merges the fields that are sent.
		return c.do(ctx, http.MethodPut, "/clients/"+url.PathEscape(r.ID), map[string]any{"enabled": enabled}, nil)
	}
	return nil
}

// DeleteUser removes a realm user by Keycloak id (OIDC subject).
func (c *Client) DeleteUser(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("keycloak admin: user id is required")
	}
	return c.do(ctx, http.MethodDelete, "/users/"+url.PathEscape(id), nil, nil)
}

// DeleteMCPClient deletes a registered client. The client has to register again to be used.
func (c *Client) DeleteMCPClient(ctx context.Context, id string) error {
	r, err := c.registered(ctx, id)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodDelete, "/clients/"+url.PathEscape(r.ID), nil, nil)
}
