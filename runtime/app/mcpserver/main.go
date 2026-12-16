// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcpserver serves the Control API to MCP clients over streamable HTTP.
// It holds no database access: each tool call forwards the caller's own
// OAuth2 access token to the native gRPC API.
//
// Exit status (ADR 0045): 0 when a signal stopped the server; 2 for a configuration error, found before anything
// listens; 1 for a failure after that, such as an unreachable OIDC issuer, the TLS files or the listener.
package mcpserver

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/client/apiclient"
	"github.com/robotelos/robotelos/internal/platform/oidcverify"
	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/internal/mcpapi"
)

// Execute runs the application and returns its exit status.
func Execute() int {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return exitStatus(logger, run(ctx, logger))
}

// configError is a configuration problem found before the server started its work. The server exits with 2 for
// it and with 1 for a failure after that (ADR 0045).
type configError struct{ err error }

func (e *configError) Error() string { return e.err.Error() }
func (e *configError) Unwrap() error { return e.err }

// exitStatus maps what run returned to the exit status and logs a failure once.
func exitStatus(logger *slog.Logger, err error) int {
	if err == nil {
		return 0
	}
	logger.Error("MCP server stopped", "error", err)
	if _, ok := errors.AsType[*configError](err); ok {
		return 2
	}
	return 1
}

func run(ctx context.Context, logger *slog.Logger) error {
	logger.Info("MCP server starting", version.Attrs()...)
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return &configError{err}
	}
	verifier, err := oidcverify.NewVerifier(ctx, oidcverify.Config{Issuer: cfg.issuer, Audience: cfg.audience})
	if err != nil {
		return fmt.Errorf("configure token verification: %w", err)
	}
	transport := grpc.WithTransportCredentials(insecure.NewCredentials())
	if cfg.apiTLS {
		creds, err := credentials.NewClientTLSFromFile(cfg.apiCAFile, "")
		if cfg.apiCAFile == "" {
			creds = credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})
			err = nil
		}
		if err != nil {
			return fmt.Errorf("load Control API CA certificate: %w", err)
		}
		transport = grpc.WithTransportCredentials(creds)
	}
	// The server calls the Control API as its caller. For the methods that have a scope it uses a short-lived token of that one
	// scope, asked for with the caller's own token, not the caller's whole identity token (ADR-MA-009). The cache is keyed by the
	// caller, so one person's token is never used for another.
	scoped := apiclient.New(nil, apiclient.IdentityFromMetadata)
	conn, err := grpc.NewClient(cfg.apiAddress, transport, grpc.WithChainUnaryInterceptor(scoped.UnaryInterceptor()))
	if err != nil {
		return fmt.Errorf("configure Control API client: %w", err)
	}
	defer func() { _ = conn.Close() }()
	scoped.SetIssuer(controlplanev1.NewAccountsClient(conn))

	handler, err := mcpapi.NewHandler(mcpapi.Config{
		Client: controlplanev1.NewAccountsClient(conn), Models: controlplanev1.NewModelsClient(conn), Prompts: controlplanev1.NewPromptsClient(conn), Skills: controlplanev1.NewSkillsClient(conn), McpServers: controlplanev1.NewMcpServersClient(conn), Agents: controlplanev1.NewAgentsClient(conn), Personas: controlplanev1.NewPersonasClient(conn), MockUsers: controlplanev1.NewMockUsersClient(conn), Channels: controlplanev1.NewChannelsClient(conn), Voices: controlplanev1.NewVoiceCatalogClient(conn), Rollouts: controlplanev1.NewAgentRolloutsClient(conn), Usage: controlplanev1.NewUsageClient(conn), UsageAdmin: controlplanev1.NewUsageAdminClient(conn), Plans: controlplanev1.NewPlanAdminClient(conn), Billing: controlplanev1.NewBillingClient(conn), Secrets: controlplanev1.NewSecretsClient(conn), Verifier: verifier,
		PublicURL: cfg.publicURL, AuthorizationServer: cfg.issuer, Logger: logger,
	})
	if err != nil {
		return fmt.Errorf("configure MCP endpoint: %w", err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", handler)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	server := &http.Server{Addr: cfg.listenAddress, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	serveErr := make(chan error, 1)
	go func() {
		logger.Info("MCP server listening", "address", cfg.listenAddress, "endpoint", cfg.publicURL+"/mcp", "tls", cfg.listenTLS())
		if cfg.listenTLS() {
			serveErr <- server.ListenAndServeTLS(cfg.certFile, cfg.keyFile)
			return
		}
		serveErr <- server.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown MCP server: %w", err)
		}
		return nil
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve MCP endpoint: %w", err)
	}
}
