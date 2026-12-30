//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/robotelos/robotelos/faultkit/proxy"
	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/participation"
	"github.com/robotelos/robotelos/voice/participation/recordtest"
)

// On Windows go-winio, which the Docker client behind Testcontainers uses, keeps one goroutine for the life of the process.
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(withPostgres{m}, goleak.IgnoreAnyFunction("github.com/Microsoft/go-winio.ioCompletionProcessor"))
}

// withPostgres stops the PostgreSQL of this binary before goleak looks.
type withPostgres struct{ m *testing.M }

func (w withPostgres) Run() int { return pgtest.Run(w.m) }

// The real clock runs here. Audio is allowed for 4 seconds after the start of the last good renewal.
var (
	realTiming = participationstore.Timing{
		Lease: 5 * time.Second, Margin: time.Second, Command: time.Second, Settle: 300 * time.Millisecond, LockTimeout: 10 * time.Second,
	}
	realRenew = time.Second
)

// base is a database of its own.
type base struct {
	t     *testing.T
	admin *sql.DB
	url   string // as the role robotelos_participation
}

func newBase(t *testing.T) *base {
	t.Helper()
	schema := pgtest.NewDatabase(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	b := &base{
		t: t, admin: pgtest.OpenDB(t, schema.Admin, 4),
		url: pgtest.WithParams(t, schema.Admin, "options", "-c role=robotelos_participation"),
	}
	b.rotatedAt("now() - interval '1 day'")
	return b
}

// rotatedAt begins a new life of the database at this time.
func (b *base) rotatedAt(when string) {
	b.t.Helper()
	if _, err := b.admin.ExecContext(b.t.Context(),
		`UPDATE robotelos_participation_store SET epoch = gen_random_uuid(), rotated_at = `+when); err != nil {
		b.t.Fatal(err)
	}
}

func (b *base) open(url string) *participationstore.Store {
	b.t.Helper()
	return b.openWith(url, realTiming)
}

func (b *base) openWith(url string, timing participationstore.Timing) *participationstore.Store {
	b.t.Helper()
	store, err := participationstore.New(pgtest.OpenDB(b.t, url, 16), timing)
	if err != nil {
		b.t.Fatal(err)
	}
	return store
}

// behindProxy is a store whose connections a test can cut.
func (b *base) behindProxy() (*participationstore.Store, *proxy.Proxy) {
	b.t.Helper()
	u, err := url.Parse(b.url)
	if err != nil {
		b.t.Fatal(err)
	}
	px := proxy.New(b.t, u.Host)
	u.Host = px.Addr()
	return b.open(u.String()), px
}

// process is one owner of a call.
type process struct {
	*Call
	t        *testing.T
	key      participationstore.Key
	provider *provider
	told     *told
}

func newKey() participationstore.Key {
	return participationstore.Key{Account: "account-secret", Call: "call-" + rand.Text(), Generation: 1}
}

// start claims the call. At the end of the test the process stops, and nothing of it is left.
func start(t *testing.T, store recordStore, key participationstore.Key, p *provider) (*process, error) {
	t.Helper()
	return startEvery(t, store, key, p, realRenew)
}

// startEvery claims the call with this time between two renewals.
func startEvery(t *testing.T, store recordStore, key participationstore.Key, p *provider, renew time.Duration) (*process, error) {
	t.Helper()
	d, l := &told{}, &logs{}
	config := testConfig("process-"+rand.Text(), p, d, l)
	config.Key, config.Renew = key, renew
	call, err := own(t.Context(), config, store)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() {
		<-call.stopped
		noSecret(t, "the log", l.String())
	})
	return &process{Call: call, t: t, key: key, provider: p, told: d}, nil
}

func started(t *testing.T, store recordStore, key participationstore.Key, p *provider) *process {
	t.Helper()
	process, err := start(t, store, key, p)
	if err != nil {
		t.Fatal(err)
	}
	return process
}

func (p *process) ok(what string, err error) {
	p.t.Helper()
	if err != nil {
		p.t.Fatalf("%s: %v", what, err)
	}
}

func (p *process) reserve(id string) (participation.Stored, error) {
	e := entry(id)
	e.Scope, e.ResourceID = testScope(p.key), p.resource(id)
	return p.Reserve(p.t.Context(), e)
}

func (p *process) resource(id string) string { return "rbt-test-" + p.key.Call + id }

// active brings an assistant in.
func (p *process) active(id string) {
	p.t.Helper()
	stored, err := p.reserve(id)
	if err != nil || !stored.Fresh {
		p.t.Fatalf("reserve %s: %+v, %v", id, stored, err)
	}
	for _, op := range []participation.Operation{participation.Create, participation.Attach} {
		_, err := p.Begin(p.t.Context(), id, op)
		p.ok("begin", err)
		p.provider.set(p.resource(id), true)
		p.ok("finish", p.Finish(p.t.Context(), id, op, participation.Present))
	}
	p.ok("activate", p.Activate(p.t.Context(), id))
	if !p.AudioAllowed(time.Now()) {
		p.t.Fatal("an active assistant has no audio")
	}
}

func (p *process) remove(id string) {
	p.t.Helper()
	p.ok("remove", participation.RemoveResource(p.t.Context(), p.Call, id, p.resource(id), p.provider))
}

// becomesActive waits until the record takes a new assistant. An early request is refused and leaves nothing.
func (p *process) becomesActive(id string) {
	p.t.Helper()
	for {
		_, err := p.reserve(id + "-early")
		if err == nil {
			break
		}
		if !errors.Is(err, participation.ErrBusy) && !errors.Is(err, participation.ErrRefused) && !errors.Is(err, participation.ErrSettling) {
			p.t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	p.remove(id + "-early")
	p.active(id)
}

func TestPostgresKeepsTheRulesOfARecord(t *testing.T) {
	t.Parallel()
	// Some cases ask again after the time of a command and want an answer before the settle time. These times leave a busy machine
	// half a second for the requests between them.
	timing := realTiming
	timing.Command, timing.Settle = 2*time.Second, time.Second
	timing.Margin = timing.Command / 4 // some cases ask for a permission of the length of one command
	b := newBase(t)
	store := b.openWith(b.url, timing)
	recordtest.Run(t, func(t *testing.T, check func(*testing.T, recordtest.Fixture)) {
		t.Helper()
		t.Parallel()
		p := started(t, store, newKey(), newProvider())
		check(t, recordtest.Fixture{
			Record: p, Scope: testScope(p.key), Timing: participation.Timing{Command: timing.Command, Settle: timing.Settle},
			Wait: time.Sleep,
		})
	})
}

// The first owner is cut off from the database and goes on to run. Both moments are on one clock.
func TestASecondOwnerNeverHasTheCallWhileTheFirstHasAudio(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	cut, px := b.behindProxy()
	direct, media, key := b.open(b.url), newProvider(), newKey()
	first := started(t, cut, key, media)
	first.active("one")
	if _, err := start(t, direct, key, media); !errors.Is(err, participationstore.ErrOwned) {
		t.Fatalf("a second owner beside the first: %v", err)
	}

	px.Cut(time.Hour)
	var sampler sync.WaitGroup
	var lastAllowed time.Time
	stop := make(chan struct{})
	sampler.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if now := time.Now(); first.AudioAllowed(now) {
				lastAllowed = now
			}
			time.Sleep(time.Millisecond)
		}
	})
	var second *process
	var claimed time.Time // before the request that succeeded
	wait.Eventually(t, "the second owner", time.Minute, func() bool {
		claimed = time.Now()
		var err error
		second, err = start(t, direct, key, media)
		if err != nil && !errors.Is(err, participationstore.ErrOwned) {
			t.Fatal(err)
		}
		return err == nil
	})
	time.Sleep(100 * time.Millisecond)
	close(stop)
	sampler.Wait()
	gap := claimed.Sub(lastAllowed)
	t.Logf("the second owner claimed %v after the last frame of the first", gap)
	if lastAllowed.IsZero() || gap <= 0 {
		t.Fatalf("last frame %v, claim %v", lastAllowed, claimed)
	}

	second.becomesActive("two")
	if media.has(first.resource("one")) || !media.has(second.resource("two")) {
		t.Fatal("the second owner did not clean up, or removed its own assistant")
	}
	px.Heal()
	select {
	case <-first.Done():
	case <-time.After(time.Minute):
		t.Fatal("the first owner does not see that another one has the call")
	}
	if first.AudioAllowed(time.Now()) || !second.AudioAllowed(time.Now()) {
		t.Fatal("the audio belongs to the second owner")
	}
	if ids, _ := first.told.all(); len(ids) == 0 || ids[0] != "one" {
		t.Fatalf("the first owner was told %q", ids)
	}
}

// lossy sends only the requests to reserve through a store of its own.
type lossy struct {
	*participationstore.Store
	reserve *participationstore.Store
}

func (l lossy) Reserve(ctx context.Context, own participationstore.Ownership, r participationstore.Request) (
	participationstore.Activation, bool, error,
) {
	return l.reserve.Reserve(ctx, own, r)
}

// speaker is a transport that takes every frame.
type speaker struct {
	voice.Transport
	frames int
}

func (s *speaker) Play([]int16) error { s.frames++; return nil }

// visit is a session of both people on a call.
type visit struct {
	*participation.Session
	t     *testing.T
	scope participation.Scope
}

func newVisit(p *process) *visit {
	p.t.Helper()
	scope := testScope(p.key)
	session, err := participation.New(p.t.Context(), scope, p.Call, "test", time.Minute, 8)
	p.ok("session", err)
	return &visit{Session: session, t: p.t, scope: scope}
}

// request asks for an assistant after both have agreed.
func (v *visit) request(id string) (*participation.Activation, bool, error) {
	v.t.Helper()
	var revision uint64
	for _, person := range []participation.Principal{v.scope.Owner, v.scope.Other} {
		var err error
		if revision, err = v.Consent(person, true); err != nil {
			v.t.Fatal(err)
		}
	}
	return v.Reserve(v.scope.Owner, participation.Request{ID: id, Scope: v.scope, Grant: "grant-secret", ConsentRevision: revision})
}

func TestALostAnswerToAReserveIsCleanedUp(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	cut, px := b.behindProxy()
	direct := b.open(b.url)
	p := started(t, lossy{direct, cut}, newKey(), newProvider())
	v := newVisit(p)
	if _, err := cut.Receipt(t.Context(), p.key, "none"); !errors.Is(err, participationstore.ErrNotFound) {
		t.Fatalf("the way through the proxy: %v", err)
	}
	px.CutAfterClientBytes("commit\x00", 200*time.Millisecond)
	if _, _, err := v.request("one"); err == nil || errors.Is(err, participation.ErrRefused) || px.Triggered() != 1 {
		t.Fatalf("the answer was not lost: %v", err)
	}
	// The session forgot the request, so it cannot remove it.
	if _, err := v.Consent(v.scope.Other, false); err != nil {
		t.Fatal(err)
	}
	wait.Eventually(t, "the end of the leftover", time.Minute, func() bool {
		a, err := direct.Receipt(t.Context(), p.key, "one")
		if err != nil {
			t.Fatal(err)
		}
		return a.State == participationstore.StateEnded
	})
	if _, fresh, err := v.request("two"); err != nil || !fresh {
		t.Fatalf("the next request: fresh %t, %v", fresh, err)
	}
}

func TestADismissalByAnotherProcessIsSeen(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	p := started(t, b.open(b.url), newKey(), newProvider())
	p.active("one")
	if _, err := b.open(b.url).Dismiss(t.Context(), p.key, "one"); err != nil {
		t.Fatal(err)
	}
	dismissed := time.Now()
	wait.Eventually(t, "the end of the audio", time.Minute, func() bool { return !p.AudioAllowed(time.Now()) })
	t.Logf("the audio ended %v after the wish, with a renewal every %v", time.Since(dismissed), realRenew)
	wait.Eventually(t, "the word to the session", time.Minute, func() bool { return p.told.times() > 0 })
	p.remove("one")
	p.active("two")
}

func TestANewStoreEpochWhileAnAssistantIsActive(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	p := started(t, b.open(b.url), newKey(), newProvider())
	p.active("one")
	b.rotatedAt("clock_timestamp()")
	wait.Eventually(t, "the end of the audio", time.Minute, func() bool { return p.told.times() > 0 && !p.AudioAllowed(time.Now()) })
	p.remove("one")
	if p.provider.has(p.resource("one")) {
		t.Fatal("the assistant is still there")
	}
	p.becomesActive("two")
}

func TestTheLifeOfAnAssistantInASession(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	store, key := b.open(b.url), newKey()
	p := started(t, store, key, newProvider())
	v := newVisit(p)
	a, fresh, err := v.request("one")
	if err != nil || !fresh {
		t.Fatalf("reserve: fresh %t, %v", fresh, err)
	}
	p.ok("announce", a.ConfirmAnnouncement())
	p.ok("create", a.AllocateResource(t.Context(), p.provider, p.provider.create))
	media, err := a.AttachMedia(t.Context(), "bridge", p.provider)
	p.ok("attach", err)
	out := &speaker{}
	guarded := a.GuardAudio(out)
	for range 100 {
		p.ok("a frame", guarded.Play(make([]int16, 160)))
		time.Sleep(20 * time.Millisecond) // beyond a renewal
	}
	if _, err := v.Consent(v.scope.Other, false); err != nil {
		t.Fatal(err)
	}
	if err := guarded.Play(make([]int16, 160)); err == nil || out.frames != 100 || media.Err() == nil {
		t.Fatalf("audio without a consent: %d frames, %v", out.frames, err)
	}
	if err := p.Release(t.Context()); !errors.Is(err, participation.ErrBusy) {
		t.Fatalf("release with an open activation: %v", err)
	}
	p.ok("remove", a.Remove(t.Context(), p.provider))
	if a.State() != participation.Ended || p.provider.has(a.ResourceID()) {
		t.Fatalf("state %s", a.State())
	}
	p.ok("release", p.Release(t.Context()))
	started(t, store, key, p.provider) // at once
}

// A restore of the database to a moment before the call was claimed, while its assistant is live: another owner can have the call, and
// only the media server knows that somebody is there.
func TestNoSecondAssistantAfterTheDatabaseWasSetBack(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	store, key, media := b.open(b.url), newKey(), newProvider()
	media.join("bridge", "person")
	invite := func(p *process, id string) (*participation.Activation, context.Context, error) {
		a, fresh, err := newVisit(p).request(id)
		if err != nil || !fresh {
			t.Fatalf("reserve %s: fresh %t, %v", id, fresh, err)
		}
		p.ok("announce", a.ConfirmAnnouncement())
		p.ok("create", a.AllocateResource(t.Context(), media, media.create))
		mediaCtx, err := a.AttachMedia(t.Context(), "bridge", media)
		return a, mediaCtx, err
	}
	// The first owner renews every 3 seconds. Its next renewal finds no row and closes its audio, so the refusal of the second one has
	// to come before that.
	const renew = 3 * time.Second
	claimed := time.Now()
	first, err := startEvery(t, store, key, media, renew)
	if err != nil {
		t.Fatal(err)
	}
	live, liveMedia, err := invite(first, "one")
	if err != nil {
		t.Fatal(err)
	}
	liveAudio := live.GuardAudio(&speaker{})
	for _, table := range []string{"robotelos_participations", "robotelos_participation_calls"} {
		if _, err := b.admin.ExecContext(t.Context(), `DELETE FROM `+table+` WHERE account_id = $1`, key.Account); err != nil {
			t.Fatal(err)
		}
	}
	second := started(t, store, key, media) // at once, although the lease of the first one would still run
	later, _, err := invite(second, "two")
	if !errors.Is(err, participation.ErrOtherAssistant) || errors.Is(err, participation.ErrCleanupUnconfirmed) {
		t.Fatalf("the second assistant next to the live one: %v", err)
	}
	if took := time.Since(claimed); took >= renew {
		t.Fatalf("the refusal came %v after the claim, not before the next renewal: the test did not prepare what it names", took)
	}
	if err := liveAudio.Play(nil); err != nil || liveMedia.Err() != nil {
		t.Fatalf("the live assistant lost its audio when the second one was refused: %v, %v", err, liveMedia.Err())
	}
	for _, c := range media.asked("attach") {
		if c.id != live.ResourceID() {
			t.Errorf("an attach of %s was sent", c.id)
		}
	}
	for _, c := range media.asked("remove") {
		if c.id != later.ResourceID() {
			t.Errorf("the second owner removed %s", c.id)
		}
	}
	if err := later.GuardAudio(&speaker{}).Play(nil); !errors.Is(err, participation.ErrStale) {
		t.Errorf("the second assistant has audio: %v", err)
	}
	if later.State() != participation.Ended || media.has(later.ResourceID()) || !media.has(live.ResourceID()) || !media.has("person") {
		t.Errorf("the second one is %s and there: %t, the live one is there: %t, the person: %t",
			later.State(), media.has(later.ResourceID()), media.has(live.ResourceID()), media.has("person"))
	}
	// The first owner learns of the lost row only at its own renewal, and then closes the audio itself.
	wait.Eventually(t, "the end of the live audio", time.Minute, func() bool { return liveAudio.Play(nil) != nil })
	if liveMedia.Err() == nil {
		t.Error("the media of the live assistant goes on after its audio was refused")
	}
}

// A restore of the database to a moment before the request: only this process knows of its assistant, so it keeps the call.
func TestACallIsNotGivenBackWhenItsActivationIsLost(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	store, key, media := b.open(b.url), newKey(), newProvider()
	first := started(t, store, key, media)
	first.active("one")
	if _, err := b.admin.ExecContext(t.Context(), `DELETE FROM robotelos_participations WHERE account_id = $1`, key.Account); err != nil {
		t.Fatal(err)
	}
	if err := first.Release(t.Context()); !errors.Is(err, participation.ErrBusy) {
		t.Fatalf("release: %v", err)
	}
	if _, err := start(t, store, key, media); !errors.Is(err, participationstore.ErrOwned) {
		t.Fatalf("a second owner: %v", err)
	}
}
