// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/filelock"
)

// Issue 1026: dev up and dev down touch only the Docker resources that this installation created, or that the person adopted. The
// tests go through Up, Down, Status and Doctor with the fake Docker, and read state.json as a file.

const otherInstallation = "0123456789abcdef0123456789abcdef"

// stackOptions use all resources of the stack: both database containers and the built-in Keycloak.
func stackOptions(t *testing.T, dir string) Options {
	t.Helper()
	o := containerOptions(t, dir)
	o.IssuerURL, o.OIDCClientSecret = "", ""
	o.KeycloakPort = freePort(t)
	return o
}

// newStack installs the fakes and returns the options of a stack that has never run.
func newStack(t *testing.T) (*fakeDocker, Options) {
	t.Helper()
	f := installFakeDocker(t)
	dir := t.TempDir()
	fakeServer(t, dir)
	return f, stackOptions(t, dir)
}

var errDockerPartDone = errors.New("the test ends up here, after the Docker part")

// upDocker runs Up to the end of its Docker part: nil means that every container was made or accepted.
func upDocker(t *testing.T, o Options) error {
	t.Helper()
	o.waitDatabase = func(context.Context, string) error { return errDockerPartDone }
	err := upOnce(t, o)
	if errors.Is(err, errDockerPartDone) {
		return nil
	}
	if err == nil {
		t.Fatal("up must not get past the wait for the database here")
	}
	return err
}

func mustUp(t *testing.T, o Options) {
	t.Helper()
	if err := upDocker(t, o); err != nil {
		t.Fatalf("up: %v", err)
	}
}

func down(t *testing.T, o Options, volumes bool) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := Down(t.Context(), o, volumes, &out)
	return out.String(), err
}

func mustDown(t *testing.T, o Options, volumes bool) string {
	t.Helper()
	out, err := down(t, o, volumes)
	if err != nil {
		t.Fatalf("down: %v\n%s", err, out)
	}
	return out
}

func rawState(t *testing.T, o Options) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(o.StateDir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}
	}
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func editState(t *testing.T, o Options, edit func(map[string]any)) {
	t.Helper()
	m := rawState(t, o)
	edit(m)
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(o.StateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(o.StateDir, "state.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func installationID(t *testing.T, o Options) string {
	t.Helper()
	id, _ := rawState(t, o)["installation_id"].(string)
	return id
}

// recordOf returns the container and volume name the state records under key.
func recordOf(t *testing.T, o Options, key string) (container, volume string) {
	t.Helper()
	m, _ := rawState(t, o)[key].(map[string]any)
	container, _ = m["container"].(string)
	volume, _ = m["volume"].(string)
	return container, volume
}

func wantNoWrites(t *testing.T, f *fakeDocker) {
	t.Helper()
	if w := f.writes(); len(w) != 0 {
		t.Fatalf("Docker must not be changed: %v", w)
	}
}

func wantAll(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("lacks %q:\n%s", w, text)
		}
	}
}

func (f *fakeDocker) reset() { f.calls, f.before, f.after, f.onRun = nil, nil, nil, nil }

// wantOwned checks that all resources of the stack exist and carry this installation's label.
func wantOwned(t *testing.T, f *fakeDocker, o Options) {
	t.Helper()
	id := installationID(t, o)
	if len(id) != 32 {
		t.Fatalf("the state must hold an installation id: %q", id)
	}
	for _, name := range []string{o.ContainerName, o.ControlContainerName, o.KeycloakContainerName} {
		if c := f.containers[name]; c == nil || c.label != id || c.status != "running" {
			t.Errorf("container %s must run with the label %s: %+v", name, id, c)
		}
	}
	for _, name := range []string{o.VolumeName, o.ControlVolumeName} {
		if v := f.volumes[name]; v == nil || v.label != id {
			t.Errorf("volume %s must have the label %s: %+v", name, id, v)
		}
	}
}

// oldStack makes what a version before the installation id left behind: containers and volumes without a label, and a state that
// records the control database and Keycloak by name only. The data database is recorded nowhere.
func oldStack(t *testing.T, f *fakeDocker, o Options) {
	t.Helper()
	f.addContainer(o.ContainerName, "exited", o.VolumeName, "").port = "127.0.0.1:" + itoa(o.PostgresPort)
	f.addContainer(o.ControlContainerName, "exited", o.ControlVolumeName, "").port = "127.0.0.1:" + itoa(o.ControlPostgresPort)
	f.addContainer(o.KeycloakContainerName, "running", "", "")
	oldState(t, o)
}

func oldState(t *testing.T, o Options) {
	t.Helper()
	editState(t, o, func(m map[string]any) {
		m["postgres_password"], m["app_password"], m["worker_password"], m["token"] = "aa", "bb", "cc", "dd"
		m["control_container"] = map[string]string{"container": o.ControlContainerName, "volume": o.ControlVolumeName}
		m["keycloak_container"] = o.KeycloakContainerName
	})
}

func TestAFreshUpRecordsThenCreatesEverythingWithTheLabel(t *testing.T) {
	f, o := newStack(t)
	f.before = func(args []string) error {
		if args[0] == "run" || args[0] == "create" || slices.Equal(args[:2], []string{"volume", "create"}) {
			data, dataVol := recordOf(t, o, "data_container")
			control, controlVol := recordOf(t, o, "control_container")
			if data != o.ContainerName || dataVol != o.VolumeName || control != o.ControlContainerName || controlVol != o.ControlVolumeName {
				t.Errorf("before %v the state must record the databases: %q %q %q %q", args[:2], data, dataVol, control, controlVol)
			}
			if args[0] == "create" && rawState(t, o)["keycloak_container"] != o.KeycloakContainerName {
				t.Errorf("before docker create the state must record Keycloak: %v", rawState(t, o)["keycloak_container"])
			}
		}
		return nil
	}
	mustUp(t, o)
	wantOwned(t, f, o)
	var order []string
	for _, w := range f.writes() {
		if strings.Contains(w, o.ContainerName) || strings.Contains(w, o.VolumeName) {
			order = append(order, strings.Join(strings.Fields(w)[:2], " "))
		}
	}
	if !slices.Equal(order, []string{"volume create", "run -d"}) {
		t.Errorf("the volume is created before the container: %v", order)
	}

	// A second up finds its own resources, running, and creates no database again.
	f.reset()
	mustUp(t, o)
	wantOwned(t, f, o)
	for _, w := range f.writes() {
		if !strings.HasPrefix(w, "rm -f cid") && !strings.Contains(w, "keycloak") && !strings.HasPrefix(w, "cp ") && !strings.HasPrefix(w, "start cid") {
			t.Errorf("a second up changes only Keycloak: %s", w)
		}
	}

	// A stopped one is started, by its id.
	f.reset()
	f.containers[o.ContainerName].status = "exited"
	mustUp(t, o)
	if !slices.Contains(f.writes(), "start "+f.containers[o.ContainerName].id) {
		t.Errorf("our stopped container is started by id: %v", f.writes())
	}
}

// foreignResources puts one resource of the stack's names there that this installation did not create.
var foreignResources = []struct {
	name string
	add  func(f *fakeDocker, o Options, label string) (resource string)
}{
	{"data container", func(f *fakeDocker, o Options, label string) string {
		f.addContainer(o.ContainerName, "running", o.VolumeName, label)
		return o.ContainerName
	}},
	{"data volume", func(f *fakeDocker, o Options, label string) string {
		f.addVolume(o.VolumeName, label)
		return o.VolumeName
	}},
	{"control container", func(f *fakeDocker, o Options, label string) string {
		f.addContainer(o.ControlContainerName, "exited", o.ControlVolumeName, label)
		return o.ControlContainerName
	}},
	{"control volume", func(f *fakeDocker, o Options, label string) string {
		f.addVolume(o.ControlVolumeName, label)
		return o.ControlVolumeName
	}},
	{"Keycloak container", func(f *fakeDocker, o Options, label string) string {
		f.addContainer(o.KeycloakContainerName, "running", "", label)
		return o.KeycloakContainerName
	}},
}

func TestUpRefusesAnyForeignResourceBeforeItChangesAnything(t *testing.T) {
	for _, tc := range foreignResources {
		for _, label := range []string{"", otherInstallation} {
			t.Run(tc.name+map[string]string{"": " without a label", otherInstallation: " of another installation"}[label], func(t *testing.T) {
				f, o := newStack(t)
				name := tc.add(f, o, label)
				err := upDocker(t, o)
				wantNoWrites(t, f)
				if err == nil {
					t.Fatal("up must refuse")
				}
				wantAll(t, err.Error(), name, "did not create")
				if label != "" {
					wantAll(t, err.Error(), label, installationIDOrNone(t, o), "docker ", "deletes")
				}
				for _, key := range []string{"data_container", "control_container", "keycloak_container"} {
					if v, ok := rawState(t, o)[key]; ok {
						t.Errorf("nothing may be recorded after a refusal: %s=%v", key, v)
					}
				}
			})
		}
	}
}

// installationIDOrNone is this installation's id as a message shows it: up refuses in the preflight, before a first state exists.
func installationIDOrNone(t *testing.T, o Options) string {
	t.Helper()
	if id := installationID(t, o); id != "" {
		return id
	}
	return "no id yet"
}

func TestAnUnclearDockerAnswerIsNotTakenForAbsent(t *testing.T) {
	inspects := map[string]func(o Options) string{
		"data container":     func(o Options) string { return o.ContainerName },
		"data volume":        func(o Options) string { return o.VolumeName },
		"control container":  func(o Options) string { return o.ControlContainerName },
		"control volume":     func(o Options) string { return o.ControlVolumeName },
		"Keycloak container": func(o Options) string { return o.KeycloakContainerName },
	}
	for _, text := range []string{
		"dial tcp: lookup docker.example.test: no such host",
		"open //./pipe/docker_engine: no such file or directory",
		"permission denied while trying to connect to the Docker daemon socket",
	} {
		for what, name := range inspects {
			t.Run(what+"/"+text, func(t *testing.T) {
				f, o := newStack(t)
				fail := func(args []string) error {
					if slices.Contains(args[:2], "inspect") && args[len(args)-1] == name(o) {
						return errors.New(text)
					}
					return nil
				}
				f.before = fail
				err := upDocker(t, o)
				wantNoWrites(t, f)
				wantErr(t, err, text)

				f.reset()
				mustUp(t, o)
				f.reset()
				before := rawState(t, o)
				f.before = fail
				_, err = down(t, o, true)
				wantNoWrites(t, f)
				wantErr(t, err, text)
				if !jsonEqual(t, before, rawState(t, o)) {
					t.Error("the state must stay as it was")
				}
			})
		}
	}
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	x, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(x, y)
}

// "docker volume create" succeeds silently on a volume that exists, so the label is read back before the volume is used.
func TestAVolumeThatAppearsBeforeTheCreateIsRefusedAndKept(t *testing.T) {
	f, o := newStack(t)
	appeared := false
	f.before = func(args []string) error {
		if slices.Equal(args[:2], []string{"volume", "create"}) && args[len(args)-1] == o.VolumeName {
			f.addVolume(o.VolumeName, "")
			appeared = true
		}
		return nil
	}
	err := upDocker(t, o)
	if !appeared {
		t.Fatal("the volume must be created by its own call, with the label")
	}
	wantErr(t, err, o.VolumeName)
	wantErr(t, err, "did not create")
	f.before = nil
	if _, err := down(t, o, true); err == nil {
		t.Error("down must fail on a recorded volume that is not ours")
	}
	if f.volumes[o.VolumeName] == nil {
		t.Error("the volume must stay")
	}
	for _, w := range f.writes() {
		if !strings.HasPrefix(w, "volume create ") {
			t.Errorf("nothing else may change: %s", w)
		}
	}
}

func TestAContainerThatWasReplacedIsNeitherStartedNorRemoved(t *testing.T) {
	setups := map[string]func(t *testing.T, f *fakeDocker, o Options){
		"created": func(t *testing.T, _ *fakeDocker, o Options) { t.Helper(); mustUp(t, o) },
		"adopted and legacy": func(t *testing.T, f *fakeDocker, o Options) {
			t.Helper()
			oldStack(t, f, o)
			o.AdoptDatabase = true
			mustUp(t, o)
		},
	}
	for setup, prepare := range setups {
		for _, which := range []string{"data", "control"} {
			t.Run(setup+"/"+which, func(t *testing.T) {
				f, o := newStack(t)
				prepare(t, f, o)
				name, volume := o.ContainerName, o.VolumeName
				if which == "control" {
					name, volume = o.ControlContainerName, o.ControlVolumeName
				}
				f.addContainer(name, "exited", volume, "")
				f.reset()
				err := upDocker(t, o)
				wantNoWrites(t, f)
				wantErr(t, err, name)
				_, err = down(t, o, true)
				wantNoWrites(t, f)
				wantErr(t, err, name)
			})
		}
	}
}

func TestAContainerOnAnotherVolumeIsRefused(t *testing.T) {
	f, o := newStack(t)
	mustUp(t, o)
	f.containers[o.ContainerName].volume = "r297-another-volume"
	f.reset()
	err := upDocker(t, o)
	wantNoWrites(t, f)
	wantErr(t, err, o.VolumeName)
	_, err = down(t, o, true)
	wantNoWrites(t, f)
	wantErr(t, err, o.VolumeName)
}

// Whatever Docker call fails, before or after it took effect: nothing foreign is touched, no volume is removed, and the next up
// completes the stack. The first case, a failure of the first call, is the failure right after the record was saved.
func TestTheNextUpRecoversFromAFailureAtAnyStep(t *testing.T) {
	f, o := newStack(t)
	mustUp(t, o)
	steps := len(f.writes())
	if steps < 7 {
		t.Fatalf("two volumes, two databases and create, cp, start of Keycloak: %v", f.writes())
	}
	broken := errors.New("the daemon broke")
	for step := range steps {
		for _, effect := range []string{"before", "after"} {
			t.Run(effect+" step "+itoa(step+1), func(t *testing.T) {
				f, o := newStack(t)
				hook := func([]string) error {
					if len(f.writes()) == step+1 {
						return broken
					}
					return nil
				}
				if effect == "before" {
					f.before = hook
				} else {
					f.after = hook
				}
				wantErr(t, upDocker(t, o), broken.Error())
				if c, v := recordOf(t, o, "data_container"); c != o.ContainerName || v != o.VolumeName {
					t.Errorf("the record must stay: %q %q", c, v)
				}
				f.reset()
				mustUp(t, o)
				wantOwned(t, f, o)
				for _, w := range f.writes() {
					if strings.HasPrefix(w, "volume rm") {
						t.Errorf("up never removes a volume: %s", w)
					}
				}
			})
		}
	}
}

func TestAStateOfAnEarlierVersionKeepsWorking(t *testing.T) {
	f, o := newStack(t)
	oldStack(t, f, o)
	control := f.containers[o.ControlContainerName]
	oldKeycloak := f.containers[o.KeycloakContainerName].id

	// The data database was never recorded: refused, and nothing else is touched either.
	err := upDocker(t, o)
	wantNoWrites(t, f)
	wantErr(t, err, "--adopt-database")

	// Adopted once, everything works: the control container is kept and pinned, Keycloak is made again with the label.
	o.AdoptDatabase = true
	mustUp(t, o)
	id := installationID(t, o)
	if f.containers[o.ControlContainerName] != control || control.status != "running" {
		t.Error("the control container of the earlier version is started, not made again")
	}
	if m, _ := rawState(t, o)["control_container"].(map[string]any); m["container_id"] != control.id {
		t.Errorf("its id is pinned: %v", m)
	}
	if kc := f.containers[o.KeycloakContainerName]; kc.id == oldKeycloak || kc.label != id || id == "" {
		t.Errorf("Keycloak is made again with the label: %+v", kc)
	}

	// down --volumes removes the containers and keeps both volumes and their records.
	o.AdoptDatabase = false
	out := mustDown(t, o, true)
	if len(f.containers) != 0 || f.volumes[o.ControlVolumeName] == nil || f.volumes[o.VolumeName] == nil {
		t.Errorf("containers %v, volumes %v", f.containers, f.volumes)
	}
	wantAll(t, out, "docker volume rm "+o.ControlVolumeName, "docker volume rm "+o.VolumeName)
	if c, _ := recordOf(t, o, "control_container"); c != o.ControlContainerName {
		t.Error("the record of a kept volume stays")
	}

	// Recorded but absent containers are created again, with the label, on the kept volumes.
	mustUp(t, o)
	for _, name := range []string{o.ContainerName, o.ControlContainerName} {
		if c := f.containers[name]; c == nil || c.label != id {
			t.Errorf("%s is created with the label: %+v", name, c)
		}
	}
	if f.volumes[o.VolumeName].label != "" || f.volumes[o.ControlVolumeName].label != "" {
		t.Error("the kept volumes are the old ones")
	}
	mustDown(t, o, true)

	// Once the person deleted the volumes, up makes new ones that are ours, and down --volumes deletes those.
	delete(f.volumes, o.VolumeName)
	delete(f.volumes, o.ControlVolumeName)
	mustUp(t, o)
	wantOwned(t, f, o)
	mustDown(t, o, true)
	if len(f.volumes) != 0 {
		t.Errorf("volumes that this installation created are deleted: %v", f.volumes)
	}
}

// An old state whose control database and Keycloak are gone: no adoption is needed, and everything is created as ours.
func TestAnOldRecordWithoutResourcesIsCreatedAnew(t *testing.T) {
	f, o := newStack(t)
	oldState(t, o)
	mustUp(t, o)
	wantOwned(t, f, o)
}

func TestAnOldRecordDoesNotCoverAResourceOfAnotherInstallation(t *testing.T) {
	for _, tc := range foreignResources[2:] {
		t.Run(tc.name, func(t *testing.T) {
			f, o := newStack(t)
			oldState(t, o)
			name := tc.add(f, o, otherInstallation)
			err := upDocker(t, o)
			wantNoWrites(t, f)
			wantErr(t, err, name)
			wantErr(t, err, otherInstallation)
			_, err = down(t, o, true)
			wantNoWrites(t, f)
			wantErr(t, err, name)
		})
	}
}

// dev down with an old state that no new dev up has touched.
func TestDownWithAStateOfAnEarlierVersion(t *testing.T) {
	f, o := newStack(t)
	oldStack(t, f, o)
	out := mustDown(t, o, true)
	if f.containers[o.ControlContainerName] != nil || f.containers[o.KeycloakContainerName] != nil {
		t.Errorf("the recorded containers are removed: %v", f.writes())
	}
	if f.containers[o.ContainerName] == nil || len(f.volumes) != 2 {
		t.Errorf("the unrecorded data container and both volumes stay: %v", f.writes())
	}
	wantAll(t, out, o.ContainerName, "--adopt-database", "docker volume rm "+o.ControlVolumeName)
}

func TestAdoptDatabase(t *testing.T) {
	adopt := func(t *testing.T) (*fakeDocker, Options) {
		t.Helper()
		f, o := newStack(t)
		o.AdoptDatabase = true
		return f, o
	}
	refused := func(t *testing.T, f *fakeDocker, o Options, wants ...string) {
		t.Helper()
		err := upDocker(t, o)
		wantNoWrites(t, f)
		if err == nil {
			t.Fatal("up --adopt-database must refuse")
		}
		wantAll(t, err.Error(), wants...)
		if c, _ := recordOf(t, o, "data_container"); c != "" {
			t.Errorf("nothing may be recorded: %q", c)
		}
	}
	t.Run("an external database", func(t *testing.T) {
		f, o := adopt(t)
		o.DatabaseURL, o.ControlDatabaseURL = "postgres://x@127.0.0.1:5999/robotelos", testControlDatabaseURL
		refused(t, f, o, "--adopt-database", "--database-url-file")
		if _, err := os.Stat(o.StateDir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("nothing may be written: %v", err)
		}
	})
	t.Run("nothing exists", func(t *testing.T) {
		f, o := adopt(t)
		refused(t, f, o, "--adopt-database", "nothing to adopt")
	})
	t.Run("another installation", func(t *testing.T) {
		for _, tc := range foreignResources[:2] {
			f, o := adopt(t)
			refused(t, f, o, tc.add(f, o, otherInstallation), otherInstallation, "deletes")
		}
	})
	t.Run("another volume at the data directory", func(t *testing.T) {
		f, o := adopt(t)
		f.addContainer(o.ContainerName, "running", "r297-another-volume", "")
		refused(t, f, o, o.ContainerName, o.VolumeName)
	})
	t.Run("a foreign control container still stops it", func(t *testing.T) {
		f, o := adopt(t)
		f.addContainer(o.ContainerName, "exited", o.VolumeName, "")
		f.addContainer(o.ControlContainerName, "exited", o.ControlVolumeName, "")
		refused(t, f, o, o.ControlContainerName)
	})
	t.Run("the volume alone", func(t *testing.T) {
		f, o := adopt(t)
		f.addVolume(o.VolumeName, "")
		mustUp(t, o)
		if c := f.containers[o.ContainerName]; c == nil || c.label != installationID(t, o) || c.volume != o.VolumeName {
			t.Fatalf("a container of ours on the adopted volume: %+v", c)
		}
		o.AdoptDatabase = false
		wantAll(t, mustDown(t, o, true), "docker volume rm "+o.VolumeName)
		if f.volumes[o.VolumeName] == nil {
			t.Fatal("the adopted volume must survive")
		}
	})
	t.Run("container and volume, recorded before the start, then a whole life", func(t *testing.T) {
		f, o := adopt(t)
		c := f.addContainer(o.ContainerName, "exited", o.VolumeName, "")
		started := false
		f.before = func(args []string) error {
			if args[0] == "start" && args[1] == c.id {
				started = true
				if name, _ := recordOf(t, o, "data_container"); name != o.ContainerName {
					t.Error("the adoption is recorded before the start")
				}
			}
			return nil
		}
		mustUp(t, o)
		if !started || f.containers[o.ContainerName] != c {
			t.Fatalf("the adopted container is started by its id: %v", f.writes())
		}
		c.port = "127.0.0.1:" + itoa(o.PostgresPort)

		// Again with the flag: already adopted, no change.
		f.reset()
		before := rawState(t, o)["data_container"]
		mustUp(t, o)
		if !jsonEqual(t, before, rawState(t, o)["data_container"]) || f.containers[o.ContainerName] != c {
			t.Error("a second adoption changes nothing")
		}

		o.AdoptDatabase = false
		mustUp(t, o) // needed once
		mustDown(t, o, false)
		if f.containers[o.ContainerName] != nil {
			t.Error("down removes the adopted container")
		}
		mustUp(t, o)
		out := mustDown(t, o, true)
		if f.volumes[o.VolumeName] == nil || f.volumes[o.ControlVolumeName] != nil {
			t.Fatalf("the adopted volume survives, the created one does not: %v", f.volumes)
		}
		wantAll(t, out, "docker volume rm "+o.VolumeName)
		mustUp(t, o)
	})
	t.Run("a way out after a replacement", func(t *testing.T) {
		f, o := newStack(t)
		mustUp(t, o)
		c := f.addContainer(o.ContainerName, "exited", o.VolumeName, "")
		wantErr(t, upDocker(t, o), o.ContainerName)
		o.AdoptDatabase = true
		mustUp(t, o)
		if c.status != "running" {
			t.Error("the person adopted the container that is there")
		}
	})
}

func TestDownVolumesRemovesExactlyWhatThisInstallationCreated(t *testing.T) {
	f, o := newStack(t)
	f.addContainer("r297-neighbour", "running", "r297-neighbour-vol", "")
	f.addContainer("r297-neighbour-labelled", "running", "r297-neighbour-labelled-vol", otherInstallation)
	mustUp(t, o)
	var want []string
	for _, name := range []string{o.KeycloakContainerName, o.ContainerName, o.ControlContainerName} {
		want = append(want, "rm -f "+f.containers[name].id)
	}
	want = append(want, "volume rm "+o.VolumeName, "volume rm "+o.ControlVolumeName)
	f.reset()
	mustDown(t, o, true)
	got := f.writes()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("down --volumes:\n got %v\nwant %v", got, want)
	}
	if len(f.containers) != 2 || len(f.volumes) != 2 {
		t.Errorf("the neighbours stay: %v %v", f.containers, f.volumes)
	}
	for _, key := range []string{"data_container", "control_container", "keycloak_container"} {
		if v, ok := rawState(t, o)[key]; ok {
			t.Errorf("the record %s is cleared: %v", key, v)
		}
	}
	mustDown(t, o, true) // idempotent
	mustUp(t, o)
}

func TestWithALostStateNothingIsDeleted(t *testing.T) {
	f, o := newStack(t)
	mustUp(t, o)
	old := installationID(t, o)
	if err := os.Remove(filepath.Join(o.StateDir, "state.json")); err != nil {
		t.Fatal(err)
	}
	f.reset()
	out := mustDown(t, o, true)
	wantNoWrites(t, f)
	wantAll(t, out, o.ContainerName, o.VolumeName, old, "docker rm -f "+o.ContainerName, "docker volume rm "+o.VolumeName, "deletes")
	err := upDocker(t, o)
	wantNoWrites(t, f)
	wantErr(t, err, o.ContainerName)
}

func TestDownLeavesAnUnrecordedDatabaseAndRemovesTheRest(t *testing.T) {
	f, o := newStack(t)
	mustUp(t, o)
	editState(t, o, func(m map[string]any) { delete(m, "data_container") })
	out := mustDown(t, o, true)
	if f.containers[o.ContainerName] == nil || f.volumes[o.VolumeName] == nil || len(f.containers) != 1 || len(f.volumes) != 1 {
		t.Fatalf("only the unrecorded data database stays: %v %v", f.containers, f.volumes)
	}
	wantAll(t, out, o.ContainerName, "did not create")
}

func TestDownRemovesNothingWhenOneRecordedResourceIsNotOurs(t *testing.T) {
	f, o := newStack(t)
	mustUp(t, o)
	f.volumes[o.ControlVolumeName].label = ""
	f.reset()
	_, err := down(t, o, true)
	wantNoWrites(t, f)
	wantErr(t, err, o.ControlVolumeName)
	wantErr(t, err, "nothing was removed")
}

func resourceLock(o Options) string { return filepath.Join(o.StateDir, "resources.lock") }

func TestUpHoldsTheResourceLockUntilTheLastCreation(t *testing.T) {
	f, o := newStack(t)
	f.before = func(args []string) error {
		if len(f.writes()) == 0 {
			return nil
		}
		l, err := filelock.Try(resourceLock(o))
		if err == nil {
			_ = l.Release()
		}
		if !errors.Is(err, filelock.ErrHeld) {
			t.Errorf("during %v the lock must be held: %v", args[:2], err)
		}
		return nil
	}
	mustUp(t, o)
	l, err := filelock.Try(resourceLock(o))
	if err != nil {
		t.Fatalf("the lock must be free after the Docker part: %v", err)
	}
	_ = l.Release()
}

// down waits for the up that is creating its resources, and then reads the state that up wrote: it never saves an older one over it.
func TestDownRacingUpKeepsTheRecord(t *testing.T) {
	f, o := newStack(t)
	oldState(t, o) // something for down to save: it clears the Keycloak record
	f.addContainer(o.KeycloakContainerName, "running", "", "")
	l, err := filelock.Try(resourceLock(o))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- Down(context.WithoutCancel(t.Context()), o, false, &bytes.Buffer{})
	}()
	time.Sleep(300 * time.Millisecond)
	if n := f.callCount(); n != 0 {
		t.Errorf("down must wait for the lock before it looks at anything: %d calls", n)
	}
	editState(t, o, func(m map[string]any) {
		m["installation_id"] = otherInstallation // any id: the state that up saved meanwhile
		m["data_container"] = map[string]string{"container": o.ContainerName, "volume": o.VolumeName, "container_origin": "created", "volume_origin": "created"}
		m["control_container"] = map[string]string{"container": o.ControlContainerName, "volume": o.ControlVolumeName, "container_origin": "legacy", "volume_origin": "legacy"}
		m["keycloak_origin"] = "legacy"
	})
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if c, v := recordOf(t, o, "data_container"); c != o.ContainerName || v != o.VolumeName {
		t.Errorf("the record that up wrote is lost: %q %q", c, v)
	}
	if installationID(t, o) != otherInstallation {
		t.Errorf("the id that up wrote is lost: %q", installationID(t, o))
	}
}

func TestAnExternalDatabaseMakesNoDockerCallForTheDataDatabase(t *testing.T) {
	f, o := newStack(t)
	mustUp(t, o)
	o.DatabaseURL, o.ControlDatabaseURL = "postgres://x@127.0.0.1:5999/robotelos", testControlDatabaseURL
	record := rawState(t, o)["data_container"]
	id := f.containers[o.ContainerName].id
	f.reset()
	mustUp(t, o)
	out := mustDown(t, o, true)
	if f.touched(o.ContainerName) || f.touched(o.VolumeName) || f.touched(id) {
		t.Errorf("a call for the data database: %v", f.calls)
	}
	if record == nil || !jsonEqual(t, record, rawState(t, o)["data_container"]) {
		t.Errorf("the earlier record stays: %v", rawState(t, o)["data_container"])
	}
	wantAll(t, out, o.ContainerName, o.VolumeName, "remain")
	if s, err := ContainerState(t.Context(), o); err != nil || s != "external" || f.touched(o.ContainerName) {
		t.Errorf("status -o json: %q %v", s, err)
	}
}

func TestStatusAndDoctorDoNotTakeAForeignContainerForOurs(t *testing.T) {
	for _, label := range []string{"", otherInstallation} {
		f, o := newStack(t)
		mustUp(t, o)
		f.addContainer(o.ContainerName, "running", o.VolumeName, label).port = "127.0.0.1:" + itoa(o.PostgresPort)
		f.addContainer(o.ControlContainerName, "running", o.ControlVolumeName, label)
		f.addContainer(o.KeycloakContainerName, "running", "", label)
		f.reset()
		files := snapshotDir(t, o.StateDir)

		var out bytes.Buffer
		if err := Status(t.Context(), o, &out); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{o.ContainerName, o.ControlContainerName, o.KeycloakContainerName} {
			if strings.Contains(out.String(), name+": running") {
				t.Errorf("status presents %s as ours:\n%s", name, out.String())
			}
			wantAll(t, out.String(), name+": not this installation's")
		}
		if s, err := ContainerState(t.Context(), o); err != nil || s != "foreign" {
			t.Errorf("status -o json: %q %v", s, err)
		}

		probes := DefaultProbes()
		probes.PortFree = func(string) error { return nil }
		var failed []string
		for _, r := range Doctor(t.Context(), o, probes) {
			if !r.OK {
				failed = append(failed, r.Detail)
			}
		}
		wantAll(t, strings.Join(failed, "\n"), o.ContainerName, o.ControlContainerName, o.KeycloakContainerName, "did not create")
		if !maps.Equal(files, snapshotDir(t, o.StateDir)) {
			t.Error("status and doctor change no file")
		}
		err := upDocker(t, o)
		wantNoWrites(t, f)
		for _, d := range failed {
			wantErr(t, err, d)
		}
	}
}

// snapshotDir returns the content of the files directly in dir.
func snapshotDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		if raw, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
			out[e.Name()] = string(raw)
		}
	}
	return out
}

func TestDoctorAndStatusOnAMachineWithoutAState(t *testing.T) {
	f, o := newStack(t)
	f.addContainer(o.ContainerName, "running", o.VolumeName, "")
	var out bytes.Buffer
	if err := Status(t.Context(), o, &out); err != nil {
		t.Fatal(err)
	}
	wantAll(t, out.String(), o.ContainerName+": not this installation's")
	if len(rawState(t, o)) != 0 {
		t.Error("status must not create the state")
	}
}

// A record is trusted only when it is whole: with an installation id, every record says where its resources come from.
func TestADamagedRecordIsRefused(t *testing.T) {
	for name, edit := range map[string]func(m map[string]any){
		"installation_id":    func(m map[string]any) { m["installation_id"] = "--rm" },
		"data_container":     func(m map[string]any) { delete(m["data_container"].(map[string]any), "volume_origin") },
		"control_container":  func(m map[string]any) { m["control_container"].(map[string]any)["container_origin"] = "adopted" }, // without an id
		"keycloak_container": func(m map[string]any) { delete(m, "keycloak_origin") },
	} {
		t.Run(name, func(t *testing.T) {
			f, o := newStack(t)
			mustUp(t, o)
			editState(t, o, edit)
			f.reset()
			wantErr(t, upDocker(t, o), name)
			_, err := down(t, o, true)
			wantErr(t, err, name)
			wantErr(t, Status(t.Context(), o, &bytes.Buffer{}), name)
			_, err = ContainerState(t.Context(), o)
			wantErr(t, err, name)
			wantNoWrites(t, f)
		})
	}
}

func TestAnUnreadableInspectIsRefused(t *testing.T) {
	installFakeDocker(t)
	for _, out := range []string{"", "[]", "{}", "not JSON"} {
		docker = func(context.Context, ...string) (string, error) { return out, nil }
		if c, err := inspectContainer(t.Context(), "r297-x"); err == nil {
			t.Errorf("container %q: %+v", out, c)
		}
		if v, err := inspectVolume(t.Context(), "r297-x"); err == nil {
			t.Errorf("volume %q: %+v", out, v)
		}
	}
}

func TestUpAndDownGiveUpOnAHeldResourceLock(t *testing.T) {
	f, o := newStack(t)
	prev := resourceLockWait
	resourceLockWait = 50 * time.Millisecond
	t.Cleanup(func() { resourceLockWait = prev })
	l, err := lockResources(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()
	wantErr(t, upDocker(t, o), "another robotelos dev command")
	_, err = down(t, o, true)
	wantErr(t, err, "another robotelos dev command")
	wantNoWrites(t, f)
}

func TestTheStateIsReplacedOwnerOnlyAndWithoutLeftovers(t *testing.T) {
	_, o := newStack(t)
	mustUp(t, o)
	assertOwnerOnly(t, filepath.Join(o.StateDir, "state.json"))
	if left, _ := filepath.Glob(filepath.Join(o.StateDir, "state.json.tmp-*")); len(left) != 0 {
		t.Errorf("temporary files stay behind: %v", left)
	}
}

func TestStatusNamesAForeignVolumeAndTheStateOfOurContainers(t *testing.T) {
	f, o := newStack(t)
	mustUp(t, o)
	var out bytes.Buffer
	if err := Status(t.Context(), o, &out); err != nil {
		t.Fatal(err)
	}
	wantAll(t, out.String(), o.ContainerName+": running", o.ControlContainerName+": running", o.KeycloakContainerName+": running (http://127.0.0.1:")
	if s, err := ContainerState(t.Context(), o); err != nil || s != "running" {
		t.Errorf("status -o json: %q %v", s, err)
	}
	mustDown(t, o, false)
	f.volumes[o.VolumeName].label = otherInstallation
	out.Reset()
	if err := Status(t.Context(), o, &out); err != nil {
		t.Fatal(err)
	}
	wantAll(t, out.String(), o.ContainerName+": not created", o.VolumeName+": not this installation's")
	if s, err := ContainerState(t.Context(), o); err != nil || s != "" {
		t.Errorf("status -o json: %q %v", s, err)
	}
}
