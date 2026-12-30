// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/cli/internal/cliconfig"
	"github.com/robotelos/robotelos/internal/version"
)

const (
	ownerPassword = "ownersecret"
	// controlOwnerPassword is the owner password of the control plane's own (external) PostgreSQL in the tests.
	controlOwnerPassword = "controlownersecret"
	// testClientSecret is a recognisable fake client secret; a test searches for it where it must not be.
	testClientSecret = "client-secret-for-tests"
	testIssuer       = "http://127.0.0.1:1/realms/test" // never contacted: the probe is replaced
	// testControlDatabaseURL is another server than the data database (port 5998, not 5999).
	testControlDatabaseURL = "postgres://postgres:" + controlOwnerPassword + "@127.0.0.1:5998/robotelos_control?sslmode=disable"
)

// testOptions describe a stack on high loopback ports that no test binds: the fakes listen on nothing. The container and volume
// names are random, so that no test, not even one whose Docker seam fails, can touch the real robotelos-dev-* containers.
func testOptions(t *testing.T, dir string) Options {
	t.Helper()
	suffix := randomSuffix(t)
	return Options{
		ContainerName:         "r297-test-data-" + suffix,
		VolumeName:            "r297-test-data-vol-" + suffix,
		ControlContainerName:  "r297-test-control-" + suffix,
		ControlVolumeName:     "r297-test-control-vol-" + suffix,
		KeycloakContainerName: "r297-test-keycloak-" + suffix,
		ControlDatabaseURL:    testControlDatabaseURL,
		ConfigPath:            filepath.Join(dir, "cfg", "config"),
		StateDir:              filepath.Join(dir, "cfg", "dev"),
		ExeDir:                dir,
		LookPath:              func(string) (string, error) { return "", exec.ErrNotFound },
		Own:                   version.Info{Version: "1.2.3"},
		Grace:                 3 * time.Second,
		DatabaseURL:           "postgres://postgres:" + ownerPassword + "@127.0.0.1:5999/robotelos?sslmode=disable",
		HTTPAddr:              "127.0.0.1:18787",
		GRPCAddr:              "off",
		IssuerURL:             testIssuer,
		OIDCClientSecret:      testClientSecret,
		WebAddr:               "127.0.0.1:18790",
		FleetGRPCAddr:         "127.0.0.1:18443",
		ControlAPIAddr:        "127.0.0.1:18444",
		runVersion:            fakeVersion,
		waitDatabase:          func(context.Context, string) error { return nil },
		probeIssuer:           func(context.Context, string) error { return nil },
	}
}

// randomSuffix is a short random hex string for names of the test's own.
func randomSuffix(t *testing.T) string {
	t.Helper()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// syncBuffer is a buffer that the logger of Up and the test may use at once.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type upRun struct {
	cancel context.CancelFunc
	result chan error
	out    *syncBuffer // what Up writes to stdout
	log    *syncBuffer // what Up logs
}

func startUp(t *testing.T, o Options) *upRun {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	r := &upRun{cancel: cancel, result: make(chan error, 1), out: &syncBuffer{}, log: &syncBuffer{}}
	logger := slog.New(slog.NewTextHandler(io.MultiWriter(os.Stderr, r.log), nil))
	go func() {
		r.result <- Up(ctx, o, logger, r.out)
	}()
	t.Cleanup(cancel)
	return r
}

// waitStack waits until both supervised children run and returns their process ids; a failed test does not leave them behind.
func waitStack(t *testing.T, record string) (dataPlane, controlPlane int) {
	t.Helper()
	dataPlane = waitForLine(t, record, dataPlaneBinary)
	controlPlane = waitForLine(t, record, controlPlaneBinary)
	killStrays(t, dataPlane, controlPlane)
	return dataPlane, controlPlane
}

// waitPidFile waits until the pid file names the processes. A process runs, and may have written its line, before dev up names it there.
func waitPidFile(t *testing.T, o Options, pids ...int) {
	t.Helper()
	var last []childPid
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		st, ok, err := readPidFile(o.pidFile())
		if err != nil || !ok {
			continue
		}
		last = st.Children
		if !slices.ContainsFunc(pids, func(pid int) bool {
			return !slices.ContainsFunc(last, func(c childPid) bool { return c.PID == pid })
		}) {
			return
		}
	}
	t.Fatalf("the pid file names %+v, not all of %v", last, pids)
}

func (r *upRun) wait(t *testing.T) error {
	t.Helper()
	select {
	case err := <-r.result:
		return err
	case <-time.After(30 * time.Second):
		t.Fatal("dev up did not return")
		return nil
	}
}

func recorded(t *testing.T, record string) []string {
	t.Helper()
	raw, err := os.ReadFile(record)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// waitForLine waits until the record holds a line of the binary name and returns the process id at its end.
func waitForLine(t *testing.T, record, name string) int {
	t.Helper()
	return waitForPrefix(t, record, name+" ")
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("process %d is still running", pid)
}

func TestUpMigratesCreatesRolesThenStartsTheDataPlaneAndStopsItOnCancel(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	o.runVersion = nil // the real one: the whole start as it is
	r := startUp(t, o)
	pid, cpPid := waitStack(t, record)

	lines := recorded(t, record)
	// The migrations run one after the other, so their lines keep a strict order. The two servers run side by side and each
	// writes its own line when it runs, so those two lines may come in either order; the start order is checked from the log below.
	if len(lines) != 6 || !strings.HasPrefix(lines[0], "robotelos-migrate up ") || !strings.HasPrefix(lines[1], "robotelos-migrate roles ") ||
		!strings.HasPrefix(lines[2], "robotelos-migrate up control ") || !strings.HasPrefix(lines[3], "robotelos-migrate roles ") {
		t.Fatalf("start order must be migrate up and roles on each server, then the two servers: %v", lines)
	}
	var dataPlaneLine, controlPlaneLine string
	for _, l := range lines[4:] {
		switch {
		case strings.HasPrefix(l, dataPlaneBinary+" "):
			dataPlaneLine = l
		case strings.HasPrefix(l, controlPlaneBinary+" "):
			controlPlaneLine = l
		}
	}
	if dataPlaneLine == "" || controlPlaneLine == "" {
		t.Fatalf("after the migrations come one data plane and one control plane line: %v", lines)
	}
	roles := lines[1] + " " + lines[3]
	for _, want := range []string{
		"--role robotelos_dev_app=robotelos_app", "--role robotelos_dev_worker=robotelos_worker", "--role robotelos_dev_engine=robotelos_engine",
		"--role robotelos_dev_web=robotelos_app", "--role robotelos_dev_control=robotelos_control", "--role robotelos_dev_fleet=robotelos_fleet",
		"--password-dir",
	} {
		if !strings.Contains(roles, want) {
			t.Errorf("roles commands lack %q: %s", want, roles)
		}
	}
	if n := strings.Count(roles, "--role "); n != 6 {
		t.Errorf("the two roles calls create the six logins, got %d: %s", n, roles)
	}
	if f := strings.Fields(controlPlaneLine); len(f) != 2 {
		t.Errorf("the control plane takes no arguments: %q", controlPlaneLine)
	}
	// The outputs other programs read stay as they were: token, token file of the gateway, users of the console, the context.
	for _, f := range []string{
		"token", "gateway-tokens.json", "users.json", "state.json", "config/data-plane.env", "logs/data-plane.log", "run/dev.json",
		"config/control-plane.env", "logs/control-plane.log", "credentials/credential-key", "secret-store",
	} {
		if _, err := os.Stat(filepath.Join(o.StateDir, filepath.FromSlash(f))); err != nil {
			t.Errorf("state directory lacks %s: %v", f, err)
		}
	}
	cfg, err := cliconfig.Load(o.ConfigPath)
	if err != nil || cfg.CurrentContext != "dev" {
		t.Fatalf("the context must be registered and current: %+v %v", cfg, err)
	}

	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatalf("a stop by the user is a clean stop: %v", err)
	}
	// Read only after Up has returned: the supervisor logs "started" after the child may already have written its line.
	logged := r.log.String()
	dp, cp := strings.Index(logged, "msg=started process=data-plane "), strings.Index(logged, "msg=started process=control-plane ")
	if dp < 0 || cp < 0 || dp > cp {
		t.Errorf("the supervisor must start the data plane before the control plane (log positions %d, %d):\n%s", dp, cp, logged)
	}
	waitGone(t, pid)
	waitGone(t, cpPid)
	if _, err := os.Stat(o.pidFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the pid file must be removed after a clean stop: %v", err)
	}
}

func TestTheDataPlaneGetsOnlyTheLoginURLsNeverTheOwnerURL(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	o = withoutControlPlane(o) // one migration, so its recorded environment is the data server's
	t.Setenv("ROBOTELOS_DATABASE_URL", "postgres://postgres:"+ownerPassword+"@elsewhere/robotelos")
	t.Setenv("ROBOTELOS_GATEWAY_DATABASE_URL", "postgres://postgres:"+ownerPassword+"@elsewhere/robotelos")
	r := startUp(t, o)
	killStrays(t, waitForLine(t, record, dataPlaneBinary))

	env, err := os.ReadFile(record + ".robotelos-data-plane.env")
	if err != nil {
		t.Fatal(err)
	}
	conf, err := os.ReadFile(filepath.Join(o.StateDir, "config", "data-plane.env"))
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"environment": string(env), "config file": string(conf)} {
		if strings.Contains(body, ownerPassword) || strings.Contains(body, "postgres:") && strings.Contains(body, "@127.0.0.1:5999") && strings.Contains(body, "postgres://postgres") {
			t.Errorf("the owner URL reached the data plane in its %s", name)
		}
		if !strings.Contains(body, "ROBOTELOS_GATEWAY_DATABASE_URL=postgres://robotelos_dev_app:") || !strings.Contains(body, "ROBOTELOS_GATEWAY_WORKER_DATABASE_URL=postgres://robotelos_dev_worker:") {
			t.Errorf("the %s lacks the login URLs of the gateway:\n%s", name, body)
		}
		if strings.Contains(body, "ROBOTELOS_DATABASE_URL=") {
			t.Errorf("the %s holds ROBOTELOS_DATABASE_URL, the variable of the owner", name)
		}
	}
	// The migrate child is the one that needs the owner.
	migrateEnv, err := os.ReadFile(record + ".robotelos-migrate.env")
	if err != nil || !strings.Contains(string(migrateEnv), "ROBOTELOS_DATABASE_URL=postgres://postgres:"+ownerPassword+"@127.0.0.1:5999") {
		t.Fatalf("robotelos-migrate runs as the owner: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(o.StateDir, "config", "data-plane.env"))
		if err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("the config file holds passwords and must be private: %v %v", info, err)
		}
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
}

func TestAVersionMismatchIsRefusedAndNothingStarts(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	fakeBinary(t, dir, "robotelos-data-plane", fakeConfig{Version: versionLine("robotelos-data-plane", "9.9.9"), Record: record, Block: true})
	o := testOptions(t, dir)
	o.runVersion = nil
	err := Up(t.Context(), o, slog.New(slog.NewTextHandler(os.Stderr, nil)), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "robotelos-data-plane") || !strings.Contains(err.Error(), "9.9.9") || !strings.Contains(err.Error(), "1.2.3") {
		t.Fatalf("the refusal must name the binary and both versions: %v", err)
	}
	if lines := recorded(t, record); len(lines) != 0 {
		t.Fatalf("nothing may start, not even the migration: %v", lines)
	}
}

func TestAMissingBinaryNamesItAndTheArchiveToDownload(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "record.txt")
	fakeBinary(t, dir, "robotelos-migrate", fakeConfig{Version: versionLine("robotelos-migrate", "1.2.3"), Record: record})
	err := Up(t.Context(), testOptions(t, dir), slog.New(slog.NewTextHandler(os.Stderr, nil)), &bytes.Buffer{})
	if err == nil {
		t.Fatal("a missing binary must stop dev up")
	}
	want := "https://github.com/robotelos/robotelos/releases/download/v1.2.3/robotelos-server_1.2.3_" + runtime.GOOS + "_" + runtime.GOARCH
	for _, s := range []string{"robotelos-data-plane", want} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("the error lacks %q: %v", s, err)
		}
	}
	if lines := recorded(t, record); len(lines) != 0 {
		t.Fatalf("nothing may start: %v", lines)
	}
}

func TestAChildThatExitsWithAnErrorStopsTheStackAndFailsUp(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	fakeBinary(t, dir, "robotelos-data-plane", fakeConfig{Version: versionLine("robotelos-data-plane", "1.2.3"), Record: record, Exit: 3, FailAfterMs: 300})
	o := testOptions(t, dir)
	err := startUp(t, o).wait(t)
	if err == nil || !strings.Contains(err.Error(), "robotelos-data-plane") {
		t.Fatalf("up must fail and name the child: %v", err)
	}
	if _, statErr := os.Stat(o.pidFile()); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("the pid file must be gone: %v", statErr)
	}
}

func TestDownWorksFromAnotherTerminalAndTwiceIsStillSuccess(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	r := startUp(t, o)
	pid, _ := waitStack(t, record)
	killStrays(t, pid)

	var out bytes.Buffer
	if err := StopProcesses(t.Context(), o, &out); err != nil {
		t.Fatal(err)
	}
	waitGone(t, pid)
	if err := r.wait(t); err != nil {
		t.Fatalf("a stop through dev down is a clean stop of dev up: %v", err)
	}
	if err := StopProcesses(t.Context(), o, &out); err != nil {
		t.Fatalf("the second down must succeed: %v", err)
	}
	if !strings.Contains(out.String(), "not running") {
		t.Fatalf("the second down says there is nothing to stop: %q", out.String())
	}
}

func TestAKilledChildThatIgnoresTheStopSignalIsKilledAfterTheGracePeriod(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	fakeBinary(t, dir, "robotelos-data-plane", fakeConfig{Version: versionLine("robotelos-data-plane", "1.2.3"), Record: record, Block: true, IgnoreStop: true})
	o := testOptions(t, dir)
	o.Grace = 500 * time.Millisecond
	r := startUp(t, o)
	pid, _ := waitStack(t, record)
	killStrays(t, pid)
	start := time.Now()
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	waitGone(t, pid)
	if time.Since(start) < o.Grace {
		t.Fatal("the child was killed before the grace period ended")
	}
}

func TestTheNextUpCleansOrphansOfACrashedCLI(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	orphan, orphanExited := startFake(t, filepath.Join(dir, exeName("robotelos-data-plane")))
	cpOrphan, cpOrphanExited := startFake(t, filepath.Join(dir, exeName("robotelos-control-plane")))
	waitStack(t, record)
	// The CLI that started them is gone: its pid is the one of a process that has ended.
	gone := exec.CommandContext(t.Context(), filepath.Join(dir, exeName("robotelos-migrate")))
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	children := []childPid{{Name: "data-plane", PID: orphan}, {Name: "control-plane", PID: cpOrphan}}
	if err := writePidFile(o.pidFile(), pidState{Supervisor: gone.Process.Pid, Children: children}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}

	r := startUp(t, o)
	pid, cpPid := waitStack(t, record)
	for name, exited := range map[string]<-chan struct{}{"data plane": orphanExited, "control plane": cpOrphanExited} {
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			t.Fatalf("the orphaned %s of the crashed CLI is still running", name)
		}
	}
	if pid == orphan || cpPid == cpOrphan {
		t.Fatal("the new children must be new processes")
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
}

func TestASecondUpWhileTheFirstRunsIsRefused(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	first := startUp(t, o)
	waitStack(t, record)
	files := []string{filepath.Join(o.StateDir, "config", "control-plane.env"), filepath.Join(o.StateDir, "credentials", "credential-key")}
	before := snapshot(t, files...)
	err := Up(t.Context(), o, slog.New(slog.NewTextHandler(os.Stderr, nil)), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("a second up must say the stack runs: %v", err)
	}
	if after := snapshot(t, files...); !reflect.DeepEqual(before, after) {
		t.Fatalf("the refused up changed the files of the running one:\nbefore %v\nafter  %v", before, after)
	}
	if lines := recorded(t, record); len(lines) != 6 {
		t.Fatalf("the refused up started something: %v", lines)
	}
	first.cancel()
	if err := first.wait(t); err != nil {
		t.Fatal(err)
	}
}

func exeName(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

func TestFindBinaryPrefersTheOneNextToTheExecutableThenPATH(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	next := filepath.Join(dir, exeName("robotelos-migrate"))
	if err := os.WriteFile(next, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	onPath := filepath.Join(other, exeName("robotelos-migrate"))
	lookPath := func(name string) (string, error) {
		if name == "robotelos-migrate" {
			return onPath, nil
		}
		return "", exec.ErrNotFound
	}
	if got, err := findBinary("robotelos-migrate", dir, lookPath); err != nil || got != next {
		t.Fatalf("got %q, %v; want the one next to the executable %q", got, err, next)
	}
	if got, err := findBinary("robotelos-migrate", other+"-none", lookPath); err != nil || got != onPath {
		t.Fatalf("got %q, %v; want the one on PATH %q", got, err, onPath)
	}
	if _, err := findBinary("robotelos-data-plane", dir, lookPath); err == nil {
		t.Fatal("a binary that is nowhere is an error")
	}
}

func TestVersionComparison(t *testing.T) {
	line := func(v, commit string) string {
		return "robotelos-migrate " + v + " (commit " + commit + ", built unknown, go1.27)"
	}
	for _, tc := range []struct {
		name    string
		own     version.Info
		out     string
		wantErr bool
	}{
		{"same release", version.Info{Version: "1.2.3"}, line("1.2.3", "abcdef0"), false},
		{"other release", version.Info{Version: "1.2.3"}, line("1.2.4", "abcdef0"), true},
		{"release against dev", version.Info{Version: "1.2.3"}, line("dev", "abcdef0"), true},
		{"dev and dev of the same commit", version.Info{Version: "dev", Commit: "abcdef0123456"}, line("dev", "abcdef0"), false},
		{"dev and dev of another commit", version.Info{Version: "dev", Commit: "1111111222"}, line("dev", "abcdef0"), true},
		{"dev without commits is accepted only if both lack one", version.Info{Version: "dev"}, line("dev", "unknown"), false},
		{"garbage", version.Info{Version: "1.2.3"}, "hello", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkVersion("robotelos-migrate", tc.own, tc.out)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error: %v", err, tc.wantErr)
			}
		})
	}
}

func TestAReusedPidIsNotTreatedAsOurProcess(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	stranger, strangerExited := startFake(t, filepath.Join(dir, exeName("robotelos-data-plane")))
	waitForLine(t, record, dataPlaneBinary)
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	// The pid file names a live process as supervisor and as child, but with a start time that is not theirs: the pids were reused.
	st := pidState{Supervisor: stranger, SupervisorStart: "not-its-start", Children: []childPid{{Name: "robotelos-data-plane", PID: stranger, Start: "not-its-start"}}}
	if err := writePidFile(o.pidFile(), st); err != nil {
		t.Fatal(err)
	}
	r := startUp(t, o)
	waitStack(t, record)
	select {
	case <-strangerExited:
		t.Fatal("a process that only has the pid of a recorded child was killed")
	case <-time.After(300 * time.Millisecond):
	}
	if !identAlive(stranger, mustStart(t, stranger)) || identAlive(stranger, "not-its-start") {
		t.Fatal("identAlive must compare the start time")
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatalf("a reused supervisor pid must not block dev up: %v", err)
	}
}

func mustStart(t *testing.T, pid int) string {
	t.Helper()
	s, err := processStart(pid)
	if err != nil || s == "" {
		t.Fatalf("start time of %d: %q %v", pid, s, err)
	}
	return s
}

// The supervisor owns the children, so it performs the graceful stop when the marker appears: dev down from another terminal cannot
// signal them (a console event reaches only the caller's console). Nothing but the marker is written here.
func TestTheSupervisorStopsItsChildrenGracefullyWhenTheStopMarkerAppears(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	r := startUp(t, o)
	pid, _ := waitStack(t, record)
	killStrays(t, pid)
	st, _, err := readPidFile(o.pidFile())
	if err != nil {
		t.Fatal(err)
	}
	if err := writeStopMarker(o.stopFile(), st); err != nil {
		t.Fatal(err)
	}
	if err := r.wait(t); err != nil {
		t.Fatalf("a stop by the marker is a clean stop: %v", err)
	}
	waitGone(t, pid)
	if _, err := os.Stat(record + ".robotelos-data-plane.graceful"); err != nil {
		t.Fatalf("the child must have seen the stop signal and left by itself, not been killed: %v", err)
	}
}

func TestDownAndStatusNeedNoDockerWithAnExternalDatabase(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	r := startUp(t, o)
	waitStack(t, record)
	t.Setenv("PATH", "") // no docker CLI
	o.DatabaseURL = ""   // the next terminal does not repeat the flag
	var out bytes.Buffer
	if err := Status(t.Context(), o, &out); err != nil || !strings.Contains(out.String(), "external") {
		t.Fatalf("status of an external database needs no Docker: %v\n%s", err, out.String())
	}
	if err := Down(t.Context(), o, false, &out); err != nil {
		t.Fatalf("down of an external database needs no Docker: %v", err)
	}
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	if err := Down(t.Context(), o, false, &out); err != nil {
		t.Fatalf("a second down is still no Docker business: %v", err)
	}
}

// Many dev up commands claim at the same moment, once on an empty state directory and once on a stale file: exactly one wins, and the
// file it wrote is the file that is there afterwards (a cleanup of the stale file must not remove the new file of the winner).
func TestManyClaimsAtOnceLetExactlyOneThrough(t *testing.T) {
	for _, stale := range []bool{false, true} {
		t.Run(map[bool]string{false: "empty", true: "stale file"}[stale], func(t *testing.T) {
			o := testOptions(t, t.TempDir()).withDefaults()
			if stale {
				gone := exec.CommandContext(t.Context(), os.Args[0], "-test.run=NoSuchTest")
				if err := gone.Run(); err != nil {
					t.Fatal(err)
				}
				if err := writePidFile(o.pidFile(), pidState{Supervisor: gone.Process.Pid, SupervisorStart: "gone"}); err != nil {
					t.Fatal(err)
				}
			}
			const n = 32
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			sups := make([]*supervisor, n)
			errs := make([]error, n)
			barrier := make(chan struct{})
			var wg sync.WaitGroup
			for i := range sups {
				sups[i] = newSupervisor(o, logger)
				wg.Go(func() {
					<-barrier
					errs[i] = sups[i].claim(t.Context(), false)
				})
			}
			close(barrier)
			wg.Wait()
			winner := -1
			for i, err := range errs {
				if err == nil {
					if winner >= 0 {
						t.Fatalf("two claims succeeded: %d and %d", winner, i)
					}
					winner = i
				}
			}
			if winner < 0 {
				t.Fatalf("no claim succeeded: %v", errs)
			}
			st, ok, err := readPidFile(o.pidFile())
			if err != nil || !ok || st.Claim == "" || st.Claim != sups[winner].claimed.Claim {
				t.Fatalf("the file must be the winner's: %+v ok=%v err=%v", st, ok, err)
			}
		})
	}
}

// dev down while dev up is still migrating: the supervisor ends the startup itself, the file of the live supervisor stays until it is gone,
// a second dev up in that window is refused, and no data plane starts.
func TestDownDuringTheStartupStopsTheSupervisorAndNothingIsRemovedUnderIt(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	fakeBinary(t, dir, "robotelos-migrate", fakeConfig{Version: versionLine("robotelos-migrate", "1.2.3"), Record: record, Block: true})
	o := testOptions(t, dir)
	r := startUp(t, o)
	killStrays(t, waitForPrefix(t, record, "robotelos-migrate up"))

	before, err := os.ReadFile(o.pidFile())
	if err != nil {
		t.Fatalf("the claim must exist during the startup: %v", err)
	}
	err = Up(t.Context(), o, slog.New(slog.NewTextHandler(io.Discard, nil)), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("a second dev up during the startup is refused: %v", err)
	}
	if after, err := os.ReadFile(o.pidFile()); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("the refused dev up touched the file of the live one: %v", err)
	}
	if err := Down(t.Context(), o, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	// This holds because release removes the pid file first, and Down returns only once the file is gone.
	if _, err := os.Stat(o.pidFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the pid file must be gone right after Down returns: %v", err)
	}
	select {
	case err := <-r.result:
		if err != nil {
			t.Fatalf("a stop during the startup is a clean stop: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the supervisor did not exit after dev down")
	}
	for _, l := range recorded(t, record) {
		if strings.HasPrefix(l, "robotelos-data-plane") {
			t.Fatalf("the data plane must not start after a stop: %v", recorded(t, record))
		}
	}
	if _, err := os.Stat(o.pidFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the file is removed once the supervisor is gone: %v", err)
	}
	if _, err := os.Stat(o.stopFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the marker is consumed: %v", err)
	}
}

// waitForPrefix is waitForLine for any prefix.
func waitForPrefix(t *testing.T, record, prefix string) int {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		for _, l := range recorded(t, record) {
			if strings.HasPrefix(l, prefix) {
				pid, err := strconv.Atoi(l[strings.LastIndex(l, " ")+1:])
				if err != nil {
					t.Fatal(err)
				}
				return pid
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no line %q in %v", prefix, recorded(t, record))
	return 0
}

// A reader never sees a half-written pid file.
func TestAPidFileIsNeverSeenHalfWritten(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, _, err := readPidFile(o.pidFile()); err != nil {
				t.Errorf("a reader saw a broken file: %v", err)
				return
			}
			// A reader that never lets go of the file would starve the remover on Windows; real readers poll.
			time.Sleep(200 * time.Microsecond)
		}
	})
	for range 200 {
		if err := createPidFile(o.pidFile(), pidState{Supervisor: 1, SupervisorStart: strings.Repeat("x", 4096)}); err != nil {
			t.Fatal(err)
		}
		// Windows refuses to remove a file that the reader has open at this moment: the production helper tries again.
		// The test removes the file only to start the next round, so it may wait longer than the 100 ms of production code.
		var rmErr error
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			if rmErr = retryFS(func() error { return os.Remove(o.pidFile()) }); rmErr == nil {
				break
			}
		}
		if rmErr != nil {
			t.Fatal(rmErr)
		}
	}
	close(stop)
	wg.Wait()
}

// withoutControlPlane clears every control plane setting: the stack of main, the data plane alone.
func withoutControlPlane(o Options) Options {
	o.IssuerURL, o.OIDCClientSecret, o.WebAddr, o.FleetGRPCAddr, o.ControlAPIAddr, o.ControlDatabaseURL = "", "", "", "", "", ""
	return o
}
