// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/caller"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/participation"
)

// File is the JSON file that names the two phones, after they were registered at the core.
type File struct {
	Proxy netip.AddrPort `json:"proxy"`
	Room  string         `json:"room"`
	User  Line           `json:"user"`
	Other Line           `json:"other"`
}

// ParseFile reads the file strictly. Its values go into SIP headers, so a control character is refused.
func ParseFile(data []byte) (File, error) {
	var f File
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return File{}, fmt.Errorf("phonelab: read the phones: %w", err)
	}
	if !f.Proxy.IsValid() || !f.User.Address.IsValid() || !f.Other.Address.IsValid() || f.Room == "" || f.User.Identity == "" || f.Other.Identity == "" {
		return File{}, errors.New("phonelab: proxy, room and the identity and address of both phones are required")
	}
	if strings.ContainsFunc(f.Room+f.User.Identity+f.User.Route+f.Other.Identity+f.Other.Route, unicode.IsControl) {
		return File{}, errors.New("phonelab: a value of the phones has a control character")
	}
	return f, nil
}

// Telephone is the phone of one person. Hangup may be called at any time, also when Dial has failed or was never called.
type Telephone interface {
	CallID() string
	Dial(ctx context.Context) error
	Speak(ctx context.Context, pcm []int16) error
	Hangup(ctx context.Context) error
}

// Config is what a Lab needs.
type Config struct {
	Phones File
	// AllowedURLs are the Robotelos servers that a request may name. The token of the person goes there.
	AllowedURLs []string
	Recordings  string // the directory; each call gets one in it
	// The voices of the people are defaults; a request can name others.
	UserVoice, OtherVoice, AssistantVoice string
	STTModel, TTSModel                    string
	TTS                                   voice.TTS
	Assistant                             Assistant
	NewRoom                               func() (Room, error)
	NewPhone                              func(PhoneConfig) Telephone
	OpenConversation                      func(ctx context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error)
	// MediaTimeout is PhoneConfig.MediaTimeout of every phone of a call: it counts from the answer, so it must be longer than the
	// silence of the setup. A phone that ends its call for it makes the setup or Stop fail with an error that wraps ErrMediaInactive.
	// Zero: never.
	MediaTimeout time.Duration
	// AuthorityStopsAfter is for a proof only. This long after the assistant came in, the authority that renews its permission stops
	// answering, so the assistant has to leave by itself. It can only go earlier with it. Zero means never.
	AuthorityStopsAfter time.Duration
	Log                 *slog.Logger
}

// Lab is a line with a second person: it calls the room with two phones, lets the assistant in when both have heard the notice, and
// takes it out again. It runs one call at a time.
type Lab struct {
	cfg Config
	ctx context.Context // of the process

	gap, settle, quiet, quietLimit, noticeLimit time.Duration
	commands                                    participation.Timing
	callLimit                                   time.Duration // after which a call that nobody ended is ended
	removeLimit                                 time.Duration // for taking the assistant out

	mu      sync.Mutex
	current *sharedCall
}

var (
	_ caller.SharedCallGateway = (*Lab)(nil)
	_ caller.TimingsGateway    = (*Lab)(nil)
)

// ErrBusy is returned for a second call at the same time.
var ErrBusy = errors.New("phonelab: the line is busy with another call")

var errNoCall = errors.New("phonelab: there is no such call")

const (
	defaultOtherVoice = "am_michael"
	// callLimit is the longest call. The assistant is there only while its permission is renewed (docs/architecture/design-durable-participation.md,
	// section 6).
	callLimit   = 15 * time.Minute
	permission  = 10 * time.Second
	renewal     = 3 * time.Second
	arriveLimit = 10 * time.Second // of a person who was answered, in the room
	endLimit    = 60 * time.Second // of the whole clean-up
	// loud is the level above which a sample counts as sound, as for the simulated person on LiveKit. noticeFrames of it are 200 ms.
	loud         = 1500
	hangover     = 700 * time.Millisecond
	noticeFrames = 10
)

// NewLab returns a lab. ctx is the context of the process: when it ends, the assistant loses its permission and a setup stops.
func NewLab(ctx context.Context, cfg Config) *Lab {
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.OtherVoice == "" {
		cfg.OtherVoice = defaultOtherVoice
	}
	return &Lab{
		cfg: cfg, ctx: ctx, gap: 400 * time.Millisecond, settle: 500 * time.Millisecond,
		quiet: 1500 * time.Millisecond, quietLimit: 30 * time.Second, noticeLimit: 2 * time.Second,
		commands:  participation.Timing{Command: 2 * time.Second, Settle: 100 * time.Millisecond},
		callLimit: callLimit, removeLimit: 30 * time.Second,
	}
}

// sharedCall is one call. work is held by the one that builds it, changes it or ends it.
type sharedCall struct {
	lab    *Lab
	id     string
	req    caller.StartRequest
	ctx    context.Context // ends when the call has to end
	cancel context.CancelFunc
	log    *slog.Logger
	voices map[string]string // of the user, the other person and the assistant
	ears   map[string]*ear
	phones map[string]Telephone
	heard  *caller.Detector // what the user heard while the assistant was in the call

	work          sync.Mutex
	over          bool
	room          Room
	bridge        string
	rec           *recording
	before, after []utterance
	notice        []int16
	consents      *participation.Session
	scope         participation.Scope
	activation    *participation.Activation
	kept          chan struct{} // closed when keep has returned
	keepErr       error         // why the assistant is not proven gone, after kept
	conversation  io.Closer     // until the assistant's session owns it
	limit         *time.Timer   // ends a call that nobody ends

	mu          sync.Mutex
	steps       []step
	session     string // of the assistant
	assistantIn bool
	silentFrom  time.Time // when the authority stops answering, or zero
	sink        func(at time.Time, pcm []int16)
}

type utterance struct {
	by  string
	pcm []int16
}

// ear counts the loud frames that a phone has received.
type ear struct {
	mu   sync.Mutex
	loud int
}

func (e *ear) hear(pcm []int16) {
	for _, v := range pcm {
		if v > loud || v < -loud {
			e.mu.Lock()
			e.loud++
			e.mu.Unlock()
			return
		}
	}
}

func (e *ear) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.loud
}

// Start implements caller.Gateway. The line always has two people, so it refuses a call without the block.
func (*Lab) Start(context.Context, gateway.StartRequest) (gateway.StartResponse, error) {
	return gateway.StartResponse{}, errors.New("phonelab: a call on this line needs the call block: who the other person is and the notice")
}

// StartShared implements caller.SharedCallGateway. When ctx ends before the assistant is in, everything is taken down again; after that
// the call does not depend on ctx.
func (l *Lab) StartShared(ctx context.Context, r caller.StartRequest) (gateway.StartResponse, error) {
	if r.Call == nil {
		return l.Start(ctx, gateway.StartRequest{})
	}
	if !gateway.URLAllowed(r.RobotelosURL, l.cfg.AllowedURLs) {
		return gateway.StartResponse{}, gateway.ErrForbiddenURL
	}
	c := l.newCall(r)
	c.work.Lock()
	defer c.work.Unlock()
	l.mu.Lock()
	if l.current != nil {
		l.mu.Unlock()
		c.cancel()
		return gateway.StartResponse{}, ErrBusy
	}
	l.current = c
	l.mu.Unlock()
	c.log.Info("phone lab: call starts", "conversation", r.ConversationID, "other", r.Call.Other.Name)

	release := context.AfterFunc(ctx, c.cancel)
	err := c.setUp()
	if !release() && err == nil {
		err = fmt.Errorf("phonelab: the request ended: %w", context.Cause(ctx))
	}
	if err != nil {
		return gateway.StartResponse{}, errors.Join(err, c.finish(err))
	}
	// The caller can have died. Its call must not keep the line and the phones for ever.
	c.limit = time.AfterFunc(l.callLimit, func() {
		if l.find(c.id) == c {
			c.log.Warn("phone lab: nobody ended the call in time")
			_ = l.Stop(l.ctx, c.id)
		}
	})
	return gateway.StartResponse{ID: c.id, Room: c.bridge, UserToken: c.id}, nil
}

func (l *Lab) newCall(r caller.StartRequest) *sharedCall {
	c := &sharedCall{
		lab: l, id: strings.ToLower(rand.Text()), req: r, heard: caller.NewDetector(loud, hangover),
		ears:   map[string]*ear{caller.ByUser: {}, caller.ByOther: {}},
		voices: map[string]string{caller.ByUser: l.cfg.UserVoice, caller.ByOther: l.cfg.OtherVoice, "assistant": l.cfg.AssistantVoice},
	}
	if r.Voice != "" {
		c.voices[caller.ByUser] = r.Voice
	}
	if r.Call.Other.Voice != "" {
		c.voices[caller.ByOther] = r.Call.Other.Voice
	}
	c.log = l.cfg.Log.With("call", c.id)
	c.ctx, c.cancel = context.WithCancel(l.ctx)
	return c
}

// at notes a step of the call with its time from the start of the recording.
func (c *sharedCall) at(name string) {
	ms := time.Since(c.rec.zero).Milliseconds()
	c.mu.Lock()
	c.steps = append(c.steps, step{Step: name, AtMS: ms})
	c.mu.Unlock()
	c.log.Info("phone lab: "+name, "at_ms", ms)
}

// setUp brings the two people together, lets them talk, and lets the assistant in.
func (c *sharedCall) setUp() error {
	if err := c.synthesizeAll(); err != nil {
		return err
	}
	if err := c.connect(); err != nil {
		return err
	}
	if err := c.say(c.before); err != nil {
		return err
	}
	c.at("before said")
	if err := c.reserve(); err != nil {
		return err
	}
	announcer := voice.Notice(&labNotice{call: c})
	if err := announcer.Give(c.ctx, c.language()); err != nil {
		return err
	}
	if err := c.activation.ConfirmAnnouncement(); err != nil {
		return fmt.Errorf("phonelab: confirm the notice: %w", err)
	}
	return c.letAssistantIn()
}

// synthesizeAll makes all speech of the lab before anybody is called, so that the people talk without odd pauses.
func (c *sharedCall) synthesizeAll() error {
	speak := func(by, text string) ([]int16, error) {
		var pcm []int16
		options := voice.TTSOptions{Model: c.lab.cfg.TTSModel, Voice: c.voices[by], Language: c.language()}
		if err := c.lab.cfg.TTS.Synthesize(c.ctx, text, options, func(p []int16) error { pcm = append(pcm, p...); return nil }); err != nil {
			return nil, fmt.Errorf("phonelab: synthesize a line: %w", err)
		}
		return pcm, nil
	}
	all := func(lines []caller.Line) ([]utterance, error) {
		var out []utterance
		for _, line := range lines {
			pcm, err := speak(line.By, line.Text)
			if err != nil {
				return nil, err
			}
			out = append(out, utterance{line.By, pcm})
		}
		return out, nil
	}
	began := time.Now()
	var err error
	if c.before, err = all(c.req.Call.Before); err != nil {
		return err
	}
	if c.after, err = all(c.req.Call.After); err != nil {
		return err
	}
	if c.notice, err = speak("assistant", c.req.Call.Notice); err != nil {
		return err
	}
	c.log.Info("phone lab: lines synthesized", "took_ms", time.Since(began).Milliseconds())
	return nil
}

func (c *sharedCall) language() string {
	if c.req.Language != "" {
		return c.req.Language
	}
	return "en"
}

// connect opens the room and calls it with one phone after the other, so that it is known whose channel arrives.
func (c *sharedCall) connect() error {
	room, err := c.lab.cfg.NewRoom()
	if err != nil {
		return err
	}
	rec := newRecording(time.Now())
	phones := c.lab.cfg.Phones
	newPhone := func(who string, line Line, said, heard int) Telephone {
		return c.lab.cfg.NewPhone(PhoneConfig{
			Proxy: phones.Proxy, Room: phones.Room, Line: line, MediaTimeout: c.lab.cfg.MediaTimeout, Log: c.log.With("phone", who),
			Sent:  func(at time.Time, pcm []int16) { rec.add(said, at, pcm) },
			Heard: func(at time.Time, pcm []int16) { rec.add(heard, at, pcm); c.hear(who, at, pcm) },
		})
	}
	c.phones = map[string]Telephone{
		caller.ByUser:  newPhone(caller.ByUser, phones.User, userSaid, userHeard),
		caller.ByOther: newPhone(caller.ByOther, phones.Other, otherSaid, otherHeard),
	}
	c.room = room
	if c.bridge, err = room.Open(c.ctx); err != nil {
		return err
	}
	rec.zero = time.Now() // no phone has dialed yet, so nobody reads it
	c.rec = rec
	c.at("dialing")
	for _, who := range []string{caller.ByUser, caller.ByOther} {
		if err := c.phones[who].Dial(c.ctx); err != nil {
			return fmt.Errorf("phonelab: the phone of the %s: %w", who, err)
		}
		arriving, cancel := context.WithTimeout(c.ctx, arriveLimit)
		err := room.Admit(arriving)
		cancel()
		if err != nil {
			return err
		}
		c.at(who + " connected")
	}
	return nil
}

// hear takes what a phone received. The detector and the caller's recorder get only what the user hears while the assistant is in.
func (c *sharedCall) hear(who string, at time.Time, pcm []int16) {
	c.ears[who].hear(pcm)
	c.mu.Lock()
	in, sink := c.assistantIn, c.sink
	c.mu.Unlock()
	if who != caller.ByUser || !in {
		return
	}
	wide := doubled(pcm)
	c.heard.Feed(wide, at)
	if sink != nil {
		sink(at, wide)
	}
}

// say lets the people say their lines with a short pause before each.
func (c *sharedCall) say(lines []utterance) error {
	for _, line := range lines {
		if err := sleep(c.ctx, c.lab.gap); err != nil {
			return err
		}
		if err := c.phones[line.by].Speak(c.ctx, line.pcm); err != nil {
			return fmt.Errorf("phonelab: the %s was speaking: %w", line.by, err)
		}
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("phonelab: the call was ended: %w", ctx.Err())
	}
}

// reserve takes the consent of both people, which the lab gives for them, and the place for the assistant. It checks first that one
// consent is not enough.
func (c *sharedCall) reserve() error {
	record, err := participation.NewMemory(c.lab.commands)
	if err != nil {
		return fmt.Errorf("phonelab: the record of the participation: %w", err)
	}
	c.scope = participation.Scope{
		Call: c.bridge, Owner: participation.Subject{Tenant: "phone-lab", Principal: "user"}, Other: participation.Subject{Tenant: "phone-lab", Principal: "other"},
		Agent: "assistant", Audience: "shared-call",
	}
	if c.consents, err = participation.New(c.lab.ctx, c.scope, record, "phonelab", permission, 2); err != nil {
		return fmt.Errorf("phonelab: the participation: %w", err)
	}
	request := participation.Request{ID: c.id, Scope: c.scope, Grant: "phone-lab"}
	if request.ConsentRevision, err = c.consents.Consent(c.scope.Owner, true); err != nil {
		return fmt.Errorf("phonelab: the consent of the user: %w", err)
	}
	if _, _, err := c.consents.Reserve(c.scope.Owner, request); !errors.Is(err, participation.ErrDenied) {
		return fmt.Errorf("phonelab: the assistant was not refused without the consent of the other person: %v", err) //nolint:errorlint // it may be nil
	}
	c.at("refused without both consents")
	if request.ConsentRevision, err = c.consents.Consent(c.scope.Other, true); err != nil {
		return fmt.Errorf("phonelab: the consent of the other person: %w", err)
	}
	if c.activation, _, err = c.consents.Reserve(c.scope.Owner, request); err != nil {
		return fmt.Errorf("phonelab: reserve the assistant: %w", err)
	}
	c.kept = make(chan struct{})
	go c.keep() // from now on, because the notice and the attach can take longer than one permission
	c.at("both consents")
	return nil
}

// keep renews the permission of the assistant until a consent is taken back, the authority gives no yes any more or the call ends.
// Then it takes the assistant out.
func (c *sharedCall) keep() {
	defer close(c.kept)
	noted := make(chan struct{})
	context.AfterFunc(c.activation.Lifetime(), func() {
		defer close(noted)
		c.mu.Lock()
		c.assistantIn = false
		c.mu.Unlock()
		c.at("permission ended")
	})
	c.keepErr = participation.Keep(c.ctx, c.activation, participation.KeepConfig{
		Authority: c.authority, Inventory: sessionFirst{c.room, c}, Renew: renewal, RemoveLimit: c.lab.removeLimit,
	})
	<-noted
	if c.keepErr == nil {
		c.at("absence confirmed")
	}
}

// authority stands in for the one that checks the grant. The lab has no grant, so it checks nothing and always says yes. For a proof
// it can stop answering.
func (c *sharedCall) authority(ctx context.Context, _ participation.Request) error {
	c.mu.Lock()
	silent := !c.silentFrom.IsZero() && !time.Now().Before(c.silentFrom)
	c.mu.Unlock()
	if !silent {
		return nil
	}
	<-ctx.Done()
	return fmt.Errorf("phonelab: the authority does not answer: %w", ctx.Err())
}

// sessionFirst stops the voice session before the leg goes, as the product does. The audio is closed already.
type sessionFirst struct {
	Room
	call *sharedCall
}

func (r sessionFirst) Remove(ctx context.Context, id string) error {
	r.call.stopSession()
	return r.Room.Remove(ctx, id) //nolint:wrapcheck // the removal adds the context
}

// stopSession stops the voice session of the assistant once, if there is one.
func (c *sharedCall) stopSession() {
	c.mu.Lock()
	session := c.session
	c.session = ""
	c.mu.Unlock()
	if session != "" {
		c.lab.cfg.Assistant.Stop(session)
	}
}

// labNotice speaks the notice of a call on a leg of its own, in the language it was synthesized in.
type labNotice struct{ call *sharedCall }

// Give implements voice.Notice. It returns nil when both phones have received sound of the notice. That is a level, not words.
func (n *labNotice) Give(ctx context.Context, language string) (err error) {
	c := n.call
	if language != c.language() {
		return fmt.Errorf("phonelab: the notice is in %q, not %q", c.language(), language)
	}
	id := "notice-" + c.id
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), arriveLimit)
		defer cancel()
		if removeErr := c.room.Remove(ctx, id); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("phonelab: remove the notice: %w", removeErr))
		}
	}()
	if err := c.room.Create(ctx, id); err != nil {
		return err
	}
	transport, err := c.room.Transport(ctx, id)
	if err != nil {
		return err
	}
	defer func() { _ = transport.Close() }()
	if err := transport.Join(ctx); err != nil {
		return fmt.Errorf("phonelab: the audio of the notice: %w", err)
	}
	if err := c.room.Attach(ctx, c.bridge, id); err != nil {
		return fmt.Errorf("phonelab: put the notice into the room: %w", err)
	}
	if err := sleep(ctx, c.lab.gap); err != nil {
		return err
	}
	user, other := c.ears[caller.ByUser], c.ears[caller.ByOther]
	userBefore, otherBefore := user.count(), other.count()
	c.at("notice")
	if err := play(ctx, transport, c.notice); err != nil {
		return err
	}
	for end := time.Now().Add(c.lab.noticeLimit); user.count()-userBefore < noticeFrames || other.count()-otherBefore < noticeFrames; {
		if time.Now().After(end) {
			return fmt.Errorf("phonelab: the notice was not heard by both people: %d and %d loud frames", user.count()-userBefore, other.count()-otherBefore)
		}
		if err := sleep(ctx, frameTime); err != nil {
			return err
		}
	}
	if err := sleep(ctx, c.lab.gap); err != nil { // the last frames are still on their way
		return err
	}
	c.at("notice heard")
	return nil
}

// play paces 24 kHz speech into a leg, a few frames ahead. After a stall (GC, scheduler, host load) it re-anchors its clock, so that
// the frame at hand is due now: pushing all overdue frames at once would overflow the short playout queue of the leg. No frame of the
// notice is dropped; a stall can only leave a short gap.
func play(ctx context.Context, transport voice.Transport, pcm []int16) error {
	const frame, ahead = voice.TTSRate / 50, 3
	began := time.Now()
	for i := 0; i*frame < len(pcm); i++ {
		due := began.Add(time.Duration(i-ahead) * frameTime)
		if err := sleep(ctx, time.Until(due)); err != nil {
			return err
		}
		if due.Before(began) { // the frames sent ahead at the start are not late
			due = began
		}
		if now := time.Now(); now.Sub(due) > frameTime {
			began = now.Add(-time.Duration(max(0, i-ahead)) * frameTime)
		}
		samples := make([]int16, frame)
		copy(samples, pcm[i*frame:])
		if err := transport.Play(samples); err != nil {
			return fmt.Errorf("phonelab: play the notice: %w", err)
		}
	}
	return nil
}

// letAssistantIn makes the leg of the assistant, opens the conversation as the user and starts the voice session in the room.
func (c *sharedCall) letAssistantIn() error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), c.lab.removeLimit)
	defer cancel()
	if err := c.activation.AllocateResource(cleanup, c.room, c.room.Create); err != nil {
		return fmt.Errorf("phonelab: the leg of the assistant: %w", err)
	}
	transport, err := c.room.Transport(c.ctx, c.activation.ResourceID())
	if err != nil {
		return err
	}
	conversation, closer, err := c.lab.cfg.OpenConversation(c.ctx, gateway.StartRequest{
		ConversationID: c.req.ConversationID, RobotelosToken: c.req.RobotelosToken, Language: c.language(),
		RobotelosURL: c.req.RobotelosURL, RobotelosTransport: c.req.RobotelosTransport,
	})
	if err != nil {
		return fmt.Errorf("phonelab: open the conversation: %w", err)
	}
	c.conversation = closer
	media, err := c.activation.AttachMedia(cleanup, c.bridge, c.room)
	if err != nil {
		return fmt.Errorf("phonelab: put the assistant into the room: %w", err)
	}
	session, err := c.lab.cfg.Assistant.StartNative(media, gateway.PreparedSession{
		Conversation: conversation, Closer: closer, Transport: c.activation.GuardAudio(transport), Language: c.language(),
	})
	if err != nil {
		return fmt.Errorf("phonelab: start the assistant: %w", err)
	}
	c.conversation = nil // the session closes it
	c.mu.Lock()
	c.session, c.assistantIn = session, media.Err() == nil
	in := c.assistantIn
	if after := c.lab.cfg.AuthorityStopsAfter; after > 0 {
		c.silentFrom = time.Now().Add(after)
	}
	c.mu.Unlock()
	if !in {
		return errors.New("phonelab: the permission of the assistant ended while it was starting")
	}
	c.at("assistant in")
	return sleep(c.ctx, c.lab.settle) // until it listens
}

// takeAssistantOut uses the order of the product: the consent ends the permission and with it the audio, then the session goes, then the
// leg. keep does the last two, also when the assistant has left by itself before.
func (c *sharedCall) takeAssistantOut() error {
	if c.activation == nil {
		return nil
	}
	_, err := c.consents.Consent(c.scope.Other, false)
	if c.conversation != nil {
		_ = c.conversation.Close()
		c.conversation = nil
	}
	var limit <-chan time.Time
	if !c.over { // keep goes on after the limit. When the call is over, it gives up by itself.
		limit = time.After(c.lab.removeLimit)
	}
	select {
	case <-c.kept:
		err = errors.Join(err, c.keepErr)
	case <-limit:
		err = errors.Join(err, participation.ErrCleanupUnconfirmed)
	}
	c.stopSession() // one that started after its permission had ended
	if err != nil {
		c.log.Error("phone lab: the assistant was not taken out", "error", err)
		return fmt.Errorf("phonelab: take the assistant out: %w", err)
	}
	c.activation = nil
	return nil
}

// find returns the call with that id, when it is the current one.
func (l *Lab) find(id string) *sharedCall {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.current == nil || l.current.id != id {
		return nil
	}
	return l.current
}

// Dismiss implements caller.SharedCallGateway: the assistant may finish its speech, goes, and the people say their last lines. When ctx
// ends while the assistant is finishing, the assistant goes at once and the lines are not said.
func (l *Lab) Dismiss(ctx context.Context, id string) error {
	c := l.find(id)
	if c == nil {
		return errNoCall
	}
	c.work.Lock()
	defer c.work.Unlock()
	if c.over {
		return errNoCall
	}
	c.at("dismissal asked")
	err := c.awaitQuiet(ctx)
	if outErr := c.takeAssistantOut(); outErr != nil || err != nil {
		return errors.Join(err, outErr)
	}
	if err := c.say(c.after); err != nil {
		return err
	}
	c.at("after said")
	return nil
}

// awaitQuiet waits until the user has heard nothing for a while and no speech is being made, but not for ever. The words of an answer
// are known before it is heard.
func (c *sharedCall) awaitQuiet(ctx context.Context) error {
	began := time.Now()
	for last := began; time.Since(last) < c.lab.quiet; {
		if time.Since(began) > c.lab.quietLimit {
			c.log.Warn("phone lab: the assistant did not go quiet in time")
			return nil
		}
		if ctx.Err() != nil {
			return fmt.Errorf("phonelab: waiting for the assistant to finish: %w", ctx.Err())
		}
		if err := sleep(c.ctx, frameTime); err != nil {
			return err
		}
		if c.lab.cfg.Assistant.Busy() {
			last = time.Now()
		}
		if all := c.heard.Stretches(); len(all) > 0 && all[len(all)-1].End.After(last) {
			last = all[len(all)-1].End
		}
	}
	return nil
}

// Stop implements caller.Gateway: the assistant goes first, then both people hang up. It does not depend on ctx.
func (l *Lab) Stop(_ context.Context, id string) error {
	c := l.find(id)
	if c == nil {
		return nil
	}
	c.cancel() // ends a setup and a dismissal that are under way
	c.work.Lock()
	defer c.work.Unlock()
	if c.over {
		return nil
	}
	return c.finish(nil)
}

// Close ends the call that is under way, if there is one.
func (l *Lab) Close(ctx context.Context) {
	l.mu.Lock()
	c := l.current
	l.mu.Unlock()
	if c != nil {
		_ = l.Stop(ctx, c.id)
	}
}

// Timings implements caller.TimingsGateway.
func (l *Lab) Timings(_ context.Context, id string) ([]voice.Stages, error) {
	c := l.find(id)
	if c == nil {
		return nil, errNoCall
	}
	c.mu.Lock()
	session := c.session
	c.mu.Unlock()
	stages, _ := l.cfg.Assistant.Timings(session)
	return stages, nil
}

// finish takes everything down, whatever of it exists, writes the files and frees the line. cause is why the setup failed.
func (c *sharedCall) finish(cause error) error {
	c.over = true
	c.cancel()
	if c.limit != nil {
		c.limit.Stop()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), endLimit)
	defer cancel()
	errs := []error{c.takeAssistantOut()}
	hungUp := make(chan error, len(c.phones))
	for who, phone := range c.phones {
		go func() {
			err := phone.Hangup(ctx)
			if err != nil {
				err = fmt.Errorf("phonelab: hang up the phone of the %s: %w", who, err)
			}
			hungUp <- err
		}()
	}
	for range c.phones {
		errs = append(errs, <-hungUp)
	}
	if c.room != nil {
		errs = append(errs, c.room.Close(ctx))
	}
	if c.rec != nil {
		c.at("hung up")
		errs = append(errs, c.save(errors.Join(append([]error{cause}, errs...)...)))
	}
	c.lab.mu.Lock()
	c.lab.current = nil
	c.lab.mu.Unlock()
	err := errors.Join(errs...)
	if err != nil || cause != nil {
		c.log.Error("phone lab: the call ended with an error", "error", caller.Redact(errors.Join(cause, err).Error()))
		return err
	}
	c.log.Info("phone lab: call ended")
	return nil
}

func (c *sharedCall) save(problem error) error {
	c.mu.Lock()
	report := callReport{
		ID: c.id, ConversationID: c.req.ConversationID, Steps: c.steps, SIPCallIDs: map[string]string{}, Voices: maps.Clone(c.voices),
		Models: map[string]string{"stt": c.lab.cfg.STTModel, "tts": c.lab.cfg.TTSModel},
	}
	c.mu.Unlock()
	for who, phone := range c.phones {
		report.SIPCallIDs[who] = phone.CallID()
	}
	if problem != nil {
		report.Error = caller.Redact(problem.Error())
	}
	dir := filepath.Join(c.lab.cfg.Recordings, c.id)
	if err := c.rec.save(dir, report); err != nil {
		return err
	}
	c.log.Info("phone lab: recording saved", "directory", dir)
	return nil
}
