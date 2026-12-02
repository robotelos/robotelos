// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
)

// CheckResult is the outcome of one preflight check.
type CheckResult struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Probes are the side effects the checks need. Tests replace them; DefaultProbes uses the real machine.
type Probes struct {
	DockerVersion   func(ctx context.Context) (string, error)
	PortFree        func(addr string) error
	ContainerStatus func(ctx context.Context, name string) (string, error)
	ContainerPort   func(ctx context.Context, name string) (int, error)
	Writable        func(dir string) error
}

// DefaultProbes checks the real machine.
func DefaultProbes() Probes {
	return Probes{
		DockerVersion: func(ctx context.Context) (string, error) {
			return docker(ctx, "version", "--format", "{{.Server.Version}}")
		},
		PortFree:        PortFree,
		ContainerStatus: containerStatus,
		ContainerPort:   publishedPort,
		Writable:        dirWritable,
	}
}

// Doctor runs every preflight check and reports all results, so the user fixes everything in one pass.
// It never stops at the first failure.
func Doctor(ctx context.Context, o Options, p Probes) []CheckResult {
	o = o.withDefaults()
	var out []CheckResult
	add := func(name string, err error, okDetail string) {
		if err != nil {
			out = append(out, CheckResult{Name: name, OK: false, Detail: err.Error()})
			return
		}
		out = append(out, CheckResult{Name: name, OK: true, Detail: okDetail})
	}

	version, err := p.DockerVersion(ctx)
	if err != nil {
		add("docker", fmt.Errorf("the Docker daemon is not reachable: %w", err), "")
	} else {
		add("docker", nil, "server "+version)
	}

	add("config file", checkConfigFile(o.ConfigPath), "readable")
	add("state directory", p.Writable(o.StateDir), "writable: "+o.StateDir)

	add("postgres port", checkPostgresPort(ctx, o, p), fmt.Sprintf("127.0.0.1:%d is free", o.PostgresPort))
	add("gateway http port", p.PortFree(o.HTTPAddr), o.HTTPAddr+" is free")
	if o.GRPCAddr != "" && !strings.EqualFold(o.GRPCAddr, "off") {
		add("gateway grpc port", p.PortFree(o.GRPCAddr), o.GRPCAddr+" is free")
	}
	return out
}

// checkPostgresPort accepts the port when our own running container publishes it: that is a restart.
func checkPostgresPort(ctx context.Context, o Options, p Probes) error {
	status, err := p.ContainerStatus(ctx, o.ContainerName)
	if err == nil && status == "running" {
		if port, err := p.ContainerPort(ctx, o.ContainerName); err == nil && port == o.PostgresPort {
			return nil
		}
	}
	return p.PortFree(fmt.Sprintf("127.0.0.1:%d", o.PostgresPort))
}

// checkConfigFile fails only when the file exists and cannot be read or parsed; a missing file is fine.
func checkConfigFile(path string) error {
	_, err := cliconfig.Load(path)
	return err
}

// PortFree reports nil when nothing listens on addr. It binds and releases the port, which is
// as close as a preflight check can get without racing another process.
func PortFree(addr string) error {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return fmt.Errorf("%s is in use or not available: %w", addr, err)
	}
	return ln.Close()
}

// dirWritable creates the directory if needed and proves that a file can be written in it.
func dirWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".doctor-*")
	if err != nil {
		return fmt.Errorf("create a file in %s: %w", dir, err)
	}
	name := f.Name()
	_ = f.Close()
	if err := os.Remove(filepath.Clean(name)); err != nil {
		return fmt.Errorf("remove %s: %w", name, err)
	}
	return nil
}

// preflight returns an error that lists every failed check, or nil when all pass.
func preflight(ctx context.Context, o Options, p Probes) error {
	var failed []string
	for _, r := range Doctor(ctx, o, p) {
		if !r.OK {
			failed = append(failed, fmt.Sprintf("%s: %s", r.Name, r.Detail))
		}
	}
	if len(failed) == 0 {
		return nil
	}
	return fmt.Errorf("preflight failed; fix these and run again:\n  %s", strings.Join(failed, "\n  "))
}
