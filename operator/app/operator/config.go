// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package operatorapp

import (
	"errors"
	"fmt"
	"net"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
)

// config is everything the operator needs, validated before the manager starts.
type config struct {
	namespace      string
	metricsAddr    string
	probeAddr      string
	leaderElection bool
	leaderID       string
}

// newCommand builds the operator command. It reads the flags, validates them and hands the config to start, which
// runs the manager. A flag mistake or an invalid config is a usage mistake (exit 2); an error of start exits 1.
func newCommand(start func(config) error) *cobra.Command {
	var c config
	cmd := clikit.New("robotelos-operator --namespace NAMESPACE [flags]", "Reconcile the AgentRuntimePools of one namespace")
	cmd.Long = `Run the AgentRuntimePool controller for one namespace.

It reconciles the shared Deployment, Service and autoscaler of each pool and writes pool status. It reads the
Kubernetes configuration of its pod, or KUBECONFIG outside a cluster.`
	cmd.Example = "  robotelos-operator --namespace=robotelos --leader-elect=true"
	fs := cmd.Flags()
	fs.StringVar(&c.namespace, "namespace", "", "the namespace whose pools this operator manages (required)")
	fs.StringVar(&c.metricsAddr, "metrics-bind-address", ":8080", "address of the metrics endpoint, or 0 to disable")
	fs.StringVar(&c.probeAddr, "health-probe-bind-address", ":8081", "address of /healthz and /readyz")
	fs.BoolVar(&c.leaderElection, "leader-elect", true, "elect a leader so that only one replica reconciles")
	fs.StringVar(&c.leaderID, "leader-election-id", "runtime-operator.runtime.robotelos.io", "name of the leader election lease")
	cmd.Args = clikit.NoArgs
	cmd.RunE = func(*cobra.Command, []string) error {
		if err := c.validate(); err != nil {
			return clikit.Usage(err)
		}
		return start(c)
	}
	return cmd
}

// validate checks the config. Every problem is reported at once.
func (c config) validate() error {
	var errs []error
	if c.namespace == "" {
		errs = append(errs, errors.New("--namespace is required: the operator is scoped to one namespace"))
	}
	for name, addr := range map[string]string{"--metrics-bind-address": c.metricsAddr, "--health-probe-bind-address": c.probeAddr} {
		if addr == "0" || addr == "" && name == "--metrics-bind-address" {
			continue
		}
		if _, _, err := net.SplitHostPort(addr); err != nil {
			errs = append(errs, fmt.Errorf("%s %q is not host:port: %w", name, addr, err))
		}
	}
	if c.leaderElection && c.leaderID == "" {
		errs = append(errs, errors.New("--leader-election-id must not be empty when leader election is on"))
	}
	return errors.Join(errs...)
}
