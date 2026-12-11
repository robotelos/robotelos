// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/transport"
)

// lateMarks hands a mark_heard frame to the server only after delay, without holding up the frames sent after it: only the session's
// wait for the marker's receipt can then keep the turn behind it.
type lateMarks struct {
	transport.Conn
	delay time.Duration
	wg    sync.WaitGroup
}

func (c *lateMarks) Send(ctx context.Context, msg []byte) error {
	if !bytes.Contains(msg, []byte(protocol.CmdMarkHeard)) {
		return c.Conn.Send(ctx, msg)
	}
	c.wg.Go(func() {
		time.Sleep(c.delay)
		_ = c.Conn.Send(context.Background(), msg)
	})
	return nil
}

// (h): against the real in-process server, the marker of a cut message is accepted and is in the journal before the person's turn.
func TestTheServerTakesTheMarkerBeforeTheTurn(t *testing.T) {
	env := protocoltest.Start(t)
	late := &lateMarks{delay: 300 * time.Millisecond}
	t.Cleanup(late.wg.Wait)
	conv, err := dialAs(t, env, aliceCall, func(c transport.Conn) transport.Conn {
		late.Conn = c
		return late
	}).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	text, err := env.Connect(aliceCall).Open(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	stt := &scriptSTT{ch: make(chan Transcript)}
	call := &serverCall{done: make(chan struct{})}
	s := &Session{
		Conversation: conv, STT: stt, TTS: call, Transport: call, BargeIn: true, Quiet: 50 * time.Millisecond,
		Log: slog.New(slog.DiscardHandler),
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("the session ended with %v", err)
		}
	})
	v := &served{t: t, env: env, s: s, call: call, voice: conv, text: text}

	const reply = "You said: tell me a long story about the sea and the ships on it"
	v.typed("tell me a long story about the sea and the ships on it")
	v.spoke(reply)
	await(t, "a part of the reply to be played", func() bool {
		s.mu.Lock()
		po := s.po
		s.mu.Unlock()
		return po.heard() > 700*time.Millisecond
	})
	s.interrupt()
	stt.ch <- Transcript{Text: "stop there", Final: true}

	var replyID string
	await(t, "the marker and the turn in the journal", func() bool {
		nctx, ncancel := context.WithTimeout(env.Context(), 50*time.Millisecond)
		defer ncancel()
		_, _ = text.Subscription().Next(nctx)
		var order []string
		for _, e := range text.Subscription().View().Timeline {
			switch {
			case e.Type == protocol.TypeHeard:
				order = append(order, "heard")
				checkServerMarker(t, e, reply)
				replyID = e.Relations[0].EventID
			case e.Type == protocol.TypeMessage && messageText(e) == "stop there":
				order = append(order, "turn")
			}
		}
		if len(order) == 2 && !slices.Equal(order, []string{"heard", "turn"}) {
			t.Fatalf("journal order %q, want the marker before the turn", order)
		}
		return len(order) == 2
	})
	for _, m := range text.Projection().Messages {
		if m.EventID == replyID && (!m.Interrupted || m.PlayedMs == 0 || m.HeardText == "") {
			t.Errorf("the reply as the person's text client shows it: %+v", m)
		}
	}
}

// shortSpeech makes 1.2 s of audio for every message: shorter than the rate's estimate of the question, so played_ms stays below total_ms.
type shortSpeech struct{ *serverCall }

func (c shortSpeech) Synthesize(_ context.Context, text string, _ TTSOptions, emit func([]int16) error) error {
	c.mu.Lock()
	c.spoken = append(c.spoken, text)
	c.mu.Unlock()
	return emit(make([]int16, 1200*TTSRate/1000))
}

// A4b against the real in-process server: an answer spoken while a choice question still plays goes out after the question's marker,
// which the server takes with interrupted false and played_ms below total_ms. Since issue #381 (A4c) also without barge-in.
func TestTheServerTakesTheMarkerOfAFullyPlayedQuestionBeforeTheAnswer(t *testing.T) {
	for _, bargeIn := range []bool{true, false} {
		t.Run(map[bool]string{true: "barge-in on", false: "barge-in off"}[bargeIn], func(t *testing.T) {
			serverMarksAFullyPlayedQuestion(t, bargeIn)
		})
	}
}

func serverMarksAFullyPlayedQuestion(t *testing.T, bargeIn bool) {
	t.Helper()
	env := protocoltest.Start(t)
	late := &lateMarks{delay: 300 * time.Millisecond}
	t.Cleanup(late.wg.Wait)
	conv, err := dialAs(t, env, aliceCall, func(c transport.Conn) transport.Conn {
		late.Conn = c
		return late
	}).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	text, err := env.Connect(aliceCall).Open(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	stt := &scriptSTT{ch: make(chan Transcript)}
	call := &serverCall{done: make(chan struct{})}
	s := &Session{
		Conversation: conv, STT: stt, TTS: shortSpeech{call}, Transport: call, BargeIn: bargeIn, Quiet: 50 * time.Millisecond,
		Log: slog.New(slog.DiscardHandler),
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("the session ended with %v", err)
		}
	})
	v := &served{t: t, env: env, s: s, call: call, voice: conv, text: text}

	v.typed("pick tea,coffee")
	v.spoke(question)
	await(t, "the choice at the call", func() bool { return len(conv.OpenChoices()) > 0 })
	stt.ch <- Transcript{Text: "tea", Final: true}
	s.mu.Lock()
	po := s.po
	s.mu.Unlock()
	if po == nil {
		t.Fatal("the session has no playout")
	}
	if po.heard() >= time.Second {
		t.Fatalf("setup: the question was nearly played (%v) when the answer was spoken", po.heard())
	}

	await(t, "the marker and the answer in the journal", func() bool {
		nctx, ncancel := context.WithTimeout(env.Context(), 50*time.Millisecond)
		defer ncancel()
		_, _ = text.Subscription().Next(nctx)
		var order []string
		for _, e := range text.Subscription().View().Timeline {
			switch {
			case e.Type == protocol.TypeHeard:
				order = append(order, "heard")
				var h protocol.HeardContent
				if err := json.Unmarshal(e.Content, &h); err != nil {
					t.Fatal(err)
				}
				if h.Interrupted || h.PlayedMs <= 0 || h.PlayedMs >= h.TotalMs || h.TotalMs != estimateTotal(question) || h.HeardText != question {
					t.Fatalf("marker %+v, want the question heard in full, played below total", h)
				}
			case e.Type == protocol.TypeMessage && messageText(e) == "tea":
				order = append(order, "answer")
			}
		}
		if len(order) == 2 && !slices.Equal(order, []string{"heard", "answer"}) {
			t.Fatalf("journal order %q, want the marker before the answer", order)
		}
		return len(order) == 2
	})
}

func messageText(e protocol.Event) string {
	var mc protocol.MessageContent
	if json.Unmarshal(e.Content, &mc) != nil {
		return ""
	}
	return protocol.MessageText(mc.Parts)
}

func checkServerMarker(t *testing.T, e protocol.Event, reply string) {
	t.Helper()
	var h protocol.HeardContent
	if err := json.Unmarshal(e.Content, &h); err != nil {
		t.Fatal(err)
	}
	if !h.Interrupted || h.PlayedMs < 700 || h.TotalMs != estimateTotal(reply) || h.HeardText == "" || len(e.Relations) != 1 {
		t.Fatalf("marker %+v %+v, want an interrupted part of the reply", h, e.Relations)
	}
}
