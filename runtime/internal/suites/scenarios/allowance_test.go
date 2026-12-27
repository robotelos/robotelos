//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A Writer is a capability that changes the world and that counts what it did: an order in a shop, a booking at an office.
type Writer struct {
	mu    sync.Mutex
	Calls []string
}

func (w *Writer) Invoke(_ context.Context, c engine.Call) (json.RawMessage, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.Calls = append(w.Calls, string(c.Input))
	return json.RawMessage(fmt.Sprintf(`{"receipt":"r%d"}`, len(w.Calls))), nil
}

func (*Writer) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (w *Writer) Count() int { w.mu.Lock(); defer w.mu.Unlock(); return len(w.Calls) }

// allowanceCatalog is the watch catalogue with two writes that wait for the person's yes: an order in a shop, and an appointment at an
// office. They are unrelated: one is bounded by a number, the other by a list of places.
func allowanceCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := watchCatalog(t).List()
	defs = append(defs,
		taskplanner.CapabilityDef{
			ID: "shop.order.place", Version: "1", Description: "Orders a product in a shop at a price.", Kind: taskplanner.KindAction, Approval: taskplanner.AskAlways,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []any{"product", "price"},
				"properties": map[string]any{"product": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}, "price": map[string]any{"type": "number"}}},
			Outputs: []string{"receipt"}, Outcome: &taskplanner.Outcome{Field: "receipt", Op: "exists"},
		},
		taskplanner.CapabilityDef{
			ID: "office.appointment.book", Version: "1", Description: "Books an appointment at an office.", Kind: taskplanner.KindAction, Approval: taskplanner.AskAlways,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []any{"permit", "office"},
				"properties": map[string]any{"permit": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}, "office": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}}},
			Outputs: []string{"receipt"}, Outcome: &taskplanner.Outcome{Field: "receipt", Op: "exists"},
		})
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// buyWhenCheap watches a price and then orders at the price that was read: the order is the step that needs a yes.
func buyWhenCheap(horizon string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Order the camera when it is cheap",
	  "successCriteria":[{"key":"ordered","fact":"order.receipt","op":"exists"}]},
	  "steps":[{"key":"watch","capability":"shop.price.get","input":{"product":"camera"},"dependsOn":[],"produces":{"price.now":"price"},
	    "watch":{"everySeconds":1,"until":"` + horizon + `","field":"price","op":"lt","value":900}},
	   {"key":"order","capability":"shop.order.place","input":{"product":"camera"},"dependsOn":["watch"],"produces":{"order.receipt":"receipt"},
	    "bindings":{"price":{"step":"watch","output":"price"}}}]}`
}

// bookWhenOpen watches a permit and then books at the office that the status names.
func bookWhenOpen(horizon string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Book an appointment when the permit is approved",
	  "successCriteria":[{"key":"booked","fact":"appointment.receipt","op":"exists"}]},
	  "steps":[{"key":"watch","capability":"catalog.item.get","input":{"item":"permit"},"dependsOn":[],"produces":{"item.seen":"status"},
	    "watch":{"everySeconds":1,"until":"` + horizon + `","field":"status","op":"eq","value":"approved"}},
	   {"key":"book","capability":"office.appointment.book","input":{"permit":"permit"},"dependsOn":["watch"],"produces":{"appointment.receipt":"receipt"},
	    "bindings":{"office":{"step":"watch","output":"office"}}}]}`
}

func condJSON(s string) []taskplanner.Cond {
	var c []taskplanner.Cond
	if err := json.Unmarshal([]byte(s), &c); err != nil {
		panic(err)
	}
	return c
}

// allowFor is the allowance that a person gave in advance, for the principal who starts the work.
func allowFor(capability, conds string) func(conversation string) engine.Allowance {
	return func(string) engine.Allowance {
		return engine.Allowance{ID: "alw_spec", AccountID: alice.Account, PrincipalID: alice.ID, Capability: capability,
			Conds: condJSON(conds), Until: time.Now().Add(time.Hour), MaxUses: 1}
	}
}

// S7: the allowance was revoked after it approved the step and before the step was sent: nothing is sent, and the person is told why.
func TestS_AnAllowanceThatIsRevokedBeforeTheSendWithdrawsTheApproval(t *testing.T) {
	shop := &Source{Answers: prices(950, 780)}
	order := &Writer{}
	w := watchWorld(t, buyWhenCheap(inSeconds(120)), shop)
	w.catalog = allowanceCatalog(t)
	w.providers = shopProviders(w, shop)
	w.providers["shop.order.place"] = order
	w.interp.On("Order the camera when it is cheap", InterpretWork)
	db := pgtest.OpenDB(t, w.sch.Engine, 2)
	if _, err := engine.Allow(w.ctx, db, allowFor("shop.order.place", `[{"field":"price","op":"lte","value":800}]`)("")); err != nil {
		t.Fatal(err)
	}
	// An engine that goes away as soon as the order is made and before it is sent.
	crashed := w.start(w.engine("engine-1", engine.Hooks{AfterIntent: func(key string) error {
		if strings.Contains(key, "/order") {
			return engine.ErrCrash
		}
		return nil
	}}))
	conv, err := w.client.Start(w.ctx, "concierge", "Camera")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "Order the camera when it is cheap"); err != nil {
		t.Fatal(err)
	}
	w.crashed(crashed)
	if n := w.count(`SELECT count(*) FROM robotelos_allowance_uses`); n != 1 {
		t.Fatalf("%d uses counted before the crash, want 1", n)
	}
	if err := engine.Revoke(w.ctx, db, alice.Account, "alw_spec"); err != nil {
		t.Fatal(err)
	}
	w.start(w.engine("engine-2", engine.Hooks{}))
	w.eventually("the approval to be withdrawn", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE outcome_code = 'APPROVAL_WITHDRAWN'`) == 1
	})
	time.Sleep(time.Second)
	if order.Count() != 0 {
		t.Fatalf("the order was sent %d times after the allowance was revoked", order.Count())
	}
	told := 0
	for _, text := range w.said(w.attach(alice, conv.ID())) {
		if strings.Contains(text, "no longer covers") {
			told++
		}
	}
	if told != 1 {
		t.Fatalf("the person was told %d times, want 1", told)
	}
}

// watchWrite is a watch on a capability that writes: a read that repeats must not change anything.
func watchWrite(capability, input string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Do it when it is time",
	  "successCriteria":[{"key":"done","fact":"receipt.seen","op":"exists"}]},
	  "steps":[{"key":"watch","capability":"` + capability + `","input":` + input + `,"dependsOn":[],"produces":{"receipt.seen":"receipt"},
	    "watch":{"everySeconds":1,"until":"` + inSeconds(120) + `","field":"receipt","op":"eq","value":"x"}}]}`
}

// A yes in advance has bounds: one without a condition is refused, and a revocation, once made, cannot be undone by anyone.
func TestS_AnAllowanceNeedsBoundsAndARevocationIsFinal(t *testing.T) {
	w := watchWorld(t, buyWhenCheap(inSeconds(120)), &Source{Answers: prices(780)})
	db := pgtest.OpenDB(t, w.sch.Engine, 2)
	bare := allowFor("shop.order.place", `[{"field":"price","op":"lte","value":800}]`)("")
	bare.Conds = nil
	if _, err := engine.Allow(w.ctx, db, bare); err == nil {
		t.Fatal("an allowance without a condition was accepted")
	}
	a := allowFor("shop.order.place", `[{"field":"price","op":"lte","value":800}]`)("")
	if ok, err := engine.Allow(w.ctx, db, a); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if err := engine.Revoke(w.ctx, db, a.AccountID, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(w.ctx, `UPDATE robotelos_allowances SET revoked_at = NULL WHERE allowance_id = $1`, a.ID); err == nil {
		t.Fatal("a revocation was cleared")
	}
}
