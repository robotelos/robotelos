// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/internal/filelock"
	"github.com/robotelos/robotelos/internal/version"
)

// releaseBase is where the release archives are published.
const releaseBase = "https://github.com/robotelos/robotelos/releases"

// archiveHint says which archive holds the server binaries of version v for this machine.
func archiveHint(v string) string {
	if v == "" || v == "dev" {
		return "this robotelos is an unstamped development build; build the server binaries from the same commit, or take a release from " + releaseBase
	}
	ext := "tar.gz"
	if runtime.GOOS == "windows" {
		ext = "zip"
	}
	return fmt.Sprintf("download %s/download/v%s/robotelos-server_%s_%s_%s.%s and unpack it next to robotelos or onto PATH",
		releaseBase, v, v, runtime.GOOS, runtime.GOARCH, ext)
}

// findBinary looks for name next to the executable, then on PATH.
func findBinary(name, exeDir string, lookPath func(string) (string, error)) (string, error) {
	file := name
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	if exeDir != "" {
		p := filepath.Join(exeDir, file)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
	}
	p, err := lookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s is neither next to the robotelos executable nor on PATH", name)
	}
	return p, nil
}

var versionLineRe = regexp.MustCompile(`^(\S+) (\S+) \(commit (\S+?),`)

// checkVersion compares the --version line of a binary with this CLI. A release build matches on the version. An unstamped build
// reports "dev" and then the commit decides: two development builds of different commits are different builds. A development
// build and a release never match.
func checkVersion(name string, own version.Info, line string) error {
	m := versionLineRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return fmt.Errorf("%s printed %q for --version, which is not a Robotelos version line", name, strings.TrimSpace(line))
	}
	gotName, gotVersion, gotCommit := m[1], m[2], m[3]
	if gotName != name {
		return fmt.Errorf("%s reports itself as %s", name, gotName)
	}
	if gotVersion != own.Version {
		return fmt.Errorf("%s is version %s but this robotelos is version %s", name, gotVersion, own.Version)
	}
	if own.Version == "dev" && shortCommit(own.Commit) != shortCommit(gotCommit) {
		return fmt.Errorf("%s is a development build of commit %s but this robotelos is commit %s", name, shortCommit(gotCommit), shortCommit(own.Commit))
	}
	return nil
}

func shortCommit(c string) string {
	if c == "" {
		return "unknown"
	}
	if len(c) > 7 {
		return c[:7]
	}
	return c
}

// resolveBinaries finds every named binary and refuses the whole start when one is missing or has another version, before
// anything is started.
func resolveBinaries(ctx context.Context, o Options, names ...string) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range names {
		p, err := findBinary(name, o.ExeDir, o.LookPath)
		if err != nil {
			return nil, fmt.Errorf("%w; %s", err, archiveHint(o.Own.Version))
		}
		raw, err := o.runVersion(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("run %s --version: %w", p, err)
		}
		if err := checkVersion(name, o.Own, string(raw)); err != nil {
			return nil, fmt.Errorf("%w (%s); %s", err, p, archiveHint(o.Own.Version))
		}
		out[name] = p
	}
	return out, nil
}

func runVersion(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, "--version").Output() //nolint:wrapcheck // the caller adds the context
}

// Spec describes one supervised process. The environment is the whole configuration: of the variables of the CLI's own
// environment only those that do not start with ROBOTELOS_ are passed on.
type Spec struct {
	Name    string
	Path    string
	Args    []string
	Env     map[string]string
	LogPath string
}

// linkFile is os.Link; a test replaces it.
var linkFile = os.Link

// fsRetryLimit is how long retryFS tries in total, and fsRetryStep the pause between two tries.
const (
	fsRetryLimit = 100 * time.Millisecond
	fsRetryStep  = 5 * time.Millisecond
)

// retryFS runs a file operation under run/ again for a moment when Windows reports that another process has the file open
// (access denied, sharing or lock violation). On Unix it never retries.
func retryFS(op func() error) error { return retryFSIf(retryableFS, op) }

// retryFSIf is retryFS with the predicate given. A file that already exists is never retried: that answer is final.
func retryFSIf(retryable func(error) bool, op func() error) error {
	deadline := time.Now().Add(fsRetryLimit)
	for {
		err := op()
		if err == nil || errors.Is(err, os.ErrExist) || !retryable(err) || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(fsRetryStep)
	}
}

func removeFile(path string) error { return retryFS(func() error { return os.Remove(path) }) }

func readFileRetry(path string) (raw []byte, err error) {
	err = retryFS(func() error {
		var e error
		raw, e = os.ReadFile(path)
		return e //nolint:wrapcheck // the callers add the context
	})
	return raw, err
}

// readPidFile returns ok=false when there is no pid file.
func readPidFile(path string) (st pidState, ok bool, err error) {
	raw, err := readFileRetry(path)
	if errors.Is(err, os.ErrNotExist) {
		return pidState{}, false, nil
	}
	if err != nil {
		return pidState{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return pidState{}, false, fmt.Errorf("parse %s: %w; delete it if no stack is running", path, err)
	}
	return st, true, nil
}

type supervisor struct {
	claimed  pidState
	stopSeen atomic.Bool // dev down asked for the stop
	o        Options
	logger   *slog.Logger
}

func newSupervisor(o Options, logger *slog.Logger) *supervisor {
	return &supervisor{o: o, logger: logger}
}

// childEnv is the environment of a child: the CLI's environment without ROBOTELOS_ variables (a database URL of the owner
// must not leak into a child that has no use for it) plus the explicit values.
func childEnv(extra map[string]string) []string {
	var out []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(strings.ToUpper(kv), "ROBOTELOS_") {
			continue
		}
		out = append(out, kv)
	}
	for _, k := range sortedKeys(extra) {
		out = append(out, k+"="+extra[k])
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func openLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the log %s: %w", path, err)
	}
	return f, nil
}

// runOnce runs a command to its end, with its output in logs/<name>.log. It runs under ctx: a cancelled start kills it.
func (s *supervisor) runOnce(ctx context.Context, name, path string, args []string, env map[string]string) error {
	logPath := filepath.Join(s.o.logDir(), name+".log")
	lf, err := openLog(logPath)
	if err != nil {
		return err
	}
	defer func() { _ = lf.Close() }()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = childEnv(env)
	cmd.Stdout, cmd.Stderr = lf, lf
	s.logger.Info("running", "command", filepath.Base(path), "args", args[0])
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s failed: %w (see %s)", filepath.Base(path), args[0], err, logPath)
	}
	return nil
}

func exitReason(err error) string {
	if err == nil {
		return "status 0"
	}
	return err.Error()
}

// waitDead polls until the process is gone, the time is up or ctx ends.
func waitDead(ctx context.Context, pid int, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for alive(pid) {
		if time.Now().After(deadline) || ctx.Err() != nil {
			return false
		}
		time.Sleep(25 * time.Millisecond)
	}
	return true
}

// pidState is the content of run/dev.json: who supervises, and the children in start order. Every process is recorded with its start
// time, because a process id alone can be reused by an unrelated process after a crash.
type pidState struct {
	Supervisor      int        `json:"supervisor"`
	SupervisorStart string     `json:"supervisorStart,omitempty"`
	Claim           string     `json:"claim,omitempty"` // one id per dev up, so that two of them in one process still differ
	Children        []childPid `json:"children"`
}

type childPid struct {
	Name  string `json:"name"`
	PID   int    `json:"pid"`
	Start string `json:"start,omitempty"`
}

// identAlive reports whether the process with this id runs and is the one that was recorded. An empty start time (a record
// without one) falls back to the id alone.
func identAlive(pid int, start string) bool {
	if !alive(pid) {
		return false
	}
	if start == "" {
		return true
	}
	got, err := processStart(pid)
	return err == nil && got == start
}

// externalMarker records that the database is not our container, so down and status need no Docker.
func (o Options) externalMarker() string { return filepath.Join(o.StateDir, "external-database") }

func (o Options) externalDatabase() bool {
	if o.DatabaseURL != "" {
		return true
	}
	_, err := os.Stat(o.externalMarker())
	return err == nil
}

type child struct {
	spec  Spec
	cmd   *exec.Cmd
	log   *os.File
	start string
	done  chan struct{}
	err   error
}

func pidsOf(cs []*child) []childPid {
	out := make([]childPid, 0, len(cs))
	for _, c := range cs {
		out = append(out, childPid{Name: c.spec.Name, PID: c.cmd.Process.Pid, Start: c.start})
	}
	return out
}

// stopPids stops children in reverse order: the stop signal, the grace period, then a kill. A process that is not the recorded one
// (its id was reused) is left alone.
func stopPids(ctx context.Context, children []childPid, grace time.Duration, logger *slog.Logger) {
	for _, c := range slices.Backward(children) {
		if !identAlive(c.PID, c.Start) {
			continue
		}
		if err := terminate(c.PID); err != nil {
			logger.Warn("the stop signal failed", "process", c.Name, "pid", c.PID, "error", err)
		}
		if waitDead(ctx, c.PID, grace) {
			continue
		}
		logger.Warn("the process did not stop in time; killing it", "process", c.Name, "pid", c.PID, "grace", grace)
		if err := forceKill(c.PID); err != nil {
			logger.Warn("kill failed", "process", c.Name, "pid", c.PID, "error", err)
		}
		waitDead(ctx, c.PID, 10*time.Second)
	}
}

// processLines describe the supervised processes for dev status.
func processLines(o Options) []string {
	st, ok, err := readPidFile(o.pidFile())
	if err != nil {
		return []string{"processes: " + err.Error()}
	}
	if !ok {
		return []string{"processes: not running"}
	}
	var out []string
	for _, c := range st.Children {
		state := "stopped"
		if identAlive(c.PID, c.Start) {
			state = "running"
		}
		out = append(out, fmt.Sprintf("process %s (pid %d): %s", c.Name, c.PID, state))
	}
	return out
}

// writePidFile replaces the file atomically: the content is complete before it becomes visible.
func writePidFile(path string, st pidState) error {
	tmp, err := writeTempPidFile(path, st)
	if err != nil {
		return err
	}
	if err := retryFS(func() error { return os.Rename(tmp, path) }); err != nil {
		_ = removeFile(tmp)
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// writeTempPidFile writes the state to a new file next to path and returns its name.
func writeTempPidFile(path string, st pidState) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode the pid file: %w", err)
	}
	return writeTempFile(path, raw)
}

// writeTempFile writes data to a new owner-only file next to path and returns its name.
func writeTempFile(path string, data []byte) (string, error) {
	var f *os.File
	if err := retryFS(func() error {
		var e error
		f, e = os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
		return e //nolint:wrapcheck // wrapped by the caller below
	}); err != nil {
		return "", fmt.Errorf("create a temporary file for %s: %w", path, err)
	}
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = removeFile(f.Name())
		return "", fmt.Errorf("write %s: %w", f.Name(), werr)
	}
	return f.Name(), nil
}

// createPidFile creates the file only if it does not exist (os.ErrExist otherwise), and a reader never sees it incomplete: the content is
// written to a temporary file first and the file appears with a hard link, which fails when the name is taken.
func createPidFile(path string, st pidState) error {
	tmp, err := writeTempPidFile(path, st)
	if err != nil {
		return err
	}
	defer func() { _ = removeFile(tmp) }()
	if err := retryFS(func() error { return linkFile(tmp, path) }); err != nil {
		if hardLinkUnsupported(err) {
			return fmt.Errorf("create %s: the run directory must support hard links: %w", path, err)
		}
		return fmt.Errorf("create %s: %w", path, err)
	}
	return nil
}

// stopMarker is run/stop. It names the supervisor it is for, so a marker left for an earlier stack means nothing to a later one.
func writeStopMarker(path string, supervisor pidState) error {
	raw, err := json.Marshal(pidState{Supervisor: supervisor.Supervisor, SupervisorStart: supervisor.SupervisorStart, Claim: supervisor.Claim})
	if err != nil {
		return fmt.Errorf("encode the stop marker: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	tmp, err := writeTempFile(path, raw) // complete before it becomes visible: the watcher never reads half of it
	if err != nil {
		return err
	}
	if err := retryFS(func() error { return os.Rename(tmp, path) }); err != nil {
		_ = removeFile(tmp)
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// markerState is what stopNames finds in run/stop.
type markerState int

const (
	markerAbsent     markerState = iota // there is no file
	markerUnreadable                    // it exists but cannot be read now: leave it alone
	markerCorrupt                       // it was read but is not a marker: a leftover that may be deleted
	markerOther                         // it names another supervisor
	markerOurs                          // it names this supervisor
)

// stopNames tells whether the marker exists, can be read, parses, and is meant for this supervisor.
func stopNames(path string, self pidState) markerState {
	raw, err := readFileRetry(path)
	if errors.Is(err, os.ErrNotExist) {
		return markerAbsent
	}
	if err != nil {
		return markerUnreadable
	}
	var m pidState
	if json.Unmarshal(raw, &m) != nil {
		return markerCorrupt
	}
	if m.Supervisor == self.Supervisor && m.SupervisorStart == self.SupervisorStart && m.Claim == self.Claim {
		return markerOurs
	}
	return markerOther
}

func sameClaim(a, b pidState) bool {
	return a.Supervisor == b.Supervisor && a.SupervisorStart == b.SupervisorStart && a.Claim == b.Claim
}

// claim takes the pid file, atomically: the file is created exclusively, complete, and names this claim before anything else starts, so
// a second dev up (even one during the migrations) is refused and cannot touch the first one's file. A stale file (its supervisor is gone)
// is cleaned up first: its children are stopped, and the file is removed only if it still has the stale content.
func (s *supervisor) claim(ctx context.Context, external bool) error {
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return fmt.Errorf("make a claim id: %w", err)
	}
	self := pidState{Supervisor: os.Getpid(), Claim: hex.EncodeToString(nonce)}
	if start, err := processStart(self.Supervisor); err == nil {
		self.SupervisorStart = start
	}
	var stopped *pidState // the stale state whose children this claim has stopped already
	for attempt := 0; ; attempt++ {
		if attempt >= 5 {
			return fmt.Errorf("another robotelos dev up is starting: %w", os.ErrExist)
		}
		stale, err := s.createOrFindStale(ctx, self, stopped)
		if err != nil {
			return err
		}
		if stale == nil {
			break
		}
		s.logger.Warn("the last robotelos dev up did not stop cleanly; stopping what it left behind", "children", len(stale.Children))
		// Outside the lock: stopping takes up to the grace period for each child. stopPids checks the identity of every process, so two
		// claimers stopping the same children do no harm.
		stopPids(ctx, stale.Children, s.o.Grace, s.logger)
		stopped = stale
	}
	s.claimed = self
	// A marker for another supervisor is a leftover; one that names this claim stays: dev down may have written it already.
	// An unreadable one is kept: it cannot be judged.
	if m := stopNames(s.o.stopFile(), self); m == markerOther || m == markerCorrupt {
		if err := removeFile(s.o.stopFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove the old stop marker: %w", err)
		}
	}
	if external {
		return writeSecret(s.o.externalMarker(), []byte("external\n"))
	}
	if err := os.Remove(s.o.externalMarker()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove the external database marker: %w", err)
	}
	return nil
}

// createOrFindStale is the critical section of claim, under the run lock: it creates the pid file, and when one is there already it
// refuses a live supervisor, removes the stale file once its children are stopped (stopped is that state), and otherwise returns the stale
// state so that the caller stops its children outside the lock. It returns nil when this claim's file exists.
func (s *supervisor) createOrFindStale(ctx context.Context, self pidState, stopped *pidState) (*pidState, error) {
	lock, err := lockRun(ctx, s.o, "another robotelos dev up is starting")
	if err != nil {
		return nil, err
	}
	defer func() { _ = lock.Release() }()
	for range 5 {
		err := createPidFile(s.o.pidFile(), self)
		if err == nil {
			return nil, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		st, ok, rerr := readPidFile(s.o.pidFile())
		if rerr != nil {
			return nil, rerr
		}
		if !ok {
			continue // it went away between the two calls: try again
		}
		if identAlive(st.Supervisor, st.SupervisorStart) {
			return nil, fmt.Errorf("a local stack is already running (robotelos dev up, pid %d); stop it with robotelos dev down", st.Supervisor)
		}
		if stopped == nil || !reflect.DeepEqual(st, *stopped) {
			return &st, nil
		}
		if err := s.removeStale(st); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("another robotelos dev up is starting: %w", os.ErrExist)
}

// removeStale removes the stale file, but only if it still has the stale content. The caller holds the run lock: every claimer and dev down
// creates, removes or replaces the file only under it, so what is read here is what is removed. Once a file is there, the exclusive create
// (createPidFile, the second guard) cannot replace it either.
func (s *supervisor) removeStale(stale pidState) error {
	got, ok, err := readPidFile(s.o.pidFile())
	if err != nil {
		return err
	}
	if !ok || !reflect.DeepEqual(got, stale) {
		return nil // gone or replaced: not ours to remove
	}
	if err := removeFile(s.o.pidFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove the stale pid file: %w", err)
	}
	return nil
}

// update and release take no run lock: the pid file that names this claim is written and removed only by this live supervisor. A claimer
// or dev down touches the file only when its supervisor is gone, and then it is not this one.
//
// update writes the children into the file, but only while the file still names this claim: no blind overwrite.
func (s *supervisor) update(children []childPid) error {
	st, ok, err := readPidFile(s.o.pidFile())
	if err != nil {
		return err
	}
	if !ok || !sameClaim(st, s.claimed) {
		return errors.New("the pid file no longer names this robotelos dev up (it was removed or taken over); stopping")
	}
	st.Children = children
	return writePidFile(s.o.pidFile(), st)
}

// release removes the stop marker and the pid file, but only while they still name this claim.
func (s *supervisor) release() {
	if s.claimed.Supervisor == 0 {
		return
	}
	if stopNames(s.o.stopFile(), s.claimed) == markerOurs {
		_ = removeFile(s.o.stopFile())
	}
	st, ok, err := readPidFile(s.o.pidFile())
	if err != nil || !ok || !sameClaim(st, s.claimed) {
		return
	}
	if err := removeFile(s.o.pidFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.logger.Warn("remove the pid file", "error", err)
	}
}

// watchStop cancels the stack (the whole startup and the supervision) when robotelos dev down writes a marker that names this claim.
// The supervisor, not dev down, stops what it started: it owns the children, and a console event from another terminal would not reach them.
func (s *supervisor) watchStop(ctx context.Context, cancel context.CancelFunc) {
	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			if stopNames(s.o.stopFile(), s.claimed) == markerOurs { // unreadable counts as not yet: keep watching
				s.stopSeen.Store(true)
				cancel()
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// run starts the processes in order and supervises them. It returns nil when ctx ends (the user, or dev down through watchStop) and an
// error when a child exits by itself. Whatever the reason, the children are stopped in reverse order and the pid file is removed.
func (s *supervisor) run(ctx context.Context, specs []Spec) (err error) {
	job, err := newJob()
	if err != nil {
		return err
	}
	defer job.close()
	var started []*child
	defer func() {
		stopPids(context.WithoutCancel(ctx), pidsOf(started), s.o.Grace, s.logger)
		for _, c := range started {
			<-c.done
			_ = c.log.Close()
		}
		s.release()
	}()

	exited := make(chan *child, len(specs))
	for _, spec := range specs {
		if ctx.Err() != nil {
			return nil
		}
		lf, err := openLog(spec.LogPath)
		if err != nil {
			return err
		}
		// Not tied to ctx: a cancelled ctx stops the children in order, with the grace period, through stopPids.
		cmd := exec.CommandContext(context.WithoutCancel(ctx), spec.Path, spec.Args...)
		cmd.Env = childEnv(spec.Env)
		cmd.Stdout, cmd.Stderr = lf, lf
		prepare(cmd)
		if err := cmd.Start(); err != nil {
			_ = lf.Close()
			return fmt.Errorf("start %s: %w", spec.Name, err)
		}
		c := &child{spec: spec, cmd: cmd, log: lf, done: make(chan struct{})}
		c.start, _ = processStart(cmd.Process.Pid) // empty when unreadable: the record then falls back to the id
		started = append(started, c)
		if err := job.assign(cmd.Process); err != nil {
			s.logger.Warn("the process could not join the job object; it will not die with the CLI", "process", spec.Name, "error", err)
		}
		go func() {
			c.err = cmd.Wait()
			close(c.done)
			exited <- c
		}()
		if err := s.update(pidsOf(started)); err != nil {
			return err
		}
		s.logger.Info("started", "process", spec.Name, "pid", cmd.Process.Pid, "log", spec.LogPath)
	}

	select {
	case <-ctx.Done():
		return nil
	case c := <-exited:
		if s.stopSeen.Load() {
			return nil
		}
		return fmt.Errorf("%s exited by itself (%v); the stack is stopped, see %s", filepath.Base(c.spec.Path), exitReason(c.err), c.spec.LogPath)
	}
}

// removeStalePidFile removes the pid file of a supervisor that is gone, under the run lock and only while it still names st: a new dev up
// may have taken the name since dev down read it, and its file must stay.
func removeStalePidFile(ctx context.Context, o Options, st pidState) error {
	lock, err := lockRun(ctx, o, "a robotelos dev command is busy with the run directory")
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()
	cur, ok, err := readPidFile(o.pidFile())
	if err != nil || !ok || !sameClaim(cur, st) {
		return nil //nolint:nilerr // unreadable or replaced: not the file dev down read, so it stays
	}
	beforeDownRemove() // test seam: the window between the re-read and the remove
	if err := removeFile(o.pidFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove the pid file: %w", err)
	}
	return nil
}

// stopFromPidFile is dev down for the processes. With a live supervisor it writes the stop marker that names it and waits until the supervisor
// has released the file (or died). It never removes the file of a live supervisor: only when the wait ran out it says so, kills the supervisor
// by its checked identity and removes the file after the process is gone.
func stopFromPidFile(ctx context.Context, o Options, stdout io.Writer) error {
	st, ok, err := readPidFile(o.pidFile())
	if err != nil {
		return err
	}
	if !ok {
		_, _ = fmt.Fprintln(stdout, "no local stack processes are running (not running)")
		return nil
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	supervisorUp := func() bool {
		cur, ok, err := readPidFile(o.pidFile())
		return err == nil && ok && sameClaim(cur, st) && identAlive(st.Supervisor, st.SupervisorStart)
	}
	if identAlive(st.Supervisor, st.SupervisorStart) {
		if err := writeStopMarker(o.stopFile(), st); err != nil {
			return err
		}
		// The supervisor needs the grace period for each child; allow for them all and some slack.
		deadline := time.Now().Add(time.Duration(len(st.Children)+1)*o.Grace + 5*time.Second)
		for supervisorUp() && time.Now().Before(deadline) && ctx.Err() == nil {
			time.Sleep(50 * time.Millisecond)
		}
		if supervisorUp() {
			_, _ = fmt.Fprintf(stdout, "the supervisor (pid %d) did not stop in time; killing it\n", st.Supervisor)
			if err := killProcess(st.Supervisor); err != nil {
				return fmt.Errorf("kill the supervisor %d: %w", st.Supervisor, err)
			}
			if !waitDead(ctx, st.Supervisor, 10*time.Second) {
				return fmt.Errorf("the supervisor %d is still running; its files stay", st.Supervisor)
			}
		}
	}
	// Whatever is left of the children (the supervisor was killed or had crashed) is stopped here.
	stopPids(ctx, st.Children, o.Grace, logger)
	for _, c := range slices.Backward(st.Children) {
		_, _ = fmt.Fprintf(stdout, "stopped %s (pid %d)\n", c.Name, c.PID)
	}
	// The supervisor is gone now. Its own release has removed the file; if it could not, remove it, but only the file that was ours to read.
	if err := removeStalePidFile(ctx, o, st); err != nil {
		return err
	}
	if stopNames(o.stopFile(), st) == markerOurs { // an unreadable marker stays
		_ = removeFile(o.stopFile())
	}
	return nil
}

// beforeDownRemove is a test seam: it runs between dev down's last look at a stale pid file and its removal, where a new dev up may take over.
var beforeDownRemove = func() {}

// runLockWait is how long a dev up or dev down waits for the run lock. The lock is held for a few file operations only (never while
// children are stopped), so a holder that does not let go in this time has hung.
var runLockWait = 10 * time.Second

const runLockPoll = 10 * time.Millisecond

// lockRun takes the run lock, <run dir>/dev.lock, which guards every removal of a stale pid file. The file is never deleted (deleting it
// would let two holders lock two different files). Each call opens its own handle, so holders in one process exclude each other too, and
// the kernel releases the lock when a holder dies. timeoutMsg is the error text when the lock stays taken.
func lockRun(ctx context.Context, o Options, timeoutMsg string) (*filelock.Lock, error) {
	return lockFileWait(ctx, filepath.Join(o.runDir(), "dev.lock"), runLockWait, timeoutMsg)
}

// lockFileWait takes the lock on path, making its directory, and waits up to wait for another holder.
func lockFileWait(ctx context.Context, path string, wait time.Duration, timeoutMsg string) (*filelock.Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create the directory of the lock: %w", err)
	}
	deadline := time.Now().Add(wait)
	for {
		l, err := filelock.Try(path)
		if err == nil {
			return l, nil
		}
		if !errors.Is(err, filelock.ErrHeld) {
			return nil, fmt.Errorf("take the lock: %w", err)
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("%s: %w", timeoutMsg, err)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for the lock: %w", ctx.Err())
		case <-time.After(runLockPoll):
		}
	}
}
