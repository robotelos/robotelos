// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"errors"
	"strconv"
	"sync"
	"testing"
)

func finishedEvent(id, state string) Event {
	return Event{Type: "PlaybackFinished", Playback: &Playback{ID: id, State: state}}
}

// stateNow reads what is in the channel without waiting. closed says that the channel has ended.
func stateNow(ch <-chan string) (state string, closed, got bool) {
	select {
	case s, ok := <-ch:
		return s, !ok, ok
	default:
		return "", false, false
	}
}

func TestPlaybacksDeliverOnlyFinishedEventsOfAnExpectedID(t *testing.T) {
	var p Playbacks
	ch, done := p.Expect("one")
	defer done()
	p.Deliver(Event{Type: "StasisStart"})
	p.Deliver(Event{Type: "PlaybackFinished"})
	p.Deliver(finishedEvent("other", "done"))
	p.Deliver(Event{Type: "PlaybackStarted", Playback: &Playback{ID: "one", State: "playing"}})
	if state, _, got := stateNow(ch); got {
		t.Fatalf("delivered %q", state)
	}
	p.Deliver(finishedEvent("one", "done"))
	if state, _, got := stateNow(ch); !got || state != "done" {
		t.Fatalf("state %q, got %t", state, got)
	}
}

func TestPlaybacksNeverBlockTheReader(t *testing.T) {
	var p Playbacks
	ch, done := p.Expect("one")
	p.Deliver(finishedEvent("one", "done"))
	p.Deliver(finishedEvent("one", "failed")) // nobody has read the first
	if state, _, _ := stateNow(ch); state != "done" {
		t.Fatalf("state %q, want the first", state)
	}
	done()
	p.Deliver(finishedEvent("one", "done"))
	if _, _, got := stateNow(ch); got {
		t.Fatal("delivered after the waiter was taken out")
	}
}

func TestPlaybacksEndClosesEveryWaiterAndLaterOnes(t *testing.T) {
	var p Playbacks
	a, doneA := p.Expect("a")
	b, doneB := p.Expect("b")
	p.End(errors.New("lost"))
	p.End(errors.New("again"))
	p.Deliver(finishedEvent("a", "done"))
	later, doneLater := p.Expect("c")
	for name, ch := range map[string]<-chan string{"a": a, "b": b, "later": later} {
		if state, closed, _ := stateNow(ch); !closed {
			t.Errorf("%s is open, state %q", name, state)
		}
	}
	doneA()
	doneB()
	doneLater()
}

func TestPlaybacksUnderConcurrentUse(t *testing.T) {
	var p Playbacks
	var wg sync.WaitGroup
	for n := range 20 {
		id := strconv.Itoa(n)
		wg.Add(2)
		go func() {
			defer wg.Done()
			ch, done := p.Expect(id)
			defer done()
			select {
			case <-ch:
			default:
			}
		}()
		go func() {
			defer wg.Done()
			p.Deliver(finishedEvent(id, "done"))
			if id == "10" {
				p.End(nil)
			}
		}()
	}
	wg.Wait()
	ch, done := p.Expect("after")
	defer done()
	if _, closed, _ := stateNow(ch); !closed {
		t.Error("open after End without a cause")
	}
}

func TestEventsDecodeAFinishedPlayback(t *testing.T) {
	messages := make(chan string, 1)
	events := listen(t, eventsServer(t, messages))
	messages <- `{"type":"PlaybackFinished","playback":{"id":"notice-1","media_uri":"sound:robotelos-notice","target_uri":"bridge:room","language":"en","state":"done"}}`
	got, err := events.Next(soon(t))
	want := Playback{ID: "notice-1", State: "done", TargetURI: "bridge:room"}
	if err != nil || got.Type != "PlaybackFinished" || got.Playback == nil || *got.Playback != want {
		t.Fatalf("next = %+v, %v, want the playback %+v", got, err, want)
	}
}
