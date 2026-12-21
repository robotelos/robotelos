// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package cliauth signs the CLI in to a Robotelos instance with the OAuth 2.0
// device authorization grant (RFC 8628) and keeps the session alive.
//
// Nothing here implements OAuth: discovery is go-oidc, the device flow and
// token refresh are golang.org/x/oauth2, and the secret is kept by the
// operating system's keychain. Only the refresh token is stored. It is small
// enough for every keychain (Windows allows 2560 bytes), and each command
// obtains a fresh access token from it.
package cliauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

var (
	// ErrNotLoggedIn means no login is stored for the context.
	ErrNotLoggedIn = errors.New("not logged in; run `robotelos login`")
	// ErrSessionExpired means the identity provider no longer accepts the stored login.
	ErrSessionExpired = errors.New("the login has expired or was revoked; run `robotelos login`")
)

// Config names the identity provider and the public client the CLI signs in as.
type Config struct {
	Issuer   string
	ClientID string
}

// Store keeps one refresh token per CLI context.
type Store interface {
	Load(contextName string) (string, error)
	Save(contextName, refreshToken string) error
	Delete(contextName string) error
}

func oauthConfig(ctx context.Context, cfg Config) (*oauth2.Config, error) {
	if strings.TrimSpace(cfg.Issuer) == "" || strings.TrimSpace(cfg.ClientID) == "" {
		return nil, errors.New("the OIDC issuer and client id are required")
	}
	provider, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("discover the identity provider: %w", err)
	}
	endpoint := provider.Endpoint()
	// A public client has no secret: send its id as a parameter instead of letting
	// x/oauth2 probe for a Basic authorization header.
	endpoint.AuthStyle = oauth2.AuthStyleInParams
	if endpoint.DeviceAuthURL == "" {
		return nil, errors.New("the identity provider does not advertise a device authorization endpoint, so robotelos login cannot use it")
	}
	return &oauth2.Config{ClientID: cfg.ClientID, Endpoint: endpoint, Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}, nil
}

// Login runs the device flow: it tells the user where to approve the request
// (written to out), waits for the approval and returns the issued token.
func Login(ctx context.Context, cfg Config, out io.Writer) (*oauth2.Token, error) {
	oc, err := oauthConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	device, err := oc.DeviceAuth(ctx)
	if err != nil {
		return nil, fmt.Errorf("start the device login: %w", err)
	}
	uri := device.VerificationURIComplete
	if uri == "" {
		uri = device.VerificationURI
	}
	if _, err := fmt.Fprintf(out, "To sign in, open this address in a browser:\n\n  %s\n\nand confirm the code %s.\nWaiting for approval...\n", uri, device.UserCode); err != nil {
		return nil, fmt.Errorf("write the login instructions: %w", err)
	}
	token, err := oc.DeviceAccessToken(ctx, device)
	if err != nil {
		return nil, fmt.Errorf("complete the device login: %w", err)
	}
	return token, nil
}

// TokenSource returns access tokens for a context, refreshing them from the
// stored refresh token. A refresh token that the provider rotates is saved at
// once, so the next command continues the same session.
func TokenSource(ctx context.Context, cfg Config, store Store, contextName string) (oauth2.TokenSource, error) {
	refresh, err := store.Load(contextName)
	if err != nil {
		return nil, err
	}
	oc, err := oauthConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &persistingSource{
		base: oc.TokenSource(ctx, &oauth2.Token{RefreshToken: refresh}), store: store, name: contextName, last: refresh,
	}, nil
}

type persistingSource struct {
	base  oauth2.TokenSource
	store Store
	name  string

	mu   sync.Mutex
	last string
}

func (s *persistingSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, err := s.base.Token()
	if err != nil {
		var retrieve *oauth2.RetrieveError
		if errors.As(err, &retrieve) && retrieve.ErrorCode == "invalid_grant" {
			return nil, ErrSessionExpired
		}
		return nil, fmt.Errorf("refresh the login: %w", err)
	}
	if token.RefreshToken != "" && token.RefreshToken != s.last {
		if err := s.store.Save(s.name, token.RefreshToken); err != nil {
			return nil, fmt.Errorf("save the refreshed login: %w", err)
		}
		s.last = token.RefreshToken
	}
	return token, nil
}

// MemoryStore keeps logins in memory, for tests and for processes that must not touch the keychain.
type MemoryStore struct {
	mu     sync.Mutex
	tokens map[string]string
}

// NewMemoryStore returns an empty in-memory store.
func NewMemoryStore() *MemoryStore { return &MemoryStore{tokens: map[string]string{}} }

// Load returns the stored refresh token or ErrNotLoggedIn.
func (m *MemoryStore) Load(name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if token, ok := m.tokens[name]; ok {
		return token, nil
	}
	return "", ErrNotLoggedIn
}

// Save stores a refresh token.
func (m *MemoryStore) Save(name, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[name] = token
	return nil
}

// Delete forgets a login; a missing one is not an error.
func (m *MemoryStore) Delete(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tokens, name)
	return nil
}

const keyringService = "robotelos"

// KeyringStore keeps logins in the operating system's keychain (Windows
// Credential Manager, macOS Keychain, or the Secret Service on Linux).
type KeyringStore struct{}

// NewKeyringStore returns a store backed by the OS keychain.
func NewKeyringStore() KeyringStore { return KeyringStore{} }

// Load returns the stored refresh token or ErrNotLoggedIn.
func (KeyringStore) Load(name string) (string, error) {
	token, err := keyring.Get(keyringService, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotLoggedIn
	}
	if err != nil {
		return "", fmt.Errorf("read the login from the keychain: %w", err)
	}
	return token, nil
}

// Save stores a refresh token.
func (KeyringStore) Save(name, token string) error {
	if err := keyring.Set(keyringService, name, token); err != nil {
		return fmt.Errorf("save the login in the keychain: %w", err)
	}
	return nil
}

// Delete forgets a login; a missing one is not an error.
func (KeyringStore) Delete(name string) error {
	if err := keyring.Delete(keyringService, name); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("delete the login from the keychain: %w", err)
	}
	return nil
}
