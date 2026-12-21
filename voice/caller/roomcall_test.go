// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/caller"
)

// hearingPerson is the user's end of a room call: it counts the loud frames it receives from the other people in the room.
type hearingPerson struct {
	*fakePerson
	mu   sync.Mutex
	loud int
}

func (p *hearingPerson) OthersLoudFrames() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loud
}

func (p *hearingPerson) add(n int) {
	p.mu.Lock()
	p.loud += n
	p.mu.Unlock()
}

// echoPerson is the other person: what it says arrives at the user as that many loud frames (0: the line is lost on the way).
type echoPerson struct {
	*fakePerson
	to     *hearingPerson
	frames int
}

func (p *echoPerson) Speak(ctx context.Context, pcm []int16) error {
	err := p.fakePerson.Speak(ctx, pcm)
	p.to.add(p.frames)
	return err
}

type roomFixture struct {
	g      *fakeGateway
	owner  *hearingPerson
	other  *echoPerson
	tts    *fakeTTS
	minted []string
	c      *caller.Caller
}

func newRoomFixture(t *testing.T) *roomFixture {
	t.Helper()
	f := &roomFixture{g: &fakeGateway{}, owner: &hearingPerson{fakePerson: &fakePerson{}}, tts: &fakeTTS{}}
	f.other = &echoPerson{fakePerson: &fakePerson{}, to: f.owner, frames: 10}
	rc := &caller.RoomCall{
		Gateway: f.g,
		Token: func(room, identity string) (string, error) {
			f.minted = append(f.minted, room+"|"+identity)
			return "other-token", nil
		},
		NewPerson: func() caller.Person { return f.other },
	}
	f.c = &caller.Caller{Gateway: rc, TTS: f.tts, NewPerson: func() caller.Person { return f.owner }, OtherHeardTimeout: 50 * time.Millisecond}
	return f
}

func roomRequest(change func(*caller.SharedCall)) caller.StartRequest {
	call := &caller.SharedCall{Other: caller.OtherPerson{Name: "Bob", Voice: "am_michael"}, Notice: "The assistant is joining the call."}
	if change != nil {
		change(call)
	}
	return caller.StartRequest{ConversationID: "c", RobotelosToken: "t", Voice: "af_bella", Call: call}
}

func TestARoomCallBringsTheOtherPersonIntoTheRoomOfTheSession(t *testing.T) {
	f := newRoomFixture(t)
	call, err := f.c.Start(t.Context(), roomRequest(nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = call.Hangup(context.Background()) })
	if len(f.g.started) != 1 || f.g.started[0].ConversationID != "c" {
		t.Fatalf("gateway starts %+v", f.g.started)
	}
	if !slices.Equal(f.minted, []string{"robotelos-s1|other-s1"}) {
		t.Errorf("minted %q, want a token of the room for other-s1", f.minted)
	}
	if !slices.Equal(f.other.joinedTo, []string{"ws://lk:7880", "other-token"}) || !slices.Equal(f.owner.joinedTo, []string{"ws://lk:7880", "person-token"}) {
		t.Errorf("other joined %q, user joined %q", f.other.joinedTo, f.owner.joinedTo)
	}
}

func TestARoomCallRefusesLinesBeforeAndAfterTheAssistant(t *testing.T) {
	for name, change := range map[string]func(*caller.SharedCall){
		"before": func(s *caller.SharedCall) { s.Before = []caller.Line{{By: caller.ByOther, Text: "Hi."}} },
		"after":  func(s *caller.SharedCall) { s.After = []caller.Line{{By: caller.ByUser, Text: "Bye."}} },
	} {
		t.Run(name, func(t *testing.T) {
			f := newRoomFixture(t)
			if _, err := f.c.Start(t.Context(), roomRequest(change)); !errors.Is(err, caller.ErrInvalidCall) {
				t.Errorf("err %v, want ErrInvalidCall", err)
			}
			if len(f.g.started) != 0 || len(f.other.joinedTo) != 0 {
				t.Errorf("started %+v, other joined %q", f.g.started, f.other.joinedTo)
			}
		})
	}
}

func TestTheOtherPersonSpeaksIntoTheCallWithItsVoiceAndTheUserHearsIt(t *testing.T) {
	f := newRoomFixture(t)
	call, err := f.c.Start(t.Context(), roomRequest(nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = call.Hangup(context.Background()) })
	if _, err := call.Say(t.Context(), "Hi Alice.", "", 0, caller.As(caller.ByOther)); err != nil {
		t.Fatal(err)
	}
	if len(f.other.spoken) != 1 || len(f.owner.spoken) != 0 {
		t.Errorf("other spoke %d, user spoke %d; want 1 and 0", len(f.other.spoken), len(f.owner.spoken))
	}
	if len(f.tts.opts) != 1 || f.tts.opts[0].Voice != "am_michael" {
		t.Errorf("synthesized with %+v, want the other person's voice", f.tts.opts)
	}
	if _, err := call.Say(t.Context(), "Hey Robo.", "", 0); err != nil {
		t.Fatal(err)
	}
	if len(f.owner.spoken) != 1 || f.tts.opts[1].Voice != "af_bella" {
		t.Errorf("user spoke %d with %+v", len(f.owner.spoken), f.tts.opts)
	}
}

func TestALineOfTheOtherPersonThatTheUserDoesNotHearIsAnError(t *testing.T) {
	f := newRoomFixture(t)
	f.other.frames = 0
	call, err := f.c.Start(t.Context(), roomRequest(nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = call.Hangup(context.Background()) })
	if _, err := call.Say(t.Context(), "Hi Alice.", "", 0, caller.As(caller.ByOther)); !errors.Is(err, caller.ErrNotHeard) {
		t.Errorf("err %v, want ErrNotHeard", err)
	}
}

func TestTheOtherPersonSpeaksOnlyOnACallThatHasOne(t *testing.T) {
	g, p := &fakeGateway{}, &fakePerson{}
	plain := newCaller(g, p, &fakeTTS{})
	call, err := plain.Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := call.Say(t.Context(), "Hi.", "", 0, caller.As(caller.ByOther)); !errors.Is(err, caller.ErrInvalidCall) {
		t.Errorf("plain call: err %v, want ErrInvalidCall", err)
	}
	// A line whose second person cannot speak during the call (the phone lab) refuses it and speaks nothing.
	sg := &sharedGateway{}
	lab := &caller.Caller{Gateway: sg, TTS: &fakeTTS{}, NewPerson: func() caller.Person { return p }}
	call, err = lab.Start(t.Context(), roomRequest(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := call.Say(t.Context(), "Hi.", "", 0, caller.As(caller.ByOther)); err == nil || len(p.spoken) != 0 {
		t.Errorf("err %v, spoken %d", err, len(p.spoken))
	}
	if _, err := call.Say(t.Context(), "Hi.", "", 0, caller.As("robot")); !errors.Is(err, caller.ErrInvalidCall) {
		t.Errorf("unknown speaker: err %v", err)
	}
}

func TestDismissingARoomCallLetsTheOtherLeaveAndStopsTheSessionOnce(t *testing.T) {
	f := newRoomFixture(t)
	call, err := f.c.Start(t.Context(), roomRequest(nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := call.Dismiss(t.Context()); err != nil {
		t.Fatal(err)
	}
	if f.other.left != 1 || !slices.Equal(f.g.stopped, []string{"s1"}) {
		t.Errorf("other left %d, stopped %q", f.other.left, f.g.stopped)
	}
	if _, err := call.Say(t.Context(), "Hi.", "", 0, caller.As(caller.ByOther)); err == nil {
		t.Error("the other person spoke after it left")
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Errorf("hang-up after the dismissal: %v", err)
	}
	if f.other.left != 1 || !slices.Equal(f.g.stopped, []string{"s1"}) || f.owner.left != 1 {
		t.Errorf("after hang-up: other left %d, stopped %q, user left %d", f.other.left, f.g.stopped, f.owner.left)
	}
}

func TestHangingUpARoomCallTakesTheOtherPersonOut(t *testing.T) {
	f := newRoomFixture(t)
	call, err := f.c.Start(t.Context(), roomRequest(nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if f.other.left != 1 || f.owner.left != 1 || !slices.Equal(f.g.stopped, []string{"s1"}) {
		t.Errorf("other left %d, user left %d, stopped %q", f.other.left, f.owner.left, f.g.stopped)
	}
}

func TestARoomCallWhoseOtherPersonCannotJoinLeavesNothingBehind(t *testing.T) {
	f := newRoomFixture(t)
	f.other.joinErr = errors.New("no room")
	if _, err := f.c.Start(t.Context(), roomRequest(nil)); err == nil {
		t.Fatal("no error")
	}
	if !slices.Equal(f.g.stopped, []string{"s1"}) || len(f.owner.joinedTo) != 0 || f.other.left != 1 {
		t.Errorf("stopped %q, user joined %q, other left %d", f.g.stopped, f.owner.joinedTo, f.other.left)
	}
	f = newRoomFixture(t)
	rc := f.c.Gateway.(*caller.RoomCall)
	rc.Token = func(string, string) (string, error) { return "", errors.New("no key") }
	if _, err := f.c.Start(t.Context(), roomRequest(nil)); err == nil || !slices.Equal(f.g.stopped, []string{"s1"}) {
		t.Errorf("err %v, stopped %q", err, f.g.stopped)
	}
}

func TestThePlainCallOfARoomCallGatewayIsTheGatewaysOwn(t *testing.T) {
	f := newRoomFixture(t)
	call, err := f.c.Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.minted) != 0 || len(f.other.joinedTo) != 0 {
		t.Errorf("a plain call brought in another person: %q", f.minted)
	}
	if err := call.Hangup(t.Context()); err != nil || !slices.Equal(f.g.stopped, []string{"s1"}) {
		t.Errorf("err %v, stopped %q", err, f.g.stopped)
	}
}

func TestTheHTTPAPISaysALineAsTheOtherPerson(t *testing.T) {
	f := newRoomFixture(t)
	srv := httptest.NewServer(f.c.Handler(""))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { f.c.Close(context.Background()) })
	body := map[string]any{"conversation_id": "c", "robotelos_token": "t", "call": map[string]any{"other": map[string]string{"name": "Bob"}, "notice": "n"}}
	resp, out := post(t, srv, "/v1/calls", "", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("start: %d %v", resp.StatusCode, out)
	}
	say := "/v1/calls/" + out["id"].(string) + "/say"
	for _, tc := range []struct {
		by   any
		want int
	}{{"other", 200}, {"user", 200}, {nil, 200}, {"robot", 400}} {
		b := map[string]any{"text": "Hi."}
		if tc.by != nil {
			b["by"] = tc.by
		}
		if resp, out := post(t, srv, say, "", b); resp.StatusCode != tc.want {
			t.Errorf("by %v: %d %v, want %d", tc.by, resp.StatusCode, out, tc.want)
		}
	}
	if len(f.other.spoken) != 1 || len(f.owner.spoken) != 2 {
		t.Errorf("other spoke %d, user %d; want 1 and 2", len(f.other.spoken), len(f.owner.spoken))
	}
	f.other.frames = 0
	if resp, _ := post(t, srv, say, "", map[string]any{"text": "Hi.", "by": "other"}); resp.StatusCode != http.StatusBadGateway {
		t.Errorf("unheard line: %d, want 502", resp.StatusCode)
	}
	if resp, _ := post(t, srv, say, "", map[string]any{"noise_ms": 100, "by": "other"}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("noise of the other person: %d, want 400", resp.StatusCode)
	}
	plain := serve(t, &fakeGateway{}, &fakePerson{}, "")
	resp, out = post(t, plain, "/v1/calls", "", map[string]any{"conversation_id": "c", "robotelos_token": "t"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("start: %d", resp.StatusCode)
	}
	if resp, _ := post(t, plain, "/v1/calls/"+out["id"].(string)+"/say", "", map[string]any{"text": "Hi.", "by": "other"}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("the other person on a call of one: %d, want 400", resp.StatusCode)
	}
}

// With a fake recognizer, a line of a call of two that the gateway never transcribed is forgotten before the next is queued and at
// hang-up, so that it cannot become the next utterance of the user. A call of one queues as before.
func TestInACallOfTwoAnUnheardScriptLineIsForgottenBeforeTheNextAndAtHangUp(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	script := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		if forget, _ := b["forget"].(bool); forget {
			bodies = append(bodies, "forget")
		} else {
			bodies = append(bodies, b["text"].(string))
		}
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(script.Close)

	f := newRoomFixture(t)
	f.c.TTS = caller.ScriptedTTS{Inner: f.tts, ScriptURL: script.URL + "/_script"}
	call, err := f.c.Start(t.Context(), roomRequest(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := call.Say(t.Context(), "Hi Alice.", "", 0, caller.As(caller.ByOther)); err != nil {
		t.Fatal(err)
	}
	if _, err := call.Say(t.Context(), "Hey Robo.", "", 0); err != nil {
		t.Fatal(err)
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"forget", "Hi Alice.", "forget", "Hey Robo.", "forget"}; !slices.Equal(bodies, want) {
		t.Errorf("the recognizer was told %q, want %q", bodies, want)
	}

	bodies = nil
	g, p := &fakeGateway{}, &fakePerson{}
	one := newCaller(g, p, &fakeTTS{})
	one.TTS = caller.ScriptedTTS{Inner: &fakeTTS{}, ScriptURL: script.URL + "/_script"}
	call, err = one.Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := call.Say(t.Context(), "Hello.", "", 0); err != nil {
		t.Fatal(err)
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(bodies, []string{"Hello."}) {
		t.Errorf("a call of one told the recognizer %q", bodies)
	}
}

// A hang-up that races the dismissal of a room call (the scenario runner hangs up while a dismissal is under way) lets the other person
// leave once and stops the session once. Run with -race.
func TestAHangUpRacingTheDismissalStopsTheSessionOnce(t *testing.T) {
	for range 50 {
		f := newRoomFixture(t)
		rc := f.c.Gateway.(*caller.RoomCall)
		s, err := rc.StartShared(t.Context(), roomRequest(nil))
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var dismissErr, stopErr error
		wg.Add(2)
		go func() { defer wg.Done(); dismissErr = rc.Dismiss(t.Context(), s.ID) }()
		go func() { defer wg.Done(); stopErr = rc.Stop(t.Context(), s.ID) }()
		wg.Wait()
		if dismissErr != nil && !errors.Is(dismissErr, caller.ErrNotDismissible) {
			t.Fatalf("dismiss: %v", dismissErr)
		}
		if stopErr != nil {
			t.Fatalf("stop: %v", stopErr)
		}
		f.g.mu.Lock()
		stopped := slices.Clone(f.g.stopped)
		f.g.mu.Unlock()
		f.other.mu.Lock()
		left := f.other.left
		f.other.mu.Unlock()
		if left != 1 || !slices.Equal(stopped, []string{"s1"}) {
			t.Fatalf("other left %d, stopped %q; want once each", left, stopped)
		}
	}
}
