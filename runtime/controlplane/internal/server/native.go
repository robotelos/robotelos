// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/controlplane/bearerauth"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/accountapi"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/apiaccess"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/conversationaccess"
	"github.com/robotelos/robotelos/runtime/controlplane/platformapi"
	"github.com/robotelos/robotelos/runtime/internal/domain/delegation"
	"github.com/robotelos/robotelos/runtime/internal/platform/netaddr"
)

// nativeConfig configures the native gRPC listener used by the CLI and MCP
// adapters. It authenticates OAuth2 access tokens, never browser sessions.
type nativeConfig struct {
	address, audience, certFile, keyFile string
	// delegationKey is the engine's public key. When set, the native API also accepts the engine's signed delegation
	// assertions (ADR-MA-009). It is a public key: nothing secret is configured here.
	delegationKey ed25519.PublicKey
	// delegationRing registers several engines, each by key id with the accounts it may act in (ROBOTELOS_API_DELEGATION_KEYS_FILE). It is
	// the alternative to the single key, which serves every account.
	delegationRing []delegation.Key
}

func (c nativeConfig) enabled() bool    { return c.address != "" }
func (c nativeConfig) tlsEnabled() bool { return c.certFile != "" }

func loadNativeConfig(getenv func(string) string) (nativeConfig, error) {
	value := func(key string) string { return strings.TrimSpace(getenv(key)) }
	cfg := nativeConfig{
		address:  value("ROBOTELOS_API_GRPC_ADDR"),
		audience: value("ROBOTELOS_API_OIDC_AUDIENCE"),
		certFile: value("ROBOTELOS_API_GRPC_TLS_CERT_FILE"),
		keyFile:  value("ROBOTELOS_API_GRPC_TLS_KEY_FILE"),
	}
	delegationKey := value("ROBOTELOS_API_DELEGATION_PUBLIC_KEY")
	keysFile := value("ROBOTELOS_API_DELEGATION_KEYS_FILE")
	if cfg.address == "" {
		if cfg.audience != "" || cfg.certFile != "" || cfg.keyFile != "" || delegationKey != "" || keysFile != "" {
			return nativeConfig{}, errors.New("ROBOTELOS_API_GRPC_ADDR is required when native API settings are present")
		}
		return nativeConfig{}, nil
	}
	if cfg.audience == "" {
		return nativeConfig{}, errors.New("ROBOTELOS_API_OIDC_AUDIENCE is required for the native API")
	}
	if (cfg.certFile == "") != (cfg.keyFile == "") {
		return nativeConfig{}, errors.New("ROBOTELOS_API_GRPC_TLS_CERT_FILE and ROBOTELOS_API_GRPC_TLS_KEY_FILE must be set together")
	}
	if delegationKey != "" && keysFile != "" {
		return nativeConfig{}, errors.New("ROBOTELOS_API_DELEGATION_PUBLIC_KEY and ROBOTELOS_API_DELEGATION_KEYS_FILE are alternatives; set one")
	}
	if keysFile != "" {
		ring, err := loadDelegationRing(keysFile)
		if err != nil {
			return nativeConfig{}, fmt.Errorf("ROBOTELOS_API_DELEGATION_KEYS_FILE: %w", err)
		}
		cfg.delegationRing = ring
	}
	if delegationKey != "" {
		raw, err := base64.StdEncoding.DecodeString(delegationKey)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nativeConfig{}, errors.New("ROBOTELOS_API_DELEGATION_PUBLIC_KEY must be a base64 Ed25519 public key (32 bytes)")
		}
		cfg.delegationKey = ed25519.PublicKey(raw)
	}
	loopback, err := netaddr.IsLoopback(cfg.address)
	if err != nil {
		return nativeConfig{}, fmt.Errorf("ROBOTELOS_API_GRPC_ADDR must be host:port: %w", err)
	}
	if !cfg.tlsEnabled() && !loopback {
		return nativeConfig{}, errors.New("the native API sends bearer tokens: TLS (ROBOTELOS_API_GRPC_TLS_CERT_FILE and _KEY_FILE) is required unless it listens on a loopback address")
	}
	return cfg, nil
}

// startNativeAPI serves the Control API over gRPC for non-browser clients.
// The caller stops the returned server (the accounts role's stop sequence bounds it); the listener is registered with
// stop as soon as it is open, so it is closed on every return path, also when the start fails after the listen.
func startNativeAPI(ctx context.Context, cfg accountsConfig, stop *roleStop, accountService *accounts.Service, conversationFleets conversationaccess.FleetResolver, authenticator *bearerauth.Authenticator, platform platformapi.Services, logger *slog.Logger) (*grpc.Server, error) {
	conversationTokens, err := conversationaccess.New(accountService, conversationaccess.Config{
		Signer: cfg.conversationSigner(), Secret: cfg.protocolJWTSecret, Fleets: conversationFleets, Issuer: cfg.protocolJWTIssuer, Audience: cfg.protocolJWTAudience,
	})
	if err != nil {
		return nil, fmt.Errorf("configure conversation access: %w", err)
	}
	accountOptions := []accountapi.Option{accountapi.WithConversationAccess(conversationTokens)}
	if cfg.tokenSigner != nil {
		// The endpoint that gives a person or a tool a short-lived, scoped token for this API (ADR-MA-009).
		issuer, err := apiaccess.NewIssuer(accountService, cfg.tokenSigner, cfg.apiAccessOptions()...)
		if err != nil {
			return nil, fmt.Errorf("configure API tokens: %w", err)
		}
		accountOptions = append(accountOptions, accountapi.WithAPIAccess(issuer))
	}
	accountAPI, err := accountapi.New(accountService, logger, accountOptions...)
	if err != nil {
		return nil, fmt.Errorf("configure account Control API: %w", err)
	}
	var options []grpc.ServerOption
	if cfg.native.tlsEnabled() {
		creds, err := credentials.NewServerTLSFromFile(cfg.native.certFile, cfg.native.keyFile)
		if err != nil {
			return nil, fmt.Errorf("load native API TLS certificate: %w", err)
		}
		options = append(options, grpc.Creds(creds))
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.native.address)
	if err != nil {
		return nil, fmt.Errorf("listen for the native API: %w", err)
	}
	stop.listener("native gRPC listener", listener)
	authenticate := authenticator.AuthFunc()
	if cfg.tokenSigner != nil {
		// Membership as a claim: a token the control plane signed for this API, checked against its own published keys.
		var claimed []grpc.ServerOption
		authenticate, claimed = apiserver.Claimed(authenticate, apiaccess.NewVerifier(cfg.tokenSigner.JWKS, cfg.apiAccessOptions()...))
		options = append(options, claimed...)
	}
	if len(cfg.native.delegationKey) != 0 || len(cfg.native.delegationRing) != 0 {
		var verifier *delegation.Verifier
		var err error
		if len(cfg.native.delegationRing) != 0 {
			verifier, err = delegation.NewKeyRing(cfg.native.delegationRing)
		} else {
			verifier, err = delegation.NewVerifier(cfg.native.delegationKey)
		}
		if err != nil {
			return nil, fmt.Errorf("configure engine delegation: %w", err)
		}
		var delegated []grpc.ServerOption
		authenticate, delegated = apiserver.Delegated(authenticate, verifier)
		options = append(options, delegated...)
	}
	server := apiserver.New(authenticate, accountAPI, logger, options...)
	platform.Register(server)
	go func() {
		logger.Info("native API listening", "address", listener.Addr().String(), "tls", cfg.native.tlsEnabled())
		if err := server.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			logger.Error("native API stopped unexpectedly", "error", err)
		}
	}()
	return server, nil
}

// loadDelegationRing reads the engines this Control API trusts to act for people: each with a key id, its Ed25519 public key
// (base64) and the accounts it may act in. An unknown field is an error, so a setting that does nothing cannot be mistaken for
// one that does; a key registered for no account is refused rather than read as "all".
func loadDelegationRing(path string) ([]delegation.Key, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the file: %w", err)
	}
	var doc struct {
		Keys []struct {
			ID        string   `json:"id"`
			PublicKey string   `json:"public_key"`
			Accounts  []string `json:"accounts"`
		} `json:"keys"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("parse the file: %w", err)
	}
	keys := make([]delegation.Key, 0, len(doc.Keys))
	for _, k := range doc.Keys {
		raw, err := base64.StdEncoding.DecodeString(k.PublicKey)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("key %q is not a base64 Ed25519 public key (32 bytes)", k.ID)
		}
		keys = append(keys, delegation.Key{ID: k.ID, Public: ed25519.PublicKey(raw), Accounts: k.Accounts})
	}
	if _, err := delegation.NewKeyRing(keys); err != nil {
		return nil, err
	}
	return keys, nil
}
