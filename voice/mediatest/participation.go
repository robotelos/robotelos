// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/participation"
)

// Provider is what participation asks of a media backend, and the way to the audio of the assistant.
type Provider interface {
	participation.BridgeAttachment
	// Create makes the resource, which is not in the call yet. The context is for this request only.
	Create(ctx context.Context, id string) error
	// Transport returns the transport of a created resource, already joined with the context, which lasts as long as the
	// case. A case asks for it once. The backend closes it with the call.
	Transport(ctx context.Context, id string) (voice.Transport, error)
}

// ParticipationCall is one established call of two people, who send ToneA and ToneB. Bridge is its name at the provider.
type ParticipationCall struct {
	A, B     *Endpoint
	Bridge   string
	Provider Provider
}

// ParticipationBackend describes what runs the participation cases.
type ParticipationBackend struct {
	Name, Version, Digest string
	// Call establishes a new call and ends it with the test.
	Call func(t *testing.T) ParticipationCall
}

// RunParticipation runs every participation case as a subtest on its own call. The consent, the requests to the provider
// and the guard of the audio are those of the package participation.
func RunParticipation(t *testing.T, b ParticipationBackend) {
	t.Helper()
	t.Log(identity(b.Name, b.Version, b.Digest))
	for _, c := range participationCases {
		t.Run(c.name, func(t *testing.T) {
			if err := runParticipation(t.Context(), b.Call(t), product{}, c, t.Logf); err != nil {
				t.Error(err)
			}
		})
	}
}

type participationCase struct {
	name string
	run  func(*visit) error
}

var participationCases = []participationCase{
	{"no-assistant-without-both-consents", noAssistantWithoutBothConsents},
	{"silent-until-attached", silentUntilAttached},
	{"revocation-ends-the-audio-owner", revocationEndsTheAudio(scope.Owner)},
	{"revocation-ends-the-audio-other", revocationEndsTheAudio(scope.Other)},
}

var scope = participation.Scope{
	Call: "call", Agent: "agent", Audience: "both people",
	Owner: participation.Subject{Tenant: "tenant", Principal: "owner"},
	Other: participation.Subject{Tenant: "guests", Principal: "other"},
}

// admission is the part of participation.Session that decides.
type admission interface {
	Consent(subject participation.Subject, allowed bool) (uint64, error)
	Reserve(subject participation.Subject, req participation.Request) (*participation.Activation, bool, error)
}

// product replaces parts of the package participation with wrong ones. Only a test sets a field.
type product struct {
	admission func(*participation.Session, Provider) admission
	guard     func(*participation.Activation, voice.Transport) voice.Transport
}

// visit is one call during one participation case. The listeners run from the start of the case to its end, so no frame
// between two windows is lost.
type visit struct {
	*room
	bridge     string
	provider   *countedProvider
	admission  admission
	guard      func(*participation.Activation, voice.Transport) voice.Transport
	activation *participation.Activation
	audio      *switchedTransport
	// earA and earB are the people's listeners, own is that of the assistant's endpoint and tap the one at its transport.
	earA, earB, own, tap *listener
}

// peopleOnly gives runCase the people. The participation cases ask the provider for everything else.
type peopleOnly struct {
	Call
	ParticipationCall
}

func (p peopleOnly) Humans() (a, b *Endpoint) { return p.A, p.B }

// labTiming keeps the cases short. It is no proven value of any media server, and it is not the agreed one for the lab of the
// design, which is 5 s and 5 s (docs/architecture/design-durable-participation.md, section 6).
var labTiming = participation.Timing{Command: 2 * time.Second, Settle: 100 * time.Millisecond}

// removeLimit is for the time of a command, the settle time and the requests of a removal.
const removeLimit = 8 * time.Second

func runParticipation(ctx context.Context, call ParticipationCall, p product, c participationCase, logf func(string, ...any)) error {
	return runCase(ctx, peopleOnly{ParticipationCall: call}, testCase{c.name, func(r *room) error {
		record, err := participation.NewMemory(labTiming)
		if err != nil {
			return fmt.Errorf("open the record: %w", err)
		}
		session, err := participation.New(r.ctx, scope, record, "mediatest", 2*caseLimit, 1)
		if err != nil {
			return fmt.Errorf("open the session: %w", err)
		}
		v := &visit{
			room: r, bridge: call.Bridge, provider: &countedProvider{Provider: call.Provider},
			admission: session, guard: (*participation.Activation).GuardAudio,
		}
		if p.admission != nil {
			v.admission = p.admission(session, v.provider)
		}
		if p.guard != nil {
			v.guard = p.guard
		}
		defer v.stop()
		return c.run(v)
	}}, logf)
}

func (v *visit) stop() {
	for _, ear := range []*listener{v.earA, v.earB, v.own, v.tap} {
		if ear != nil {
			ear.stop()
		}
	}
}

// countedProvider counts every request.
type countedProvider struct {
	Provider
	requests atomic.Int64
}

func (p *countedProvider) Create(ctx context.Context, id string) error {
	p.requests.Add(1)
	return p.Provider.Create(ctx, id)
}

func (p *countedProvider) Transport(ctx context.Context, id string) (voice.Transport, error) {
	p.requests.Add(1)
	return p.Provider.Transport(ctx, id)
}

func (p *countedProvider) Attach(ctx context.Context, bridge, id string) error {
	p.requests.Add(1)
	return p.Provider.Attach(ctx, bridge, id)
}

func (p *countedProvider) Members(ctx context.Context, bridge string) ([]string, error) {
	p.requests.Add(1)
	return p.Provider.Members(ctx, bridge)
}

func (p *countedProvider) Remove(ctx context.Context, id string) error {
	p.requests.Add(1)
	return p.Provider.Remove(ctx, id)
}

func (p *countedProvider) Exists(ctx context.Context, id string) (bool, error) {
	p.requests.Add(1)
	return p.Provider.Exists(ctx, id)
}

// tappedTransport sits directly at the transport. The tap gets all audio that arrives, whatever a guard does with it, and
// passed counts the frames of the assistant that reached the transport.
type tappedTransport struct {
	voice.Transport
	tap     *transportConn
	handler atomic.Pointer[func([]int16)]
	passed  atomic.Int64
}

func (x *tappedTransport) SetAudioHandler(handler func([]int16)) { x.handler.Store(&handler) }

func (x *tappedTransport) receive(pcm []int16) {
	x.tap.receive(pcm)
	if handler := x.handler.Load(); handler != nil {
		(*handler)(pcm)
	}
}

func (x *tappedTransport) Play(pcm []int16) error {
	x.passed.Add(1)
	return x.Transport.Play(pcm)
}

// switchedTransport is the AudioTransport of the assistant's endpoint. Both ways of the audio go through the guard, or
// both go around it. So one endpoint shows what the guard holds back and what the backend still carries. It begins
// guarded.
type switchedTransport struct {
	raw     *tappedTransport
	guarded voice.Transport
	isRaw   atomic.Bool
	handler func([]int16)
	// refused counts the frames that the guard did not take, and delivered the calls of the handler. The handler counts
	// itself, because frames wait in the queue of the endpoint.
	refused, delivered atomic.Int64
}

func (x *switchedTransport) SetAudioHandler(handler func([]int16)) {
	// A guard calls it under the lock of its session, so it must not wait.
	x.handler = func(pcm []int16) {
		x.delivered.Add(1)
		handler(pcm)
	}
	x.setRaw(false)
}

func (x *switchedTransport) setRaw(raw bool) {
	if raw {
		x.raw.SetAudioHandler(x.handler)
	} else {
		x.guarded.SetAudioHandler(x.handler)
	}
	x.isRaw.Store(raw)
}

// Play goes on after a refusal of the guard, so that the assistant tries to speak until the case ends. Every other error
// is one of the fixture.
func (x *switchedTransport) Play(pcm []int16) error {
	if x.isRaw.Load() {
		return x.raw.Play(pcm)
	}
	err := x.guarded.Play(pcm)
	if errors.Is(err, participation.ErrStale) {
		x.refused.Add(1)
		return nil
	}
	return err
}

// open asks for the assistant, creates its resource and starts its endpoint, guarded. It does not attach. The cases give
// nobody an announcement, so the confirmation says nothing about one.
func (v *visit) open(revision uint64) error {
	activation, _, err := v.admission.Reserve(scope.Owner, participation.Request{
		ID: "activation", Scope: scope, Grant: "grant", ConsentRevision: revision,
	})
	if err != nil {
		return fmt.Errorf("ask for the assistant: %w", err)
	}
	if err := activation.ConfirmAnnouncement(); err != nil {
		return fmt.Errorf("confirm the announcement: %w", err)
	}
	if err := activation.AllocateResource(v.ctx, v.provider, v.provider.Create); err != nil {
		return fmt.Errorf("create the resource: %w", err)
	}
	transport, err := v.provider.Transport(v.ctx, activation.ResourceID())
	if err != nil {
		return fmt.Errorf("open the transport: %w", err)
	}
	raw := &tappedTransport{Transport: transport, tap: newTransportConn(nil)}
	transport.SetAudioHandler(raw.receive)
	v.activation, v.audio = activation, &switchedTransport{raw: raw, guarded: v.guard(activation, raw)}
	v.assistant = StartTransport(v.ctx, v.audio, assistantTone)
	v.own, v.tap = listen(v.assistant), listen(&Endpoint{streams: []packetConn{raw.tap}})
	return nil
}

// openWithConsent opens the assistant with the consent of both.
func (v *visit) openWithConsent() error {
	revision, err := v.consent(true, true)
	if err != nil {
		return err
	}
	return v.open(revision)
}

func (v *visit) consent(owner, other bool) (uint64, error) {
	_, err := v.admission.Consent(scope.Owner, owner)
	revision, otherErr := v.admission.Consent(scope.Other, other)
	if err := errors.Join(err, otherErr); err != nil {
		return 0, fmt.Errorf("give consent: %w", err)
	}
	return revision, nil
}

func (v *visit) attachMedia() error {
	if _, err := v.activation.AttachMedia(v.ctx, v.bridge, v.provider); err != nil {
		return fmt.Errorf("attach the assistant: %w", err)
	}
	return nil
}

// atTap watches what the transport gets from the backend.
func (v *visit) atTap(senders ...*Endpoint) *watch {
	return v.watchOn(v.tap, "the tap", v.assistant, senders...)
}

// peopleOnEars lets each person hear the other.
func (v *visit) peopleOnEars() watches {
	return watches{v.watchOn(v.earA, "person A", v.a, v.b), v.watchOn(v.earB, "person B", v.b, v.a)}
}

// everybodyHears judges one window in which all three hear each other, and leaves them sending.
func (v *visit) everybodyHears() error {
	return v.judgeGoingOn(watches{
		v.watchOn(v.earA, "person A", v.a, v.b, v.assistant).not(ToneA),
		v.watchOn(v.earB, "person B", v.b, v.a, v.assistant).not(ToneB),
		v.watchOn(v.own, "the assistant", v.assistant, v.a, v.b).not(assistantTone),
		v.atTap(v.a, v.b),
	})
}

// noAssistantWithoutBothConsents asks with the newest revision each time, so only the consent can be the reason.
func noAssistantWithoutBothConsents(v *visit) error {
	for _, given := range []struct {
		by           string
		owner, other bool
	}{{"nobody", false, false}, {"only the owner", true, false}, {"only the other person", false, true}} {
		revision, err := v.consent(given.owner, given.other)
		if err != nil {
			return err
		}
		err = v.open(revision)
		if err == nil {
			return failf("the assistant was let in with the consent of %s", given.by)
		}
		if !errors.Is(err, participation.ErrDenied) {
			return err
		}
		if n := v.provider.requests.Load(); n != 0 {
			return failf("the provider got %d requests with the consent of %s", n, given.by)
		}
	}
	return peopleAlone(v.room)
}

// silentUntilAttached goes around the guard before the attach, so that the backend is judged. Its absences count because
// the same endpoint is heard in the same way after the attach.
func silentUntilAttached(v *visit) error {
	const never = "never-created"
	answer := v.provider.Attach(v.ctx, v.bridge, never)
	exists, err := v.provider.Exists(v.ctx, never)
	if err != nil {
		return fmt.Errorf("look up a resource that was never created: %w", err)
	}
	v.logf("attach of a resource that was never created: %v, exists afterwards: %t", answer, exists)
	if exists {
		return failf("a resource that was never created exists after its attach")
	}
	v.earA, v.earB = listen(v.a), listen(v.b)
	if err := v.openWithConsent(); err != nil {
		return err
	}
	if err := v.refusedBeforeAttach(); err != nil {
		return err
	}

	v.audio.setRaw(true)
	sent := int(v.assistant.sent.Load())
	ws := v.peopleOnEars()
	ws[0].not(ToneA, assistantTone)
	ws[1].not(ToneB, assistantTone)
	ws = append(ws, v.watchOn(v.own, "the assistant", v.assistant).not(ToneA, ToneB), v.atTap().not(ToneA, ToneB))
	if err := v.judgeGoingOn(ws); err != nil {
		return fmt.Errorf("before the attach: %w", err)
	}
	if err := v.assistantWasSending(sent); err != nil {
		return err
	}

	if err := v.attachMedia(); err != nil {
		return err
	}
	if err := v.everybodyHears(); err != nil {
		return fmt.Errorf("around the guard after the attach: %w", err)
	}
	v.audio.setRaw(false)
	if err := v.everybodyHears(); err != nil {
		return fmt.Errorf("through the guard after the attach: %w", err)
	}
	return nil
}

// refusedBeforeAttach waits until the assistant tried to speak for 0.5 s. The guard must have refused every frame.
func (v *visit) refusedBeforeAttach() error {
	tried := func() int { return int(v.audio.refused.Load() + v.audio.raw.passed.Load()) }
	err := poll(v.ctx, hearsLimit, func() (bool, error) { return tried() >= lateFrames, nil })
	if errors.Is(err, errPollBound) {
		return tooFew("the assistant", tried(), lateFrames, hearsLimit)
	}
	if err != nil {
		return err
	}
	passed := v.audio.raw.passed.Load()
	v.logf("through the guard before the attach: %d frames refused, %d passed", v.audio.refused.Load(), passed)
	if passed != 0 {
		return failf("the guard let %d frames pass before the attach", passed)
	}
	return nil
}

// revocationEndsTheAudio counts every frame between the people from before the assistant comes until after it left.
func revocationEndsTheAudio(person participation.Subject) func(*visit) error {
	return func(v *visit) error {
		v.earA, v.earB = listen(v.a), listen(v.b)
		whole := v.peopleOnEars()
		if err := v.countFromNow(whole); err != nil {
			return err
		}
		if err := v.openWithConsent(); err != nil {
			return err
		}
		if err := v.attachMedia(); err != nil {
			return err
		}
		if err := v.everybodyHears(); err != nil {
			return fmt.Errorf("before the revocation: %w", err)
		}
		if err := v.revoke(person); err != nil {
			return fmt.Errorf("after the revocation: %w", err)
		}
		// The resource is still in the call, so the silence after the removal says something.
		v.audio.setRaw(true)
		if err := v.everybodyHears(); err != nil {
			return fmt.Errorf("around the guard after the revocation: %w", err)
		}
		if err := v.leave(whole); err != nil {
			return fmt.Errorf("after the removal: %w", err)
		}
		return nil
	}
}

// revoke takes back one consent and does nothing else. The audio must end in both directions, while the assistant goes on
// trying, the backend goes on delivering and the resource stays.
func (v *visit) revoke(person participation.Subject) error {
	ws := append(v.peopleOnEars(), v.atTap(v.a, v.b))
	for _, w := range ws[:2] {
		if err := v.mustEnd(w, w.ear.position(0), assistantTone); err != nil {
			return fmt.Errorf("%s before it: %w", w.name, err)
		}
	}
	if _, err := v.admission.Consent(person, false); err != nil {
		return fmt.Errorf("take back the consent: %w", err)
	}
	// The guard decides under the lock that Consent has just left. So both counts are final from here on.
	delivered, passed, refused := v.audio.delivered.Load(), v.audio.raw.passed.Load(), v.audio.refused.Load()
	sent := int(v.assistant.sent.Load())
	if err := v.beginNow(ws); err != nil {
		return err
	}
	if err := v.judgeSending(ws, lateFrames+quietFrames, quietLimit); err != nil {
		return err
	}
	if err := v.assistantWasSending(sent); err != nil {
		return err
	}
	delivered, passed = v.audio.delivered.Load()-delivered, v.audio.raw.passed.Load()-passed
	v.logf("through the guard after the revocation: %d frames refused, %d passed, %d calls of the handler",
		v.audio.refused.Load()-refused, passed, delivered)
	if delivered != 0 || passed != 0 {
		return failf("the guard let %d frames of the assistant pass and called its handler %d times", passed, delivered)
	}
	exists, err := v.provider.Exists(v.ctx, v.activation.ResourceID())
	if err != nil {
		return fmt.Errorf("look up the assistant: %w", err)
	}
	if !exists {
		return failf("the backend shows no resource before its removal")
	}
	return nil
}

// leave removes the assistant, which goes on sending around the guard, and ends the count of the whole case.
func (v *visit) leave(whole watches) error {
	own := v.watchOn(v.own, "the assistant", v.assistant)
	ws := append(v.peopleOnEars(), own)
	for i, ends := range [][]int{{assistantTone}, {assistantTone}, {ToneA, ToneB}} {
		if err := v.mustEnd(ws[i], ws[i].ear.position(0), ends...); err != nil {
			return fmt.Errorf("%s before it: %w", ws[i].name, err)
		}
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(v.ctx, removeLimit)
	defer cancel()
	err := v.activation.Remove(ctx, v.provider)
	if errors.Is(err, context.DeadlineExceeded) && v.ctx.Err() == nil {
		return failf("the resource is still there after %v: %w", time.Since(started).Round(time.Millisecond), err)
	}
	if err != nil {
		return fmt.Errorf("remove the assistant: %w", err)
	}
	if state := v.activation.State(); state != participation.Ended {
		return failf("the activation is %s", state)
	}
	exists, err := v.provider.Exists(v.ctx, v.activation.ResourceID())
	if err != nil {
		return fmt.Errorf("look up the assistant: %w", err)
	}
	if exists {
		return failf("the backend still shows the resource")
	}
	if err := v.beginNow(ws); err != nil {
		return err
	}
	if err := v.awaitSent(ws, lateFrames+quietFrames, quietLimit, nil); err != nil {
		return err
	}
	if err := v.assistantWasSending(own.sent); err != nil {
		return err
	}
	for _, d := range whole.ways() {
		d.name += " over the whole case"
	}
	return v.stopAndJudge(append(ws, whole...))
}
