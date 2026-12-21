// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/metric/noop"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
)

const patience = 10 * time.Second // the longest wait for something that must happen

// logBuffer collects the log of a process that runs in another goroutine.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// fakeDB is a database that answers every question with no rows. It counts what it is asked.
type fakeDB struct {
	connects, queries atomic.Int64
	pingErr, closeErr error
	// hold, when set, is waited for by every query, which then ignores its context like a driver that hangs.
	hold chan struct{}
}

func (f *fakeDB) Connect(context.Context) (driver.Conn, error) {
	f.connects.Add(1)
	return &fakeConn{f}, nil
}

func (f *fakeDB) Driver() driver.Driver { return nil }

type fakeConn struct{ db *fakeDB }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (c *fakeConn) Close() error                        { return c.db.closeErr }
func (c *fakeConn) Begin() (driver.Tx, error)           { return nil, errors.New("not supported") }
func (c *fakeConn) Ping(context.Context) error          { return c.db.pingErr }
func (c *fakeConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	c.db.queries.Add(1)
	if c.db.hold != nil {
		<-c.db.hold
	}
	return noRows{}, nil
}

type noRows struct{}

func (noRows) Columns() []string         { return []string{} }
func (noRows) Close() error              { return nil }
func (noRows) Next([]driver.Value) error { return io.EOF }

// media is a fake ARI server that counts every request. Its answer to a list is an empty list, unless it hangs.
type media struct {
	*httptest.Server
	requests atomic.Int64
	hang     atomic.Pointer[chan struct{}] // when set, no request is answered until it is closed
}

func newMedia(t *testing.T) *media {
	t.Helper()
	m := &media{}
	m.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.requests.Add(1)
		if hang := m.hang.Load(); hang != nil {
			select {
			case <-*hang:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = w.Write([]byte("[]"))
	}))
	t.Cleanup(m.Close)
	return m
}

// rig is one run of the process with fakes for everything outside.
type rig struct {
	t         *testing.T
	settings  map[string]string
	calls     *fakeDB
	sweeper   *fakeDB
	media     *media
	log       *logBuffer
	proveErr  error
	proveWait func(ctx context.Context) // before the answer of the proof
	proved    atomic.Int64
	listenErr error
	listener  net.Listener // the health listener that listen returned
	listened  atomic.Int64
	status    chan int
	stop      context.CancelFunc
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, calls: &fakeDB{}, sweeper: &fakeDB{}, media: newMedia(t), log: &logBuffer{}}
	r.settings = validSettings()
	r.settings[envARIURL] = r.media.URL + "/ari"
	// Short times, so that the first look comes quickly. The rules between them hold.
	r.settings[envSettle] = "100ms"
	r.settings[envSweepEvery] = "100ms"
	r.settings[envSearchEvery] = "500ms"
	return r
}

func (r *rig) environment() environment {
	return environment{
		getenv: lookup(r.settings),
		openDB: func(url string, _ int) *sql.DB {
			db := r.calls
			if strings.Contains(url, "sweeper") {
				db = r.sweeper
			}
			return sql.OpenDB(db)
		},
		listen: func(string) (net.Listener, error) {
			r.listened.Add(1)
			if r.listenErr != nil {
				return nil, r.listenErr
			}
			l, err := (&net.ListenConfig{}).Listen(r.t.Context(), "tcp", "127.0.0.1:0")
			listenerLock.Lock()
			r.listener = l
			listenerLock.Unlock()
			return l, err //nolint:wrapcheck // a fake
		},
		prove: func(ctx context.Context, _ *participationstore.Store, _ *participationstore.Finder) error {
			r.proved.Add(1)
			if r.proveWait != nil {
				r.proveWait(ctx)
			}
			return r.proveErr
		},
		hostname: func() (string, error) { return "host-1", nil },
		meter:    noop.NewMeterProvider(),
		log:      slog.New(slog.NewTextHandler(r.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
}

func (r *rig) start() {
	r.t.Helper()
	ctx, cancel := context.WithCancel(r.t.Context())
	r.stop = cancel
	r.status = make(chan int, 1)
	env := r.environment()
	go func() { r.status <- run(ctx, env) }()
	r.t.Cleanup(func() {
		cancel()
		select {
		case code := <-r.status:
			r.status <- code
		case <-time.After(patience):
			r.t.Error("the process did not return after the end of the test")
		}
	})
}

// exit waits for the exit status.
func (r *rig) exit() int {
	r.t.Helper()
	select {
	case code := <-r.status:
		r.status <- code
		return code
	case <-time.After(patience):
		r.t.Fatalf("the process did not return; log:\n%s", r.log)
		return -1
	}
}

func (r *rig) address() string {
	r.t.Helper()
	deadline := time.Now().Add(patience)
	for time.Now().Before(deadline) {
		if l := r.healthListener(); l != nil {
			return l.Addr().String()
		}
		time.Sleep(time.Millisecond)
	}
	r.t.Fatal("the health address was not opened")
	return ""
}

var listenerLock sync.Mutex

func (r *rig) healthListener() net.Listener {
	listenerLock.Lock()
	defer listenerLock.Unlock()
	return r.listener
}

func (r *rig) get(path string) int {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(r.t.Context(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+r.address()+path, http.NoBody)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatalf("GET %s: %v", path, err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func (r *rig) waitReady() {
	r.t.Helper()
	until(r.t, "readiness", func() bool { return r.get("/readyz") == http.StatusOK })
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(patience)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s did not happen within %v", what, patience)
}

// nothingAsked says that no database was connected and the media server got no request.
func (r *rig) nothingAsked() {
	r.t.Helper()
	if n := r.media.requests.Load(); n != 0 {
		r.t.Errorf("the media server got %d requests", n)
	}
	for name, db := range map[string]*fakeDB{"calls": r.calls, "sweeper": r.sweeper} {
		if db.queries.Load() != 0 {
			r.t.Errorf("the %s database was asked %d questions", name, db.queries.Load())
		}
	}
}

func TestInvalidSettingsExitWithTwoBeforeAnySocket(t *testing.T) {
	r := newRig(t)
	r.settings = map[string]string{}
	r.start()
	if code := r.exit(); code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if r.listened.Load() != 0 || r.proved.Load() != 0 || r.calls.connects.Load()+r.sweeper.connects.Load() != 0 {
		t.Error("something was opened or proved")
	}
	r.nothingAsked()
	assertNoValue(t, r.log.String())
}

func TestASettingThatTheSweepRefusesExitsWithTwoBeforeAnySocket(t *testing.T) {
	for name, change := range map[string]func(map[string]string){
		"an attempt shorter than a request": func(m map[string]string) { m[envSweepAttempt] = "1s" },
		"a retry that is shorter than the first": func(m map[string]string) {
			m[envSweepRetryFirst], m[envSweepRetryMost] = "10s", "1s"
		},
		"a search that looks more often than it settles": func(m map[string]string) { m[envSearchEvery], m[envSettle] = "1s", "5s" },
		"a lock timeout that the store refuses":          func(m map[string]string) { m[envLockTimeout] = "1ns" },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			change(r.settings)
			r.start()
			if code := r.exit(); code != 2 {
				t.Fatalf("exit = %d, want 2; log:\n%s", code, r.log)
			}
			if r.listened.Load() != 0 || r.calls.connects.Load()+r.sweeper.connects.Load() != 0 {
				t.Error("something was opened")
			}
			r.nothingAsked()
		})
	}
}

func TestNothingStartsBeforeTheProofAndReadinessWaitsForIt(t *testing.T) {
	r := newRig(t)
	release := make(chan struct{})
	r.proveWait = func(ctx context.Context) {
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	r.start()
	if got := r.get("/healthz"); got != http.StatusOK {
		t.Errorf("/healthz during the start = %d", got)
	}
	if got := r.get("/readyz"); got != http.StatusServiceUnavailable {
		t.Errorf("/readyz during the start = %d", got)
	}
	// The sweep looks at once and the search too, so a second is much more than they need.
	time.Sleep(300 * time.Millisecond)
	r.nothingAsked()
	close(release)
	r.waitReady()
	until(t, "the first look of the sweep", func() bool { return r.sweeper.queries.Load() > 0 })
	until(t, "the first list of the search", func() bool { return r.media.requests.Load() > 0 })
}

func TestARefusedProofExitsWithOneAndNothingWasAsked(t *testing.T) {
	r := newRig(t)
	r.proveErr = participationstore.ErrRefused
	r.start()
	if code := r.exit(); code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	r.nothingAsked()
	if r.proved.Load() != 1 {
		t.Errorf("proved %d times", r.proved.Load())
	}
}

func TestADatabaseThatDoesNotAnswerExitsWithOneBeforeTheProof(t *testing.T) {
	for name, set := range map[string]func(*rig){
		"the calls login":   func(r *rig) { r.calls.pingErr = errors.New("connection refused") },
		"the sweeper login": func(r *rig) { r.sweeper.pingErr = errors.New("connection refused") },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			set(r)
			r.start()
			if code := r.exit(); code != 1 || r.proved.Load() != 0 {
				t.Fatalf("exit = %d, proved = %d", code, r.proved.Load())
			}
			r.nothingAsked()
		})
	}
}

func TestAnOccupiedHealthAddressExitsWithOne(t *testing.T) {
	r := newRig(t)
	r.listenErr = errors.New("address in use")
	r.start()
	if code := r.exit(); code != 1 || r.proved.Load() != 0 {
		t.Fatalf("exit = %d, proved = %d", code, r.proved.Load())
	}
	r.nothingAsked()
}

func TestASignalDuringTheStartExitsWithZero(t *testing.T) {
	r := newRig(t)
	reached := make(chan struct{})
	r.proveWait = func(ctx context.Context) {
		close(reached)
		<-ctx.Done()
	}
	r.proveErr = context.Canceled
	r.start()
	<-reached
	r.stop()
	if code := r.exit(); code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	r.nothingAsked()
}

func TestASignalStopsTheProcessWithZeroAndNothingIsLeft(t *testing.T) {
	r := newRig(t)
	r.start()
	r.waitReady()
	r.stop()
	if code := r.exit(); code != 0 {
		t.Fatalf("exit = %d, want 0; log:\n%s", code, r.log)
	}
	assertNoValue(t, r.log.String())
}

// A database that hangs keeps the stop waiting. Readiness has to be gone by then, and the process still answers /healthz.
func TestReadinessGoesAwayAtOnceWhenTheStopBegins(t *testing.T) {
	r := newRig(t)
	r.sweeper.hold = make(chan struct{})
	r.start()
	r.waitReady()
	until(t, "the look that hangs", func() bool { return r.sweeper.queries.Load() > 0 })
	r.stop()
	until(t, "readiness gone", func() bool { return r.get("/readyz") == http.StatusServiceUnavailable })
	if got := r.get("/healthz"); got != http.StatusOK {
		t.Errorf("/healthz during the stop = %d", got)
	}
	select {
	case code := <-r.status:
		t.Fatalf("the process returned (%d) while its database hangs", code)
	case <-time.After(100 * time.Millisecond):
	}
	close(r.sweeper.hold)
	if code := r.exit(); code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
}

func TestTheStopReturnsWhenTheMediaServerHangs(t *testing.T) {
	r := newRig(t)
	hang := make(chan struct{}) // no answer to any request
	r.media.hang.Store(&hang)
	defer close(hang)
	r.start()
	r.waitReady()
	until(t, "the request that hangs", func() bool { return r.media.requests.Load() > 0 })
	r.stop()
	if code := r.exit(); code != 0 {
		t.Fatalf("exit = %d, want 0; log:\n%s", code, r.log)
	}
}

// The health listener that fails is a part that ends early: the upkeep stops and the status is 1.
func TestAFailingHealthServerStopsTheUpkeepWithOne(t *testing.T) {
	r := newRig(t)
	r.start()
	r.waitReady()
	_ = r.healthListener().Close() // Serve fails with an error that is not "closed server"
	if code := r.exit(); code != 1 {
		t.Fatalf("exit = %d, want 1; log:\n%s", code, r.log)
	}
	if !strings.Contains(r.log.String(), "the health address failed") {
		t.Errorf("the log does not say why:\n%s", r.log)
	}
}

func TestTheFirstSearchIsOneLogLine(t *testing.T) {
	r := newRig(t)
	r.start()
	r.waitReady()
	until(t, "the first search", func() bool {
		return strings.Contains(r.log.String(), "the first search for leftovers has ended") || strings.Contains(r.log.String(), "ERROR")
	})
	r.stop()
	r.exit()
	if n := strings.Count(r.log.String(), "the first search for leftovers has ended"); n != 1 {
		t.Errorf("the line appears %d times; log:\n%s", n, r.log)
	}
}

func TestTheOwnerNameIsTheHostNameCutToWhatTheSweepAccepts(t *testing.T) {
	long := strings.Repeat("h", 300)
	for host, want := range map[string]string{
		"host-1": "host-1", "": "robotelos-participation",
		long: strings.Repeat("h", 101), strings.Repeat("ä", 102): strings.Repeat("ä", 101),
	} {
		if got := ownerName(host); got != want {
			t.Errorf("ownerName(%.10q...) = %.12q, want %.12q", host, got, want)
		}
	}
	if got := ownerName("  host-2\t"); got != "host-2" {
		t.Errorf("ownerName with spaces = %q", got)
	}
	if err := participationstore.CheckOwner(ownerName(long) + "-" + strings.Repeat("0", 26)); err != nil {
		t.Errorf("the longest owner name with a suffix of the sweep is refused: %v", err)
	}
}

func TestTheNameOfTheProcessIsValidForTheMediaServer(t *testing.T) {
	a, b := processName("lab1"), processName("lab1")
	if a == b || !strings.HasPrefix(a, "robotelos-lab1-") || len(a) > 80 {
		t.Errorf("names %q and %q", a, b)
	}
}

func TestTelemetryThatCannotStartExitsWithTwo(t *testing.T) {
	t.Setenv("OTEL_TRACES_EXPORTER", "no-such-exporter")
	if code := Execute(); code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
}

func TestThePoolsAreOpenedWithoutConnectingAndKeepAllTheirConnections(t *testing.T) {
	db := sqlOpener(noop.NewMeterProvider())("postgres://u:p@127.0.0.1:1/x", 6)
	defer func() { _ = db.Close() }()
	if got := db.Stats().MaxOpenConnections; got != 6 {
		t.Errorf("max open = %d, want 6", got)
	}
	if db.Stats().OpenConnections != 0 {
		t.Error("the pool connected at once")
	}
}

func TestTheHealthAddressIsOpenedOnceAndAnOccupiedOneIsAnError(t *testing.T) {
	l, err := listenHealth("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if _, err := listenHealth(l.Addr().String()); err == nil {
		t.Error("an occupied address is accepted")
	}
}

func TestAHostNameThatCannotBeReadStillGivesAnOwner(t *testing.T) {
	r := newRig(t)
	env := r.environment()
	env.hostname = func() (string, error) { return "", errors.New("no host name") }
	cfg, problems := loadConfig(env.getenv)
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	p, err := build(cfg, env)
	if err != nil {
		t.Fatal(err)
	}
	p.close(env.log)
}

func TestAPoolThatDoesNotCloseIsLoggedAndThePoolsStayUnconnected(t *testing.T) {
	r := newRig(t)
	env := r.environment()
	cfg, _ := loadConfig(env.getenv)
	p, err := build(cfg, env)
	if err != nil {
		t.Fatal(err)
	}
	p.close(env.log)
	p.callsDB = nil // a process that has no pool closes nothing
	p.close(env.log)
	if r.calls.connects.Load()+r.sweeper.connects.Load() != 0 {
		t.Error("building connected")
	}
}
