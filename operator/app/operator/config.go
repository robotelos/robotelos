// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package operatorapp

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
)

// config is everything the operator needs, validated before the manager starts.
type config struct {
	namespace      string
	metricsAddr    string
	probeAddr      string
	leaderElection bool
	leaderID       string
}

// parseConfig reads and validates the command line. Every problem is reported at once.
func parseConfig(args []string, output io.Writer) (config, error) {
	var c config
	fs := flag.NewFlagSet("runtime-operator", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.StringVar(&c.namespace, "namespace", "", "the namespace whose pools this operator manages (required)")
	fs.StringVar(&c.metricsAddr, "metrics-bind-address", ":8080", "address of the metrics endpoint, or 0 to disable")
	fs.StringVar(&c.probeAddr, "health-probe-bind-address", ":8081", "address of /healthz and /readyz")
	fs.BoolVar(&c.leaderElection, "leader-elect", true, "elect a leader so that only one replica reconciles")
	fs.StringVar(&c.leaderID, "leader-election-id", "runtime-operator.runtime.robotelos.io", "name of the leader election lease")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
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
	if len(errs) > 0 {
		return config{}, errors.Join(errs...)
	}
	return c, nil
}
