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
// (containers gone, volumes kept) and down --volumes (volumes gone), and checks the ownership rules on what Docker really answers: the
// labels, ids and mounts, a foreign volume that is refused, and an adopted one that survives down --volumes. It uses random names and free
// ports of its own and removes only what it created, also on failure.
func TestTheDefaultContainerPathWithRealDocker(t *testing.T) {
	if os.Getenv(dockerSwitch) != "1" {
		t.Skipf("opt-in: set %s=1 to run up and down against real Docker", dockerSwitch)
	}
	// Asked for by the switch, the test must run: a skip here would let a CI job pass without it.
	if err := exec.CommandContext(t.Context(), "docker", "version", "--format", "{{.Server.Version}}").Run(); err != nil {
		t.Fatalf("%s=1 asks for real Docker, which is not available: %v", dockerSwitch, err)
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
	upAndStop := func(o Options) {
		t.Helper()
		_ = os.Remove(record)
		r := startUp(t, o)
		waitStack(t, record)
		r.cancel()
		if err := r.wait(t); err != nil {
			t.Fatal(err)
		}
	}
	wantContainers := func(exist bool) {
		t.Helper()
		for _, n := range names {
			if c, err := inspectContainer(t.Context(), n); err != nil || (c != nil) != exist {
				t.Fatalf("container %s: %+v %v, want it to exist: %v", n, c, err, exist)
			}
		}
	}
	wantVolume := func(name string, exist bool) {
		t.Helper()
		if v, err := inspectVolume(t.Context(), name); err != nil || (v != nil) != exist {
			t.Fatalf("volume %s: %+v %v, want it to exist: %v", name, v, err, exist)
		}
	}

	// A foreign volume of the data name is refused, and nothing is created.
	if _, err := runDocker(t.Context(), "volume", "create", o.VolumeName); err != nil {
		t.Fatal(err)
	}
	wantErr(t, upOnce(t, o), o.VolumeName)
	wantContainers(false)
	wantVolume(o.ControlVolumeName, false)

	// Adopted, it is used, and down --volumes keeps it but deletes the control volume, which up created.
	adopting := o
	adopting.AdoptDatabase = true
	upAndStop(adopting)
	id := readStateFile(t, o).InstallationID
	for i, n := range names {
		c, err := inspectContainer(t.Context(), n)
		if err != nil || c == nil || c.Status != "running" || c.Labels[installationLabel] != id || !c.holdsVolume(volumes[i]) {
			t.Fatalf("container %s: %+v %v", n, c, err)
		}
	}
	down := o
	down.IssuerURL, down.OIDCClientSecret, down.ControlContainerName, down.ControlVolumeName = "", "", "", "" // a second terminal
	if err := Down(t.Context(), down, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	wantContainers(false)
	wantVolume(o.VolumeName, true)
	wantVolume(o.ControlVolumeName, false)

	// Without the adopted volume everything is created: down keeps the volumes, down --volumes deletes them.
	if _, err := runDocker(t.Context(), "volume", "rm", o.VolumeName); err != nil {
		t.Fatal(err)
	}
	upAndStop(o)
	wantContainers(true)
	if err := Down(t.Context(), down, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	wantContainers(false)
	for _, v := range volumes {
		wantVolume(v, true)
	}
	if err := Down(t.Context(), down, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, v := range volumes {
		wantVolume(v, false)
	}
	if st := readStateFile(t, o); !st.DataContainer.zero() || !st.ControlContainer.zero() {
		t.Fatalf("down --volumes clears the records: %+v %+v", st.DataContainer, st.ControlContainer)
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
