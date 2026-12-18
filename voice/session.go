// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

// Conversation is the part of a protocol conversation the gateway uses. *robotelos.Conversation
// implements it.
type Conversation interface {
	Send(ctx context.Context, text string, opts ...robotelos.SendOption) error
	Next(ctx context.Context) (client.Message, error)
	// MarkHeard records how much of the agent message eventID the person heard (ADR 0038). A session calls it for every message it cut
	// off and every choice question played in full, from one goroutine (see heardMarks).
	MarkHeard(ctx context.Context, eventID string, h protocol.HeardContent) error
}

// The gateway hands the client's conversation to the session as it is.
var (
	_ Conversation    = (*robotelos.Conversation)(nil)
	_ FeatureReporter = (*robotelos.Conversation)(nil)
)

// ChoiceReporter is optionally implemented by a Conversation that knows which choices the person can still answer; *robotelos.Conversation
// implements it. A session calls both from the goroutine that calls Next, at every message, and OpenChoices also from the goroutine
// that forwards the person's turns, before each turn. While a choice is open the agent's speech is neither paused nor interrupted. Without
// it the session knows of no choice, and so of no question.
type ChoiceReporter interface {
	// CatchUp takes what the server has sent, waiting up to wait for it; robotelos.ErrNotCaughtUp means that was not enough. It is
	// called only from the goroutine that calls Next.
	CatchUp(ctx context.Context, wait time.Duration) error
	// OpenChoices lists the choices the person may still answer, as far as what was taken says. It must be safe to call while Next or
	// CatchUp runs on another goroutine, and must not wait for I/O.
	OpenChoices() []robotelos.OpenChoice
}

// Session is one call joined to one conversation. The person's speech becomes messages of
// the conversation as that person; the agent's messages are spoken and shown as captions.
// What happens in the conversation is the truth: the captions of both sides come from the
// committed messages, so the call and any other client of the same person show the same.
type Session struct {
	Conversation Conversation
	STT          STT
	TTS          TTS
	Transport    Transport
	STTOptions   STTOptions
	TTSOptions   TTSOptions
	// Quiet is the silence that ends a turn; zero selects DefaultQuiet.
	Quiet time.Duration
	// Grace is how long a call with nobody in it is kept, so that a person who drops and
	// returns finds the same session; zero selects DefaultGrace. JoinTimeout is how long the
	// session waits for the first person; zero selects DefaultJoinTimeout. Both apply only to a
	// Transport that implements PeopleReporter.
	Grace       time.Duration
	JoinTimeout time.Duration
	Log         *slog.Logger
	// SuppressTranscriptLogs records recognition without the recognized words.
	SuppressTranscriptLogs bool
	// Timeline, when set, records when the stages of each turn were reached (see Timeline).
	Timeline *Timeline
	// BargeIn lets the person's speech pause and interrupt the agent's (see bargeTrigger). With it, typed text of the person interrupts too,
	// a reply to an earlier message is only captioned after an interrupt, and an open choice stops all of this (see admit and
	// ChoiceReporter). Either way the speech goes through a playout and gets its heard markers (see heardMarks); off, nothing pauses,
	// interrupts or drops it.
	BargeIn bool

	// presence adds up the time people were in the call (see Length).
	presence presence

	choicesMu    sync.Mutex // serializes reading and setting the open choices (refreshChoices); taken before mu
	mu           sync.Mutex // see bargein.go
	epoch        uint64
	po           *playout      // set by Run
	trigger      *bargeTrigger // nil without barge-in
	queued       chan spoken
	cancelSpeech context.CancelFunc
	own          []ownMessage // the person's latest messages, with barge-in
	marks        *heardMarks  // set by Run
	questions    []openQuestion
	choices      ChoiceReporter // when the conversation reports choices
	lastTurn     chan struct{}  // closed when the latest turn is forwarded
	afterStamp   func()         // test hook
	// beforeInterrupt is a test hook between the trigger's decision on a transcript and the interrupt.
	beforeInterrupt func()
}

// Defaults of Session.Grace and Session.JoinTimeout.
const (
	DefaultGrace       = 15 * time.Second
	DefaultJoinTimeout = 2 * time.Minute
)

// watchPeople closes gone when nobody has come within joinTimeout, or when the last person has
// been away for grace. It tells the playout when the last person leaves and when somebody is back,
// so that what plays while nobody listens is not counted as heard, and adds the time people were
// in the call to p.
func watchPeople(ctx context.Context, people <-chan int, grace, joinTimeout time.Duration, gone chan<- struct{}, po *playout, p *presence) {
	timer := time.NewTimer(joinTimeout)
	defer timer.Stop()
	seen := false
	for {
		select {
		case <-ctx.Done():
			return
		case n, ok := <-people:
			switch {
			case !ok:
				return
			case n > 0:
				seen = true
				p.enter(time.Now())
				timer.Stop()
				po.back()
			case seen:
				p.leave(time.Now())
				timer.Reset(grace)
				po.left(time.Now())
			}
		case <-timer.C:
			close(gone)
			return
		}
	}
}

// Run joins the call and carries the conversation until ctx ends, the call ends or speech
// recognition fails. It returns nil when the call ends or ctx ends.
func (s *Session) Run(ctx context.Context) error {
	log := s.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	defer func() { _ = s.Transport.Close() }()
	if err := s.Transport.Join(ctx); err != nil {
		return fmt.Errorf("voice: join the call: %w", err)
	}
	stt, err := s.STT.Open(ctx, s.STTOptions)
	if err != nil {
		return fmt.Errorf("voice: open speech recognition: %w", err)
	}
	defer func() { _ = stt.Close() }()

	// The agent's speech goes through a playout, which counts what was played, and the heard markers follow it (issue #381). With
	// barge-in, what the person says can also pause and interrupt it; without, nothing does, and a long message waits for room in the
	// playout instead of failing.
	var wg sync.WaitGroup
	speak := make(chan spoken, speakQueue) // agent messages that wait to be spoken
	played := make(chan awaited, speakQueue)
	po := newPlayout(s.Transport)
	po.waitForRoom = !s.BargeIn
	marks := newHeardMarks(s.Conversation, log)
	// Whether the person spoke while an approval question played, with or without barge-in; it never interrupts (ADR 0038 M14).
	watch := newSpeechWatch()
	marks.watch = watch
	if fr, ok := s.Conversation.(FeatureReporter); ok {
		marks.feature = func() bool { return fr.HasServerFeature(protocol.FeatureHeardSpokeBeforeEnd) }
	}
	choices, _ := s.Conversation.(ChoiceReporter)
	var trigger *bargeTrigger
	if s.BargeIn {
		trigger = newBargeTrigger(po, s.Timeline, log)
	}
	s.mu.Lock()
	s.po, s.queued, s.trigger, s.marks, s.choices = po, speak, trigger, marks, choices
	s.mu.Unlock()
	wg.Go(func() { po.run(ctx) })
	wg.Go(func() { marks.run(ctx) })
	wg.Go(func() { s.recordPlayback(ctx, played, log) })
	wg.Go(func() { watchSpeech(ctx, trigger, watch, stt) })

	gone := make(chan struct{})
	if pr, ok := s.Transport.(PeopleReporter); ok {
		grace, joinTimeout := s.Grace, s.JoinTimeout
		if grace <= 0 {
			grace = DefaultGrace
		}
		if joinTimeout <= 0 {
			joinTimeout = DefaultJoinTimeout
		}
		wg.Go(func() { watchPeople(ctx, pr.People(), grace, joinTimeout, gone, po, &s.presence) })
	} else {
		// A call that does not report its people has a person in it from the join until the end.
		s.presence.enter(time.Now())
	}
	defer func() { s.presence.leave(time.Now()) }()
	fail := make(chan error, 4)
	report := func(err error) {
		select {
		case fail <- err:
		default:
		}
	}

	// Audio from the call to the recognizer. The call's receive loop must never wait for
	// the network, so audio goes through a bounded queue and an overflow drops audio.
	audio := make(chan []int16, 512)
	s.Transport.SetAudioHandler(func(pcm []int16) {
		watch.audio(time.Now(), pcm)
		if trigger != nil {
			trigger.audio(time.Now(), pcm) // here, so that the pause is set before the audio waits for anything
		}
		cp := append([]int16(nil), pcm...)
		select {
		case audio <- cp:
		default:
			log.Warn("voice: audio dropped, recognition is behind")
		}
	})
	wg.Go(func() {
		meter := newMeter(time.Now())
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-tick.C:
				meter.report(now, log)
			case pcm := <-audio:
				meter.add(pcm, log)
				if err := stt.Write(pcm); err != nil {
					watch.failed()
					report(fmt.Errorf("voice: send audio to recognition: %w", err))
					return
				}
			}
		}
	})

	// What the recognizer hears: interim lines are captions only; a finished turn becomes a
	// message of the conversation.
	turns := &TurnBuilder{Quiet: s.Quiet, OnTurn: func(text string) {
		s.Timeline.TurnSent()
		log.Info("voice: sending the turn", "chars", len(text))
		s.forwardTurn(ctx, text, log)
	}}
	defer turns.Stop()
	wg.Go(func() {
		for tr := range stt.Transcripts() {
			if tr.Text != "" {
				watch.transcript(time.Now())
			}
			if tr.Final && tr.Text != "" {
				if s.SuppressTranscriptLogs {
					log.Info("voice: heard", "chars", len(tr.Text))
				} else {
					log.Info("voice: heard", "text", tr.Text)
				}
				s.Timeline.FinalTranscript()
			}
			// Before the caption and the turn: the agent goes quiet without waiting for either.
			if trigger != nil {
				if at, cut := trigger.transcript(time.Now(), tr); cut {
					if s.beforeInterrupt != nil {
						s.beforeInterrupt()
					}
					if s.interrupt() {
						s.Timeline.interruptedAfter(at.turn, at.after)
						log.Info("voice: the person interrupted the agent")
					}
				}
			}
			if !tr.Final && tr.Text != "" {
				_ = s.Transport.SendCaption(Caption{Role: "user", Text: tr.Text})
			}
			turns.Add(tr)
		}
		if ctx.Err() == nil {
			watch.failed()
			report(errors.New("voice: speech recognition ended"))
		}
	})

	// What the conversation says, in order: captions for both sides, speech for the agent.
	wg.Go(func() {
		for {
			m, err := s.Conversation.Next(ctx)
			var next spoken
			var say bool
			if err == nil {
				next, say, err = s.admit(ctx, trigger, choices, m, log)
			}
			if err != nil {
				if ctx.Err() == nil {
					report(fmt.Errorf("voice: read the conversation: %w", err))
				}
				return
			}
			switch {
			case m.Mine:
				_ = s.Transport.SendCaption(Caption{Role: "user", Text: m.Text, Final: true})
			case say:
				_ = s.Transport.SendCaption(Caption{Role: "agent", Text: m.Text, Final: true})
				next.turn = s.Timeline.AgentReply()
				select {
				case speak <- next:
				case <-ctx.Done():
					return
				}
			case m.Text != "":
				_ = s.Transport.SendCaption(Caption{Role: "agent", Text: m.Text, Final: true})
			}
		}
	})
	wg.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case next := <-speak:
				s.speakBuffered(ctx, next, played, log)
				if trigger != nil {
					trigger.settled(next.epoch) // it is in the playout now, or dropped
				}
			}
		}
	})

	var result error
	select {
	case <-ctx.Done():
	case <-s.Transport.Done():
	case <-gone:
		log.Info("voice: nobody is in the call any more, ending the session")
	case result = <-fail:
	}
	// The call is over from here: what winds down afterwards, and a session that does not wind down, is not time a person was in it.
	s.presence.leave(time.Now())
	cancel()
	// The messages the call ended get their markers after the writers stopped, on a context of their own with one limit of heardWait for
	// all of them: the session's is cancelled, and the conversation stays open until Run returns.
	endCtx, endCancel := context.WithTimeout(context.WithoutCancel(ctx), heardWait)
	defer endCancel()
	turns.Flush()
	wg.Wait()
	s.settleEnded(played, log)
	marks.flush(endCtx)
	return result
}

// Length is the time people were in the call: from a person coming to the last one leaving, the time nobody was in it not counted,
// and the grace that waited for a return not counted. It is zero for a call nobody joined. It is final once Run has returned.
func (s *Session) Length() time.Duration { return s.presence.total(time.Now()) }

// presence adds up intervals in which at least one person was in the call.
type presence struct {
	mu    sync.Mutex
	since time.Time // zero when nobody is in the call
	sum   time.Duration
}

func (p *presence) enter(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.since.IsZero() {
		p.since = now
	}
}

func (p *presence) leave(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.since.IsZero() {
		p.sum += now.Sub(p.since)
		p.since = time.Time{}
	}
}

// total is the time so far: an interval that is still open counts up to now, so a call can be measured while it runs.
func (p *presence) total(now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.since.IsZero() && now.After(p.since) {
		return p.sum + now.Sub(p.since)
	}
	return p.sum
}
