//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// An allowance for a standing goal (ADR 0052 decision 6, robotelos/robotelos#837, plan 3.28). A round of a standing goal runs while
// nobody watches. It may skip the question only through an allowance whose owner named that standing goal; a general allowance, one that
// names another standing goal, or a named one whose bounds the step leaves, makes the round ask, and nothing is sent until the yes. Two
// unrelated writes: an order in a shop bounded by a price, and an appointment at an office bounded by a list of places.

type allowanceSource struct {
	name, capability, key, inside, outside, conds string
}

func allowanceSources() []allowanceSource {
	return []allowanceSource{
		{"shop", "shop.order.place", "price/camera", orderNow(780), orderNow(850), `[{"field":"price","op":"lte","value":800}]`},
		{"office", "office.appointment.book", "permit/42", appointmentNow("north"), appointmentNow("west"), `[{"field":"office","op":"in","value":["north","south"]}]`},
	}
}

// orderNow orders the camera at a price, at once.
func orderNow(price int) string {
	return fmt.Sprintf(`{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Order the camera",
	  "successCriteria":[{"key":"ordered","fact":"order.receipt","op":"exists"}]},
	  "steps":[{"key":"order","capability":"shop.order.place","input":{"product":"camera","price":%d},"dependsOn":[],"produces":{"order.receipt":"receipt"}}]}`, price)
}

// appointmentNow books an appointment for the permit at an office, at once.
func appointmentNow(office string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Book an appointment for the permit",
	  "successCriteria":[{"key":"booked","fact":"appointment.receipt","op":"exists"}]},
	  "steps":[{"key":"book","capability":"office.appointment.book","input":{"permit":"permit","office":"` + office + `"},"dependsOn":[],"produces":{"appointment.receipt":"receipt"}}]}`
}

// allowanceRound sets up a standing goal that an event starts, with the allowance that tune gives, lets an event start its round and
// returns the writer that the round would use.
func allowanceRound(t *testing.T, s allowanceSource, plan string, allow func(standing string) *engine.Allowance) (*world, *Writer) {
	t.Helper()
	writer := &Writer{}
	w, conv := standingRig(t, plan, nil)
	w.catalog = allowanceCatalog(t)
	w.providers = map[string]engine.Provider{s.capability: writer}
	w.standOn("std_a_"+s.name, conv, "Do it when "+s.key+" changes", []string{s.key}, nil)
	w.standOn("std_a_other", conv, "Something else", []string{"other/key"}, nil)
	if a := allow("std_a_" + s.name); a != nil {
		if _, err := engine.Allow(w.ctx, pgtest.OpenDB(t, w.sch.Engine, 2), *a); err != nil {
			t.Fatal(err)
		}
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	if got := w.observe(event(s.key, 1)); got.Started != 1 {
		t.Fatalf("the event: %+v, want one round", got)
	}
	return w, writer
}

func allowanceOf(s allowanceSource, standing string) *engine.Allowance {
	return &engine.Allowance{
		ID: "alw_" + s.name, AccountID: alice.Account, PrincipalID: alice.ID, Capability: s.capability,
		Conds: condJSON(s.conds), Until: time.Now().Add(time.Hour), MaxUses: 1, Standing: standing,
	}
}

// SA1: an allowance that names the standing goal lets its round write within the bounds, without asking, once.
func TestSA1_AnAllowanceThatNamesTheScheduleLetsItsRoundWriteWithinItsBounds(t *testing.T) {
	for _, s := range allowanceSources() {
		t.Run(s.name, func(t *testing.T) {
			w, writer := allowanceRound(t, s, s.inside, func(standing string) *engine.Allowance { return allowanceOf(s, standing) })
			w.eventually("the round to be achieved", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
			})
			if n := writer.Count(); n != 1 {
				t.Errorf("%d writes, want 1", n)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND payload::jsonb ->> 'allowance' = $1`, "alw_"+s.name); n != 1 {
				t.Errorf("%d approvals given by the allowance, want 1", n)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_allowance_uses WHERE allowance_id = $1`, "alw_"+s.name); n != 1 {
				t.Errorf("%d uses, want 1", n)
			}
		})
	}
}

// SA2: a general allowance, one that names another standing goal, and a named one whose bounds the step leaves: the round asks, nothing
// is written before the yes, and no use is counted.
func TestSA2_AnyOtherAllowanceLeavesTheRoundAsking(t *testing.T) {
	for _, s := range allowanceSources() {
		for _, c := range []struct {
			name  string
			plan  string
			allow func(standing string) *engine.Allowance
		}{
			{"general", s.inside, func(string) *engine.Allowance { return allowanceOf(s, "") }},
			{"another schedule", s.inside, func(string) *engine.Allowance { return allowanceOf(s, "std_a_other") }},
			{"outside its bounds", s.outside, func(standing string) *engine.Allowance { return allowanceOf(s, standing) }},
			{"none", s.inside, func(string) *engine.Allowance { return nil }},
		} {
			t.Run(s.name+"/"+c.name, func(t *testing.T) {
				w, writer := allowanceRound(t, s, c.plan, c.allow)
				w.eventually("the round to ask", func() bool {
					return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
				})
				time.Sleep(500 * time.Millisecond) // a write before the yes would show now
				if n := writer.Count(); n != 0 {
					t.Fatalf("%d writes before the yes, want none", n)
				}
				if n := w.count(`SELECT count(*) FROM robotelos_allowance_uses`); n != 0 {
					t.Errorf("%d uses of an allowance, want none", n)
				}
				if err := w.decide("APPROVE", "evt_sa2_yes"); err != nil {
					t.Fatal(err)
				}
				w.eventually("the round to be achieved", func() bool {
					return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
				})
				if n := writer.Count(); n != 1 {
					t.Errorf("%d writes after the yes, want 1", n)
				}
			})
		}
	}
}

// SA3: an allowance that names a standing goal is only for that goal's rounds: the work a person starts asks, and an allowance cannot
// name a standing goal that the person did not set up in the account.
func TestSA3_ANamedAllowanceIsForTheRoundsOfItsGoalOnly(t *testing.T) {
	s := allowanceSources()[0]
	writer := &Writer{}
	w, conv := standingRig(t, s.inside, nil)
	w.catalog = allowanceCatalog(t)
	w.providers = map[string]engine.Provider{s.capability: writer}
	w.standOn("std_a_shop", conv, "Order the camera when its price changes", []string{s.key}, nil)
	db := pgtest.OpenDB(t, w.sch.Engine, 2)
	if _, err := engine.Allow(w.ctx, db, *allowanceOf(s, "std_a_shop")); err != nil {
		t.Fatal(err)
	}
	for name, a := range map[string]engine.Allowance{
		"no such goal":    {ID: "alw_x1", AccountID: alice.Account, PrincipalID: alice.ID, Capability: s.capability, Conds: condJSON(s.conds), Until: time.Now().Add(time.Hour), MaxUses: 1, Standing: "std_none"},
		"another person":  {ID: "alw_x2", AccountID: alice.Account, PrincipalID: "par_bob", Capability: s.capability, Conds: condJSON(s.conds), Until: time.Now().Add(time.Hour), MaxUses: 1, Standing: "std_a_shop"},
		"another account": {ID: "alw_x3", AccountID: "acct_other", PrincipalID: alice.ID, Capability: s.capability, Conds: condJSON(s.conds), Until: time.Now().Add(time.Hour), MaxUses: 1, Standing: "std_a_shop"},
	} {
		if _, err := engine.Allow(w.ctx, db, a); !errors.Is(err, engine.ErrAllowanceStanding) {
			t.Errorf("%s: %v, want the allowance refused", name, err)
		}
	}
	w.interp.On("Order the camera", InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c, err := w.client.Start(w.ctx, "concierge", "Shopping")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Send(w.ctx, "Order the camera"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the person's own run to ask", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	time.Sleep(500 * time.Millisecond)
	if n := writer.Count(); n != 0 {
		t.Errorf("%d writes by the person's own run without a yes, want none", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_allowance_uses`); n != 0 {
		t.Errorf("%d uses of the named allowance by other work, want none", n)
	}
}
