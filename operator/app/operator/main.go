// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package operatorapp runs the AgentRuntimePool controller. It reconciles the shared
// Deployment, Service and autoscaler of each pool and writes pool status. It does not read or
// write the Robotelos control plane, and it never creates anything per agent.
package operatorapp

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"

	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/operator/api/v1alpha1"
	"github.com/robotelos/robotelos/operator/internal/controller"
)

// Execute runs the application and returns its exit status: 0 after a clean stop and for --help, 1 when the
// manager fails, 2 for a flag mistake or an invalid config.
func Execute() int {
	return execute(os.Args[1:], os.Stdout, os.Stderr)
}

// execute is Execute with its arguments and streams injected. The manager logs to stderr.
func execute(args []string, stdout, stderr io.Writer) int {
	cmd := newCommand(func(cfg config) error { return run(cfg, stderr) })
	// The manager stops on SIGINT and SIGTERM through ctrl.SetupSignalHandler in run, not through this context.
	return clikit.Run(context.Background(), cmd, args, stdout, stderr)
}

// run starts the manager with a validated config and returns when it stops.
func run(cfg config, logOut io.Writer) error {
	// Logged before the Kubernetes configuration is looked up, so a start that fails there still says which build it was.
	slog.New(slog.NewJSONHandler(logOut, nil)).Info("operator starting", version.Attrs()...)
	ctrl.SetLogger(zap.New())
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		return fmt.Errorf("register Kubernetes types: %w", err)
	}
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		return err
	}
	kubeConfig, err := ctrl.GetConfig()
	if err != nil {
		return fmt.Errorf("load Kubernetes config: %w", err)
	}
	mgr, err := ctrl.NewManager(kubeConfig, ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: cfg.metricsAddr},
		HealthProbeBindAddress: cfg.probeAddr,
		LeaderElection:         cfg.leaderElection,
		LeaderElectionID:       cfg.leaderID,
		Cache:                  cache.Options{DefaultNamespaces: map[string]cache.Config{cfg.namespace: {}}},
	})
	if err != nil {
		return fmt.Errorf("create manager: %w", err)
	}
	if err := (&controller.Reconciler{Client: mgr.GetClient(), Scheme: mgr.GetScheme()}).SetupWithManager(mgr); err != nil {
		return fmt.Errorf("set up controller: %w", err)
	}
	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		return fmt.Errorf("register health check: %w", err)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		return fmt.Errorf("register readiness check: %w", err)
	}
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		return fmt.Errorf("start operator manager: %w", err)
	}
	return nil
}
