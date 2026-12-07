// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"log/slog"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/dispatch"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/execution/hosts/substrate"
	"github.com/robotelos/robotelos/runtime/internal/domain/executions"
	"github.com/robotelos/robotelos/runtime/internal/persistence/postgres"
	"github.com/robotelos/robotelos/runtime/internal/platform/config"
	"github.com/robotelos/robotelos/runtime/internal/platform/httpserver"
)

// runDispatch is the dispatch role: it polls the durable dispatch outbox and runs assignments on the
// Substrate host. Without a database it serves liveness only.
func runDispatch(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if cfg.DatabaseURL == "" {
		logger.Info("database is not configured; serving liveness only")
		return httpserver.New("data-plane", cfg.HTTPAddress, logger).Run(ctx)
	}
	store, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	controlClient, err := substrate.Dial(substrate.DialConfig{
		Address:               cfg.Substrate.Address,
		ServerName:            cfg.Substrate.ServerName,
		CAFile:                cfg.Substrate.CAFile,
		ClientCredentialsFile: cfg.Substrate.ClientCredentialsFile,
		TokenFile:             cfg.Substrate.TokenFile,
	})
	if err != nil {
		return err
	}
	defer func() { _ = controlClient.Close() }()
	host, err := substrate.New(controlClient.Control, substrate.Config{
		Atespace:         cfg.Substrate.Atespace,
		TemplateAtespace: cfg.Substrate.TemplateAtespace,
		TemplateName:     cfg.Substrate.TemplateName,
		IngressAddress:   cfg.Substrate.IngressAddress,
		HarnessPort:      cfg.Substrate.HarnessPort,
	})
	if err != nil {
		return err
	}
	dialer, err := dispatch.NewTLSGRPCDialer(
		cfg.Substrate.CAFile,
		cfg.Substrate.IngressServerName,
		cfg.Substrate.IngressClientCredentialsFile,
	)
	if err != nil {
		return err
	}
	defer func() { _ = dialer.Close() }()
	worker, err := executions.New(store, dispatch.New(host, dialer.Dial), "local-development", logger)
	if err != nil {
		return err
	}
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	workerErrors := make(chan error, 1)
	go func() { workerErrors <- runOutboxWorker(workerCtx, worker, logger) }()
	httpErrors := make(chan error, 1)
	go func() { httpErrors <- httpserver.New("data-plane", cfg.HTTPAddress, logger).Run(workerCtx) }()
	select {
	case <-ctx.Done():
		return nil
	case err := <-workerErrors:
		cancel()
		return err
	case err := <-httpErrors:
		cancel()
		return err
	}
}

// dispatcher is what the polling loop needs of the dispatch service: one attempt to lease and dispatch
// an outbox record. It is a seam for the loop's test, not an abstraction of the service.
type dispatcher interface {
	DispatchOne(ctx context.Context) (bool, error)
}

// runOutboxWorker polls the outbox every 250 ms until ctx ends. A failed iteration is logged and the
// loop goes on: the next poll may succeed.
func runOutboxWorker(ctx context.Context, worker dispatcher, logger *slog.Logger) error {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := worker.DispatchOne(ctx); err != nil {
			logger.ErrorContext(ctx, "dispatch worker iteration failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
