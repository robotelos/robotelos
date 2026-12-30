// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/robotelos/robotelos/cli/internal/cliconfig"
)

// CheckResult is the outcome of one preflight check.
type CheckResult struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Probes are the side effects the checks need. Tests replace them; DefaultProbes uses the real machine.
type Probes struct {
	DockerVersion func(ctx context.Context) (string, error)
	PortFree      func(addr string) error
	Writable      func(dir string) error
	Issuer        func(ctx context.Context, issuer string) error
	look          inspector // reads the containers and volumes
}

// DefaultProbes checks the real machine.
func DefaultProbes() Probes {
	return Probes{
		DockerVersion: func(ctx context.Context) (string, error) {
			return docker(ctx, "version", "--format", "{{.Server.Version}}")
		},
		PortFree: PortFree,
		Writable: dirWritable,
		Issuer:   fetchIssuer,
		look:     dockerInspector(),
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

	var found stackResources
	version, err := p.DockerVersion(ctx)
	if err != nil {
		add("docker", fmt.Errorf("the Docker daemon is not reachable: %w", err), "")
	} else {
		add("docker", nil, "server "+version)
		if o.usesDocker() {
			var problems []error
			found, problems = inspectRecorded(ctx, o, p.look)
			for _, err := range problems {
				add("docker resources", err, "")
			}
			if len(problems) == 0 {
				add("docker resources", nil, "no container or volume of another origin is in the way")
			}
		}
	}

	add("config file", checkConfigFile(o.ConfigPath), "readable")
	add("state directory", p.Writable(o.StateDir), "writable: "+o.StateDir)

	add("postgres port", checkPostgresPort(found.data, o.PostgresPort, p), fmt.Sprintf("127.0.0.1:%d is free", o.PostgresPort))
	add("gateway http port", p.PortFree(o.HTTPAddr), o.HTTPAddr+" is free")
	if o.GRPCAddr != "" && !strings.EqualFold(o.GRPCAddr, "off") {
		add("gateway grpc port", p.PortFree(o.GRPCAddr), o.GRPCAddr+" is free")
	}
	if !o.controlPlane() {
		return out
	}
	if o.DatabaseURL == "" && o.ControlDatabaseURL == "" {
		add("control postgres port", checkPostgresPort(found.control, o.ControlPostgresPort, p), fmt.Sprintf("127.0.0.1:%d is free", o.ControlPostgresPort))
	}
	add("control plane web port", p.PortFree(o.WebAddr), o.WebAddr+" is free")
	add("fleet grpc port", p.PortFree(o.FleetGRPCAddr), o.FleetGRPCAddr+" is free")
	if !off(o.ControlAPIAddr) {
		add("control api port", p.PortFree(o.ControlAPIAddr), o.ControlAPIAddr+" is free")
	}
	if o.builtinKeycloak() {
		var err error
		if version == "" {
			err = errNoDockerForKeycloak(errors.New("the Docker daemon is not reachable"))
		} else if found.keycloak == nil || found.keycloak.current == nil {
			err = p.PortFree(fmt.Sprintf("127.0.0.1:%d", o.KeycloakPort)) // a container of ours is removed and made again by up
		}
		add("identity provider", err, fmt.Sprintf("built-in Keycloak on 127.0.0.1:%d (container %s)", o.KeycloakPort, o.KeycloakContainerName))
		return out
	}
	probe := p.Issuer
	if probe == nil {
		probe = o.probeIssuer
	}
	add("identity provider", checkIssuer(ctx, o.IssuerURL, probe), o.IssuerURL+" answers with its discovery document")
	return out
}

// inspectRecorded is the check of dev up without its writes: the state is read, not made, and nothing is locked.
func inspectRecorded(ctx context.Context, o Options, look inspector) (stackResources, []error) {
	st, _, err := readState(o.StateDir)
	if err != nil {
		return stackResources{}, []error{err}
	}
	if err := recoverRecords(ctx, o, &st, look); err != nil {
		return stackResources{}, []error{err}
	}
	return inspectStack(ctx, o, st, look)
}

// checkPostgresPort accepts the port when our own running container publishes it: that is a restart.
func checkPostgresPort(found *pgResources, port int, p Probes) error {
	if found != nil && found.publishes == port {
		return nil
	}
	return p.PortFree(fmt.Sprintf("127.0.0.1:%d", port))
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
