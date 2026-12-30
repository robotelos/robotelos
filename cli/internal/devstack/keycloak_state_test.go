// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
)

// startKeycloakRecordingState runs prepareResources (both databases external: Keycloak alone) against the fake Docker and returns the state file as it was when the container was
// created.
func startKeycloakRecordingState(t *testing.T, f *fakeDocker, o Options) State {
	t.Helper()
	st, err := LoadOrCreateState(o.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	var atCreate State
	created := false
	docker = func(ctx context.Context, args ...string) (string, error) {
		if args[0] == "create" {
			atCreate, created = readStateFile(t, o), true
		}
		return f.run(ctx, args...)
	}
	if _, _, err := prepareResources(t.Context(), o, &st, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("no container was created")
	}
	return atCreate
}

// A new start records the published port before the container exists, and status prints that port, not the one it was given.
func TestTheKeycloakPortIsRecordedBeforeCreateAndStatusPrintsIt(t *testing.T) {
	f := installFakeDocker(t)
	o := keycloakOptions(t, t.TempDir()).withDefaults()
	atCreate := startKeycloakRecordingState(t, f, o)
	if atCreate.KeycloakContainer != o.KeycloakContainerName || atCreate.KeycloakPort != o.KeycloakPort {
		t.Fatalf("at create the state must hold the container and port %d: %+v", o.KeycloakPort, atCreate.KeycloakPort)
	}

	// status from a second terminal without --keycloak-port: the options carry the default, the state the port in use.
	other := o
	other.KeycloakPort = defaultKeycloakPort
	var out bytes.Buffer
	if err := Status(t.Context(), other, &out); err != nil {
		t.Fatal(err)
	}
	want := "(http://127.0.0.1:" + itoa(o.KeycloakPort) + "/realms/robotelos)"
	if !strings.Contains(out.String(), want) || strings.Contains(out.String(), ":"+itoa(defaultKeycloakPort)+"/") {
		t.Fatalf("status must print the recorded port %s:\n%s", want, out.String())
	}
}

// A second start on another port saves the new port before it creates the container again.
func TestAChangedKeycloakPortIsSaved(t *testing.T) {
	f := installFakeDocker(t)
	o := keycloakOptions(t, t.TempDir()).withDefaults()
	writeState(t, o, func(s *State) {
		s.KeycloakContainer, s.KeycloakFrom, s.KeycloakPort = o.KeycloakContainerName, provenanceCreated, 1111
	})
	f.addContainer(o.KeycloakContainerName, "running", "", readStateFile(t, o).InstallationID)
	atCreate := startKeycloakRecordingState(t, f, o)
	if atCreate.KeycloakPort != o.KeycloakPort {
		t.Fatalf("at create the state must hold the new port %d, got %d", o.KeycloakPort, atCreate.KeycloakPort)
	}
	if got := readStateFile(t, o).KeycloakPort; got != o.KeycloakPort {
		t.Fatalf("the saved port: %d", got)
	}
}

// A state file written before the port was recorded still reads; status then names the container but prints no URL.
func TestAnOldStateWithoutTheKeycloakPortPrintsNoURL(t *testing.T) {
	f := installFakeDocker(t)
	o := keycloakOptions(t, t.TempDir()).withDefaults()
	writeState(t, o, func(s *State) { s.KeycloakContainer, s.KeycloakFrom = o.KeycloakContainerName, provenanceLegacy })
	raw, err := os.ReadFile(statePath(o.StateDir))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("keycloak_port")) {
		t.Fatalf("an old state has no keycloak_port field:\n%s", raw)
	}
	f.addContainer(o.KeycloakContainerName, "running", "", "")
	var out bytes.Buffer
	if err := Status(t.Context(), o, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Keycloak container "+o.KeycloakContainerName+": running") || strings.Contains(out.String(), "/realms/") {
		t.Fatalf("status must name the container and print no URL:\n%s", out.String())
	}
}

func TestARecordedKeycloakPortMustBeAPort(t *testing.T) {
	o := keycloakOptions(t, t.TempDir()).withDefaults()
	writeState(t, o, func(s *State) { s.KeycloakPort = 70000 })
	if _, _, err := readState(o.StateDir); err == nil || !strings.Contains(err.Error(), "keycloak_port") {
		t.Fatalf("a recorded port out of range must be refused: %v", err)
	}
}

// down says it removed the Keycloak container only when there was one to remove.
func TestDownReportsOnlyAKeycloakContainerItRemoved(t *testing.T) {
	for _, tc := range []struct {
		name   string
		exists bool
		want   string
		absent string
	}{
		{"exists", true, "removed container %s", "does not exist"},
		{"gone", false, "container %s does not exist", "removed container"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installFakeDocker(t)
			o := keycloakOptions(t, t.TempDir())
			o.DatabaseURL = "postgres://x@127.0.0.1:5999/robotelos" // external: Down touches only Keycloak
			writeState(t, o.withDefaults(), func(s *State) { s.KeycloakContainer, s.KeycloakFrom = o.KeycloakContainerName, provenanceLegacy })
			if tc.exists {
				f.addContainer(o.KeycloakContainerName, "running", "", "")
			}
			var out bytes.Buffer
			if err := Down(t.Context(), o, false, &out); err != nil {
				t.Fatal(err)
			}
			want := strings.ReplaceAll(tc.want, "%s", o.KeycloakContainerName)
			if !strings.Contains(out.String(), want) || strings.Contains(out.String(), strings.ReplaceAll(tc.absent, "%s", o.KeycloakContainerName)) {
				t.Fatalf("down output must say %q:\n%s", want, out.String())
			}
			if readStateFile(t, o.withDefaults()).KeycloakContainer != "" {
				t.Fatal("the record must be cleared")
			}
		})
	}
}
