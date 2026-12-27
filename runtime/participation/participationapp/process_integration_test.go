//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/proxy"
	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The built binary of robotelos-participation runs as a child process against a real PostgreSQL with real logins and a fake ARI server
// of this test. The times are shorter than the lab's, within the rules between them, so that the file runs in about a minute.

const (
	// The three secrets of a child. No output of a child may hold one of them.
	callsPassword  = "pw-of-the-calls-3b7d"
	searchPassword = "pw-of-the-search-81ca"
	ariPassword    = "pw-of-the-ari-5e09"

	labInstallation = "labx"
	labProvider     = "media-lab"
	// foreignPrefix is the resource prefix of another installation on the same media server.
	foreignPrefix = "rbt-othr-"

	// childWait bounds each wait for a child or for the database to show a result.
	childWait = time.Minute
	// stopWait bounds the stop of a child after SIGTERM: the package doc says 24 s at most, and an idle one needs far less.
	stopWait = 15 * time.Second
	// ariTimeout is the timeout of the ARI client of a child, which a killed child has to be faster than.
	ariTimeout = 5 * time.Second
)

// labTiming is what the children are told, in settings. The lease is as long as in realTiming of the call tests.
var labTiming = participationstore.Timing{
	Lease: 5 * time.Second, Margin: time.Second, Command: time.Second, Settle: 300 * time.Millisecond, LockTimeout: 10 * time.Second,
}

// ---- the built binary

var (
	buildOnce sync.Once
	builtPath string
	builtErr  error
)

// binary builds robotelos-participation once per test run into a directory that main_integration_test.go removes at the end.
func binary(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "robotelos-participation-test-") //nolint:usetesting // the binary is used by all tests and removed after the last one
		if err != nil {
			builtErr = err
			return
		}
		binaryDir = dir
		name := "robotelos-participation"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		root, err := filepath.Abs("../../..") // this package is runtime/participation/participationapp
		if err != nil {
			builtErr = err
			return
		}
		cmd := exec.CommandContext(context.Background(), "go", "build", "-o", filepath.Join(dir, name), "./cmd/robotelos-participation")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			builtErr = fmt.Errorf("go build: %w\n%s", err, out)
			return
		}
		builtPath = filepath.Join(dir, name)
	})
	if builtErr != nil {
		t.Fatal(builtErr)
	}
	return builtPath
}

// ---- the fake ARI server

type ariRequest struct{ method, path, user string }

// fakeARI speaks what asterisk.Client asks: list, get and delete of channels. It checks the basic authentication and records each
// request.
type fakeARI struct {
	*httptest.Server
	mu       sync.Mutex
	channels map[string]bool
	log      []ariRequest
	users    map[string]bool
	badAuth  int
	// holdNext makes the next delete wait, until the test ends or the client goes away. held gets the user of that request.
	holdNext atomic.Bool
	held     chan string
	// mode is a persistent behavior of the whole server, set by setMode: it stays until the test ends, when release frees what hangs.
	mode    atomic.Int32
	release chan struct{}
}

// The modes of the fake ARI server. mediaKeeps answers ok to a removal and keeps the channel; mediaHangs does not answer at all.
const (
	mediaWorks int32 = iota
	mediaKeeps
	mediaHangs
)

func newFakeARI(t *testing.T) *fakeARI {
	t.Helper()
	f := &fakeARI{channels: map[string]bool{}, users: map[string]bool{}, held: make(chan string, 1), release: make(chan struct{})}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(func() {
		close(f.release) // what hangs in a mode goes free before the server waits for its requests
		f.CloseClientConnections()
		f.Close()
		if f.badAuthCount() != 0 {
			t.Errorf("the fake ARI server refused %d requests for their credentials", f.badAuthCount())
		}
	})
	return f
}

func (f *fakeARI) serve(w http.ResponseWriter, r *http.Request) {
	user, password, ok := r.BasicAuth()
	f.mu.Lock()
	allowed := ok && password == ariPassword && f.users[user]
	if !allowed {
		f.badAuth++
	}
	f.log = append(f.log, ariRequest{r.Method, r.URL.Path, user})
	f.mu.Unlock()
	if !allowed {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if f.mode.Load() == mediaHangs {
		select {
		case <-f.release:
		case <-r.Context().Done():
		}
		return
	}
	rest, found := strings.CutPrefix(r.URL.Path, "/ari/channels")
	id := strings.TrimPrefix(rest, "/")
	switch {
	case !found:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet && id == "":
		f.mu.Lock()
		list := []map[string]string{}
		for name := range f.channels {
			list = append(list, map[string]string{"id": name, "name": "PJSIP/test"})
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(list)
	case r.Method == http.MethodGet:
		if f.has(id) {
			_, _ = w.Write([]byte("{}"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodDelete:
		if f.holdNext.CompareAndSwap(true, false) {
			f.held <- user
			<-r.Context().Done() // until the client goes away or the server closes
			return
		}
		f.mu.Lock()
		existed := f.channels[id]
		if f.mode.Load() != mediaKeeps {
			delete(f.channels, id)
		}
		f.mu.Unlock()
		if existed {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *fakeARI) allow(user string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users[user] = true
}

func (f *fakeARI) add(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.channels[id] = true
}

func (f *fakeARI) has(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.channels[id]
}

func (f *fakeARI) badAuthCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.badAuth
}

// requests is how many requests were made, all of them or the lists of the channels only.
func (f *fakeARI) requests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.log)
}

func (f *fakeARI) lists() (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.log {
		if r.method == http.MethodGet && r.path == "/ari/channels" {
			n++
		}
	}
	return n
}

// deletes returns the users who asked to delete this channel.
func (f *fakeARI) deletes(id string) (users []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.log {
		if r.method == http.MethodDelete && r.path == "/ari/channels/"+id {
			users = append(users, r.user)
		}
	}
	return users
}

// ---- the database with its two real logins

type lab struct {
	t             *testing.T
	ctx           context.Context
	schema        pgtest.Schema
	admin         *sql.DB
	store         *participationstore.Store // the direct login of the test, as the role of the calls
	calls, search string                    // the names of the two logins
	ari           *fakeARI
}

func randomName(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// newLab makes a database of its own, two logins with random names that are dropped at the end, and a fake ARI server.
func newLab(t *testing.T) *lab {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	t.Cleanup(cancel)
	schema := pgtest.NewDatabase(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	l := &lab{
		t: t, ctx: ctx, schema: schema, admin: pgtest.OpenDB(t, schema.Admin, 4),
		calls: randomName("pa_"), search: randomName("pa_"), ari: newFakeARI(t),
	}
	// A fresh database delays the first cleanup (the store waits for the longest command of an older life), so give it an old one.
	l.exec(`UPDATE robotelos_participation_store SET epoch = gen_random_uuid(), rotated_at = now() - interval '1 day'`,
		`CREATE ROLE `+l.calls+` LOGIN PASSWORD '`+callsPassword+`' IN ROLE robotelos_participation`,
		`CREATE ROLE `+l.search+` LOGIN PASSWORD '`+searchPassword+`' IN ROLE robotelos_participation_sweeper`)
	t.Cleanup(func() {
		for _, role := range []string{l.calls, l.search} {
			for _, q := range []string{`DROP OWNED BY ` + role, `DROP ROLE IF EXISTS ` + role} {
				if _, err := l.admin.ExecContext(context.Background(), q); err != nil {
					t.Errorf("%s: %v", q, err)
				}
			}
		}
	})
	direct := pgtest.WithParams(t, schema.Admin, "options", "-c role=robotelos_participation")
	store, err := participationstore.New(pgtest.OpenDB(t, direct, 8), labTiming)
	if err != nil {
		t.Fatal(err)
	}
	l.store = store
	return l
}

func (l *lab) exec(stmts ...string) {
	l.t.Helper()
	for _, s := range stmts {
		if _, err := l.admin.ExecContext(l.ctx, s); err != nil {
			l.t.Fatalf("%s: %v", strings.SplitN(s, " ", 3)[0], err) // the statement can hold a password
		}
	}
}

func (l *lab) count(query string, args ...any) (n int) {
	l.t.Helper()
	if err := l.admin.QueryRowContext(l.ctx, query, args...).Scan(&n); err != nil {
		l.t.Fatalf("%s: %v", query, err)
	}
	return n
}

// login is the URL of a login of this lab, on the address of the database unless host says otherwise.
func (l *lab) login(user, password, host string) string {
	l.t.Helper()
	u, err := url.Parse(l.schema.Admin)
	if err != nil {
		l.t.Fatal(err)
	}
	u.User = url.UserPassword(user, password)
	if host != "" {
		u.Host = host
	}
	return u.String()
}

func (l *lab) dbHost() string {
	l.t.Helper()
	u, err := url.Parse(l.schema.Admin)
	if err != nil {
		l.t.Fatal(err)
	}
	return u.Host
}

func newCall() string { return "call-" + rand.Text() }

// open leaves an activation behind: a row of the call, its assistant at the media server, the create written down. The owner is named.
func (l *lab) open(owner, call string) (string, participationstore.Ownership) {
	l.t.Helper()
	resource := "rbt-" + labInstallation + "-" + call
	l.ari.add(resource)
	return resource, l.openAs(owner, call, resource)
}

// openAs is open for a resource that the caller names, which the fake ARI server need not know.
func (l *lab) openAs(owner, call, resource string) (own participationstore.Ownership) {
	l.t.Helper()
	key := participationstore.Key{Account: "account-secret", Call: call, Generation: 1}
	own, _, err := l.store.Claim(l.ctx, key, owner)
	if err != nil {
		l.t.Fatal(err)
	}
	if _, _, err := l.store.Reserve(l.ctx, own, participationstore.Request{
		ID: "old", Principal: "principal-secret", Other: "other-secret", Agent: "agent", Audience: "both people", Grant: "grant-secret",
		ConsentRevision: 1, Permission: time.Minute, Provider: labProvider, Resource: resource,
	}); err != nil {
		l.t.Fatal(err)
	}
	if _, err := l.store.Begin(l.ctx, own, "old", participationstore.Create); err != nil {
		l.t.Fatal(err)
	}
	return own
}

// strand is a call whose owner has stopped: its lease has run out.
func (l *lab) strand() (resource string) {
	l.t.Helper()
	call := newCall()
	resource, _ = l.open("stopped", call)
	l.exec(`UPDATE robotelos_participation_calls SET lease_until = clock_timestamp() - interval '1 second' WHERE call_id = '` + call + `'`)
	return resource
}

// alive is a call whose owner keeps renewing its lease, reaching the database directly, until the test ends.
func (l *lab) alive() (resource string) {
	l.t.Helper()
	resource, own := l.open("alive", newCall())
	ctx, cancel := context.WithCancel(context.WithoutCancel(l.ctx))
	var renewing sync.WaitGroup
	l.t.Cleanup(func() { cancel(); renewing.Wait() })
	renewing.Go(func() {
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
			if renewed, _, err := l.store.Renew(ctx, own); err == nil {
				own = renewed
			}
		}
	})
	return resource
}

// orphan is a resource of this installation without any row.
func (l *lab) orphan() string {
	id := "rbt-" + labInstallation + "-" + rand.Text()
	l.ari.add(id)
	return id
}

// ended is the number of rows whose activation has ended.
func (l *lab) ended() int {
	return l.count(`SELECT count(*) FROM robotelos_participations WHERE state = 'ended'`)
}

// unfinished is the number of rows whose activation has not ended.
func (l *lab) unfinished() int {
	return l.count(`SELECT count(*) FROM robotelos_participations WHERE state <> 'ended'`)
}

// ---- a child process

// port returns a free loopback port. Somebody else can take it before the child does: startReady tries again.
func port(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}

// settings are the settings of a child. A test changes what it needs.
type settings map[string]string

type child struct {
	t            *testing.T
	l            *lab
	cmd          *exec.Cmd
	out          *logBuffer
	done         chan struct{} // closed after code is set
	code         int
	user         string // its user at the ARI server
	health, prom string // the ports
}

var probe = &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}

// spawn starts a child with the lab values. change edits its settings before the start.
func (l *lab) spawn(t *testing.T, change func(s settings)) *child {
	t.Helper()
	c := &child{t: t, l: l, out: &logBuffer{}, done: make(chan struct{}), user: randomName("ari-"), health: port(t), prom: port(t)}
	l.ari.allow(c.user)
	s := settings{
		envDatabaseURL: l.login(l.calls, callsPassword, ""), envSweeperDatabaseURL: l.login(l.search, searchPassword, ""),
		envInstallation: labInstallation, envProvider: labProvider,
		envARIURL: l.ari.URL + "/ari", envARIUser: c.user, envARIPassword: ariPassword,
		envLease: "5s", envMargin: "1s", envCommand: "1s", envSettle: "300ms", envLockTimeout: "10s", envRenew: "1s",
		envSweepEvery: "200ms", envSweepParallel: "4", envSweepAttempt: "20s", envSweepRetryFirst: "200ms", envSweepRetryMost: "2s",
		envSearchEvery: "400ms", envSearchParallel: "2", envHealthListen: "127.0.0.1:" + c.health,
	}
	if change != nil {
		change(s)
	}
	// A minimal environment: nothing of the one around the test (OTEL_*, PG*) reaches the child.
	env := []string{
		"OTEL_METRICS_EXPORTER=prometheus", "OTEL_TRACES_EXPORTER=none", "OTEL_LOGS_EXPORTER=none",
		"OTEL_EXPORTER_PROMETHEUS_HOST=127.0.0.1", "OTEL_EXPORTER_PROMETHEUS_PORT=" + c.prom,
	}
	if runtime.GOOS == "windows" {
		env = append(env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	for k, v := range s {
		env = append(env, k+"="+v)
	}
	c.cmd = exec.CommandContext(context.Background(), binary(t))
	c.cmd.Env = env
	c.cmd.Stdout, c.cmd.Stderr = c.out, c.out
	if err := c.cmd.Start(); err != nil {
		t.Fatalf("start the process: %v", err)
	}
	go func() {
		_ = c.cmd.Wait()
		c.code = c.cmd.ProcessState.ExitCode()
		close(c.done)
	}()
	t.Cleanup(func() {
		_ = c.cmd.Process.Kill() // an error means that it is gone already
		<-c.done
		for name, secret := range map[string]string{"calls": callsPassword, "search": searchPassword, "ari": ariPassword} {
			if strings.Contains(c.out.String(), secret) {
				t.Errorf("the output of the process holds the password of the %s", name)
			}
		}
	})
	return c
}

// log is the output of the child without any of the three passwords, for a failure message.
func (c *child) log() string {
	out := c.out.String()
	for _, secret := range []string{callsPassword, searchPassword, ariPassword} {
		out = strings.ReplaceAll(out, secret, "***")
	}
	return out
}

func (c *child) exited() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// exit waits for the end of the child and returns its exit status.
func (c *child) exit(within time.Duration) int {
	c.t.Helper()
	select {
	case <-c.done:
		return c.code
	case <-time.After(within):
		c.t.Fatalf("the process did not end within %v; output:\n%s", within, c.log())
		return -1
	}
}

func (c *child) status(path string) int {
	req, err := http.NewRequestWithContext(c.t.Context(), http.MethodGet, "http://127.0.0.1:"+c.health+path, http.NoBody)
	if err != nil {
		c.t.Fatal(err)
	}
	res, err := probe.Do(req)
	if err != nil {
		return 0
	}
	_ = res.Body.Close()
	return res.StatusCode
}

// addressTaken says that the output of a child shows that somebody took one of its ports.
func addressTaken(out string) bool {
	out = strings.ToLower(out)
	return strings.Contains(out, "address already in use") || strings.Contains(out, "only one usage of each socket address")
}

// startReady starts a child and waits for its readiness. A port that somebody took meanwhile is tried again with other ports.
func (l *lab) startReady(t *testing.T, change func(s settings)) *child {
	t.Helper()
	for attempt := 1; ; attempt++ {
		c := l.spawn(t, change)
		deadline := time.Now().Add(childWait)
		for !c.exited() && time.Now().Before(deadline) {
			if c.status("/readyz") == http.StatusOK {
				return c
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !c.exited() || !addressTaken(c.out.String()) || attempt == 3 {
			t.Fatalf("the process is not ready (ended: %t); output:\n%s", c.exited(), c.log())
		}
	}
}

// metric adds up the series of a Prometheus metric that have all the given labels.
func (c *child) metric(name string, labels ...string) (sum float64, series int) {
	c.t.Helper()
	req, err := http.NewRequestWithContext(c.t.Context(), http.MethodGet, "http://127.0.0.1:"+c.prom+"/metrics", http.NoBody)
	if err != nil {
		c.t.Fatal(err)
	}
	res, err := probe.Do(req)
	if err != nil {
		return 0, 0
	}
	defer func() { _ = res.Body.Close() }()
	body, _ := io.ReadAll(res.Body)
	for line := range strings.SplitSeq(string(body), "\n") {
		if !strings.HasPrefix(line, name+"{") && !strings.HasPrefix(line, name+" ") {
			continue
		}
		ok := true
		for _, label := range labels {
			ok = ok && strings.Contains(line, label)
		}
		if !ok {
			continue
		}
		value, err := strconv.ParseFloat(line[strings.LastIndex(line, " ")+1:], 64)
		if err == nil {
			sum += value
			series++
		}
	}
	return sum, series
}

// nothingOpenInTheMetrics says that the gauges of the four states show zero.
func (c *child) nothingOpenInTheMetrics() bool {
	sum, series := c.metric("robotelos_participation_activations")
	return series == 4 && sum == 0
}

// stays watches for at least looks more looks of the search at the media server, and fails the test when one of these channels is
// asked to be removed meanwhile.
func (l *lab) stays(t *testing.T, looks int, ids ...string) {
	t.Helper()
	start := l.ari.lists()
	wait.Eventually(t, "more looks of the search", childWait, func() bool {
		for _, id := range ids {
			if users := l.ari.deletes(id); len(users) > 0 {
				t.Fatalf("%s was asked to be removed", id)
			}
		}
		return l.ari.lists() >= start+looks
	})
}

func (l *lab) waitGone(t *testing.T, what string, ids ...string) {
	t.Helper()
	wait.Eventually(t, what, childWait, func() bool {
		return !slices.ContainsFunc(ids, l.ari.has)
	})
}

// ---- the cases

// a: the call of a dead owner, with its channel.
func TestTheProcessCleansUpTheCallOfADeadOwner(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	resource := l.strand()
	person := "person-" + rand.Text()
	l.ari.add(person)
	c := l.startReady(t, nil)
	wait.Eventually(t, "the end of the activation", childWait, func() bool { return l.ended() == 1 && l.unfinished() == 0 })
	l.waitGone(t, "the removal of the channel", resource)
	wait.Eventually(t, "the visit and no open activation in the metrics", childWait, func() bool {
		visits, _ := c.metric("robotelos_participation_sweep_visits_total", `outcome="cleaned"`)
		return visits >= 1 && c.nothingOpenInTheMetrics()
	})
	if users := l.ari.deletes(resource); len(users) == 0 || slices.ContainsFunc(users, func(u string) bool { return u != c.user }) {
		t.Errorf("the channel was removed by %q, want only %q", users, c.user)
	}
	l.stays(t, 3, person)
	if c.exited() {
		t.Errorf("the process ended with %d; output:\n%s", c.code, c.log())
	}
}

// b: a channel without a row is removed by the search. A channel of a person, one of another installation and one of a live assistant
// stay.
func TestTheProcessRemovesALeftoverWithoutARowAndLeavesTheOthers(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	orphan := l.orphan()
	person, foreign := "person-"+rand.Text(), foreignPrefix+rand.Text()
	l.ari.add(person)
	l.ari.add(foreign)
	live := l.alive()
	c := l.startReady(t, nil)
	l.waitGone(t, "the removal of the leftover", orphan)
	wait.Eventually(t, "the removal in the metrics", childWait, func() bool {
		n, _ := c.metric("robotelos_participation_leftovers_removals_total", `result="ok"`)
		return n >= 1
	})
	// More than two looks of the search: the first sees a channel, the second removes it, and a wrongly removed one would be gone by now.
	l.stays(t, 4, person, foreign, live)
	if users := l.ari.deletes(orphan); len(users) == 0 || users[0] != c.user {
		t.Errorf("the leftover was removed by %q, want %q", users, c.user)
	}
	if c.exited() {
		t.Errorf("the process ended with %d; output:\n%s", c.code, c.log())
	}
}

// c: two processes over several leftovers. Removals repeat without harm, so this does not show that one process owns a call: it shows
// that two of them in one database cause no error and leave nothing behind.
func TestTwoProcessesCleanUpSeveralLeftoversWithoutAnError(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	var resources []string
	for range 8 {
		resources = append(resources, l.strand())
	}
	for range 4 {
		resources = append(resources, l.orphan())
	}
	first, second := l.startReady(t, nil), l.startReady(t, nil)
	wait.Eventually(t, "every activation ended", childWait, func() bool { return l.ended() == 8 && l.unfinished() == 0 })
	l.waitGone(t, "the removal of every channel", resources...)
	for i, c := range []*child{first, second} {
		if c.exited() || c.status("/readyz") != http.StatusOK {
			t.Errorf("process %d ended (%t) or is not ready; output:\n%s", i+1, c.exited(), c.log())
		}
	}
}

// d: the process that holds a removal is killed. The other one waits for the end of the lease and finishes.
func TestTheOtherProcessFinishesAfterOneIsKilledInARemoval(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	resource := l.strand()
	l.ari.holdNext.Store(true)
	first, second := l.startReady(t, nil), l.startReady(t, nil)
	var holder, survivor *child
	select {
	case user := <-l.ari.held:
		holder, survivor = first, second
		if user == second.user {
			holder, survivor = second, first
		}
	case <-time.After(childWait):
		t.Fatal("no process asked to remove the channel")
	}
	start := time.Now()
	if err := holder.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if holder.exit(ariTimeout) == 0 || time.Since(start) >= ariTimeout {
		t.Errorf("the killed process ended with 0 or too late")
	}
	wait.Eventually(t, "the other process finishes the call after the lease", childWait, func() bool {
		return l.ended() == 1 && l.unfinished() == 0 && !l.ari.has(resource)
	})
	if survivor.exited() {
		t.Errorf("the other process ended with %d; output:\n%s", survivor.code, survivor.log())
	}
	if users := l.ari.deletes(resource); !slices.Contains(users, survivor.user) {
		t.Errorf("the channel was never removed by the other process: %q", users)
	}
}

// e: both databases are gone for a while. The process stays up, removes nothing it cannot know, and goes on afterwards.
func TestTheProcessSurvivesALostDatabaseAndGoesOn(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	cut1, cut2 := proxy.New(t, l.dbHost()), proxy.New(t, l.dbHost())
	live := l.alive() // its owner reaches the database directly
	c := l.startReady(t, func(s settings) {
		s[envDatabaseURL] = l.login(l.calls, callsPassword, cut1.Addr())
		s[envSweeperDatabaseURL] = l.login(l.search, searchPassword, cut2.Addr())
	})
	l.stays(t, 2, live)

	cut1.Cut(time.Hour)
	cut2.Cut(time.Hour)
	start := l.ari.lists()
	wait.Eventually(t, "the sweep and the search say that they cannot look, and three lists", childWait, func() bool {
		out := c.out.String()
		return strings.Contains(out, "the sweep cannot look for calls without an owner") &&
			strings.Contains(out, "the search for leftovers cannot look") && l.ari.lists() >= start+3
	})
	// Made during the outage, by the direct connection of the test.
	late, lateOrphan := l.strand(), l.orphan()
	l.stays(t, 3, live)
	if c.exited() || c.status("/healthz") != http.StatusOK {
		t.Fatalf("the process did not stay up; output:\n%s", c.log())
	}
	if !l.ari.has(late) || !l.ari.has(lateOrphan) {
		t.Fatal("something was removed that the process could not know")
	}

	cut1.Heal()
	cut2.Heal()
	wait.Eventually(t, "the late call and the late leftover are cleaned up", childWait, func() bool {
		return l.ended() == 1 && l.unfinished() == 1 && !l.ari.has(late) && !l.ari.has(lateOrphan) // the live call stays open
	})
	wait.Eventually(t, "the sweep and the search say that they look again", childWait, func() bool {
		out := c.out.String()
		return strings.Contains(out, "the sweep finds calls again") && strings.Contains(out, "the search for leftovers looks again")
	})
	l.stays(t, 3, live)
	if c.exited() {
		t.Errorf("the process ended with %d; output:\n%s", c.code, c.log())
	}
}

// f: logins that are not the agreed ones, a database that does not answer and a password that is wrong end the process with 1, and the
// media server is not asked at all.
func TestTheProcessEndsWithOneAndAsksNothingWhenTheDatabaseOrTheLoginsAreWrong(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	unreachable := "127.0.0.1:" + port(t) // nobody listens
	for name, tc := range map[string]struct {
		change func(s settings)
		reason string
	}{
		"the two logins swapped": {func(s settings) {
			s[envDatabaseURL], s[envSweeperDatabaseURL] = l.login(l.search, searchPassword, ""), l.login(l.calls, callsPassword, "")
		}, "does not work as its own role"},
		"a database that does not answer": {func(s settings) {
			s[envDatabaseURL], s[envSweeperDatabaseURL] = l.login(l.calls, callsPassword, unreachable), l.login(l.search, searchPassword, unreachable)
		}, "does not answer"},
		"a wrong password": {func(s settings) { s[envDatabaseURL] = l.login(l.calls, "pw-wrong-0000", "") }, "28P01"}, // invalid_password
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// An occupied port ends the process too, with 1 (health) or 2 (metrics): try again with other ports, as startReady does.
			var c *child
			var code int
			for attempt := 1; attempt <= 3; attempt++ {
				c = l.spawn(t, tc.change)
				if code = c.exit(childWait); !addressTaken(c.out.String()) {
					break
				}
			}
			if code != 1 {
				t.Fatalf("exit = %d, want 1; output:\n%s", code, c.log())
			}
			if !strings.Contains(c.out.String(), tc.reason) {
				t.Errorf("the output does not give the reason %q; output:\n%s", tc.reason, c.log())
			}
			if strings.Contains(c.out.String(), "pw-wrong-0000") {
				t.Error("the output holds the wrong password")
			}
		})
	}
	// The subtests have ended here. Not even a list may have reached the media server.
	t.Cleanup(func() {
		if n := l.ari.requests(); n != 0 {
			t.Errorf("the media server got %d requests", n)
		}
	})
}

// g: SIGTERM ends a running process with 0, within the bound of the package doc.
func TestTheProcessEndsWithZeroOnSIGTERM(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGTERM for a child process")
	}
	t.Parallel()
	l := newLab(t)
	c := l.startReady(t, nil)
	if err := c.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if code := c.exit(stopWait); code != 0 {
		t.Fatalf("exit = %d, want 0; output:\n%s", code, c.log())
	}
	if !strings.Contains(c.out.String(), "participation process stopped") {
		t.Errorf("the output does not say that the process stopped:\n%s", c.log())
	}
}
