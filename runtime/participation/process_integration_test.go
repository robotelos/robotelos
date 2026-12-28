//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"bufio"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/proc"
	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/participation"
)

// Slice P2b-2 of issue #533 (docs/architecture/design-durable-participation.md): the owner of a call is a real process that is
// killed (SIGKILL) or frozen (SIGSTOP) at a chosen step, and another owner in this process takes the call over and invites again.
// Both talk to a fake media server of this test over HTTP, which logs each request on the clock of this process.
//
// The child is this test binary, run again for TestHelperParticipationProcess. It is told on stdin when to go on, and says on stdout
// with fixed lines where it is.

const (
	helperMode    = "ROBOTELOS_PARTICIPATION_HELPER_MODE"
	helperDB      = "ROBOTELOS_PARTICIPATION_HELPER_DATABASE_URL"
	helperMedia   = "ROBOTELOS_PARTICIPATION_HELPER_MEDIA_URL"
	helperAccount = "ROBOTELOS_PARTICIPATION_HELPER_ACCOUNT"
	helperCall    = "ROBOTELOS_PARTICIPATION_HELPER_CALL"

	// The modes of the child: the step after which it waits to be killed or frozen.
	modeBeforeCreate = "before-create" // the create is written down and not sent
	modeAfterCreate  = "after-create"  // the create has succeeded
	modeInRemoval    = "in-removal"    // the assistant is active, and its removal is on its way
	modeHold         = "hold"          // between the create and the attach, with no store call open
	modeInRenewal    = "in-renewal"    // between the create and the attach, with the renewals of the lease running

	childActivation = "child"
	childCaller     = "child"
	replacementName = "replacement"
	callerHeader    = "X-Caller"
	mediaBridge     = "bridge"
)

// The times of the lab. They are test values: no flag of a program sets them yet.
var (
	labTiming = participationstore.Timing{
		Lease: 6 * time.Second, Margin: time.Second, Command: 5 * time.Second, Settle: 5 * time.Second, LockTimeout: 10 * time.Second,
	}
	labRenew      = 2 * time.Second
	labPermission = 10 * time.Second
	// heldPermission outlasts the freeze, so that only the lost ownership can refuse the frozen child.
	heldPermission = time.Minute
	// processWait bounds each wait for a line of the child or for a step of the replacement.
	processWait = time.Minute
)

// TestHelperParticipationProcess is the child process. It does nothing in a normal run.
func TestHelperParticipationProcess(t *testing.T) {
	mode := os.Getenv(helperMode)
	if mode == "" {
		t.Skip("helper process only")
	}
	ctx := context.Background()
	db, err := sql.Open("pgx", os.Getenv(helperDB))
	if err != nil {
		t.Fatal(err)
	}
	store, err := participationstore.New(db, labTiming)
	if err != nil {
		t.Fatal(err)
	}
	key := participationstore.Key{Account: os.Getenv(helperAccount), Call: os.Getenv(helperCall), Generation: 1}
	media := newMediaClient(os.Getenv(helperMedia), childCaller)
	gated := &gatedStore{Store: store}
	call, err := own(ctx, Config{
		Key: key, Owner: "child", Installation: "test", Provider: "media", Inventory: media, Renew: labRenew,
		Dismissed: func(string) {}, Log: slog.New(slog.NewTextHandler(os.Stderr, nil)),
	}, gated)
	if err != nil {
		t.Fatal(err)
	}
	permission := labPermission
	if mode == modeHold || mode == modeInRenewal {
		permission = heldPermission
	}
	scope := testScope(key)
	session, err := participation.New(ctx, scope, call, "test", permission, 8)
	if err != nil {
		t.Fatal(err)
	}
	revision := consent(t, session, scope)
	a, fresh, err := session.Reserve(scope.Owner, participation.Request{
		ID: childActivation, Scope: scope, Grant: "grant-secret", ConsentRevision: revision,
	})
	if err != nil || !fresh {
		t.Fatalf("reserve: fresh %t, %v", fresh, err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	in := bufio.NewScanner(os.Stdin)
	fmt.Println("RESERVED")
	awaitLine(t, in, "go")
	cleanup, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	if mode == modeBeforeCreate {
		_ = a.AllocateResource(cleanup, media, func(context.Context, string) error {
			fmt.Println("CREATE-HELD")
			select {} // killed here: the create is written down, and nothing was sent
		})
	}
	if err := a.AllocateResource(cleanup, media, media.create); err != nil {
		t.Fatal(err)
	}
	fmt.Println("CREATED")
	switch mode {
	case modeAfterCreate:
		select {} // killed here
	case modeInRemoval:
		if _, err := a.AttachMedia(cleanup, mediaBridge, media); err != nil {
			t.Fatal(err)
		}
		fmt.Println("ACTIVE")
		awaitLine(t, in, "remove")
		removal, stop := context.WithTimeout(ctx, time.Minute)
		defer stop()
		_ = a.Remove(removal, media) // the media server holds the removal, and the child is killed here
		select {}
	case modeHold, modeInRenewal:
		if mode == modeHold {
			gated.hold()
			if call.AudioAllowed(time.Now()) { // sampled in the same step: no store call is open
				fmt.Println("HOLDING")
			} else {
				fmt.Println("HOLDING-WITHOUT-AUDIO")
			}
		} else {
			fmt.Println("RENEWING")
		}
		awaitLine(t, in, "try")
		if mode == modeHold {
			gated.release()
		}
		_, err := a.AttachMedia(cleanup, mediaBridge, media)
		err = firstOf(err) // the error of the attach, not the one of the removal after it
		fmt.Fprintf(os.Stderr, "the attach after the hold: %s: %v\n", layer(err), err)
		fmt.Println("ATTACH " + verdict(err))
		_, err = call.Reserve(ctx, participation.Entry{
			ID: "child-again", ResourceID: "rbt-test-again-" + rand.Text(), Scope: scope, Grant: "grant-secret",
			ConsentRevision: revision, Permission: labPermission,
		})
		fmt.Fprintf(os.Stderr, "the reserve after the hold: %s: %v\n", layer(err), err)
		fmt.Println("RESERVE " + verdict(err))
		fmt.Println("AUDIO " + strconv.FormatBool(call.AudioAllowed(time.Now())))
		select {}
	}
	t.Fatalf("unknown mode %q", mode)
}

func awaitLine(t *testing.T, in *bufio.Scanner, want string) {
	t.Helper()
	for in.Scan() {
		if in.Text() == want {
			return
		}
	}
	t.Fatalf("stdin ended before %q", want)
}

// firstOf returns the first error of a join.
func firstOf(err error) error {
	if joined, ok := err.(interface{ Unwrap() []error }); ok && len(joined.Unwrap()) > 0 { //nolint:errorlint // only the top level
		return joined.Unwrap()[0]
	}
	return err
}

// verdict is what the parent expects: a fixed word, chosen with errors.Is.
func verdict(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, participation.ErrBusy):
		return "busy"
	case errors.Is(err, participation.ErrRefused):
		return "refused"
	}
	return "other"
}

// layer names the rule that refused, for the log of the child.
func layer(err error) string {
	for _, l := range []struct {
		name string
		err  error
	}{
		{"store: lost", participationstore.ErrLost},
		{"store: owned", participationstore.ErrOwned},
		{"store: old store", participationstore.ErrOldStore},
		{"store: late", participationstore.ErrLate},
		{"store: unclear", participationstore.ErrUnclear},
		{"store: refused", participationstore.ErrRefused},
		{"store: busy", participationstore.ErrBusy},
		{"record: busy", participation.ErrBusy},
		{"record: refused", participation.ErrRefused},
		{"session: stale", participation.ErrStale},
	} {
		if errors.Is(err, l.err) {
			return l.name
		}
	}
	if err == nil {
		return "none"
	}
	return "other"
}

// gatedStore lets the child hold every request to the store before its transaction begins: then the child is frozen with no
// transaction open. A request that runs when the hold begins is waited for.
type gatedStore struct {
	*participationstore.Store

	mu       sync.Mutex
	held     chan struct{} // closed by release; nil while open
	inflight int
	idle     chan struct{} // closed when the last running request has returned during a hold
}

func (g *gatedStore) enter(ctx context.Context) error {
	for {
		g.mu.Lock()
		held := g.held
		if held == nil {
			g.inflight++
			g.mu.Unlock()
			return nil
		}
		g.mu.Unlock()
		select {
		case <-held:
		case <-ctx.Done():
			return fmt.Errorf("wait at the gate: %w", ctx.Err())
		}
	}
}

func (g *gatedStore) exit() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.inflight--
	if g.inflight == 0 && g.idle != nil {
		close(g.idle)
		g.idle = nil
	}
}

// hold returns when no request is open and every new one waits.
func (g *gatedStore) hold() {
	g.mu.Lock()
	g.held = make(chan struct{})
	var idle chan struct{}
	if g.inflight > 0 {
		idle = make(chan struct{})
		g.idle = idle
	}
	g.mu.Unlock()
	if idle != nil {
		<-idle
	}
}

func (g *gatedStore) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	close(g.held)
	g.held = nil
}

func (g *gatedStore) Claim(ctx context.Context, key participationstore.Key, owner string) (
	participationstore.Ownership, []participationstore.Activation, error,
) {
	if err := g.enter(ctx); err != nil {
		return participationstore.Ownership{}, nil, err
	}
	defer g.exit()
	return g.Store.Claim(ctx, key, owner)
}

func (g *gatedStore) Renew(ctx context.Context, own participationstore.Ownership) (
	participationstore.Ownership, []participationstore.Activation, error,
) {
	if err := g.enter(ctx); err != nil {
		return participationstore.Ownership{}, nil, err
	}
	defer g.exit()
	return g.Store.Renew(ctx, own)
}

func (g *gatedStore) Release(ctx context.Context, own participationstore.Ownership) error {
	if err := g.enter(ctx); err != nil {
		return err
	}
	defer g.exit()
	return g.Store.Release(ctx, own)
}

func (g *gatedStore) Reserve(ctx context.Context, own participationstore.Ownership, r participationstore.Request) (
	participationstore.Activation, bool, error,
) {
	if err := g.enter(ctx); err != nil {
		return participationstore.Activation{}, false, err
	}
	defer g.exit()
	return g.Store.Reserve(ctx, own, r)
}

func (g *gatedStore) Receipt(ctx context.Context, key participationstore.Key, id string) (participationstore.Activation, error) {
	if err := g.enter(ctx); err != nil {
		return participationstore.Activation{}, err
	}
	defer g.exit()
	return g.Store.Receipt(ctx, key, id)
}

func (g *gatedStore) RenewPermission(ctx context.Context, own participationstore.Ownership, id string, permission time.Duration) (
	time.Time, error,
) {
	if err := g.enter(ctx); err != nil {
		return time.Time{}, err
	}
	defer g.exit()
	return g.Store.RenewPermission(ctx, own, id, permission)
}

func (g *gatedStore) Begin(ctx context.Context, own participationstore.Ownership, id, op string) (participationstore.Command, error) {
	if err := g.enter(ctx); err != nil {
		return participationstore.Command{}, err
	}
	defer g.exit()
	return g.Store.Begin(ctx, own, id, op)
}

func (g *gatedStore) Finish(ctx context.Context, own participationstore.Ownership, id, op, result string) error {
	if err := g.enter(ctx); err != nil {
		return err
	}
	defer g.exit()
	return g.Store.Finish(ctx, own, id, op, result)
}

func (g *gatedStore) Activate(ctx context.Context, own participationstore.Ownership, id string) error {
	if err := g.enter(ctx); err != nil {
		return err
	}
	defer g.exit()
	return g.Store.Activate(ctx, own, id)
}

func (g *gatedStore) Close(ctx context.Context, own participationstore.Ownership, id string) error {
	if err := g.enter(ctx); err != nil {
		return err
	}
	defer g.exit()
	return g.Store.Close(ctx, own, id)
}

func (g *gatedStore) EndUnused(ctx context.Context, own participationstore.Ownership, id string) error {
	if err := g.enter(ctx); err != nil {
		return err
	}
	defer g.exit()
	return g.Store.EndUnused(ctx, own, id)
}

func (g *gatedStore) StartLook(ctx context.Context, own participationstore.Ownership, id string) (participationstore.Look, error) {
	if err := g.enter(ctx); err != nil {
		return participationstore.Look{}, err
	}
	defer g.exit()
	return g.Store.StartLook(ctx, own, id)
}

func (g *gatedStore) End(ctx context.Context, own participationstore.Ownership, look participationstore.Look) error {
	if err := g.enter(ctx); err != nil {
		return err
	}
	defer g.exit()
	return g.Store.End(ctx, own, look)
}

// mediaClient reaches the fake media server and names its caller in each request.
type mediaClient struct {
	base, caller string
	http         *http.Client
}

func newMediaClient(base, caller string) *mediaClient {
	// No idle connection outlives a request, so no goroutine of the client is left after the test.
	return &mediaClient{base: base, caller: caller, http: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}}
}

func (m *mediaClient) do(ctx context.Context, op string, query url.Values) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.base+"/"+op+"?"+query.Encode(), http.NoBody)
	if err != nil {
		return "", fmt.Errorf("media server %s: %w", op, err)
	}
	req.Header.Set(callerHeader, m.caller)
	resp, err := m.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("media server %s: %w", op, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("media server %s: %w", op, err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("media server %s: %s", op, resp.Status)
	}
	return string(body), nil
}

func (m *mediaClient) create(ctx context.Context, name string) error {
	_, err := m.do(ctx, "create", url.Values{"name": {name}})
	return err
}

func (m *mediaClient) Attach(ctx context.Context, bridge, name string) error {
	_, err := m.do(ctx, "attach", url.Values{"bridge": {bridge}, "name": {name}})
	return err
}

func (m *mediaClient) Members(ctx context.Context, bridge string) ([]string, error) {
	body, err := m.do(ctx, "look", url.Values{"bridge": {bridge}})
	return strings.Fields(body), err
}

func (m *mediaClient) Remove(ctx context.Context, name string) error {
	_, err := m.do(ctx, "remove", url.Values{"name": {name}})
	return err
}

func (m *mediaClient) Exists(ctx context.Context, name string) (bool, error) {
	body, err := m.do(ctx, "exists", url.Values{"name": {name}})
	return body == "true", err
}

// mediaServer is the fake media server of one call. Its inventory holds the resources of the people too.
type mediaServer struct {
	url  string
	held chan string // the name of each removal that is held open

	mu             sync.Mutex
	present        map[string]bool
	bridges        map[string]string // the bridge that a resource is in
	requests       []mediaRequest
	mostAssistants int    // the most resources of ours that were there at once
	holdRemovalsOf string // the caller whose removals are held open until it is gone
	release        chan struct{}
}

// mediaRequest is one request, at its arrival on the clock of this process.
type mediaRequest struct {
	at               time.Time
	caller, op, name string
}

func newMediaServer(t *testing.T, human string) *mediaServer {
	t.Helper()
	s := &mediaServer{held: make(chan string, 8), present: map[string]bool{human: true}, bridges: map[string]string{human: mediaBridge}, release: make(chan struct{})}
	server := httptest.NewServer(http.HandlerFunc(s.serve))
	s.url = server.URL
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(s.release) }) // before the server closes, and so before goleak looks
	return s
}

func (s *mediaServer) serve(w http.ResponseWriter, r *http.Request) {
	op, name, caller := strings.TrimPrefix(r.URL.Path, "/"), r.URL.Query().Get("name"), r.Header.Get(callerHeader)
	s.mu.Lock()
	s.requests = append(s.requests, mediaRequest{at: time.Now(), caller: caller, op: op, name: name})
	hold := op == "remove" && caller == s.holdRemovalsOf
	s.mu.Unlock()
	if hold {
		select {
		case s.held <- name:
		default:
		}
		select {
		case <-r.Context().Done(): // the caller is gone, and the removal never took effect
		case <-s.release:
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch op {
	case "create":
		s.present[name] = true
		ours := 0
		for n, there := range s.present {
			if there && strings.HasPrefix(n, "rbt-") {
				ours++
			}
		}
		s.mostAssistants = max(s.mostAssistants, ours)
	case "attach":
		if !s.present[name] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		s.bridges[name] = r.URL.Query().Get("bridge")
	case "look":
		for name, bridge := range s.bridges {
			if bridge == r.URL.Query().Get("bridge") {
				_, _ = fmt.Fprintln(w, name)
			}
		}
	case "remove":
		delete(s.bridges, name)
		delete(s.present, name) // also when it is missing: otherwise the removal would never end
	case "exists":
		_, _ = io.WriteString(w, strconv.FormatBool(s.present[name]))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *mediaServer) holdRemovals(caller string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.holdRemovalsOf = caller
}

func (s *mediaServer) has(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.present[name]
}

func (s *mediaServer) log() ([]mediaRequest, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]mediaRequest(nil), s.requests...), s.mostAssistants
}

// stoppedCall is one call whose first owner is a child process.
type stoppedCall struct {
	t      *testing.T
	b      *base
	key    participationstore.Key
	human  string
	media  *mediaServer
	store  *participationstore.Store
	child  *proc.Worker
	goTime time.Time // taken before the child may begin its first command
	// wakes: the child is frozen and later tries its attach, which begins with a look at the call before the store refuses it.
	wakes bool
}

func newStoppedCall(t *testing.T, mode string) *stoppedCall {
	t.Helper()
	b := newBase(t)
	key := participationstore.Key{Account: "account-secret-" + rand.Text()[:8], Call: "call-" + rand.Text(), Generation: 1}
	human := "human-" + key.Call
	c := &stoppedCall{
		t: t, b: b, key: key, human: human, media: newMediaServer(t, human), store: b.openWith(b.url, labTiming),
		wakes: mode == modeHold || mode == modeInRenewal,
	}
	c.child = proc.Start(t, proc.Options{TestRun: "TestHelperParticipationProcess", Env: []string{
		helperMode + "=" + mode, helperDB + "=" + b.url, helperMedia + "=" + c.media.url,
		helperAccount + "=" + key.Account, helperCall + "=" + key.Call,
	}})
	c.child.Expect(t, "RESERVED", processWait)
	c.goTime = time.Now() // on this clock, before the child enters Begin
	c.send("go")
	return c
}

func (c *stoppedCall) send(line string) {
	c.t.Helper()
	if err := c.child.Send(line); err != nil {
		c.t.Fatal(err)
	}
}

func (c *stoppedCall) kill() {
	c.t.Helper()
	if err := c.child.Kill(); err != nil {
		c.t.Fatal(err)
	}
}

// old is the activation of the child.
func (c *stoppedCall) old() participationstore.Activation {
	c.t.Helper()
	a, err := c.store.Receipt(c.t.Context(), c.key, childActivation)
	if err != nil {
		c.t.Fatal(err)
	}
	return a
}

// replace claims the call in this process as soon as the lease of the child has ended.
func (c *stoppedCall) replace() *Call {
	c.t.Helper()
	d, l := &told{}, &logs{}
	config := Config{
		Key: c.key, Owner: replacementName, Installation: "test", Provider: "media", Inventory: newMediaClient(c.media.url, replacementName),
		Renew: labRenew, Dismissed: d.dismissed, Log: slog.New(slog.NewTextHandler(l, nil)),
	}
	deadline := time.Now().Add(processWait)
	for {
		call, err := own(c.t.Context(), config, c.store)
		if err == nil {
			c.t.Cleanup(func() {
				<-call.stopped
				noSecret(c.t, "the log", l.String())
			})
			return call
		}
		if !errors.Is(err, participationstore.ErrOwned) || time.Now().After(deadline) {
			c.t.Fatalf("the replacement does not own the call: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// invite brings the assistant of the replacement in, and asks at once and again until the call takes it. It returns its resource.
func (c *stoppedCall) invite(call *Call) string {
	c.t.Helper()
	scope := testScope(c.key)
	session, err := participation.New(c.t.Context(), scope, call, "test", labPermission, 8)
	if err != nil {
		c.t.Fatal(err)
	}
	revision := consent(c.t, session, scope)
	deadline := time.Now().Add(processWait)
	for {
		a, fresh, err := session.Reserve(scope.Owner, participation.Request{
			ID: replacementName, Scope: scope, Grant: "grant-secret", ConsentRevision: revision,
		})
		if err == nil && fresh {
			media := newMediaClient(c.media.url, replacementName)
			cleanup, cancel := context.WithTimeout(c.t.Context(), processWait)
			defer cancel()
			if err := a.ConfirmAnnouncement(); err != nil {
				c.t.Fatal(err)
			}
			// Only an ended old activation lets a new assistant be created: otherwise two could be in the call at once.
			if old := c.old(); old.State != participationstore.StateEnded {
				c.t.Fatalf("the replacement may create its assistant while the old activation is %s, not ended", old.State)
			}
			if err := a.AllocateResource(cleanup, media, media.create); err != nil {
				c.t.Fatalf("the create of the replacement: %v", err)
			}
			if _, err := a.AttachMedia(cleanup, mediaBridge, media); err != nil {
				c.t.Fatalf("the attach of the replacement: %v", err)
			}
			return a.ResourceID()
		}
		retry := errors.Is(err, participation.ErrBusy) || errors.Is(err, participation.ErrRefused) || errors.Is(err, participation.ErrSettling)
		if !retry {
			c.t.Fatalf("the replacement asks for an assistant: fresh %t, %v", fresh, err)
		}
		if time.Now().After(deadline) {
			old := c.old()
			c.t.Fatalf("the replacement could not invite within %v (%v): the old assistant %s was not removed: it is present at the media "+
				"server: %t, and its activation is %s", processWait, err, old.Resource, c.media.has(old.Resource), old.State)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// check compares what the media server saw and the rows with the rules of a takeover. stopped is when the child was killed or frozen.
func (c *stoppedCall) check(oldResource, newResource string, stopped time.Time) {
	c.t.Helper()
	requests, most := c.media.log()
	if most > 1 {
		c.t.Errorf("%d assistants of ours were in the call at once", most)
	}
	earliest := c.goTime.Add(labTiming.Command + labTiming.Settle)
	looked, removed := false, false
	for _, r := range requests {
		if r.op == "look" {
			// A look names no resource. The old process looks for its own attach before it is stopped, and a frozen one after it
			// wakes, when it tries the attach. Any other look of it is wrong.
			if r.caller == childCaller && r.at.After(stopped) && !c.wakes {
				c.t.Errorf("the old process looked at the call at %v, after it was stopped at %v", r.at, stopped)
			}
			if r.caller != childCaller && r.caller != replacementName {
				c.t.Errorf("a request of an unknown caller: %+v", r)
			}
			continue
		}
		if r.name == c.human {
			c.t.Errorf("the resource of a person was touched: %+v", r)
		}
		switch r.caller {
		case childCaller:
			if r.name != oldResource {
				c.t.Errorf("the old process sent %s for %s, not for its own %s", r.op, r.name, oldResource)
			}
			if r.op != "remove" && r.at.After(stopped) {
				c.t.Errorf("the old process sent %s at %v, after it was stopped at %v", r.op, r.at, stopped)
			}
		case replacementName:
			if r.op == "remove" && r.name != oldResource {
				c.t.Errorf("the replacement removed %s, which is not the old resource %s", r.name, oldResource)
			}
			if (r.op == "exists" && r.name == oldResource) || r.op == "create" {
				looked = looked || r.op == "exists"
				if r.at.Before(earliest) {
					c.t.Errorf("the replacement sent %s for %s %v after the go, before the command time and the settle time (%v) had passed",
						r.op, r.name, r.at.Sub(c.goTime), labTiming.Command+labTiming.Settle)
				}
			}
			removed = removed || (r.op == "remove" && r.name == oldResource)
		default:
			c.t.Errorf("a request of an unknown caller: %+v", r)
		}
	}
	if !looked || !removed {
		c.t.Errorf("the replacement looked for the old resource: %t, removed it by its name: %t", looked, removed)
	}
	if c.media.has(oldResource) || !c.media.has(newResource) || !c.media.has(c.human) {
		c.t.Errorf("at the media server the old assistant is there: %t, the new one: %t, the person: %t",
			c.media.has(oldResource), c.media.has(newResource), c.media.has(c.human))
	}
	old := c.old()
	if old.State != participationstore.StateEnded || old.Observed != participationstore.Absent {
		c.t.Errorf("the old activation is %s, observed %s", old.State, old.Observed)
	}
	if a, err := c.store.Receipt(c.t.Context(), c.key, replacementName); err != nil || a.State != participationstore.StateActive {
		c.t.Errorf("the new activation is %s, %v", a.State, err)
	}
}

// A process that stops at a step of the invitation leaves its assistant to the next owner of the call. That owner removes the old
// assistant by its name, looks for it only after the command time and the settle time, and only then brings a new one in.
func TestAnOwnerProcessThatStops(t *testing.T) {
	t.Parallel()
	t.Run("killed after the create was written down and before it was sent", func(t *testing.T) {
		t.Parallel()
		c := newStoppedCall(t, modeBeforeCreate)
		c.child.Expect(t, "CREATE-HELD", processWait)
		if old := c.old(); old.Operation != participationstore.Create {
			t.Fatalf("the create is not written down before it is sent: %+v", old)
		}
		c.kill()
		killed := time.Now()
		resource := c.old().Resource
		newResource := c.invite(c.replace())
		c.check(resource, newResource, killed)
		requests, _ := c.media.log()
		for _, r := range requests {
			if r.caller == childCaller && r.op == "create" {
				t.Errorf("the create of the killed process reached the media server: %+v", r)
			}
		}
	})
	t.Run("killed after the create", func(t *testing.T) {
		t.Parallel()
		c := newStoppedCall(t, modeAfterCreate)
		c.child.Expect(t, "CREATED", processWait)
		resource := c.old().Resource
		if !c.media.has(resource) {
			t.Fatal("the create did not reach the media server")
		}
		c.kill()
		killed := time.Now()
		c.check(resource, c.invite(c.replace()), killed)
	})
	t.Run("killed while its removal is held open", func(t *testing.T) {
		t.Parallel()
		c := newStoppedCall(t, modeInRemoval)
		c.media.holdRemovals(childCaller)
		c.child.Expect(t, "ACTIVE", processWait)
		resource := c.old().Resource
		c.send("remove")
		select {
		case name := <-c.media.held:
			if name != resource {
				t.Fatalf("the removal of %s is held, want %s", name, resource)
			}
		case <-time.After(processWait):
			t.Fatal("no removal reached the media server")
		}
		c.kill()
		killed := time.Now()
		if !c.media.has(resource) {
			t.Fatal("the held removal took effect")
		}
		c.check(resource, c.invite(c.replace()), killed)
	})
	t.Run("frozen beyond its lease", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("Windows has no SIGSTOP and SIGCONT")
		}
		c := newStoppedCall(t, modeHold)
		c.child.Expect(t, "HOLDING", processWait) // with audio, and with no store call open
		resource := c.old().Resource
		if err := c.child.Stop(); err != nil {
			t.Fatal(err)
		}
		frozen := time.Now()
		replacement := c.replace()
		// The lease of the replacement runs while the child wakes up, so the child cannot claim the call again.
		if err := c.child.Continue(); err != nil {
			t.Fatal(err)
		}
		c.send("try")
		c.child.Expect(t, "ATTACH refused", processWait)
		c.child.Expect(t, "RESERVE refused", processWait)
		c.child.Expect(t, "AUDIO false", processWait)
		c.check(resource, c.invite(replacement), frozen)
	})
	t.Run("frozen inside a transaction of the store that holds the lock on the call", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("Windows has no SIGSTOP and SIGCONT")
		}
		c := newStoppedCall(t, modeInRenewal)
		c.child.Expect(t, "RENEWING", processWait)
		resource := c.old().Resource
		session := c.lockActivations()
		frozen := c.freezeInsideARenewal(session)
		replacement := c.replace()
		// The lease of the child, the idle limit of half the lease, and one claim.
		if took, most := time.Since(frozen), labTiming.Lease+labTiming.Lease/2+requestLimit; took > most {
			t.Fatalf("the replacement took the call over %v after the freeze, want at most %v", took, most)
		}
		if state := c.sessionState(session); state != "" {
			t.Fatalf("the session of the frozen child is still there: %q", state)
		}
		if err := c.child.Continue(); err != nil {
			t.Fatal(err)
		}
		c.send("try")
		c.child.Expect(t, "ATTACH refused", processWait)
		c.child.Expect(t, "RESERVE refused", processWait)
		c.child.Expect(t, "AUDIO false", processWait)
		c.check(resource, c.invite(replacement), frozen)
	})
	t.Run("not frozen, the same child brings its assistant in", func(t *testing.T) {
		t.Parallel()
		c := newStoppedCall(t, modeHold)
		c.child.Expect(t, "HOLDING", processWait)
		resource := c.old().Resource
		c.send("try")
		c.child.Expect(t, "ATTACH ok", processWait)
		requests, _ := c.media.log()
		attached := false
		for _, r := range requests {
			attached = attached || (r.caller == childCaller && r.op == "attach" && r.name == resource)
		}
		if !attached {
			t.Fatalf("the attach of the child did not reach the media server: %+v", requests)
		}
	})
}
