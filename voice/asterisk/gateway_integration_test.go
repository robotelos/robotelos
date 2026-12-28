// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package asterisk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/mediatest"
	"github.com/robotelos/robotelos/voice/participation"
	"github.com/robotelos/robotelos/voice/rtp"
)

func TestNativeGatewayInSIPCall(t *testing.T) {
	address := os.Getenv("ROBOTELOS_TEST_ASTERISK_SIP")
	if address == "" {
		t.Skip("set ROBOTELOS_TEST_ASTERISK_SIP to the isolated SIP lab listener")
	}
	sip, err := netip.ParseAddrPort(address)
	if err != nil || !sip.Addr().Unmap().IsLoopback() || sip.Port() == 0 {
		t.Fatal("ROBOTELOS_TEST_ASTERISK_SIP must be a loopback address and port")
	}
	evidence := telephony.NewEvidence(telephony.SIPLab)
	if path := os.Getenv("ROBOTELOS_TEST_TELEPHONY_EVIDENCE"); path != "" {
		t.Cleanup(func() {
			data, err := json.MarshalIndent(evidence, "", "  ")
			if err != nil {
				t.Errorf("encode telephony evidence: %v", err)
				return
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Errorf("write telephony evidence: %v", err)
			}
		})
	}
	lab := startMixerLab(t)
	a := dialLab(t, lab.ctx, sip, lab.extension, "a", 350, 1)
	lab.attachHuman(t)
	b := dialLab(t, lab.ctx, sip, lab.extension, "b", 550, 2)
	lab.attachHuman(t)
	observe(evidence, func() { a.hears(t, []int{550}, []int{350, 850}) }, telephony.BeforeBToA)
	observe(evidence, func() { b.hears(t, []int{350}, []int{550, 850}) }, telephony.BeforeAToB)

	scope := participation.Scope{
		Call: lab.bridge, Owner: participation.Subject{Tenant: "acct_lab", Principal: "par_alice"},
		Other: participation.Subject{Tenant: "lab-guests", Principal: "par_other"},
		Agent: "mock", Audience: "shared-lab",
	}
	controller, err := participation.New(lab.ctx, scope, labRecord(t), "lab", time.Minute, 4)
	if err != nil {
		t.Fatal(err)
	}
	assistant := "gateway-" + lab.suffix
	request := participation.Request{ID: assistant, Scope: scope, Grant: "grant"}
	if _, _, err := controller.Reserve(scope.Owner, request); !errors.Is(err, participation.ErrDenied) {
		t.Fatalf("unconsented activation was admitted: %v", err)
	}
	if exists, err := lab.client.Exists(lab.ctx, assistant); err != nil || exists {
		t.Fatalf("provider resource before admission: exists=%t err=%v", exists, err)
	}
	evidence.Record(telephony.DeniedBeforeConsent, true)
	if _, err := controller.Consent(scope.Owner, true); err != nil {
		t.Fatal(err)
	}
	request.ConsentRevision, err = controller.Consent(scope.Other, true)
	if err != nil {
		t.Fatal(err)
	}
	activation, fresh, err := controller.Reserve(scope.Owner, request)
	if err != nil || !fresh {
		t.Fatalf("reserve assistant: fresh=%t err=%v", fresh, err)
	}
	replay, fresh, err := controller.Reserve(scope.Owner, request)
	if err != nil || fresh || replay != activation {
		t.Fatalf("duplicate activation: fresh=%t err=%v", fresh, err)
	}
	evidence.Record(telephony.DuplicateSuppressed, true)
	defer activation.Stop()

	// Send a synthetic announcement tone on a separate provider leg. Verify
	// receipt at both humans before allowing the assistant to attach.
	noticeID := "notice-" + lab.suffix
	notice := addMarker(t, lab.ctx, lab.client, lab.bridge, noticeID, lab.host, 1250, 4)
	observe(evidence, func() { a.hears(t, []int{550, 1250}, []int{350, 850}) }, telephony.NoticeToA)
	observe(evidence, func() { b.hears(t, []int{350, 1250}, []int{550, 850}) }, telephony.NoticeToB)
	notice.Stop()
	if err := lab.client.Remove(lab.ctx, noticeID); err != nil {
		t.Fatal(err)
	}
	waitChannelGone(t, lab.ctx, lab.client, noticeID)
	if err := activation.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}

	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	destination := netip.AddrPortFrom(lab.host, conn.LocalAddr().(*net.UDPAddr).AddrPort().Port())
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := lab.client.Remove(cleanup, activation.ResourceID()); err != nil {
			t.Errorf("remove gateway leg: %v", err)
		}
	})
	if err := activation.AllocateResource(lab.ctx, lab.client, func(ctx context.Context, resourceID string) error {
		return lab.client.Create(ctx, resourceID, destination)
	}); err != nil {
		t.Fatal(err)
	}
	peer, err := lab.client.Peer(activation.Lifetime(), activation.ResourceID())
	if err != nil {
		t.Fatal(err)
	}
	transport, err := rtp.New(conn, peer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = transport.Close() })

	const privateResult = "synthetic-private-companion-result"
	env := protocoltest.Start(t, protocoltest.WithAgent("companion-fixture", protocoltest.Reply(privateResult)))
	owner := env.Connect(protocoltest.NewPrincipal(scope.Owner.Principal, scope.Owner.Tenant))
	shared := env.Connect(protocoltest.NewPrincipal("par_lab_mixed", scope.Owner.Tenant))
	privateConversation, err := owner.Start(env.Context(), "companion-fixture", "Private companion conversation")
	if err != nil {
		t.Fatal(err)
	}
	if err := privateConversation.Send(env.Context(), "request private fixture result"); err != nil {
		t.Fatal(err)
	}
	for {
		message, err := privateConversation.Next(env.Context())
		if err != nil {
			t.Fatal(err)
		}
		if !message.Mine && message.Text == privateResult {
			break
		}
	}
	if _, err := shared.Open(env.Context(), privateConversation.ID()); err == nil {
		t.Fatal("shared voice principal opened the owner's conversation")
	} else if rejected, ok := errors.AsType[*protocol.Error](err); !ok || rejected.Code != protocol.CodeUnknownConversation {
		t.Fatalf("private conversation returned %v, want unknown conversation", err)
	}
	conversation, err := shared.Start(env.Context(), scope.Agent, "Authorized shared lab conversation")
	if err != nil {
		t.Fatal(err)
	}
	captions := &captionProbe{Transport: transport}
	var logOutput bytes.Buffer
	g := gateway.New(gateway.Config{Log: slog.New(slog.NewTextHandler(&logOutput, nil)), STT: labSTT{}, TTS: labTTS{}, Quiet: 40 * time.Millisecond})
	t.Cleanup(g.Close)
	// Attach the assistant after both humans received the announcement.
	mediaCtx, err := activation.AttachMedia(lab.ctx, lab.bridge, lab.client)
	if err != nil {
		t.Fatal(err)
	}
	closed := make(closedConversation)
	id, err := g.StartNative(mediaCtx, gateway.PreparedSession{
		Conversation: conversation, Closer: closed, Transport: activation.GuardAudio(captions), Language: "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	observe(evidence, func() { a.hears(t, []int{550, 850}, []int{350}) }, telephony.DuringBToA, telephony.AssistantToA)
	observe(evidence, func() { b.hears(t, []int{350, 850}, []int{550}) }, telephony.DuringAToB, telephony.AssistantToB)

	if _, err := controller.Consent(scope.Other, false); err != nil {
		t.Fatal(err)
	}
	if mediaCtx.Err() == nil {
		t.Fatal("revoked consent left the media lease active")
	}
	evidence.Record(telephony.LeaseRevoked, true)
	g.Stop(id)
	select {
	case <-closed:
	default:
		t.Fatal("gateway left the conversation connection open")
	}
	if logs := logOutput.String(); !strings.Contains(logs, "voice: heard") || strings.Contains(logs, "hello conference") ||
		strings.Contains(logs, privateResult) {
		t.Fatal("native log omitted recognition metadata or included conversation payload")
	}
	if captions.forwarded.Load() != 0 {
		t.Fatal("native SIP forwarded captions")
	}
	var sharedReply bool
	for _, message := range conversation.Projection().Messages {
		if strings.Contains(message.Text, privateResult) {
			t.Fatal("private result entered the shared voice conversation")
		}
		if !message.Mine && message.Text == "You said: hello conference" {
			sharedReply = true
		}
	}
	if !sharedReply {
		t.Fatal("the shared voice reply was not recorded in the shared conversation")
	}
	observe(evidence, func() {
		if err := activation.Remove(lab.ctx, lostRemoveReply{lab.client}); err != nil {
			t.Fatal(err)
		}
	}, telephony.AssistantRemoved)
	observe(evidence, func() { a.hears(t, []int{550}, []int{350, 850}) }, telephony.AfterBToA)
	observe(evidence, func() { b.hears(t, []int{350}, []int{550, 850}) }, telephony.AfterAToB)
	assertAllocationAndAttachRollback(t, lab, controller, scope, a, b, true)
	assertAllocationAndAttachRollback(t, lab, controller, scope, a, b, false)
}

func assertAllocationAndAttachRollback(t *testing.T, lab mixerLab, controller *participation.Session, scope participation.Scope, a, b markerEndpoint, loseCreateReply bool) {
	t.Helper()
	revision, err := controller.Consent(scope.Other, true)
	if err != nil {
		t.Fatal(err)
	}
	prefix := "attach-rollback-"
	if loseCreateReply {
		prefix = "create-rollback-"
	}
	id := prefix + lab.suffix
	activation, fresh, err := controller.Reserve(scope.Owner, participation.Request{ID: id, Scope: scope, Grant: "grant", ConsentRevision: revision})
	if err != nil || !fresh {
		t.Fatalf("reserve rollback fixture: fresh=%t err=%v", fresh, err)
	}
	defer activation.Stop()
	noticeID := "notice-" + id
	notice := addMarker(t, lab.ctx, lab.client, lab.bridge, noticeID, lab.host, 1250, 5)
	a.hears(t, []int{550, 1250}, []int{350, 850})
	b.hears(t, []int{350, 1250}, []int{550, 850})
	notice.Stop()
	if err := lab.client.Remove(lab.ctx, noticeID); err != nil {
		t.Fatal(err)
	}
	waitChannelGone(t, lab.ctx, lab.client, noticeID)
	if err := activation.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}

	rx, err := net.ListenUDP("udp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rx.Close() })
	destination := netip.AddrPortFrom(lab.host, rx.LocalAddr().(*net.UDPAddr).AddrPort().Port())
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := lab.client.Remove(cleanup, activation.ResourceID()); err != nil {
			t.Errorf("remove rollback fixture: %v", err)
		}
	})
	err = activation.AllocateResource(lab.ctx, lab.client, func(ctx context.Context, resourceID string) error {
		if createErr := lab.client.Create(ctx, resourceID, destination); createErr != nil {
			return createErr
		}
		if loseCreateReply {
			return context.DeadlineExceeded
		}
		return nil
	})
	if loseCreateReply {
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, participation.ErrCleanupUnconfirmed) {
			t.Fatalf("allocation rollback: %v", err)
		}
		if present, lookupErr := lab.client.Exists(lab.ctx, activation.ResourceID()); present || lookupErr != nil || activation.State() != participation.Ended {
			t.Fatalf("allocation rollback: present=%t state=%s lookup=%v", present, activation.State(), lookupErr)
		}
		a.hears(t, []int{550}, []int{350, 850})
		b.hears(t, []int{350}, []int{550, 850})
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if media, err := activation.AttachMedia(lab.ctx, lab.bridge, lostAttachReply{lab.client}); media != nil ||
		!errors.Is(err, context.DeadlineExceeded) || errors.Is(err, participation.ErrCleanupUnconfirmed) {
		t.Fatalf("attachment rollback: media=%v err=%v", media, err)
	}
	if activation.State() != participation.Ended {
		t.Fatalf("attachment rollback left state %s", activation.State())
	}
	if attached, err := lab.client.Attached(lab.ctx, lab.bridge, activation.ResourceID()); err != nil || attached {
		t.Fatalf("attachment rollback left bridge membership: attached=%t err=%v", attached, err)
	}
	a.hears(t, []int{550}, []int{350, 850})
	b.hears(t, []int{350}, []int{550, 850})
}

// otherWithAttach brings another assistant in directly after the attach, before the look that follows it.
type otherWithAttach struct {
	*Client
	enter func()
}

func (p otherWithAttach) Attach(ctx context.Context, bridge, id string) error {
	err := p.Client.Attach(ctx, bridge, id)
	p.enter()
	return err
}

// TestNoSecondAssistantOnTheMixer: an assistant of another installation is in the bridge, before the attach or directly after it. Ours
// leaves without a frame, and the other one and the people go on.
func TestNoSecondAssistantOnTheMixer(t *testing.T) {
	for name, before := range map[string]bool{"before the attach": true, "after the attach": false} {
		t.Run(name, func(t *testing.T) {
			lab := startMixerLab(t)
			a, b := lab.addHumans(t)
			otherID := "rbt-other-" + lab.suffix
			enter := func() { addMarker(t, lab.ctx, lab.client, lab.bridge, otherID, lab.host, 850, 3) }

			scope := participation.Scope{
				Call: lab.bridge, Owner: participation.Subject{Tenant: "acct_lab", Principal: "par_alice"},
				Other: participation.Subject{Tenant: "lab-guests", Principal: "par_other"}, Agent: "mock", Audience: "shared-lab",
			}
			session, err := participation.New(lab.ctx, scope, labRecord(t), "lab", time.Minute, 1)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := session.Consent(scope.Owner, true); err != nil {
				t.Fatal(err)
			}
			revision, err := session.Consent(scope.Other, true)
			if err != nil {
				t.Fatal(err)
			}
			activation, _, err := session.Reserve(scope.Owner, participation.Request{
				ID: "second", Scope: scope, Grant: "grant", ConsentRevision: revision,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := activation.ConfirmAnnouncement(); err != nil { // nobody gets a notice here
				t.Fatal(err)
			}
			_, destination, err := openLeg(t, lab.client, activation.ResourceID(), lab.host)
			if err != nil {
				t.Fatal(err)
			}
			if err := activation.AllocateResource(lab.ctx, lab.client, func(ctx context.Context, id string) error {
				return lab.client.Create(ctx, id, destination)
			}); err != nil {
				t.Fatal(err)
			}

			provider := participation.BridgeAttachment(lab.client)
			if before {
				enter()
			} else {
				provider = otherWithAttach{lab.client, enter}
			}
			media, err := activation.AttachMedia(lab.ctx, lab.bridge, provider)
			if media != nil || !errors.Is(err, participation.ErrOtherAssistant) || errors.Is(err, participation.ErrCleanupUnconfirmed) {
				t.Fatalf("attach next to another assistant: media=%v err=%v", media, err)
			}
			members, err := lab.client.Members(lab.ctx, lab.bridge)
			slices.Sort(members)
			if want := []string{"a-" + lab.suffix, "b-" + lab.suffix, otherID}; err != nil || !slices.Equal(members, want) {
				t.Fatalf("in the bridge are %q, want %q: %v", members, want, err)
			}
			drain(t, a, b)
			a.hears(t, []int{mediatest.ToneB, 850}, []int{mediatest.ToneA})
			b.hears(t, []int{mediatest.ToneA, 850}, []int{mediatest.ToneB})
		})
	}
}

type lostAttachReply struct{ *Client }

func (p lostAttachReply) Attach(ctx context.Context, bridge, id string) error {
	if err := p.Client.Attach(ctx, bridge, id); err != nil {
		return err
	}
	attached, err := p.Client.Attached(ctx, bridge, id)
	if err != nil {
		return err
	}
	if !attached {
		return errors.New("fixture did not observe the provider applying attachment")
	}
	return context.DeadlineExceeded
}

// The provider applies deletion, then the fixture loses the acknowledgment.
type lostRemoveReply struct{ *Client }

func (p lostRemoveReply) Remove(ctx context.Context, id string) error {
	if err := p.Client.Remove(ctx, id); err != nil {
		return err
	}
	return context.DeadlineExceeded
}

// A failed probe can call Fatal. Record its result during stack unwinding.
func observe(evidence telephony.Evidence, probe func(), checks ...telephony.Check) {
	passed := false
	defer func() {
		for _, check := range checks {
			evidence.Record(check, passed)
		}
	}()
	probe()
	passed = true
}

type captionProbe struct {
	voice.Transport
	forwarded atomic.Int64
}

func (p *captionProbe) SendCaption(voice.Caption) error {
	p.forwarded.Add(1)
	return nil
}

type closedConversation chan struct{}

func (c closedConversation) Close() error {
	close(c)
	return nil
}

type labSTT struct{}

func (labSTT) Open(ctx context.Context, _ voice.STTOptions) (voice.STTStream, error) {
	stream := &labRecognition{result: make(chan voice.Transcript, 1)}
	context.AfterFunc(ctx, func() { _ = stream.Close() })
	return stream, nil
}

type labRecognition struct {
	mu           sync.Mutex
	sent, closed bool
	result       chan voice.Transcript
}

func (s *labRecognition) Write(pcm []int16) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.sent {
		return nil
	}
	for _, sample := range pcm {
		if sample > 300 || sample < -300 {
			s.result <- voice.Transcript{Text: "hello conference", Final: true}
			s.sent = true
			break
		}
	}
	return nil
}

func (s *labRecognition) Transcripts() <-chan voice.Transcript { return s.result }

func (s *labRecognition) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.result)
	}
	return nil
}

// labTTS speaks an 850 Hz marker until the session stops it. A one-shot
// reply could end before the post-removal check, and a silent but still
// bridged assistant would then pass that check too. The reply is paced in
// real time, with a small lead so the playout never runs dry, and bounded by
// labTTSMax so it cannot outlive the lab.
type labTTS struct{}

const (
	labTTSChunk = 100 * time.Millisecond
	labTTSLead  = 3 // chunks sent before pacing starts
	labTTSMax   = 30 * time.Second
)

func (labTTS) Synthesize(ctx context.Context, text string, _ voice.TTSOptions, emit func([]int16) error) error {
	if text != "You said: hello conference" {
		return fmt.Errorf("unexpected lab response %q", text)
	}
	// 850 Hz completes whole cycles in 100 ms, so the chunks join without a click.
	pcm := make([]int16, voice.TTSRate*int(labTTSChunk/time.Millisecond)/1000)
	for i := range pcm {
		pcm[i] = int16(1800 * math.Sin(2*math.Pi*850*float64(i)/voice.TTSRate))
	}
	tick := time.NewTicker(labTTSChunk)
	defer tick.Stop()
	for sent := 0; sent < int(labTTSMax/labTTSChunk); sent++ {
		if err := emit(pcm); err != nil {
			return err
		}
		if sent < labTTSLead {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
	return nil
}

// TestLabTTSPlaysUntilStopped needs no lab. The post-removal check only
// proves the assistant is gone if the assistant was still speaking when it
// was removed, so the lab reply must keep sending until it is stopped.
func TestLabTTSPlaysUntilStopped(t *testing.T) {
	const reply = "You said: hello conference"
	t.Run("context end", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		emits := make(chan struct{}, 1024)
		done := make(chan error, 1)
		go func() {
			done <- labTTS{}.Synthesize(ctx, reply, voice.TTSOptions{}, func(pcm []int16) error {
				if level16(pcm, 850) < 200 {
					t.Error("lab reply chunk lacks the 850 Hz marker")
				}
				emits <- struct{}{}
				return nil
			})
		}()
		listen := time.After(time.Second)
		for listening := true; listening; {
			select {
			case err := <-done:
				t.Fatalf("lab reply ended after %d chunks before it was stopped: %v", len(emits), err)
			case <-listen:
				listening = false
			}
		}
		if len(emits) < 4 {
			t.Fatalf("lab reply sent %d chunks in a second, want a continuous stream", len(emits))
		}
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("lab reply kept playing after its context ended")
		}
	})
	t.Run("emit error", func(t *testing.T) {
		stop := errors.New("playout stopped")
		calls := 0
		err := labTTS{}.Synthesize(t.Context(), reply, voice.TTSOptions{}, func([]int16) error {
			if calls++; calls == 2 {
				return stop
			}
			return nil
		})
		if !errors.Is(err, stop) || calls != 2 {
			t.Fatalf("Synthesize = %v after %d emits, want the first emit error after 2", err, calls)
		}
	})
}

func level16(pcm []int16, hz int) float64 {
	var real, imag float64
	for i, sample := range pcm {
		sin, cos := math.Sincos(2 * math.Pi * float64(hz*i) / voice.TTSRate)
		real += float64(sample) * cos
		imag += float64(sample) * sin
	}
	return math.Hypot(real, imag) / float64(len(pcm))
}
