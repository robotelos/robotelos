// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/caller"
	"github.com/robotelos/robotelos/voice/gateway"
)

// world is the room, the phones, the assistant and the speech service in one, and the order in which they were used.
type world struct {
	mu     sync.Mutex
	log    []string
	fail   string // the step that fails
	block  string // the step that waits until its context has ended
	deaf   string // the person whose phone hears nothing
	phones map[string]PhoneConfig
	legs   map[string]bool
	bridge map[string]bool // who is in the room
	busy   bool
	media  context.Context // of the assistant
	starts func()          // runs while the session of the assistant starts
	gone   time.Time       // when the session was stopped
}

func (w *world) do(ctx context.Context, what string) error {
	w.mu.Lock()
	w.log = append(w.log, what)
	fail, block := w.fail == what, w.block == what
	w.mu.Unlock()
	if block {
		<-ctx.Done()
		return ctx.Err()
	}
	if fail {
		return errors.New("broken: " + what)
	}
	return nil
}

func (w *world) steps() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.log)
}

// soundEverywhere is what the mixer does: everybody hears it.
func (w *world) soundEverywhere(pcm []int16) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for who, p := range w.phones {
		if who != w.deaf {
			p.Heard(time.Now(), pcm)
		}
	}
}

func (w *world) Open(ctx context.Context) (string, error) { return "bridge", w.do(ctx, "open room") }
func (w *world) Close(ctx context.Context) error          { return w.do(ctx, "close room") }

func (w *world) Admit(ctx context.Context) error {
	if err := w.do(ctx, "admit"); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.bridge[fmt.Sprintf("sip-%d", len(w.bridge))] = true
	return nil
}

func legName(id string) string {
	if strings.HasPrefix(id, "notice-") {
		return "notice"
	}
	return "assistant"
}

func (w *world) Create(ctx context.Context, id string) error {
	w.mu.Lock()
	w.legs[id] = true
	w.mu.Unlock()
	return w.do(ctx, "create "+legName(id))
}

func (w *world) Attach(ctx context.Context, _, id string) error {
	if err := w.do(ctx, "attach "+legName(id)); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.legs[id] {
		w.bridge[id] = true
	}
	return nil
}

func (w *world) Members(ctx context.Context, _ string) ([]string, error) {
	if err := w.do(ctx, "look"); err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Collect(maps.Keys(w.bridge)), nil
}

func (w *world) Remove(ctx context.Context, id string) error {
	if err := w.do(ctx, "remove "+legName(id)); err != nil {
		return err // the leg is still there
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.legs, id)
	delete(w.bridge, id)
	return nil
}

func (w *world) Exists(_ context.Context, id string) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.legs[id], nil
}

func (w *world) Transport(context.Context, string) (voice.Transport, error) {
	return &leg{w: w}, nil
}

type leg struct{ w *world }

func (*leg) Join(context.Context) error      { return nil }
func (*leg) SetAudioHandler(func([]int16))   {}
func (*leg) Interrupt()                      {}
func (*leg) SendCaption(voice.Caption) error { return nil }
func (*leg) Done() <-chan struct{}           { return nil }
func (*leg) Close() error                    { return nil }
func (l *leg) Play(pcm []int16) error {
	if len(pcm) != 480 {
		return fmt.Errorf("a frame of %d samples", len(pcm))
	}
	l.w.soundEverywhere(tone(160, pcm[0]))
	return nil
}

type fakePhone struct {
	w   *world
	who string
	cfg PhoneConfig
}

func (p *fakePhone) CallID() string { return "sip-" + p.who }
func (p *fakePhone) Dial(ctx context.Context) error {
	return p.w.do(ctx, "dial "+p.who)
}

func (p *fakePhone) Speak(ctx context.Context, pcm []int16) error {
	p.cfg.Sent(time.Now(), tone(160, pcm[0]))
	p.w.mu.Lock()
	for who, other := range p.w.phones {
		if who != p.who && who != p.w.deaf {
			other.Heard(time.Now(), tone(160, pcm[0]))
		}
	}
	p.w.mu.Unlock()
	return p.w.do(ctx, fmt.Sprintf("%s says %d", p.who, pcm[0]))
}
func (p *fakePhone) Hangup(ctx context.Context) error { return p.w.do(ctx, "hang up "+p.who) }

// The assistant.
func (w *world) StartNative(ctx context.Context, s gateway.PreparedSession) (string, error) {
	if s.Language != "en" {
		return "", fmt.Errorf("language %q", s.Language)
	}
	w.mu.Lock()
	w.media = ctx
	w.mu.Unlock()
	if w.starts != nil {
		w.starts()
	}
	return "session", w.do(ctx, "assistant starts")
}

func (w *world) Stop(string) {
	_ = w.do(context.Background(), "assistant stops")
	w.gone = time.Now()
}

func (w *world) Timings(string) ([]voice.Stages, bool) {
	return []voice.Stages{{}}, true
}

func (w *world) Busy() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.busy
}

// speech is the speech service: a text is spoken as a number of loud samples that stands for it.
type speech struct{ w *world }

var spokenAs = map[string]int16{"Hi Alice.": 2001, "Hi Bob.": 2002, "It joins.": 2003, "See you.": 2004, "Bye.": 2005}

func (s speech) Synthesize(ctx context.Context, text string, o voice.TTSOptions, emit func([]int16) error) error {
	if err := s.w.do(ctx, "synthesize "+o.Voice); err != nil {
		return err
	}
	return emit(tone(24000/2, spokenAs[text]))
}

const secret = "eyJhbGciOiJub25l.eyJzdWIiOiJhIn0.sig"

func testLab(t *testing.T, w *world) (*Lab, *bytes.Buffer) {
	t.Helper()
	w.phones, w.legs, w.bridge = map[string]PhoneConfig{}, map[string]bool{}, map[string]bool{}
	var logged bytes.Buffer
	lab := NewLab(t.Context(), Config{
		Phones:         File{User: Line{Identity: "user"}, Other: Line{Identity: "other"}},
		AllowedURLs:    []string{"ws://127.0.0.1:8787"},
		Recordings:     t.TempDir(),
		UserVoice:      "af_bella",
		AssistantVoice: "bf_emma",
		TTS:            speech{w}, Assistant: w,
		NewRoom: func() (Room, error) { return w, nil },
		NewPhone: func(c PhoneConfig) Telephone {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.phones[c.Line.Identity] = c
			return &fakePhone{w: w, who: c.Line.Identity, cfg: c}
		},
		OpenConversation: func(ctx context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			if r.RobotelosToken != secret || r.ConversationID != "conv" {
				return nil, nil, fmt.Errorf("request %+v", r)
			}
			return struct{ voice.Conversation }{}, closer{w}, w.do(ctx, "open conversation")
		},
		Log: slog.New(slog.NewTextHandler(&logged, nil)),
	})
	lab.gap, lab.settle, lab.quiet, lab.quietLimit, lab.commands.Settle = time.Millisecond, time.Millisecond, 30*time.Millisecond, 300*time.Millisecond, time.Millisecond
	lab.noticeLimit, lab.commands.Command = 100*time.Millisecond, 300*time.Millisecond
	return lab, &logged
}

type closer struct{ w *world }

func (c closer) Close() error { return c.w.do(context.Background(), "close conversation") }

func sharedRequest() caller.StartRequest {
	return caller.StartRequest{
		ConversationID: "conv", RobotelosToken: secret, RobotelosURL: "ws://127.0.0.1:8787/ws", Language: "en",
		Call: &caller.SharedCall{
			Other:  caller.OtherPerson{Name: "Bob", Voice: "am_michael"},
			Before: []caller.Line{{By: "other", Text: "Hi Alice."}, {By: "user", Text: "Hi Bob."}},
			Notice: "It joins.",
			After:  []caller.Line{{By: "other", Text: "See you."}, {By: "user", Text: "Bye."}},
		},
	}
}

func inOrder(t *testing.T, got []string, want ...string) {
	t.Helper()
	rest := got
	for _, w := range want {
		i := slices.Index(rest, w)
		if i < 0 {
			t.Fatalf("no %q after the steps before it, in\n%s", w, strings.Join(got, "\n"))
		}
		rest = rest[i+1:]
	}
}

func count(all []string, what string) int {
	n := 0
	for _, s := range all {
		if s == what {
			n++
		}
	}
	return n
}

func TestTheAssistantJoinsTwoPeopleAndIsSentAway(t *testing.T) {
	w := &world{}
	lab, logged := testLab(t, w)
	s, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, w.steps(),
		"synthesize am_michael", "synthesize af_bella", "synthesize bf_emma",
		"open room", "dial user", "admit", "dial other", "admit", "other says 2001", "user says 2002",
		"create notice", "attach notice", "remove notice",
		"create assistant", "open conversation", "look", "attach assistant", "look", "assistant starts")
	if _, err := lab.StartShared(t.Context(), sharedRequest()); !errors.Is(err, ErrBusy) {
		t.Errorf("a second call: %v, want busy", err)
	}

	person := lab.NewPerson()
	if err := person.Join(t.Context(), s.LiveKitURL, "someone else"); err == nil {
		t.Error("joined a call that does not exist")
	}
	if err := person.Join(t.Context(), s.LiveKitURL, s.UserToken); err != nil {
		t.Fatal(err)
	}
	if n := len(person.AgentStretches()); n != 0 {
		t.Errorf("%d stretches before the assistant spoke: the notice and the people do not count", n)
	}
	if err := person.Speak(t.Context(), tone(480, 2100)); err != nil {
		t.Fatal(err)
	}
	w.soundEverywhere(tone(160, 6000)) // the assistant answers
	if n := len(person.AgentStretches()); n != 1 {
		t.Errorf("%d stretches, want the answer", n)
	}
	if stages, err := lab.Timings(t.Context(), s.ID); err != nil || len(stages) != 1 {
		t.Errorf("timings %v %v", stages, err)
	}

	began := time.Now()
	if err := lab.Dismiss(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if w.gone.Sub(began) < lab.quiet {
		t.Error("the assistant was not given the time to finish")
	}
	inOrder(t, w.steps(), "assistant starts", "user says 2100", "assistant stops", "remove assistant", "other says 2004", "user says 2005")
	if w.media.Err() == nil {
		t.Error("the media is still permitted")
	}
	w.soundEverywhere(tone(160, 6000)) // Bob
	if n := len(person.AgentStretches()); n != 1 {
		t.Errorf("%d stretches: the detector still counts after the dismissal", n)
	}
	if n := count(w.steps(), "hang up user"); n != 0 {
		t.Error("the phones hung up before the end of the call")
	}
	if err := person.Leave(); err != nil || count(w.steps(), "hang up user") != 0 {
		t.Error("leaving hangs up; that is the lab's to do")
	}
	if err := person.Speak(t.Context(), tone(480, 1)); err == nil {
		t.Error("spoke after leaving")
	}
	if err := lab.Stop(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	steps := w.steps()
	inOrder(t, steps, "user says 2005", "close room")
	for _, once := range []string{"hang up user", "hang up other", "close room", "assistant stops"} {
		if n := count(steps, once); n != 1 {
			t.Errorf("%q %d times", once, n)
		}
	}
	checkReport(t, lab, s.ID, "")
	if text := logged.String(); strings.Contains(text, secret) || strings.Contains(text, "Hi Alice") {
		t.Errorf("a token or words in the log: %s", text)
	}
	if err := lab.Stop(t.Context(), s.ID); err != nil {
		t.Errorf("a second stop: %v", err)
	}
	// The line is free again.
	if s, err = lab.StartShared(t.Context(), sharedRequest()); err != nil {
		t.Fatal(err)
	}
	if err := lab.Stop(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
}

func checkReport(t *testing.T, lab *Lab, id, problem string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(lab.cfg.Recordings, id, "call.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r callReport
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Error, problem) || (problem == "") != (r.Error == "") {
		t.Errorf("error %q, want %q", r.Error, problem)
	}
	if strings.Contains(string(b), secret) || r.SIPCallIDs["user"] != "sip-user" || r.Voices["assistant"] != "bf_emma" || len(r.Steps) == 0 {
		t.Errorf("report %s", b)
	}
	if problem == "" {
		var names []string
		for _, s := range r.Steps {
			names = append(names, s.Step)
		}
		inOrder(t, names, "dialing", "user connected", "other connected", "notice", "notice heard", "assistant in", "permission ended", "absence confirmed", "after said", "hung up")
	}
}

func TestACallThatIsStoppedWithoutDismissalTakesTheAssistantOutFirst(t *testing.T) {
	w := &world{}
	lab, _ := testLab(t, w)
	s, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatal(err)
	}
	// The request that hangs up may be gone already.
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if err := lab.Stop(gone, s.ID); err != nil {
		t.Fatal(err)
	}
	steps := w.steps()
	inOrder(t, steps, "assistant starts", "assistant stops", "remove assistant", "hang up user", "close room")
	inOrder(t, steps, "remove assistant", "hang up other", "close room")
	if count(steps, "other says 2004") != 0 {
		t.Error("the closing lines were said without a dismissal")
	}
	if err := lab.Dismiss(t.Context(), s.ID); err == nil {
		t.Error("dismissed from a call that is over")
	}
}

func TestAFailedSetupLeavesNothingBehind(t *testing.T) {
	for _, broken := range []string{
		"open room", "dial user", "admit", "dial other", "other says 2001", "create notice", "attach notice",
		"create assistant", "open conversation", "look", "attach assistant", "assistant starts",
	} {
		t.Run(broken, func(t *testing.T) {
			w := &world{fail: broken}
			lab, _ := testLab(t, w)
			if _, err := lab.StartShared(t.Context(), sharedRequest()); err == nil || !strings.Contains(err.Error(), "broken") {
				t.Fatalf("start: %v", err)
			}
			steps := w.steps()
			for _, want := range []string{"hang up user", "hang up other", "close room"} {
				if count(steps, want) != 1 {
					t.Errorf("no %q in %v", want, steps)
				}
			}
			if len(w.legs) != 0 {
				t.Errorf("legs left: %v", w.legs)
			}
			if count(steps, "open conversation") == 1 && broken != "open conversation" && count(steps, "close conversation") != 1 {
				t.Errorf("the conversation was left open: %v", steps)
			}
			if broken != "open room" {
				ids, err := os.ReadDir(lab.cfg.Recordings)
				if err != nil || len(ids) != 1 {
					t.Fatalf("recordings %v %v", ids, err)
				}
				checkReport(t, lab, ids[0].Name(), "broken")
			}
			w.mu.Lock()
			w.fail = ""
			w.mu.Unlock()
			s, err := lab.StartShared(t.Context(), sharedRequest())
			if err != nil {
				t.Fatalf("the line is not free again: %v", err)
			}
			if err := lab.Stop(t.Context(), s.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestACancelledSetupLeavesNothingBehind(t *testing.T) {
	for _, at := range []string{"synthesize am_michael", "dial other", "user says 2002", "attach assistant"} {
		t.Run(at, func(t *testing.T) {
			w := &world{block: at}
			lab, _ := testLab(t, w)
			ctx, cancel := context.WithCancel(t.Context())
			go func() {
				for count(w.steps(), at) == 0 {
					time.Sleep(time.Millisecond)
				}
				cancel()
			}()
			if _, err := lab.StartShared(ctx, sharedRequest()); err == nil {
				t.Fatal("a cancelled setup succeeded")
			}
			if len(w.legs) != 0 {
				t.Errorf("legs left: %v", w.legs)
			}
			if n := count(w.steps(), "close room"); at != "synthesize am_michael" && n != 1 {
				t.Errorf("room closed %d times", n)
			}
		})
	}
}

func TestTheAssistantStaysOutWhenAPersonDidNotHearTheNotice(t *testing.T) {
	w := &world{deaf: "other"}
	lab, _ := testLab(t, w)
	if _, err := lab.StartShared(t.Context(), sharedRequest()); err == nil || !strings.Contains(err.Error(), "notice") {
		t.Fatalf("start: %v", err)
	}
	if steps := w.steps(); count(steps, "create assistant") != 0 || count(steps, "close room") != 1 {
		t.Errorf("steps %v", steps)
	}
}

func TestADismissalWaitsWhileTheAssistantStillMakesItsSpeech(t *testing.T) {
	w := &world{}
	lab, _ := testLab(t, w)
	s, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	w.busy = true
	w.mu.Unlock()
	began := time.Now()
	if err := lab.Dismiss(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if took := w.gone.Sub(began); took < lab.quietLimit {
		t.Errorf("dismissed after %v although a speech was being made; the limit is %v", took, lab.quietLimit)
	}
	lab.Close(t.Context())
	if count(w.steps(), "close room") != 1 {
		t.Error("closing the lab left the call")
	}
}

func TestALineRefusesWhatItCannotRun(t *testing.T) {
	w := &world{}
	lab, _ := testLab(t, w)
	r := sharedRequest()
	r.RobotelosURL = "ws://elsewhere:1/ws"
	if _, err := lab.StartShared(t.Context(), r); !errors.Is(err, gateway.ErrForbiddenURL) {
		t.Errorf("the token would go to an address nobody allowed: %v", err)
	}
	if _, err := lab.Start(t.Context(), gateway.StartRequest{}); err == nil {
		t.Error("a call of one person was started")
	}
	if len(w.steps()) != 0 {
		t.Errorf("steps %v", w.steps())
	}
}

func TestTheFileOfThePhonesIsChecked(t *testing.T) {
	const good = `{"proxy":"172.22.0.21:5060","room":"sip:3@ims",
 "user":{"identity":"sip:1@ims","address":"172.22.0.18:5092","route":"<sip:orig@scscf:6060;lr>"},
 "other":{"identity":"sip:2@ims","address":"172.22.0.18:5093","route":"<sip:orig@scscf:6060;lr>"}}`
	f, err := ParseFile([]byte(good))
	if err != nil || f.Proxy.Port() != 5060 || f.Other.Address.Port() != 5093 || f.User.Route != "<sip:orig@scscf:6060;lr>" {
		t.Fatalf("%+v %v", f, err)
	}
	for name, bad := range map[string]string{
		"a line break":  strings.Replace(good, `;lr>"}`, `;lr>\r\n"}`, 1),
		"no proxy":      strings.Replace(good, "172.22.0.21:5060", "", 1),
		"no room":       strings.Replace(good, "sip:3@ims", "", 1),
		"no identity":   strings.Replace(good, "sip:2@ims", "", 1),
		"no address":    strings.Replace(good, `"address":"172.22.0.18:5092",`, "", 1),
		"unknown field": strings.Replace(good, `"room"`, `"rooms"`, 1),
	} {
		if _, err := ParseFile([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// slowSpeech makes no sound until it may.
type slowSpeech struct{ started, finish chan struct{} }

func (s slowSpeech) Synthesize(context.Context, string, voice.TTSOptions, func([]int16) error) error {
	close(s.started)
	<-s.finish
	return nil
}

func TestTheAssistantIsBusyWhileItsSpeechIsMade(t *testing.T) {
	s := slowSpeech{make(chan struct{}), make(chan struct{})}
	a, ok := NewAssistant(nil, s, voice.STTOptions{}, voice.TTSOptions{}, nil).(nativeAssistant)
	if !ok || a.Busy() {
		t.Fatal("busy at the start")
	}
	done := make(chan error)
	go func() { done <- a.speech.Synthesize(t.Context(), "x", voice.TTSOptions{}, nil) }()
	<-s.started
	if !a.Busy() {
		t.Error("not busy while a speech is made")
	}
	close(s.finish)
	if err := <-done; err != nil || a.Busy() {
		t.Errorf("busy %v, error %v after the speech", a.Busy(), err)
	}
}

// TestACallThatNobodyEndsFreesTheLine: the runner died while the call was up.
func TestACallThatNobodyEndsFreesTheLine(t *testing.T) {
	w := &world{}
	lab, _ := testLab(t, w)
	lab.callLimit = 50 * time.Millisecond
	s, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); lab.find(s.ID) != nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the call still has the line")
		}
	}
	inOrder(t, w.steps(), "assistant starts", "assistant stops", "remove assistant", "hang up user", "close room")
	lab.callLimit = time.Hour
	if _, err := lab.StartShared(t.Context(), sharedRequest()); err != nil {
		t.Errorf("the next call: %v", err)
	}
	lab.Close(t.Context())
}

// TestTheLimitOfAnEndedCallIsStopped: the timer of a call that ended must not wait on for minutes and hold the call.
func TestTheLimitOfAnEndedCallIsStopped(t *testing.T) {
	lab, _ := testLab(t, &world{})
	s, err := lab.StartShared(t.Context(), sharedRequest())
	if err != nil {
		t.Fatal(err)
	}
	call := lab.find(s.ID)
	if err := lab.Stop(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if call.limit.Stop() {
		t.Error("the limit of the call was still running")
	}
}
