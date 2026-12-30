// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// Two PostgreSQL servers on one data directory destroy it, and Docker does not prevent them. So up starts nothing on a volume that
// another container mounts, wherever it mounts it and whether it runs or not.

const otherContainer = "r297-other-container"

// adopting returns o with --adopt-database.
func adopting(o Options) Options {
	o.AdoptDatabase = true
	return o
}

func stopDatabases(f *fakeDocker, o Options) {
	f.containers[o.ContainerName].status, f.containers[o.ControlContainerName].status = "exited", "exited"
}

func TestUpRefusesAVolumeThatAnotherContainerMounts(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, f *fakeDocker, o Options) Options{
		"recorded data volume": func(t *testing.T, f *fakeDocker, o Options) Options {
			t.Helper()
			mustUp(t, o)
			stopDatabases(f, o)
			f.addContainer(otherContainer, "running", o.VolumeName, "")
			return o
		},
		"recorded control volume, mounted elsewhere": func(t *testing.T, f *fakeDocker, o Options) Options {
			t.Helper()
			mustUp(t, o)
			stopDatabases(f, o)
			f.addContainer(otherContainer, "running", "", "").also = o.ControlVolumeName
			return o
		},
		"recorded volume without its container, the other one is stopped": func(t *testing.T, f *fakeDocker, o Options) Options {
			t.Helper()
			mustUp(t, o)
			mustDown(t, o, false)
			f.addContainer(otherContainer, "exited", o.VolumeName, installationID(t, o))
			return o
		},
		"adopted volume": func(_ *testing.T, f *fakeDocker, o Options) Options {
			f.addContainer(otherContainer, "running", o.VolumeName, "")
			return adopting(o)
		},
		"adopted container and volume": func(_ *testing.T, f *fakeDocker, o Options) Options {
			f.addContainer(o.ContainerName, "exited", o.VolumeName, "")
			f.addContainer(otherContainer, "running", "", "").also = o.VolumeName
			return adopting(o)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, o := newStack(t)
			o = prepare(t, f, o)
			f.reset()
			before := rawState(t, o)
			err := upDocker(t, o)
			wantNoWrites(t, f)
			wantErr(t, err, otherContainer)
			if strings.Contains(err.Error(), "--volumes") {
				t.Errorf("deleting the data is no way out here: %v", err)
			}
			if !jsonEqual(t, before, rawState(t, o)) {
				t.Error("the state must stay as it was")
			}
			delete(f.containers, otherContainer)
			mustUp(t, o)
		})
	}
}

// The person frees the name with docker rename: the renamed container still has the volume. Renamed back, everything works.
func TestUpRefusesTheVolumeOfARenamedContainer(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, f *fakeDocker, o Options) Options{
		"created": func(t *testing.T, _ *fakeDocker, o Options) Options { t.Helper(); mustUp(t, o); return o },
		"to adopt": func(_ *testing.T, f *fakeDocker, o Options) Options {
			f.addContainer(o.ContainerName, "running", o.VolumeName, "").port = "127.0.0.1:" + itoa(o.PostgresPort)
			return adopting(o)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, o := newStack(t)
			o = prepare(t, f, o)
			f.rename(o.ContainerName, otherContainer)
			f.reset()
			err := upDocker(t, o)
			wantNoWrites(t, f)
			wantErr(t, err, "docker rename "+otherContainer+" "+o.ContainerName)
			f.rename(otherContainer, o.ContainerName)
			mustUp(t, o)
		})
	}
}

func TestNoRefusalPresentsARenameAsAWayOut(t *testing.T) {
	f, o := newStack(t)
	f.addContainer(o.ContainerName, "running", o.VolumeName, "")
	err := upDocker(t, o)
	wantErr(t, err, "docker rename does not free the volume")
	if strings.Contains(err.Error(), "docker rename keeps") {
		t.Errorf("a renamed container still uses the volume: %v", err)
	}
}

// The check is repeated right before each start of a server: the first answer may be old by then.
func TestAContainerThatTakesTheVolumeAfterTheChecksStopsTheStart(t *testing.T) {
	for _, verb := range []string{"start", "run"} {
		for _, which := range []string{"data", "control"} {
			t.Run(verb+"/"+which, func(t *testing.T) {
				f, o := newStack(t)
				mustUp(t, o)
				if verb == "start" {
					stopDatabases(f, o)
				} else {
					mustDown(t, o, false)
				}
				f.reset()
				mustUp(t, o)
				volume := map[string]string{"data": o.VolumeName, "control": o.ControlVolumeName}[which]
				asks := func(args []string) bool { return args[0] == "ps" && slices.Contains(args, "volume="+volume) }
				total := 0
				for _, c := range f.calls {
					if asks(c) {
						total++
					}
				}
				if total < 2 {
					t.Fatalf("the holders must be read before the first change and again before the %s: %d", verb, total)
				}

				if verb == "start" {
					stopDatabases(f, o)
				} else {
					mustDown(t, o, false)
				}
				f.reset()
				seen := 0
				f.before = func(args []string) error {
					if asks(args) {
						seen++
						if seen == total { // the last look, right before the start
							f.addContainer(otherContainer, "running", volume, "")
						}
					}
					return nil
				}
				wantErr(t, upDocker(t, o), otherContainer)
				for _, c := range f.calls {
					last := c[len(c)-1]
					if c[0] == verb && (slices.Contains(c, volume+":/var/lib/postgresql/data") || f.containers[o.ContainerName] != nil && which == "data" && last == f.containers[o.ContainerName].id) {
						t.Errorf("no server may start on the volume: %v", c)
					}
				}
			})
		}
	}
}

func TestAnUnclearAnswerAboutTheHoldersIsARefusal(t *testing.T) {
	broken := errors.New("dial tcp: lookup docker.example.test: no such host")
	for name, fails := range map[string]func(f *fakeDocker, args []string) bool{
		"ps":      func(_ *fakeDocker, args []string) bool { return args[0] == "ps" },
		"inspect": func(f *fakeDocker, args []string) bool { return args[len(args)-1] == f.containers[otherContainer].id },
	} {
		t.Run(name, func(t *testing.T) {
			f, o := newStack(t)
			mustUp(t, o)
			stopDatabases(f, o)
			f.addContainer(otherContainer, "exited", o.VolumeName, "")
			f.reset()
			f.before = func(args []string) error {
				if fails(f, args) {
					return broken
				}
				return nil
			}
			err := upDocker(t, o)
			wantNoWrites(t, f)
			wantErr(t, err, broken.Error())
		})
	}
}

// Docker's volume filter also matches a mount path, and a listed container may be gone at the inspect: only a mount of the volume counts.
func TestAContainerThatOnlyMatchesTheFilterIsNoHolder(t *testing.T) {
	f, o := newStack(t)
	mustUp(t, o)
	stopDatabases(f, o)
	f.filterOnly = []string{f.addContainer(otherContainer, "running", "r297-another-volume", "").id, "cid-gone"}
	mustUp(t, o)
}
