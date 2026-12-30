//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilityrules"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Which person may use which capability is decided by the rules of the account (ADR 0035 decisions 10 and 11, robotelos/robotelos#945).
// The scenarios run the engine over the stored rules, read with the engine's own database role.

const askDinner = "Book a table for two at 19:00"

// rulesWorld is a world whose engine asks the stored rules.
func rulesWorld(t *testing.T, w *world) *world {
	t.Helper()
	w.policy.rules = capabilityrules.New(pgtest.OpenDB(t, w.sch.Engine, 2))
	return w
}

// setRules replaces the rules of the account by another version of them.
func (w *world) setRules(version int, rules ...capabilityrules.Rule) {
	w.t.Helper()
	for _, r := range rules {
		effect := "ALLOW"
		if r.Deny {
			effect = "DENY"
		}
		w.exec(`INSERT INTO robotelos_capability_rules (account_id, version, rule_id, effect, person_id, capability, class, server_id, tool)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, alice.Account, version, r.ID, effect, r.Principal, r.Capability, r.Class, r.Server, r.Tool)
	}
	w.exec(`INSERT INTO robotelos_capability_policies (account_id, version) VALUES ($1, $2)
		ON CONFLICT (account_id) DO UPDATE SET version = excluded.version, updated_at = now()`, alice.Account, version)
}

// ruled is the Operation of a capability: its state, its outcome code, and the rule and version that answered last.
func (w *world) ruled(capability string) string {
	w.t.Helper()
	return w.str(`SELECT coalesce((SELECT state || '/' || coalesce(outcome_code, '') || '/' || policy_rule || '/' || policy_version
		FROM robotelos_engine_operations WHERE capability = $1 ORDER BY created_at LIMIT 1), '')`, capability)
}

// toldStop waits until the run has stopped for the reason and the person was told.
func (w *world) toldStop(reason string) {
	w.t.Helper()
	w.eventually("the person to be told "+reason, func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/' || $1 || '%' AND state = 'SUCCEEDED'`, reason) == 1
	})
}

// afterPlan runs f once, when the step of the capability is stored and not yet sent: the plan was admitted before.
func (w *world) afterPlan(f func()) engine.Hooks {
	var done atomic.Bool
	return engine.Hooks{AfterIntent: func(key string) error {
		if w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key = $1 AND kind = 'capability' AND capability LIKE 'restaurant.%'`, key) == 1 && done.CompareAndSwap(false, true) {
			f()
		}
		return nil
	}}
}

var (
	mayAll  = capabilityrules.Rule{ID: "everyone"}
	mayRead = capabilityrules.Rule{ID: "read", Class: taskplanner.KindQuery}
	noWrite = capabilityrules.Rule{ID: "no-write", Deny: true, Principal: alice.ID, Class: taskplanner.KindAction}
)

// CR1: a person without the right to write is not offered the write, and a plan that holds it all the same is not admitted.
func TestCR1_AWriteThePersonMayNotDoIsNeitherOfferedNorPlanned(t *testing.T) {
	t.Run("planned", func(t *testing.T) {
		w := rulesWorld(t, plannerWorld(t, ReserveAnswer))
		w.setRules(1, mayAll)
		// The planner was shown the write; the right goes before its plan is admitted.
		w.start(w.engine("engine-1", engine.Hooks{AfterIntent: func(key string) error {
			if key == "m1" {
				w.setRules(2, mayRead)
			}
			return nil
		}}))
		w.converse().send(askDinner)
		w.toldStop("not_allowed")
		if got := w.ruled(capabilities.RestaurantReserve); got != "" {
			t.Errorf("the write became an Operation: %s", got)
		}
	})
	w := rulesWorld(t, plannerWorld(t, ReserveAnswer))
	w.setRules(1, mayRead)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.converse().send(askDinner)
	w.eventually("the run to stop", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/%' AND state = 'SUCCEEDED'`) == 1
	})
	if input := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key = 'm1'`); strings.Contains(input, `"id":"`+capabilities.RestaurantReserve) {
		t.Errorf("the write was offered to the planner:\n%s", input)
	}
	if _, calls := w.rest.Counts(); calls != 0 {
		t.Errorf("the provider was called %d times, want never", calls)
	}
}

// CR2: the right is taken away after the plan was admitted. The step is refused when it is to be sent, the person is told, the provider
// counts no call, and the Operation names the rule that refused.
func TestCR2_AWriteRefusedAfterThePlanIsNotSentAndTold(t *testing.T) {
	w := rulesWorld(t, plannerWorld(t, ReserveAnswer))
	w.setRules(1, mayAll)
	w.start(w.engine("engine-1", w.afterPlan(func() { w.setRules(2, mayAll, noWrite) })))
	w.converse().send(askDinner)
	w.toldStop("not_allowed")
	if got := w.ruled(capabilities.RestaurantReserve); got != "FAILED/NOT_ALLOWED/no-write/2" {
		t.Errorf("the step is %s", got)
	}
	if _, calls := w.rest.Counts(); calls != 0 {
		t.Errorf("the provider was called %d times, want never", calls)
	}
}

// CR3: with the right the same plan runs, and the Operation records the rule that admitted it. An account without rules is judged by the
// default, which has a name too.
func TestCR3_AWriteThatIsAllowedRecordsItsRule(t *testing.T) {
	for name, c := range map[string]struct {
		rules []capabilityrules.Rule
		want  string
	}{
		"a rule for the person": {[]capabilityrules.Rule{mayRead, {ID: "alice-table", Principal: alice.ID, Capability: capabilities.RestaurantReserve}}, "SUCCEEDED//alice-table/1"},
		"no rules":              {nil, "SUCCEEDED//" + capabilityrules.RuleDefaultCompiled + "/0"},
	} {
		t.Run(name, func(t *testing.T) {
			w := rulesWorld(t, plannerWorld(t, ReserveAnswer))
			if c.rules != nil {
				w.setRules(1, c.rules...)
			}
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.requireAchieved(w.ask(askDinner, "Done:"))
			if got := w.ruled(capabilities.RestaurantReserve); got != c.want {
				t.Errorf("the step is %s, want %s", got, c.want)
			}
		})
	}
}

// CR4: two people of one account ask for the same thing, and each gets their own answer.
func TestCR4_TwoPeopleOfOneAccountGetTheirOwnAnswer(t *testing.T) {
	w := rulesWorld(t, plannerWorld(t, ReserveAnswer))
	w.setRules(1, mayRead, capabilityrules.Rule{ID: "alice-writes", Principal: alice.ID, Class: taskplanner.KindAction})
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.requireAchieved(w.ask(askDinner, "Done:"))

	conv, err := telephoneScenarioClient(t, w, bob, "text").Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, askDinner); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run of the second person to stop", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/%' AND state = 'SUCCEEDED'`) == 1
	})
	if _, calls := w.rest.Counts(); calls != 1 {
		t.Errorf("the provider was called %d times, want once, for the person who may", calls)
	}
}

// CR5: the rules cannot be read when the step is to be sent. Nothing is sent. When they can be read again soon the step runs; when they
// stay unreadable the step is refused and the person is told, instead of the run waiting without an end (robotelos/robotelos#411).
func TestCR5_RulesThatCannotBeReadAreNoPermission(t *testing.T) {
	// unreadable takes the right to read the rules from the engine and waits until the step was held back by it.
	unreadable := func(t *testing.T) *world {
		t.Helper()
		w := rulesWorld(t, plannerWorld(t, ReserveAnswer))
		w.setRules(1, mayAll)
		w.start(w.engine("engine-1", w.afterPlan(func() { w.exec(`REVOKE SELECT ON robotelos_capability_rules FROM robotelos_engine`) })))
		return w
	}
	t.Run("for a moment", func(t *testing.T) {
		w := unreadable(t)
		c := w.converse()
		c.send(askDinner)
		w.eventually("the step to wait", func() bool { return w.ruled(capabilities.RestaurantReserve) == "AUTHORIZED///0" })
		time.Sleep(300 * time.Millisecond) // the engine asks again meanwhile
		if _, calls := w.rest.Counts(); calls != 0 {
			t.Fatalf("the provider was called %d times without an answer of the policy", calls)
		}
		w.exec(`GRANT SELECT ON robotelos_capability_rules TO robotelos_engine`)
		c.hear("Done:")
		if got := w.ruled(capabilities.RestaurantReserve); got != "SUCCEEDED//everyone/1" {
			t.Errorf("the step is %s", got)
		}
	})
	t.Run("for good", func(t *testing.T) {
		w := unreadable(t)
		w.converse().send(askDinner)
		w.eventually("the step to wait", func() bool { return w.ruled(capabilities.RestaurantReserve) == "AUTHORIZED///0" })
		w.exec(`UPDATE robotelos_engine_operations SET updated_at = updated_at - interval '2 minutes' WHERE capability = $1`, capabilities.RestaurantReserve)
		w.toldStop("internal")
		if got := w.ruled(capabilities.RestaurantReserve); got != "FAILED/POLICY_UNREADABLE//0" {
			t.Errorf("the step is %s", got)
		}
		if _, calls := w.rest.Counts(); calls != 0 {
			t.Errorf("the provider was called %d times, want never", calls)
		}
	})
}

// lostOnce loses the answer of every call and has no evidence of any; after the first call it runs then.
type lostOnce struct {
	calls atomic.Int64
	then  func()
}

func (l *lostOnce) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	if l.calls.Add(1) == 1 {
		l.then()
	}
	return nil, errors.New("the connection was lost")
}

func (l *lostOnce) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// CR6: a write was sent and its answer was lost, and then the right is taken away. It is not sent a second time, and it is not told as
// something that was not done: nobody knows.
func TestCR6_AWriteWithAnOpenOutcomeIsNotSentAgainWithoutTheRight(t *testing.T) {
	w := rulesWorld(t, plannerWorld(t, ReserveAnswer))
	w.setRules(1, mayAll)
	provider := &lostOnce{then: func() { w.setRules(2, mayAll, noWrite) }}
	w.providers = map[string]engine.Provider{capabilities.RestaurantReserve: provider}
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.converse().send(askDinner)
	w.toldStop("uncertain")
	if got := w.ruled(capabilities.RestaurantReserve); !strings.HasPrefix(got, "UNKNOWN//everyone/1") {
		t.Errorf("the step is %s: it is open, and the rule of its last send stays", got)
	}
	if n := provider.calls.Load(); n != 1 {
		t.Errorf("the provider was called %d times, want once", n)
	}
}

// refusesTheResend is a policy that refuses from the second question on that is asked after the first call.
type refusesTheResend struct {
	taskplanner.Policy
	provider *lostOnce
	after    atomic.Int64
}

func (r *refusesTheResend) Authorize(ctx context.Context, q taskplanner.Question) (taskplanner.Ruling, error) {
	if q.Capability == capabilities.RestaurantReserve && r.provider.calls.Load() > 0 && r.after.Add(1) > 1 {
		return taskplanner.Ruling{Rule: "gone", Version: 2}, taskplanner.ErrNotAuthorized
	}
	return r.Policy.Authorize(ctx, q)
}

// CR6: the same when the right goes between the decision to send the write again and the send.
func TestCR6_AResendRefusedAtTheLastMomentStaysOpen(t *testing.T) {
	w := rulesWorld(t, plannerWorld(t, ReserveAnswer))
	provider := &lostOnce{then: func() {}}
	policy := &refusesTheResend{Policy: w.policy.rules, provider: provider}
	w.policy.rules = policy
	w.providers = map[string]engine.Provider{capabilities.RestaurantReserve: provider}
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.converse().send(askDinner)
	w.toldStop("uncertain")
	if got := w.ruled(capabilities.RestaurantReserve); got != "UNKNOWN//"+capabilityrules.RuleDefaultCompiled+"/0" {
		t.Errorf("the step is %s: it is open, and the rule of its last send stays", got)
	}
	if n, asked := provider.calls.Load(), policy.after.Load(); n != 1 || asked < 3 {
		t.Errorf("%d calls and %d questions after the first, want one call and the resend asked about", n, asked)
	}
}

// CR7: what a tool of a server carries out needs a rule that names the server and the tool. Without rules, and with a rule for the
// capability alone, it is not offered; with the rule of the one server the same plan runs over either server and records it.
func TestCR7_AToolOfAServerNeedsARuleThatNamesIt(t *testing.T) {
	for _, s := range carriedServers() {
		named := capabilityrules.Rule{ID: "busy-" + s.name, Capability: capabilities.CalendarBusy, Server: mcpServerID, Tool: s.tool}
		for name, c := range map[string]struct {
			rules []capabilityrules.Rule
			want  string
			calls int
		}{
			"no rules":            {nil, "", 0},
			"the capability only": {[]capabilityrules.Rule{mayAll, {ID: "busy", Capability: capabilities.CalendarBusy}}, "", 0},
			"another tool":        {[]capabilityrules.Rule{mayAll, {ID: "other", Server: mcpServerID, Tool: s.tool + "_other"}}, "", 0},
			"the tool":            {[]capabilityrules.Rule{mayAll, named}, "SUCCEEDED//" + named.ID + "/1", 1},
		} {
			t.Run(s.name+"/"+name, func(t *testing.T) {
				w, counts := carriedWorld(t, s, s.answer)
				rulesWorld(t, w)
				w.agents = carriedAgent(s.pin())
				if c.rules != nil {
					w.setRules(1, c.rules...)
				}
				w.start(w.engine("engine-1", engine.Hooks{}))
				w.converse().send(appointmentCases()[1].ask)
				if c.calls == 0 {
					w.eventually("the run to stop", func() bool {
						return w.count(`SELECT count(*) FROM robotelos_engine_runs`) == 1 && w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status IN ('PENDING', 'RUNNING')`) == 0
					})
				} else {
					w.eventually("the question about the appointment", func() bool {
						return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) == 1
					})
				}
				if got := w.ruled(capabilities.CalendarBusy); got != c.want {
					t.Errorf("calendar.busy is %q, want %q", got, c.want)
				}
				if n := counts.Calls(s.tool); n != c.calls {
					t.Errorf("the tool was called %d times, want %d", n, c.calls)
				}
			})
		}
	}
}

// silentOnce is a policy that gives no answer to the n-th question about one capability, counted from 1.
type silentOnce struct {
	taskplanner.Policy
	capability string
	n          int64
	asked      atomic.Int64
}

func (s *silentOnce) Authorize(ctx context.Context, q taskplanner.Question) (taskplanner.Ruling, error) {
	if q.Capability == s.capability && s.asked.Add(1) == s.n {
		return taskplanner.Ruling{}, errors.New("the rules cannot be read")
	}
	return s.Policy.Authorize(ctx, q)
}

// CR8: a single question that gets no answer refuses nothing, wherever it is asked: the pass is tried again and the work goes on as if
// nothing had been. Each question about the capability is left unanswered once, in a world of its own.
func TestCR8_OneUnansweredQuestionRefusesNothing(t *testing.T) {
	for _, c := range []struct {
		name, capability string
		run              func(t *testing.T, silent *silentOnce)
	}{
		{"a first plan", capabilities.RestaurantReserve, func(t *testing.T, silent *silentOnce) {
			t.Helper()
			w := rulesWorld(t, plannerWorld(t, ReserveAnswer))
			silent.Policy, w.policy.rules = w.policy.rules, silent
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.requireAchieved(w.ask(askDinner, "Done:"))
		}},
		{"a changed plan", "route.walk", func(t *testing.T, silent *silentOnce) {
			t.Helper()
			w, walk, _ := replanWorld(t, TableThenTaxi, LaterTableOnFoot)
			silent.Policy, w.policy.rules = capabilityrules.New(pgtest.OpenDB(t, w.sch.Engine, 2)), silent
			tableGone(t, w, engine.Hooks{})
			w.eventually("the run to complete", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
			})
			if n := walk.calls.Load(); n != 1 {
				t.Errorf("the way on foot was asked for %d times, want once", n)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			for n := int64(1); ; n++ {
				silent := &silentOnce{capability: c.capability, n: n}
				c.run(t, silent)
				if t.Failed() {
					t.Fatalf("question %d about %s got no answer", n, c.capability)
				}
				if silent.asked.Load() < n {
					if n < 4 {
						t.Errorf("only %d questions were asked: offered, admitted and sent are three", n-1)
					}
					return
				}
			}
		})
	}
}

// CR9: a table is only requested, and the person may not read how it stands. That is no refusal of the restaurant: the run stops as not
// allowed, and the request is told as open.
func TestCR9_ARefusedReadingOfARequestIsNotARefusalOfTheProvider(t *testing.T) {
	w, _, _ := replanWorld(t, TableThenTaxi)
	w.catalog = laterCatalog(t, 3600)
	restaurant, status := &taking{}, &reading{}
	status.status.Store("requested")
	w.providers["restaurant.reserve"], w.providers["restaurant.status"] = restaurant, status
	rulesWorld(t, w)
	w.setRules(1, mayAll, capabilityrules.Rule{ID: "no-status", Deny: true, Capability: "restaurant.status"})
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "On it")
	w.toldStop("not_allowed")
	if uncertain, _ := w.stopData()["uncertain"].([]any); len(uncertain) != 1 {
		t.Errorf("the request may still be confirmed: %v", uncertain)
	}
	if n := status.calls.Load(); n != 0 {
		t.Errorf("the restaurant was asked %d times how the request stands", n)
	}
}

// CR10: a policy whose version has no rule admits nothing. It is not the same as an account without a policy.
func TestCR10_APolicyWithoutARuleAdmitsNothing(t *testing.T) {
	w := rulesWorld(t, plannerWorld(t, ReserveAnswer))
	w.setRules(1)
	ruling, err := w.policy.rules.Authorize(w.ctx, taskplanner.Question{Account: alice.Account, Principal: alice.ID, Capability: capabilities.RestaurantReserve, Class: taskplanner.KindAction})
	if !errors.Is(err, taskplanner.ErrNotAuthorized) || ruling != (taskplanner.Ruling{Rule: capabilityrules.RuleNoMatch, Version: 1}) {
		t.Errorf("Authorize = %+v, %v", ruling, err)
	}
}
