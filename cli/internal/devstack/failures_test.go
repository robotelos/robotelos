// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// failDocker makes every docker call that starts with prefix fail; all others go to the fake.
func failDocker(f *fakeDocker, prefix ...string) {
	docker = func(ctx context.Context, args ...string) (string, error) {
		if len(args) >= len(prefix) && slices.Equal(args[:len(prefix)], prefix) {
			return "", errors.New("daemon broke at " + strings.Join(prefix, " "))
		}
		return f.run(ctx, args...)
	}
}

func wantErr(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("want an error with %q, got %v", want, err)
	}
}

// blockPath puts a directory where a file must be written, or a file where a directory must be made.
func blockPath(t *testing.T, path string, asDir bool) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var err error
	if asDir {
		err = os.Mkdir(path, 0o700)
	} else {
		err = os.WriteFile(path, []byte("x"), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func corruptState(t *testing.T, o Options) {
	t.Helper()
	blockPath(t, statePath(o.StateDir), false)
}

func TestACorruptStateStopsUpDownAndStatus(t *testing.T) {
	f := installFakeDocker(t)
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	corruptState(t, o)
	wantErr(t, upOnce(t, o), "state.json")
	wantErr(t, Down(t.Context(), o, true, io.Discard), "state.json")
	wantErr(t, Status(t.Context(), o, io.Discard), "state.json")
	if len(f.calls) != 0 {
		t.Errorf("no docker call without a readable state: %v", f.calls)
	}
	if lines := recorded(t, record); len(lines) != 0 {
		t.Errorf("nothing may start: %v", lines)
	}
}

// A failure of any step before the servers is returned, and no server starts.
func TestAFailedStepOfUpStartsNoServer(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sabotage func(t *testing.T, o *Options, f *fakeDocker)
		want     string
	}{
		{"data container cannot be created", func(_ *testing.T, _ *Options, f *fakeDocker) { failDocker(f, "run") }, "daemon broke at run"},
		{"data env file cannot be written", func(t *testing.T, o *Options, _ *fakeDocker) {
			t.Helper()
			blockPath(t, o.withDefaults().envFile(), true)
		}, "postgres"},
		{"control database never answers", func(_ *testing.T, o *Options, _ *fakeDocker) {
			calls := 0
			o.waitDatabase = func(context.Context, string) error {
				calls++
				if calls > 1 {
					return errors.New("control database is silent")
				}
				return nil
			}
		}, "control database is silent"},
		{"control role passwords cannot be written", func(t *testing.T, o *Options, _ *fakeDocker) { t.Helper(); blockPath(t, o.controlRoleDir(), false) }, "control-roles"},
		{"token file cannot be written", func(t *testing.T, o *Options, _ *fakeDocker) { t.Helper(); blockPath(t, o.tokenFile(), true) }, "token"},
		{"context cannot be registered", func(t *testing.T, o *Options, _ *fakeDocker) { t.Helper(); blockPath(t, o.ConfigPath, true) }, "config"},
		{"data plane config cannot be written", func(t *testing.T, o *Options, _ *fakeDocker) {
			t.Helper()
			blockPath(t, filepath.Join(o.configDir(), "data-plane.env"), true)
		}, "data-plane.env"},
		{"control plane config cannot be written", func(t *testing.T, o *Options, _ *fakeDocker) {
			t.Helper()
			blockPath(t, filepath.Join(o.configDir(), "control-plane.env"), true)
		}, "control-plane.env"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installFakeDocker(t)
			dir := t.TempDir()
			record := fakeServer(t, dir)
			o := containerOptions(t, dir)
			tc.sabotage(t, &o, f)
			wantErr(t, upOnce(t, o), tc.want)
			for _, l := range recorded(t, record) {
				if !strings.HasPrefix(l, "robotelos-migrate ") {
					t.Errorf("no server may start: %v", l)
				}
			}
		})
	}
}

func TestPreparingTheControlDatabaseReportsWhatDockerAndTheStateRefuse(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	prepare := func(t *testing.T, o Options, st *State) error {
		t.Helper()
		_, _, err := prepareResources(t.Context(), o, st, logger)
		return err
	}
	options := func(t *testing.T) Options {
		t.Helper()
		o := containerOptions(t, t.TempDir()).withDefaults()
		o.DatabaseURL = testOptions(t, t.TempDir()).DatabaseURL // the control container alone
		return o
	}

	t.Run("an external URL without a scheme", func(t *testing.T) {
		o := options(t)
		o.ControlDatabaseURL = "localhost:5432"
		wantErr(t, prepare(t, o, &State{InstallationID: otherInstallation}), "--control-database-url-file")
	})
	t.Run("a state without an installation id", func(t *testing.T) {
		f := installFakeDocker(t)
		wantErr(t, prepare(t, options(t), &State{}), "installation id")
		if len(f.calls) != 0 {
			t.Errorf("no docker call: %v", f.calls)
		}
	})
	t.Run("a record of another container", func(t *testing.T) {
		f := installFakeDocker(t)
		st := State{InstallationID: otherInstallation, ControlContainer: createdRecord("r297-old", "r297-old-vol")}
		wantErr(t, prepare(t, options(t), &st), "r297-old-vol")
		if len(f.calls) != 0 {
			t.Errorf("no docker call: %v", f.calls)
		}
	})
	for _, prefix := range [][]string{{"container", "inspect"}, {"volume", "inspect"}, {"volume", "create"}, {"run"}} {
		t.Run("docker fails at "+strings.Join(prefix, " "), func(t *testing.T) {
			failDocker(installFakeDocker(t), prefix...)
			o := options(t)
			wantErr(t, prepare(t, o, &State{InstallationID: otherInstallation}), "daemon broke at "+strings.Join(prefix, " "))
		})
	}
	t.Run("the record cannot be saved", func(t *testing.T) {
		f := installFakeDocker(t)
		o := options(t)
		blockPath(t, statePath(o.StateDir), true)
		wantErr(t, prepare(t, o, &State{InstallationID: otherInstallation}), "state.json")
		wantNoWrites(t, f) // no container without a record
		if left, _ := filepath.Glob(statePath(o.StateDir) + ".tmp-*"); len(left) != 0 {
			t.Errorf("a failed save leaves no temporary file: %v", left)
		}
	})
	t.Run("the env file cannot be written", func(t *testing.T) {
		installFakeDocker(t)
		o := options(t)
		blockPath(t, o.controlContainer().envFile, true)
		wantErr(t, prepare(t, o, &State{InstallationID: otherInstallation}), "control-postgres.env")
	})
}

func TestPrepareRefusesAnExternalURLThatIsNotPostgres(t *testing.T) {
	o := testOptions(t, t.TempDir())
	o.DatabaseURL = "mysql://127.0.0.1/x"
	_, _, err := prepareResources(t.Context(), o, &State{InstallationID: otherInstallation}, slog.New(slog.DiscardHandler))
	wantErr(t, err, "--database-url-file")
}

func TestAnExternalURLWithoutAPortWaitsOnTheDefaultPort(t *testing.T) {
	addr, err := externalURL("postgres://owner@db.example.test/robotelos", dataURLSource)
	if err != nil || addr != "db.example.test:5432" {
		t.Fatalf("got %q %v", addr, err)
	}
}

func TestOurContainerIsStartedOrRefusedByItsPort(t *testing.T) {
	f := installFakeDocker(t)
	o := withoutControlPlane(containerOptions(t, t.TempDir())).withDefaults()
	o.NoControlPlane = true
	st, err := LoadOrCreateState(o.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	prepare := func() error {
		_, _, err := prepareResources(t.Context(), o, &st, slog.New(slog.DiscardHandler))
		return err
	}
	if err := prepare(); err != nil {
		t.Fatal(err)
	}
	c := f.containers[o.ContainerName]
	c.status = "exited"
	if err := prepare(); err != nil {
		t.Fatal(err)
	}
	if c.status != "running" || !slices.Contains(f.writes(), "start "+c.id) {
		t.Fatalf("a stopped container is started: %v", f.calls)
	}
	f.calls = nil

	c.port = "127.0.0.1:1"
	wantErr(t, prepare(), "--postgres-port 1")
	c.port = "nonsense"
	wantErr(t, prepare(), "cannot read the published port")
	failDocker(f, "port")
	wantErr(t, prepare(), "daemon broke at port")
	wantNoWrites(t, f)
}

func TestDownAndStatusReportDockerFailures(t *testing.T) {
	recordControl := func(st *State) {
		st.ControlContainer = createdRecord("r297-rec-ctl", "r297-rec-ctl-vol")
	}
	for _, prefix := range [][]string{{"version"}, {"container", "inspect"}, {"volume", "inspect"}, {"rm"}, {"volume", "rm"}} {
		t.Run(strings.Join(prefix, " "), func(t *testing.T) {
			f := installFakeDocker(t)
			o := containerOptions(t, t.TempDir())
			writeState(t, o, recordControl)
			f.addContainer("r297-rec-ctl", "running", "r297-rec-ctl-vol", readStateFile(t, o).InstallationID)
			failDocker(f, prefix...)
			wantErr(t, Down(t.Context(), o, true, io.Discard), "daemon broke at "+strings.Join(prefix, " "))
			if st := readStateFile(t, o); st.ControlContainer.zero() {
				t.Error("the record must stay when down failed")
			}
		})
	}
	t.Run("the recorded control container cannot be removed", func(t *testing.T) {
		f := installFakeDocker(t)
		o := containerOptions(t, t.TempDir())
		writeState(t, o, recordControl)
		c := f.addContainer("r297-rec-ctl", "running", "r297-rec-ctl-vol", readStateFile(t, o).InstallationID)
		failDocker(f, "rm", "-f", c.id)
		wantErr(t, Down(t.Context(), o, true, io.Discard), "daemon broke")
		if st := readStateFile(t, o); st.ControlContainer.zero() {
			t.Error("the record must stay when the container stays")
		}
	})
	t.Run("status", func(t *testing.T) {
		f := installFakeDocker(t)
		o := containerOptions(t, t.TempDir())
		writeState(t, o, recordControl)
		f.addContainer("r297-rec-ctl", "exited", "r297-rec-ctl-vol", readStateFile(t, o).InstallationID)
		var out bytes.Buffer
		if err := Status(t.Context(), o, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "control plane PostgreSQL container r297-rec-ctl: exited") {
			t.Errorf("status: %s", out.String())
		}
		failDocker(f, "container", "inspect")
		wantErr(t, Status(t.Context(), o, io.Discard), "daemon broke at container inspect")
	})
}

func TestTheControlPlaneChecksRefuseWhatTheyCannotUse(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()

	noIssuer := o
	noIssuer.IssuerURL = ""
	// Without an issuer the built-in Keycloak is used, so its port has to be one.
	badPort := noIssuer
	badPort.KeycloakPort = 70000
	wantErr(t, validateControlPlane(badPort), "--keycloak-port")
	if err := checkIssuer(t.Context(), "", nil); !errors.Is(err, errNoIssuer) {
		t.Errorf("check: %v", err)
	}
	wantErr(t, CheckControlFlags(noIssuer), "--issuer-url")

	badData := o
	badData.DatabaseURL = "mysql://127.0.0.1/x"
	wantErr(t, checkControlServer(badData), "--database-url-file")

	for addr, want := range map[string]bool{"nonsense": false, "LocalHost:1": true, "[::1]:1": true, "example.test:1": false} {
		if got := loopbackAddr(addr); got != want {
			t.Errorf("loopbackAddr(%q) = %v", addr, got)
		}
	}
}

func TestPrepareControlPlaneFailsInsteadOfWritingAHalfConfig(t *testing.T) {
	const owner = "postgres://postgres:pw@127.0.0.1:5999/robotelos_control"
	for _, tc := range []struct {
		name  string
		owner string
		block func(o Options) (path string, asDir bool)
		want  string
	}{
		{"secret store is a file", owner, func(o Options) (string, bool) { return o.secretStoreDir(), false }, "secret-store"},
		{"owner URL does not parse", "postgres://%zz", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := testOptions(t, t.TempDir()).withDefaults()
			if tc.block != nil {
				path, asDir := tc.block(o)
				blockPath(t, path, asDir)
			}
			_, _, err := prepareControlPlane(o, "bin", tc.owner, State{}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error with %q, got %v", tc.want, err)
			}
			if _, err := os.Stat(filepath.Join(o.configDir(), "control-plane.env")); err == nil {
				t.Error("no config may be written")
			}
		})
	}
}

func TestACredentialKeyThatCannotBeCheckedIsNotReplaced(t *testing.T) {
	o := testOptions(t, t.TempDir())
	o.StateDir += "\x00" // an unusable path: the key is neither there nor missing
	wantErr(t, ensureCredentialKey(o), "check the credential key")
}

func TestStateAndSecretsFailWhereTheDirectoryIsAFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	blockPath(t, file, false)
	if _, err := LoadOrCreateState(file); err == nil {
		t.Error("state under a file must fail")
	}
	wantErr(t, secureDir(filepath.Join(file, "sub")), "create")
	wantErr(t, writeSecret(filepath.Join(file, "sub", "s"), []byte("x")), "create")
}

func TestDoctorWithoutAnIssuerProbeUsesTheOneOfTheOptions(t *testing.T) {
	installFakeDocker(t)
	o := testOptions(t, t.TempDir())
	o.probeIssuer = func(context.Context, string) error { return errors.New("probe of the options ran") }
	probes := DefaultProbes()
	probes.Issuer = nil
	for _, r := range Doctor(t.Context(), o, probes) {
		if r.Name == "identity provider" {
			if r.OK || !strings.Contains(r.Detail, "probe of the options ran") {
				t.Fatalf("result: %+v", r)
			}
			return
		}
	}
	t.Fatal("no identity provider check")
}
