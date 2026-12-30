// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func idFile(o Options) string { return filepath.Join(o.StateDir, "installation-id") }

func readID(t *testing.T, o Options) string {
	t.Helper()
	raw, err := os.ReadFile(idFile(o))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

func writeID(t *testing.T, o Options, content string) {
	t.Helper()
	if err := os.MkdirAll(o.StateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(idFile(o), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// olderCLI rewrites the state as a version before the installation id does: it keeps only the fields that it knows.
func olderCLI(t *testing.T, o Options) {
	t.Helper()
	editState(t, o, func(m map[string]any) {
		for _, k := range []string{"installation_id", "data_container", "keycloak_origin", "keycloak_container_id"} {
			delete(m, k)
		}
		if c, ok := m["control_container"].(map[string]any); ok {
			m["control_container"] = map[string]any{"container": c["container"], "volume": c["volume"]}
		}
	})
}

// everyCommand runs up, down, status (both forms) and doctor, and returns what each says; "" is success.
func everyCommand(t *testing.T, o Options) map[string]string {
	t.Helper()
	out := map[string]string{}
	add := func(name string, err error) {
		out[name] = ""
		if err != nil {
			out[name] = err.Error()
		}
	}
	add("up", upDocker(t, o))
	_, err := down(t, o, true)
	add("down", err)
	add("status", Status(t.Context(), o, &bytes.Buffer{}))
	_, err = ContainerState(t.Context(), o)
	add("status -o json", err)
	for _, r := range Doctor(t.Context(), o, DefaultProbes()) {
		if !r.OK {
			out["doctor"] += r.Detail
		}
	}
	return out
}

func TestTheInstallationIDHasAFileOfItsOwn(t *testing.T) {
	_, o := newStack(t)
	mustUp(t, o)
	if id := readID(t, o); id != installationID(t, o) || len(id) != 32 {
		t.Errorf("the file and the state hold the same id: %q %q", id, installationID(t, o))
	}
	assertOwnerOnly(t, idFile(o))
	// A state that has its id gets the file again.
	if err := os.Remove(idFile(o)); err != nil {
		t.Fatal(err)
	}
	mustUp(t, o)
	if readID(t, o) != installationID(t, o) {
		t.Error("the file is written again from the state")
	}
}

func TestADamagedOrMismatchedInstallationIDFileIsRefused(t *testing.T) {
	for name, content := range map[string]string{"empty": "", "damaged": "--rm", "two lines": otherInstallation + "\n" + otherInstallation, "mismatch": otherInstallation} {
		for _, older := range []bool{false, true} {
			if name == "mismatch" && older {
				continue // there is nothing to compare it with
			}
			t.Run(name+map[bool]string{true: " after an older version"}[older], func(t *testing.T) {
				f, o := newStack(t)
				mustUp(t, o)
				if older {
					olderCLI(t, o)
				}
				writeID(t, o, content)
				f.reset()
				before := rawState(t, o)
				for command, text := range everyCommand(t, o) {
					if !strings.Contains(text, "installation-id") {
						t.Errorf("%s must refuse and name the file: %q", command, text)
					}
				}
				wantNoWrites(t, f)
				if !jsonEqual(t, before, rawState(t, o)) {
					t.Error("the state must stay as it was")
				}
			})
		}
	}
}

// The first up wrote the id and stopped before the state: the next one goes on with that id.
func TestAnIDWithoutAStateIsUsedAgain(t *testing.T) {
	f, o := newStack(t)
	writeID(t, o, otherInstallation+"\n")
	mustUp(t, o)
	wantOwned(t, f, o)
	if installationID(t, o) != otherInstallation {
		t.Errorf("the id is used again: %q", installationID(t, o))
	}
}

func TestNothingIsLostWhenAnOlderVersionRewroteTheState(t *testing.T) {
	setup := func(t *testing.T) (*fakeDocker, Options, string) {
		t.Helper()
		f, o := newStack(t)
		mustUp(t, o)
		id := installationID(t, o)
		olderCLI(t, o)
		f.reset()
		return f, o, id
	}
	t.Run("up", func(t *testing.T) {
		f, o, id := setup(t)
		data, control := f.containers[o.ContainerName], f.containers[o.ControlContainerName]
		mustUp(t, o)
		wantOwned(t, f, o)
		if installationID(t, o) != id || f.containers[o.ContainerName] != data || f.containers[o.ControlContainerName] != control {
			t.Error("the same installation with the same containers")
		}
		mustDown(t, o, true)
		if len(f.containers) != 0 || len(f.volumes) != 0 {
			t.Errorf("all were created by this installation: %v %v", f.containers, f.volumes)
		}
	})
	t.Run("up with the volumes alone", func(t *testing.T) {
		f, o, _ := setup(t)
		clear(f.containers)
		mustUp(t, o)
		wantOwned(t, f, o)
		mustDown(t, o, true)
		if len(f.volumes) != 0 {
			t.Errorf("both volumes are ours: %v", f.volumes)
		}
	})
	t.Run("down", func(t *testing.T) {
		f, o, id := setup(t)
		mustDown(t, o, false)
		if len(f.containers) != 0 || len(f.volumes) != 2 {
			t.Errorf("down removes the containers: %v %v", f.containers, f.volumes)
		}
		if c, _ := recordOf(t, o, "data_container"); installationID(t, o) != id || c != o.ContainerName {
			t.Errorf("down saves the finished records: %v", rawState(t, o))
		}
		mustDown(t, o, true)
		if len(f.volumes) != 0 {
			t.Errorf("both volumes are ours: %v", f.volumes)
		}
	})
	t.Run("status and doctor", func(t *testing.T) {
		_, o, _ := setup(t)
		files := snapshotDir(t, o.StateDir)
		var out bytes.Buffer
		if err := Status(t.Context(), o, &out); err != nil {
			t.Fatal(err)
		}
		wantAll(t, out.String(), o.ContainerName+": running", o.ControlContainerName+": running", o.KeycloakContainerName+": running")
		if s, err := ContainerState(t.Context(), o); err != nil || s != "running" {
			t.Errorf("status -o json: %q %v", s, err)
		}
		for _, r := range Doctor(t.Context(), o, DefaultProbes()) {
			if r.Name == "docker resources" && !r.OK {
				t.Errorf("doctor: %s", r.Detail)
			}
		}
		if !maps.Equal(files, snapshotDir(t, o.StateDir)) {
			t.Error("status and doctor change no file")
		}
	})
	t.Run("a start with external databases does not end the recovery", func(t *testing.T) {
		f, o, _ := setup(t)
		external := o
		external.DatabaseURL, external.ControlDatabaseURL = "postgres://x@127.0.0.1:5999/robotelos", testControlDatabaseURL
		mustUp(t, external)
		if f.touched(o.ContainerName) || f.touched(o.ControlContainerName) {
			t.Errorf("no call for the databases: %v", f.calls)
		}
		mustDown(t, external, false)
		mustUp(t, o)
		wantOwned(t, f, o)
		mustDown(t, o, true)
		if len(f.volumes) != 0 {
			t.Errorf("both volumes are ours: %v", f.volumes)
		}
	})
	t.Run("without the control plane", func(t *testing.T) {
		f, o, _ := setup(t)
		alone := withoutControlPlane(o)
		alone.NoControlPlane, alone.ControlPostgresPort, alone.KeycloakPort = true, 0, 0
		mustUp(t, alone)
		mustDown(t, o, true)
		if len(f.containers) != 0 || len(f.volumes) != 0 {
			t.Errorf("all were created by this installation: %v %v", f.containers, f.volumes)
		}
	})
}

// The record of an adopted database cannot be restored: its volume has no label of ours, so the person says it once more.
func TestAnAdoptedDatabaseIsNotRestoredWithoutTheFlag(t *testing.T) {
	f, o := newStack(t)
	f.addContainer(o.ContainerName, "exited", o.VolumeName, "")
	mustUp(t, adopting(o))
	olderCLI(t, o)
	f.containers[o.ContainerName].port = "127.0.0.1:" + itoa(o.PostgresPort)
	f.reset()
	err := upDocker(t, o)
	wantNoWrites(t, f)
	wantErr(t, err, "--adopt-database")
	if installationID(t, o) != "" {
		t.Error("a refused up must not end the recovery")
	}
	mustUp(t, adopting(o))
	mustDown(t, o, true)
	if len(f.volumes) != 1 || f.volumes[o.VolumeName] == nil {
		t.Errorf("only the adopted volume stays: %v", f.volumes)
	}
}

// Whichever read fails during a recovery, nothing is taken for a resource of an earlier version, and the next command still knows what is
// ours: down --volumes deletes both volumes in the end.
func TestAFailureDuringTheRecoveryKeepsIt(t *testing.T) {
	broken := errors.New("dial tcp: lookup docker.example.test: no such host")
	for name, command := range map[string]func(t *testing.T, o Options) error{
		"up":   upDocker,
		"down": func(t *testing.T, o Options) error { t.Helper(); _, err := down(t, o, true); return err },
	} {
		t.Run(name, func(t *testing.T) {
			for step := 0; ; step++ {
				f, o := newStack(t)
				mustUp(t, o)
				olderCLI(t, o)
				f.reset()
				reads, failed := 0, false
				f.before = func(args []string) error {
					if args[0] == "ps" || slices.Contains(args, "inspect") {
						reads++
						if reads == step+1 && len(f.writes()) == 0 {
							failed = true
							return broken
						}
					}
					return nil
				}
				err := command(t, o)
				if !failed {
					if step < 5 {
						t.Fatalf("a recovery reads five resources: %d", step)
					}
					return
				}
				wantErr(t, err, broken.Error())
				wantNoWrites(t, f)
				if installationID(t, o) != "" {
					t.Fatalf("step %d: the state is finished without a clear answer: %v", step, rawState(t, o))
				}
				f.reset()
				mustDown(t, o, true)
				if len(f.containers) != 0 || len(f.volumes) != 0 {
					t.Fatalf("step %d: all are ours: %v %v", step, f.containers, f.volumes)
				}
			}
		})
	}
}

func TestTheRecoveryDoesNotTakeOverAnotherInstallation(t *testing.T) {
	f, o := newStack(t)
	mustUp(t, o)
	olderCLI(t, o)
	f.volumes[o.ControlVolumeName].label = otherInstallation
	f.reset()
	err := upDocker(t, o)
	wantNoWrites(t, f)
	wantErr(t, err, otherInstallation)
	_, err = down(t, o, true)
	wantNoWrites(t, f)
	wantErr(t, err, otherInstallation)
}

// legacyStack is an old stack whose databases are adopted and legacy, up once and then without its containers.
func legacyStack(t *testing.T) (*fakeDocker, Options) {
	t.Helper()
	f, o := newStack(t)
	oldStack(t, f, o)
	mustUp(t, adopting(o))
	for _, name := range []string{o.ContainerName, o.ControlContainerName} {
		f.containers[name].port = "127.0.0.1:" + itoa(map[string]int{o.ContainerName: o.PostgresPort, o.ControlContainerName: o.ControlPostgresPort}[name])
	}
	return f, o
}

// Without a label and without its container, a volume is known by its creation time only.
func TestAnUnlabelledVolumeThatWasReplacedIsRefused(t *testing.T) {
	t.Run("data", func(t *testing.T) {
		f, o := legacyStack(t)
		mustDown(t, o, false)
		f.addVolume(o.VolumeName, "")
		f.reset()
		err := upDocker(t, o)
		wantNoWrites(t, f)
		wantErr(t, err, o.VolumeName)
		wantErr(t, err, "--adopt-database")
		if strings.Contains(err.Error(), "--volumes") {
			t.Errorf("down --volumes keeps an adopted volume: %v", err)
		}
		_, err = down(t, o, true)
		wantNoWrites(t, f)
		wantErr(t, err, o.VolumeName)
		mustUp(t, adopting(o))
		mustUp(t, o)
	})
	t.Run("control", func(t *testing.T) {
		f, o := legacyStack(t)
		mustDown(t, o, false)
		f.addVolume(o.ControlVolumeName, "")
		f.reset()
		err := upDocker(t, o)
		wantNoWrites(t, f)
		created := f.volumes[o.ControlVolumeName].createdAt
		wantAll(t, err.Error(), o.ControlVolumeName, "volume_created_at", "control_container", created)
		if strings.Contains(err.Error(), "--adopt-database") {
			t.Errorf("there is no such way for the control database: %v", err)
		}
		// The way out of the message, without a deletion.
		editState(t, o, func(m map[string]any) { m["control_container"].(map[string]any)["volume_created_at"] = created })
		mustUp(t, o)
	})
}

// Docker reports the time of the volume's directory, which can change: while our container holds the volume, the new time is taken over.
func TestTheVolumeTimeFollowsWhileOurContainerHoldsIt(t *testing.T) {
	for _, command := range []string{"up", "down"} {
		t.Run(command, func(t *testing.T) {
			f, o := legacyStack(t)
			f.volumes[o.VolumeName].createdAt = "2026-05-05T05:05:05Z"
			f.volumes[o.ControlVolumeName].createdAt = "2026-05-05T05:05:06Z"
			if command == "up" {
				mustUp(t, o)
				clear(f.containers) // removed by hand: nothing but the state knows the time
			} else {
				mustDown(t, o, false)
			}
			mustUp(t, o)
			if f.volumes[o.VolumeName].label != "" {
				t.Error("the volume is the old one")
			}
		})
	}
}

func TestTheVolumeTimeIsComparedAsATime(t *testing.T) {
	f, o := legacyStack(t)
	f.volumes[o.VolumeName].createdAt = "2026-05-05T05:05:05Z"
	mustDown(t, o, false)
	f.volumes[o.VolumeName].createdAt = "2026-05-05T07:05:05+02:00"
	mustUp(t, o)
	mustDown(t, o, false)
	f.volumes[o.VolumeName].createdAt = ""
	f.reset()
	err := upDocker(t, o)
	wantNoWrites(t, f)
	wantErr(t, err, "creation time")
}

// A container of an earlier version is known by its name only, so it must at least run the image that dev up uses.
func TestAnUnlabelledContainerOfAnotherImageIsNotOurs(t *testing.T) {
	for _, which := range []string{"control", "Keycloak"} {
		t.Run(which, func(t *testing.T) {
			f, o := newStack(t)
			oldStack(t, f, o)
			name := map[string]string{"control": o.ControlContainerName, "Keycloak": o.KeycloakContainerName}[which]
			f.containers[name].image = "docker.example.test/postgres/keycloak-exporter:16-alpine"
			err := upDocker(t, adopting(o))
			wantNoWrites(t, f)
			wantErr(t, err, "keycloak-exporter")
			wantErr(t, err, name)
			_, err = down(t, o, true)
			wantNoWrites(t, f)
			wantErr(t, err, name)
		})
	}
	t.Run("another tag of the same image", func(t *testing.T) {
		f, o := newStack(t)
		oldStack(t, f, o)
		f.containers[o.ControlContainerName].image = "docker.io/library/postgres:15"
		mustUp(t, adopting(o))
	})
}

func TestTheRepositoryOfAnImage(t *testing.T) {
	for ref, want := range map[string]string{
		"postgres":           "postgres",
		"postgres:16-alpine": "postgres",
		"docker.io/library/postgres:16@sha256:abc": "postgres",
		"localhost:5000/postgres":                  "localhost:5000/postgres",
		"localhost:5000/postgres:16":               "localhost:5000/postgres",
		defaultKeycloakImage:                       "quay.io/keycloak/keycloak",
	} {
		if got := imageRepository(ref); got != want {
			t.Errorf("%s: %q, want %q", ref, got, want)
		}
	}
}

func TestARecordOfOtherNamesOffersNoDeletionOfAnAdoptedVolume(t *testing.T) {
	_, o := legacyStack(t)
	old := o.VolumeName
	o.ContainerName, o.VolumeName = "r297-new-name", "r297-new-volume"
	err := upDocker(t, o)
	wantErr(t, err, old)
	if strings.Contains(err.Error(), "--volumes") {
		t.Errorf("down --volumes keeps an adopted volume and its record: %v", err)
	}
}
