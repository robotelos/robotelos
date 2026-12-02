// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/caller"
)

func loud(n int) []int16 {
	p := make([]int16, n)
	for i := range p {
		p[i] = 8000
	}
	return p
}

func TestTheDetectorFindsWhenTheAgentStartedAndStoppedSpeaking(t *testing.T) {
	d := caller.NewDetector(1500, 100*time.Millisecond)
	after := time.Now()
	go func() {
		time.Sleep(50 * time.Millisecond)
		start := time.Now()
		for time.Since(start) < 200*time.Millisecond {
			d.Feed(loud(160), time.Now())
			time.Sleep(10 * time.Millisecond)
		}
		for time.Since(start) < 600*time.Millisecond {
			d.Feed(make([]int16, 160), time.Now())
			time.Sleep(10 * time.Millisecond)
		}
	}()
	sp, ok, err := d.Wait(t.Context(), after, 3*time.Second)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if lead := sp.Start.Sub(after); lead < 40*time.Millisecond || lead > 400*time.Millisecond {
		t.Errorf("speech started %v after the reference time, want about 50 ms", lead)
	}
	if dur := sp.End.Sub(sp.Start); dur < 150*time.Millisecond || dur > 400*time.Millisecond {
		t.Errorf("speech lasted %v, want about 200 ms", dur)
	}
}

func TestTheDetectorReportsSilenceWithinTheWindow(t *testing.T) {
	d := caller.NewDetector(1500, 100*time.Millisecond)
	d.Feed(make([]int16, 160), time.Now())
	started := time.Now()
	_, ok, err := d.Wait(t.Context(), started, 200*time.Millisecond)
	if err != nil || ok {
		t.Fatalf("ok=%v err=%v, want silence", ok, err)
	}
	if time.Since(started) < 190*time.Millisecond {
		t.Error("Wait returned before the window was over")
	}
}

func TestSpeechBeforeTheReferenceTimeDoesNotCount(t *testing.T) {
	d := caller.NewDetector(1500, 50*time.Millisecond)
	d.Feed(loud(160), time.Now()) // the agent still talking from the turn before
	time.Sleep(120 * time.Millisecond)
	d.Feed(make([]int16, 160), time.Now())
	_, ok, _ := d.Wait(t.Context(), time.Now(), 150*time.Millisecond)
	if ok {
		t.Error("speech from before the reference time was counted as the answer")
	}
}

func TestSpeechThatNeverEndsInTheWindowIsReportedAsFarAsItWent(t *testing.T) {
	d := caller.NewDetector(1500, 100*time.Millisecond)
	after := time.Now()
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				d.Feed(loud(160), time.Now())
				time.Sleep(10 * time.Millisecond)
			}
		}
	}()
	sp, ok, _ := d.Wait(t.Context(), after, 300*time.Millisecond)
	if !ok || sp.End.Sub(sp.Start) < 200*time.Millisecond {
		t.Errorf("ok=%v speech=%+v", ok, sp)
	}
}

func TestWaitStopsWhenTheContextEnds(t *testing.T) {
	d := caller.NewDetector(1500, 100*time.Millisecond)
	ctx, cancel := contextWithCancel(t)
	cancel()
	if _, _, err := d.Wait(ctx, time.Now(), time.Minute); err == nil {
		t.Error("a cancelled wait returned no error")
	}
}

func TestWaitingForTheAgentToSpeakReturnsTheStretchGoingOnOrTheNextOne(t *testing.T) {
	t.Run("speaking already", func(t *testing.T) {
		d := caller.NewDetector(1500, time.Second)
		start := time.Now().Add(-3 * time.Second)
		for at := start; at.Before(time.Now()); at = at.Add(500 * time.Millisecond) {
			d.Feed(loud(160), at)
		}
		began := time.Now()
		got, ok, err := d.AwaitSpeaking(t.Context(), 5*time.Second)
		if err != nil || !ok || !got.Equal(start) {
			t.Errorf("got %v %v %v, want the start of the stretch %v", got, ok, err, start)
		}
		if time.Since(began) > time.Second {
			t.Error("it waited although the agent was speaking")
		}
	})
	t.Run("the next one, not one that is over", func(t *testing.T) {
		d := caller.NewDetector(1500, 100*time.Millisecond)
		d.Feed(loud(160), time.Now().Add(-time.Second))
		next := make(chan time.Time, 1)
		timer := time.AfterFunc(100*time.Millisecond, func() {
			at := time.Now()
			next <- at
			d.Feed(loud(160), at)
		})
		defer timer.Stop()
		got, ok, err := d.AwaitSpeaking(t.Context(), 5*time.Second)
		if err != nil || !ok {
			t.Fatalf("got %v %v %v", got, ok, err)
		}
		if want := <-next; !got.Equal(want) {
			t.Errorf("start %v, want %v", got, want)
		}
	})
	t.Run("silence", func(t *testing.T) {
		d := caller.NewDetector(1500, 100*time.Millisecond)
		d.Feed(make([]int16, 160), time.Now())
		if _, ok, err := d.AwaitSpeaking(t.Context(), 50*time.Millisecond); ok || err != nil {
			t.Errorf("ok=%v err=%v", ok, err)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := contextWithCancel(t)
		cancel()
		if _, ok, err := caller.NewDetector(1500, time.Second).AwaitSpeaking(ctx, time.Minute); ok || !errors.Is(err, context.Canceled) {
			t.Errorf("ok=%v err=%v", ok, err)
		}
	})
}

func TestTheDetectorGivesACopyOfItsStretches(t *testing.T) {
	d := caller.NewDetector(1500, 100*time.Millisecond)
	if got := d.Stretches(); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	at := time.Now()
	d.Feed([]int16{8000}, at)
	d.Feed([]int16{8000}, at.Add(50*time.Millisecond))
	got := d.Stretches()
	d.Feed([]int16{8000}, at.Add(time.Second))
	if len(got) != 1 || !got[0].Start.Equal(at) || !got[0].End.Equal(at.Add(50*time.Millisecond)) || len(d.Stretches()) != 2 {
		t.Errorf("%v, then %v", got, d.Stretches())
	}
}
