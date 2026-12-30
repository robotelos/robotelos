// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/robotelos/robotelos/runtime/controlplane/usage"
)

func TestTheClaimLastsTheWholeSendInTheWorstCaseAndTheMargin(t *testing.T) {
	if got := claimDuration(500, 32, 15*time.Second); got != 270*time.Second {
		t.Fatalf("claim with the defaults = %v, want 270s (15s × (1 + 16) + 15s)", got)
	}
	if got := claimDuration(1, 1, 15*time.Second); got != 45*time.Second {
		t.Fatalf("claim of one row = %v, want 45s (the batch, one single send, the margin)", got)
	}
	if recordTimeout >= claimMargin {
		t.Fatal("the record must fit in the margin of the claim")
	}
}

func TestRatingMakesEventsAndHoldsWhatCannotBeRated(t *testing.T) {
	cat, err := usage.NewCatalog([]usage.Multiplier{{Provider: "ollama", Model: "*", Num: 1, Den: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 4, 12, 0, 0, 0, time.FixedZone("x", 3600))
	rows := []inboxRow{
		{key: "model", account: "a", provider: "ollama", model: "m", status: "ok", input: 2500, at: at, fleet: "f"},
		{key: "voice", account: "a", provider: voiceProvider, model: voiceModel, status: "ok", voiceSeconds: 90, environment: "prod", at: at},
		{key: "voice-without-seconds", account: "a", provider: voiceProvider, model: voiceModel, status: "ok", at: at},
		{key: "unrated", account: "a", provider: "openai", model: "m", status: "ok", at: at},
	}
	r := rate(rows, cat)
	if len(r.events) != 2 || r.events[0].ID != "model" || r.events[1].ID != "voice" {
		t.Fatalf("events %+v, want the model call and the voice call", r.events)
	}
	m := r.events[0]
	if m.Data["credits"] != int64(3) || m.Data["environment"] != environmentUnknown || m.Data["fleet"] != "f" || !m.Time.Equal(at) ||
		m.Time.Location() != time.UTC || m.Subject != usage.SubjectKey("a") {
		t.Fatalf("model event %+v", m)
	}
	v := r.events[1]
	if v.Type != usage.EventTypeVoice || v.Data["minutes"] != 1.5 || v.Data["environment"] != "prod" {
		t.Fatalf("voice event %+v", v)
	}
	if _, ok := v.Data["credits"]; ok {
		t.Fatal("a voice call was rated into credits")
	}
	if len(r.held) != 2 || r.held["voice-without-seconds"] == "" || r.held["unrated"] == "" {
		t.Fatalf("held %v, want the voice row without seconds and the unrated row, each with a reason", r.held)
	}
}

func events(n int) []usage.Event {
	es := make([]usage.Event, n)
	for i := range es {
		es[i] = usage.Event{ID: fmt.Sprintf("e%d", i)}
	}
	return es
}

func TestABatchTheMeterAcceptsIsSentInOneCall(t *testing.T) {
	defer goleak.VerifyNone(t)
	calls := 0
	s := sender{parallelism: 4, ingest: func(context.Context, []usage.Event) error { calls++; return nil }}
	got := s.send(context.Background(), events(3))
	if calls != 1 || len(got.accepted) != 3 || got.err != nil || len(got.unsent) != 0 {
		t.Fatalf("%d calls, %+v; want one call and three accepted", calls, got)
	}
	if got := s.send(context.Background(), nil); calls != 1 || got.err != nil {
		t.Fatal("nothing to send made a call")
	}
}

func TestAMeterThatIsDownLeavesEveryEventUnsent(t *testing.T) {
	defer goleak.VerifyNone(t)
	down := fmt.Errorf("%w: down", usage.ErrUnavailable)
	s := sender{parallelism: 4, ingest: func(context.Context, []usage.Event) error { return down }}
	got := s.send(context.Background(), events(3))
	if !errors.Is(got.err, usage.ErrUnavailable) || len(got.unsent) != 3 || len(got.accepted) != 0 {
		t.Fatalf("%+v; want all three unsent with the failure", got)
	}
}

// After a refused batch the events go one by one, never more at once than the bound, and each gets its own result.
func TestARefusedBatchIsSentOneByOneWithinTheBound(t *testing.T) {
	defer goleak.VerifyNone(t)
	var mu sync.Mutex
	running, most := 0, 0
	s := sender{parallelism: 3, ingest: func(_ context.Context, es []usage.Event) error {
		if len(es) > 1 {
			return fmt.Errorf("%w: the batch holds a bad event", usage.ErrRejected)
		}
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		if es[0].ID == "e4" {
			return fmt.Errorf("%w: bad", usage.ErrRejected)
		}
		return nil
	}}
	got := s.send(context.Background(), events(10))
	if most != 3 {
		t.Fatalf("%d sends at once, want the bound of 3", most)
	}
	if len(got.accepted) != 9 || got.rejected["e4"] == "" || len(got.unsent) != 0 || got.err != nil {
		t.Fatalf("%+v; want nine accepted and e4 refused with its reason", got)
	}
}

// A failure that is not a refusal stops the single sends: those not started stay unsent, and the failure is reported.
func TestAFailureDuringTheSingleSendsStopsTheRest(t *testing.T) {
	defer goleak.VerifyNone(t)
	down := fmt.Errorf("%w: down", usage.ErrUnavailable)
	s := sender{parallelism: 1, ingest: func(_ context.Context, es []usage.Event) error {
		switch {
		case len(es) > 1:
			return fmt.Errorf("%w: bad batch", usage.ErrRejected)
		case es[0].ID == "e1":
			return down
		}
		return nil
	}}
	got := s.send(context.Background(), events(4))
	if !errors.Is(got.err, usage.ErrUnavailable) || !slices.Equal(got.accepted, []string{"e0"}) || !slices.Equal(got.unsent, []string{"e1", "e2", "e3"}) {
		t.Fatalf("%+v; want e0 accepted, e1 to e3 unsent and the failure", got)
	}
}

// A send that reaches its deadline returns, and what was not sent stays unsent.
func TestASendThatReachesItsDeadlineLeavesTheRestUnsent(t *testing.T) {
	defer goleak.VerifyNone(t)
	s := sender{parallelism: 2, ingest: func(ctx context.Context, es []usage.Event) error {
		if len(es) > 1 {
			return fmt.Errorf("%w: bad batch", usage.ErrRejected)
		}
		<-ctx.Done() // a meter that does not answer
		return fmt.Errorf("%w: %w", usage.ErrUnavailable, ctx.Err())
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := s.send(ctx, events(5))
	if time.Since(start) > 5*time.Second {
		t.Fatal("the send outlived its deadline")
	}
	if !errors.Is(got.err, context.DeadlineExceeded) || len(got.unsent) != 5 || len(got.accepted) != 0 {
		t.Fatalf("%+v; want all five unsent at the deadline", got)
	}
}
