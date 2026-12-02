// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

// fakeProbes answers every check as healthy unless a test overrides a field.
func fakeProbes() Probes {
	return Probes{
		DockerVersion:   func(context.Context) (string, error) { return "27.0.1", nil },
		PortFree:        func(string) error { return nil },
		ContainerStatus: func(context.Context, string) (string, error) { return "", nil },
		ContainerPort:   func(context.Context, string) (int, error) { return 0, nil },
		Writable:        func(string) error { return nil },
	}
}

func resultByName(t *testing.T, results []CheckResult, name string) CheckResult {
	t.Helper()
	for _, r := range results {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no check named %q in %+v", name, results)
	return CheckResult{}
}

func TestDoctorPassesWhenEverythingIsReady(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev")}.withDefaults()
	results := Doctor(context.Background(), o, fakeProbes())
	for _, r := range results {
		if !r.OK {
			t.Fatalf("check %s failed on a healthy machine: %s", r.Name, r.Detail)
		}
	}
	if len(results) < 5 {
		t.Fatalf("expected a check per requirement, got %d", len(results))
	}
}

func TestDoctorReportsEveryFailureAtOnce(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev")}.withDefaults()
	p := fakeProbes()
	p.DockerVersion = func(context.Context) (string, error) { return "", errors.New("daemon not running") }
	p.PortFree = func(addr string) error {
		if strings.HasSuffix(addr, ":8787") {
			return errors.New("address already in use")
		}
		return nil
	}
	results := Doctor(context.Background(), o, p)

	if r := resultByName(t, results, "docker"); r.OK || !strings.Contains(r.Detail, "daemon not running") {
		t.Fatalf("docker: %+v", r)
	}
	if r := resultByName(t, results, "gateway http port"); r.OK || !strings.Contains(r.Detail, "already in use") {
		t.Fatalf("http port: %+v", r)
	}
	if r := resultByName(t, results, "gateway grpc port"); !r.OK {
		t.Fatalf("grpc port is free and must pass: %+v", r)
	}
}

func TestDoctorAcceptsPostgresPortPublishedByOurOwnContainer(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev")}.withDefaults()
	p := fakeProbes()
	// The port is busy because our own container runs there: that is a restart, not a conflict.
	p.PortFree = func(addr string) error {
		if strings.HasSuffix(addr, ":5433") {
			return errors.New("address already in use")
		}
		return nil
	}
	p.ContainerStatus = func(context.Context, string) (string, error) { return "running", nil }
	p.ContainerPort = func(context.Context, string) (int, error) { return 5433, nil }
	r := resultByName(t, Doctor(context.Background(), o, p), "postgres port")
	if !r.OK {
		t.Fatalf("our running container must not fail the port check: %+v", r)
	}
}

func TestDoctorRejectsPostgresPortUsedByAnotherProcess(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev")}.withDefaults()
	p := fakeProbes()
	p.PortFree = func(addr string) error {
		if strings.HasSuffix(addr, ":5433") {
			return errors.New("address already in use")
		}
		return nil
	}
	r := resultByName(t, Doctor(context.Background(), o, p), "postgres port")
	if r.OK {
		t.Fatalf("a foreign process on the port must fail: %+v", r)
	}
}

func TestDoctorFailsOnAConfigFileThatDoesNotParse(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	if err := writeSecret(cfg, []byte("contexts: [this is: not yaml")); err != nil {
		t.Fatal(err)
	}
	o := Options{ConfigPath: cfg, StateDir: filepath.Join(dir, "dev")}.withDefaults()
	r := resultByName(t, Doctor(context.Background(), o, fakeProbes()), "config file")
	if r.OK {
		t.Fatalf("a broken config file must fail the check: %+v", r)
	}
}

func TestDoctorSkipsGRPCWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), GRPCAddr: "off"}.withDefaults()
	for _, r := range Doctor(context.Background(), o, fakeProbes()) {
		if r.Name == "gateway grpc port" {
			t.Fatalf("gRPC is off, so there is nothing to check: %+v", r)
		}
	}
}

func TestDoctorReportsAnUnwritableStateDirectory(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev")}.withDefaults()
	p := fakeProbes()
	p.Writable = func(string) error { return errors.New("permission denied") }
	r := resultByName(t, Doctor(context.Background(), o, p), "state directory")
	if r.OK {
		t.Fatalf("an unwritable state directory must fail: %+v", r)
	}
}

// The real probes must be usable on a machine without Docker: they report, they do not panic.
func TestRealPortProbeDetectsABusyPort(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("cannot open a loopback port here:", err)
	}
	defer func() { _ = ln.Close() }()
	if err := PortFree(ln.Addr().String()); err == nil {
		t.Fatal("a port that is listening must not be reported free")
	}
}

func TestPreflightNamesEveryFailedCheck(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev")}.withDefaults()
	p := fakeProbes()
	p.DockerVersion = func(context.Context) (string, error) { return "", errors.New("daemon not running") }
	p.PortFree = func(_ string) error { return errors.New("in use") }
	err := preflight(context.Background(), o, p)
	if err == nil {
		t.Fatal("preflight must refuse to start when checks fail")
	}
	for _, want := range []string{"docker", "gateway http port", "postgres port"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the error must name %q: %v", want, err)
		}
	}
}

func TestPreflightPassesOnAHealthyMachine(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev")}.withDefaults()
	if err := preflight(context.Background(), o, fakeProbes()); err != nil {
		t.Fatal(err)
	}
}
