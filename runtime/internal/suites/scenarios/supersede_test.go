//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/providerstub"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/reservation"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// Booking, cancelling and booking again (docs/architecture/design-superseding-capabilities.md), through the whole engine with the provider
// stub as the world.

const (
	cancelTable = "Cancel that table"
	bookAgain   = "Book the same table again"
)

// cancelProposal is a semantic-v1 plan that cancels a table with the input the model wrote. The engine keeps nothing of it: which table is
// meant is a question of its own, and an id the model wrote is never sent.
func cancelProposal(input string) string {
	return `{
  "planFormat": "semantic-v1", "intent": "GOAL",
  "goal": {"statement": "Cancel the table", "successCriteria": [{"key": "cancelled", "fact": "cancel.status", "op": "equals", "value": "cancelled"}]},
  "steps": [{"key": "cancel", "capability": "restaurant.cancel", "input": ` + input + `,
             "dependsOn": [], "produces": {"cancel.status": "status"}}]
}`
}

// failingCancel is a provider whose answer never arrives: what happened is not known.
type failingCancel struct{}

func (failingCancel) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	return nil, errors.New("the connection broke")
}

func (failingCancel) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (w *world) appendAnswers(answers ...string) {
	w.model.mu.Lock()
	defer w.model.mu.Unlock()
	for _, a := range answers {
		w.model.answers = append(w.model.answers, json.RawMessage(a))
	}
}

// sameSource is a provider that speaks to the source.
type sameSource struct {
	engine.Provider
	source string
}

func (s sameSource) Source() string { return s.source }

// supersedeWorld is a restaurant that books and cancels. The model leaves it open which table is meant: the only one is taken, as the person
// is shown it before they say yes.
func supersedeWorld(t *testing.T, cancel func(remote *httptest.Server) engine.Provider, cancelRetrySafe bool) (w *world, stub *providerstub.Server) {
	t.Helper()
	stub = providerstub.NewServer()
	if err := providerstub.RegisterRestaurant(stub, providerstub.RestaurantConfirm); err != nil {
		t.Fatal(err)
	}
	remote := httptest.NewServer(stub)
	t.Cleanup(remote.Close)
	reserve, err := reservation.New(remote.URL, remote.Client())
	if err != nil {
		t.Fatal(err)
	}
	w = newWorld(t, ReserveProposal)
	w.model.Refer("unclear")
	ends := cancel(remote)
	if _, ok := ends.(engine.Sourced); !ok {
		ends = sameSource{ends, reserve.Source()}
	}
	w.providers = map[string]engine.Provider{"restaurant.reserve": reserve, "restaurant.cancel": ends, "taxi.book": w.taxi}
	cat := RestaurantCatalog()
	def := cat["restaurant.cancel"]
	def.RetrySafe = cancelRetrySafe
	cat["restaurant.cancel"] = def
	w.catalog = cat
	w.interp.On(cancelTable, InterpretWork).On(bookAgain, InterpretWork)
	return w, stub
}

// cancel asks for the cancellation, says yes to the question and waits for the message.
func (w *world) cancel(c *talk, until string) {
	w.t.Helper()
	c.say(cancelTable, "yes or no")
	w.yesToTheCancel()
	c.hear(until)
}

func (w *world) yesToTheCancel() {
	w.t.Helper()
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.decide("APPROVE", fmt.Sprintf("evt_yes_cancel_%d", w.approvalWaits())); err != nil {
		w.t.Fatal(err)
	}
}

func effectsOf(stub *providerstub.Server, capability string) []providerstub.Effect {
	var out []providerstub.Effect
	for _, e := range stub.Effects() {
		if e.Capability == capability {
			out = append(out, e)
		}
	}
	return out
}

func reservationIDOf(t *testing.T, e providerstub.Effect) string {
	t.Helper()
	var r struct {
		ID string `json:"reservation_id"`
	}
	if err := json.Unmarshal(e.Result, &r); err != nil || r.ID == "" {
		t.Fatalf("no reservation id in %s: %v", e.Result, err)
	}
	return r.ID
}

// Book X, cancel X, book X again: the provider holds two bookings and one cancel, the second booking is on a new key, and when the engine
// crashes after the provider took the second booking, the retry finds it on that key: it stays one booking.
func TestBookCancelBookIsTwoBookingsAndOneCancelAndARetryKeepsTheNewKey(t *testing.T) {
	w, stub := supersedeWorld(t, func(remote *httptest.Server) engine.Provider {
		p, err := reservation.NewFor("restaurant.cancel", remote.URL, remote.Client())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}, true)
	var dispatches atomic.Int32
	var crashed sync.Once
	first := w.start(w.engine("engine-supersede-a", engine.Hooks{AfterDispatch: func(key string) error {
		if !strings.HasPrefix(key, "c/") || dispatches.Add(1) != 3 {
			return nil
		}
		var crash error
		crashed.Do(func() { crash = engine.ErrCrash }) // after the provider took the second booking
		return crash
	}}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	booked := effectsOf(stub, "restaurant.reserve")
	if len(booked) != 1 {
		t.Fatalf("%d bookings after the first request, want 1", len(booked))
	}
	w.appendAnswers(cancelProposal(`{"reservation_id": "R-invented"}`), ReserveProposal)
	w.cancel(c, "Done:")
	if got := len(effectsOf(stub, "restaurant.cancel")); got != 1 {
		t.Fatalf("%d cancels, want 1", got)
	}
	if err := c.conv.Send(w.ctx, bookAgain); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-first:
		if !errors.Is(err, engine.ErrCrash) {
			t.Fatalf("the first engine stopped with %v, want the simulated crash", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the first engine did not stop after the second booking")
	}
	if got := len(effectsOf(stub, "restaurant.reserve")); got != 2 {
		t.Fatalf("%d bookings after the crash, want 2: the second booking is a new one", got)
	}
	w.start(w.engine("engine-supersede-b", engine.Hooks{}))
	c.hear("Done:")

	reserves := effectsOf(stub, "restaurant.reserve")
	if len(reserves) != 2 || len(effectsOf(stub, "restaurant.cancel")) != 1 {
		t.Fatalf("effects: %d bookings and %d cancels, want 2 and 1", len(reserves), len(effectsOf(stub, "restaurant.cancel")))
	}
	if reserves[0].IdempotencyKey == reserves[1].IdempotencyKey {
		t.Fatalf("both bookings are on the key %q", reserves[0].IdempotencyKey)
	}
	keys := w.str(`SELECT string_agg(idempotency_key, ',' ORDER BY created_at) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`)
	parts := strings.Split(keys, ",")
	if len(parts) != 2 || parts[1] != parts[0]+"/1" {
		t.Errorf("the ledger keys of the bookings are %q, want the second to be the first and /1", keys)
	}
	for _, e := range reserves {
		if !strings.Contains(keys, e.IdempotencyKey) {
			t.Errorf("the provider holds a booking on %q, which the ledger does not", e.IdempotencyKey)
		}
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve' AND state = 'SUCCEEDED'`); got != 2 {
		t.Errorf("%d bookings succeeded in the ledger, want 2", got)
	}
}

// A cancel whose outcome is not known neither releases the key nor lets the rebooking go out under the old key: the run that would send it
// stops as for any outcome that is not known, and the provider holds one booking.
func TestARebookingAfterACancelWithAnUnknownOutcomeIsHeldBackAndTheRunStops(t *testing.T) {
	w, stub := supersedeWorld(t, func(*httptest.Server) engine.Provider { return failingCancel{} }, false)
	w.start(w.engine("engine-supersede-u", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	booked := effectsOf(stub, "restaurant.reserve")
	if len(booked) != 1 {
		t.Fatalf("%d bookings, want 1", len(booked))
	}
	w.appendAnswers(cancelProposal(`{"reservation_id": "R-invented"}`), ReserveProposal)
	c.say(cancelTable, "yes or no")
	w.yesToTheCancel()
	w.eventually("the cancel to be unknown and its run to stop", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel' AND state = 'UNKNOWN'`) == 1 &&
			w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%unknown%'`) == 1
	})
	if err := c.conv.Send(w.ctx, bookAgain); err != nil {
		t.Fatal(err)
	}
	w.eventually("the rebooking run to stop, held back", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%held back%'`) == 1
	})
	if got := len(effectsOf(stub, "restaurant.reserve")); got != 1 {
		t.Errorf("%d bookings at the provider, want 1: the rebooking was not sent", got)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); got != 1 {
		t.Errorf("%d booking operations in the ledger, want 1: the rebooking left no intent", got)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%held back%' AND pause_reason LIKE '%c/%'`); got != 1 {
		t.Errorf("the stop does not name the held back step")
	}
}

// The cancel the provider was sent names the booking the ledger holds, and nothing else (design-cancel-with-approval.md, 3.3).
func TestTheCancelSendsOnlyTheIDOfTheBookingTheLedgerHolds(t *testing.T) {
	w, stub := supersedeWorld(t, func(remote *httptest.Server) engine.Provider {
		p, err := reservation.NewFor("restaurant.cancel", remote.URL, remote.Client())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}, true)
	w.start(w.engine("engine-cancel-ref", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	booked := effectsOf(stub, "restaurant.reserve")
	if len(booked) != 1 {
		t.Fatalf("%d bookings, want 1", len(booked))
	}
	w.appendAnswers(cancelProposal(`{"reservation_id": "R-invented"}`))
	w.cancel(c, "Done:")
	input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`)
	var got map[string]any
	if err := json.Unmarshal([]byte(input), &got); err != nil || len(got) != 1 || got["reservation_id"] != reservationIDOf(t, booked[0]) {
		t.Errorf("the cancel was sent %s, want exactly the id of the booking", input)
	}
}

// A cancel that names no booking the ledger holds is refused: no cancel Operation, the run ends CANCELLED with its reason, and a booking
// after it is not held back.
func TestACancelOfNoKnownBookingIsRefusedAndABookingStillWorks(t *testing.T) {
	w, stub := supersedeWorld(t, func(*httptest.Server) engine.Provider { return failingCancel{} }, true)
	w.start(w.engine("engine-cancel-none", engine.Hooks{}))
	c := w.converse()
	w.model.mu.Lock()
	w.model.answers = []json.RawMessage{json.RawMessage(cancelProposal(`{}`)), json.RawMessage(ReserveProposal)}
	w.model.mu.Unlock()
	c.say(cancelTable, "I had to stop")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`); n != 0 {
		t.Errorf("%d cancel operations, want none", n)
	}
	w.eventually("the refused run to end CANCELLED", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.stopReason(); got != "BOOKING_UNKNOWN" {
		t.Errorf("the stop reason is %q, want BOOKING_UNKNOWN", got)
	}
	if n := w.approvalWaits() + len(w.model.ReferRequests()); n != 0 {
		t.Errorf("%d questions about nothing, want none", n)
	}
	c.say("Book a table for two at 19:00", "Done:")
	if got := len(effectsOf(stub, "restaurant.reserve")); got != 1 {
		t.Errorf("%d bookings, want 1: the refused cancel holds nothing back", got)
	}
}

// Two bookings match: the cancel is refused, and the narrator is given the facts of both and no id.
func TestACancelThatMatchesTwoBookingsTellsTheirFactsAndNoID(t *testing.T) {
	w, stub := supersedeWorld(t, func(*httptest.Server) engine.Provider { return failingCancel{} }, true)
	w.interp.On("Book a table for two at 20:00", InterpretWork)
	w.start(w.engine("engine-cancel-two", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	w.appendAnswers(strings.Replace(ReserveProposal, `"time": "19:00"}`, `"time": "20:00"}`, 1), cancelProposal(`{}`))
	c.say("Book a table for two at 20:00", "Done:")
	booked := effectsOf(stub, "restaurant.reserve")
	if len(booked) != 2 {
		t.Fatalf("%d bookings, want 2", len(booked))
	}
	c.say(cancelTable, "I had to stop")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`); n != 0 {
		t.Errorf("%d cancel operations, want none", n)
	}
	if n := w.approvalWaits(); n != 0 {
		t.Errorf("%d approvals were opened, want none", n)
	}
	facts := w.stopFacts()
	if facts["reason"] != "BOOKING_AMBIGUOUS" {
		t.Fatalf("the stop is %v, want BOOKING_AMBIGUOUS", facts)
	}
	b, _ := json.Marshal(facts["bookings"])
	for _, e := range booked {
		if strings.Contains(string(b), reservationIDOf(t, e)) {
			t.Errorf("the narrator is given an id: %s", b)
		}
	}
	if !strings.Contains(string(b), "19:00") || !strings.Contains(string(b), "20:00") {
		t.Errorf("the narrator is not given both bookings: %s", b)
	}
}

// realCancel is the provider stub's cancel.
func realCancel(t *testing.T) func(remote *httptest.Server) engine.Provider {
	t.Helper()
	return func(remote *httptest.Server) engine.Provider {
		p, err := reservation.NewFor("restaurant.cancel", remote.URL, remote.Client())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
}

func (w *world) approvalWaits() int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`)
}

// A cancel that waits for a yes and matches one booking asks the person; nothing is sent before the yes, and after it the cancel is sent
// exactly the id of the booking the ledger holds.
func TestACancelThatNeedsAYesAndMatchesOneBookingAsksAndSendsOnlyTheID(t *testing.T) {
	w, stub := supersedeWorld(t, realCancel(t), true)
	w.start(w.engine("engine-cancel-yes-one", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	booked := effectsOf(stub, "restaurant.reserve")
	if len(booked) != 1 {
		t.Fatalf("%d bookings, want 1", len(booked))
	}
	w.appendAnswers(cancelProposal(`{"reservation_id": "R-invented"}`))
	c.say(cancelTable, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`); n != 0 {
		t.Errorf("%d cancel operations before the yes, want none", n)
	}
	if err := w.decide("APPROVE", "evt_yes_cancel"); err != nil {
		t.Fatal(err)
	}
	c.hear("Done:")
	if got := len(effectsOf(stub, "restaurant.cancel")); got != 1 {
		t.Errorf("%d cancels at the provider, want 1", got)
	}
	input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`)
	var got map[string]any
	if err := json.Unmarshal([]byte(input), &got); err != nil || len(got) != 1 || got["reservation_id"] != reservationIDOf(t, booked[0]) {
		t.Errorf("the cancel was sent %s, want exactly the id of the booking", input)
	}
}

// A second cancel of a booking whose first cancel has an unknown outcome stops as an unknown outcome before the person is asked: the second
// run pauses and opens no approval (the first cancel run had one).
func TestACancelThatNeedsAYesOfABookingWithAnOpenCancelPausesWithoutAsking(t *testing.T) {
	w, stub := supersedeWorld(t, func(*httptest.Server) engine.Provider { return failingCancel{} }, false)
	w.start(w.engine("engine-cancel-yes-open", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	if got := len(effectsOf(stub, "restaurant.reserve")); got != 1 {
		t.Fatalf("%d bookings, want 1", got)
	}
	w.appendAnswers(cancelProposal(`{}`))
	c.say(cancelTable, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.decide("APPROVE", "evt_yes_cancel"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the first cancel to be unknown and its run to stop", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel' AND state = 'UNKNOWN'`) == 1 &&
			w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%unknown%'`) == 1
	})
	w.appendAnswers(cancelProposal(`{}`))
	if err := c.conv.Send(w.ctx, cancelTable); err != nil {
		t.Fatal(err)
	}
	w.eventually("the second cancel run to stop, held back", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND pause_reason LIKE '%held back%'`) == 1
	})
	if n := w.approvalWaits(); n != 1 {
		t.Errorf("%d approvals, want only the first cancel's", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits w JOIN robotelos_engine_runs r USING (run_id)
		WHERE w.kind = 'APPROVAL' AND r.pause_reason LIKE '%held back%'`); n != 0 {
		t.Errorf("the second cancel run opened %d approvals, want none", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel'`); n != 1 {
		t.Errorf("%d cancel operations, want only the first", n)
	}
}

// keepLanded keeps the table that a landed step of the run made, as the engine keeps it.
func (w *world) keepLanded(ctx context.Context, tx *sql.Tx, runID, input, result string) error {
	var in struct {
		Date, Time string
		PartySize  int `json:"party_size"`
	}
	var out struct {
		ID string `json:"reservation_id"`
	}
	if err := errors.Join(json.Unmarshal([]byte(input), &in), json.Unmarshal([]byte(result), &out)); err != nil {
		return fmt.Errorf("land: read the table: %w", err)
	}
	var account, owner, agent string
	if err := tx.QueryRowContext(ctx, `SELECT account_id, request->'origin'->>'Subject', COALESCE(request->>'agent_id', '') FROM robotelos_engine_runs WHERE run_id = $1`, runID).
		Scan(&account, &owner, &agent); err != nil {
		return fmt.Errorf("land: read the run: %w", err)
	}
	source := w.providers[capabilities.RestaurantReserve].(engine.Sourced).Source()
	identity, _ := json.Marshal([]string{account, owner, source, capabilities.ThingReservation, out.ID})
	sum := sha256.Sum256(identity)
	id := "thing_" + hex.EncodeToString(sum[:16])
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_things (thing_id, account_id, owner_id, agent_id, source, type, external_id, starts_at, run_id, op_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::timestamptz, $9, 'c/landed00/step')`,
		id, account, owner, agent, source, capabilities.ThingReservation, out.ID, in.Date+"T"+in.Time+":00Z", runID); err != nil {
		return fmt.Errorf("land: keep the table: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_facts (account_id, scope_kind, scope_id, key, value, source) VALUES ($1, 'resource', $2, 'party_size', to_json($3::int), 'landed')`,
		account, id, in.PartySize); err != nil {
		return fmt.Errorf("land: keep the size of the table: %w", err)
	}
	return nil
}

// landedRun is the run under which land records a step.
const landedRun = "run_landed_booking"

// land records a SUCCEEDED step of capability under a separate, finished run of the same account and lineage as the run that wrote the
// report reportKey, as a step made elsewhere in the conversation would be. The refused run's own ledger is not changed.
func (w *world) land(ctx context.Context, reportKey, capability, input, result string) error {
	tx, err := w.admin.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("land: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status, fact_seq, lineage_root, owner_environment, owner_agent, owner_principal)
		SELECT $1, r.account_id, r.conversation_id, r.request, 'CANCELLED', 1, r.lineage_root, r.owner_environment, r.owner_agent, r.owner_principal
		FROM robotelos_engine_runs r JOIN robotelos_engine_operations o ON o.run_id = r.run_id
		WHERE o.op_key = $2`, landedRun, reportKey); err != nil {
		return fmt.Errorf("land: insert the run: %w", err)
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_operations
		  (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, attempt, result, result_digest)
		SELECT run_id, 'c/landed00/step', account_id, 'capability', $2, $3::json, 'sha256:0123456789abcdef',
		  conversation_id || '/c/landed00/step/0123456789ab', 'SUCCEEDED', 1, $4::json, 'sha256:landed'
		FROM robotelos_engine_runs WHERE run_id = $1`, landedRun, capability, input, result)
	if err != nil {
		return fmt.Errorf("land: insert the step: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.Join(errors.New("the landed step was not recorded"), err)
	}
	if capability == capabilities.RestaurantReserve {
		if err := w.keepLanded(ctx, tx, landedRun, input, result); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("land: commit: %w", err)
	}
	return nil
}

// A refusal that was reported is not resolved again: what lands after the report (under another run of the same lineage) and would make
// the words name one booking is neither asked about nor cancelled.
//   - names no booking: a booking lands, so the words name it;
//   - names two bookings: one of them is cancelled elsewhere, so the words name the other.
func TestARefusedReferenceIsNotResolvedAgainWhenABookingLandsAfterTheReport(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ambiguous bool
	}{
		{"no booking", false},
		{"two bookings", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, stub := supersedeWorld(t, func(*httptest.Server) engine.Provider { return failingCancel{} }, true)
			w.interp.On("Book a table for two at 20:00", InterpretWork)
			reason, reportKey := "BOOKING_UNKNOWN", "r/stop/booking_unknown"
			if tc.ambiguous {
				reason, reportKey = "BOOKING_AMBIGUOUS", "r/stop/booking_ambiguous"
			}
			// lands is the capability, input and result of the step that lands.
			var lands atomic.Value
			booking := `{"date": "2030-06-15", "party_size": 2, "time": "19:00"}`
			lands.Store([3]string{"restaurant.reserve", booking, `{"status": "confirmed", "reservation_id": "R-landed"}`})
			var once sync.Once
			landed := make(chan error, 1)
			w.start(w.engine("engine-cancel-landed", engine.Hooks{AfterIntent: func(key string) error {
				if key != reportKey {
					return nil
				}
				var err error
				once.Do(func() {
					s := lands.Load().([3]string)
					err = w.land(w.ctx, reportKey, s[0], s[1], s[2])
					landed <- err
				})
				return err
			}}))
			c := w.converse()
			if tc.ambiguous {
				c.say("Book a table for two at 19:00", "Done:")
				w.appendAnswers(strings.Replace(ReserveProposal, `"time": "19:00"}`, `"time": "20:00"}`, 1))
				c.say("Book a table for two at 20:00", "Done:")
				booked := effectsOf(stub, "restaurant.reserve")
				if len(booked) != 2 {
					t.Fatalf("%d bookings, want 2", len(booked))
				}
				lands.Store([3]string{"restaurant.cancel", `{"reservation_id": "` + reservationIDOf(t, booked[0]) + `"}`, `{"status": "cancelled"}`})
				w.appendAnswers(cancelProposal(`{}`))
			} else {
				w.model.mu.Lock()
				w.model.answers = []json.RawMessage{json.RawMessage(cancelProposal(`{}`))}
				w.model.mu.Unlock()
			}
			if err := c.conv.Send(w.ctx, cancelTable); err != nil {
				t.Fatal(err)
			}
			cancels := `SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.cancel' AND run_id <> $1`
			w.eventually("the refused run to end, ask or cancel", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED' AND run_id <> $1`, landedRun) == 1 ||
					w.approvalWaits() > 0 || w.count(cancels, landedRun) > 0
			})
			select {
			case err := <-landed:
				if err != nil {
					t.Fatalf("the step did not land after the report: %v", err)
				}
			default:
				t.Fatal("the hook did not see the report of the refusal")
			}
			if n := w.approvalWaits(); n != 0 {
				t.Errorf("%d approvals were opened after the step landed, want none", n)
			}
			if n := w.count(cancels, landedRun); n != 0 {
				t.Errorf("%d cancel operations, want none: the refused run cancelled a booking", n)
			}
			w.eventually("the refused run to end CANCELLED", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED' AND run_id <> $1`, landedRun) == 1
			})
			if got := w.stopReason(); got != reason {
				t.Errorf("the stop reason is %q, want %s", got, reason)
			}
		})
	}
}

// stopFacts is the data of the last "work.stopped" fact the narrator was given.
func (w *world) stopFacts() map[string]any {
	var out map[string]any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindWorkStopped {
				out = f.Data
			}
		}
	}
	return out
}

func (w *world) stopReason() string {
	s, _ := w.stopFacts()["reason"].(string)
	return s
}
