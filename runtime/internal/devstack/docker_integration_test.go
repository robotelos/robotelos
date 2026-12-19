// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package devstack

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// dockerSwitch opts in to the Docker test: make check and CI run the integration tag on every gate.
const dockerSwitch = "ROBOTELOS_DEVSTACK_DOCKER"

// TestTheDefaultContainerPathWithRealDocker runs up with the fake children against real Docker for both database containers, then down
// (containers gone, volumes kept) and down --volumes (volumes gone). It uses random names and free ports of its own and removes only
// what it created, also on failure.
func TestTheDefaultContainerPathWithRealDocker(t *testing.T) {
	if os.Getenv(dockerSwitch) != "1" {
		t.Skipf("opt-in: set %s=1 to run up and down against real Docker", dockerSwitch)
	}
	if err := exec.CommandContext(t.Context(), "docker", "version", "--format", "{{.Server.Version}}").Run(); err != nil {
		t.Skipf("Docker is not available: %v", err)
	}
	realDocker(t)
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := containerOptions(t, dir)
	o.waitDatabase = waitForTCP // the real wait: the containers must accept connections
	names := []string{o.ContainerName, o.ControlContainerName}
	volumes := []string{o.VolumeName, o.ControlVolumeName}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for _, n := range names {
			_, _ = runDocker(ctx, "rm", "-f", n)
		}
		for _, v := range volumes {
			_, _ = runDocker(ctx, "volume", "rm", "-f", v)
		}
	})

	r := startUp(t, o)
	waitStack(t, record)
	for _, n := range names {
		if s, err := containerStatus(t.Context(), n); err != nil || s != "running" {
			t.Fatalf("container %s: %q %v", n, s, err)
		}
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}

	down := o
	down.IssuerURL, down.OIDCClientSecret, down.ControlContainerName, down.ControlVolumeName = "", "", "", "" // a second terminal
	if err := Down(t.Context(), down, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if s, err := containerStatus(t.Context(), n); err != nil || s != "" {
			t.Fatalf("down must remove %s: %q %v", n, s, err)
		}
	}
	for _, v := range volumes {
		if ok, err := volumeExists(t.Context(), v); err != nil || !ok {
			t.Fatalf("down must keep the volume %s: %v %v", v, ok, err)
		}
	}
	if err := Down(t.Context(), down, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, v := range volumes {
		if ok, err := volumeExists(t.Context(), v); err != nil || ok {
			t.Fatalf("down --volumes must remove %s: %v %v", v, ok, err)
		}
	}
	if st := readStateFile(t, o); !st.ControlContainer.zero() {
		t.Fatalf("down --volumes clears the record: %+v", st.ControlContainer)
	}
	for _, l := range recorded(t, record) {
		if strings.Contains(l, controlOwnerPassword) {
			t.Fatal("a command line holds a password")
		}
	}
}

// realDocker installs the real Docker for this test; TestMain puts a refusing one in place for all others.
func realDocker(t *testing.T) {
	t.Helper()
	prevD, prevI := docker, dockerInput
	docker, dockerInput = runDocker, runDockerInput
	t.Cleanup(func() { docker, dockerInput = prevD, prevI })
}
