//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"fmt"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/modelstest"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The engine role runs the notifier when channels are configured (robotelos/robotelos#595): a notification that is due is delivered
// through the simulated channel of its destination, one whose channel the role does not serve is refused, and the notifier stops with
// the role. What is planned, gated, read and asked is the notifier's own business, played end to end in internal/suites/scenarios.
func TestTheEngineRoleDeliversDueNotificationsThroughItsChannels(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sd.Admin, 2)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := admin.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO robotelos_notification_destinations (destination_id, account_id, principal_id, channel, address, opted_in_at)
	      VALUES ('dst_push', 'acct_n', 'par_ann', 'push', 'device-ann-1', now()), ('dst_sms', 'acct_n', 'par_ann', 'sms', '+4915100000001', now())`)
	exec(`INSERT INTO robotelos_notifications (notification_id, account_id, conversation_id, event_id, destination_id)
	      VALUES ('ntf_push', 'acct_n', 'conv_n', 'evt_invoice', 'dst_push'), ('ntf_sms', 'acct_n', 'conv_n', 'evt_parcel', 'dst_sms')`)

	m := engineEnv()
	m["ROBOTELOS_ENGINE_DATABASE_URL"], m["ROBOTELOS_ENGINE_APP_DATABASE_URL"] = sd.Engine, sd.App
	m["ROBOTELOS_ENGINE_ENVIRONMENT"] = "dev"
	m["ROBOTELOS_ENGINE_NOTIFY_CHANNELS"] = "push=simulated, whatsapp=simulated"
	m["ROBOTELOS_ENGINE_NOTIFY_INTERVAL"] = "50ms"
	stop := start(t, m)
	defer func() { _ = stop() }()

	state := func(id string) (s, reason, receipt string) {
		t.Helper()
		if err := admin.QueryRowContext(t.Context(), `SELECT state, COALESCE(reason, ''), COALESCE(receipt, '') FROM robotelos_notifications WHERE notification_id = $1`, id).
			Scan(&s, &reason, &receipt); err != nil {
			t.Fatal(err)
		}
		return
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		p, _, _ := state("ntf_push")
		s, _, _ := state("ntf_sms")
		if p != "PENDING" && s != "PENDING" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("notifications still pending: push %s, sms %s", p, s)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if s, reason, receipt := state("ntf_push"); s != "SENT" || receipt != "sim_ntf_push" {
		t.Errorf("push: %s %s %q, want SENT through the simulated channel", s, reason, receipt)
	}
	if s, reason, _ := state("ntf_sms"); s != "REFUSED" || reason != "no_channel" {
		t.Errorf("sms: %s %s, want REFUSED no_channel", s, reason)
	}
	if err := stop(); err != nil {
		t.Fatalf("a clean stop returned %v", err)
	}
	// Stopped with the role: a notification due now stays as it is.
	exec(`INSERT INTO robotelos_notifications (notification_id, account_id, conversation_id, event_id, destination_id)
	      VALUES ('ntf_late', 'acct_n', 'conv_n', 'evt_late', 'dst_push')`)
	time.Sleep(300 * time.Millisecond)
	if s, _, _ := state("ntf_late"); s != "PENDING" {
		t.Errorf("after the stop: %s, want PENDING", s)
	}
}

// The whole path in the production processes (robotelos/robotelos#595): a person asks for a reminder and leaves before the agent is done.
// The report of the run is planned for them by the engine role, and delivered once through the simulated channel of their destination.
// Only the model is a script; it plans once the person has gone.
func TestAPersonWhoLeftIsNotifiedOfTheResultOnce(t *testing.T) {
	gone := make(chan struct{})
	url, _ := modelstest.Server(t, modelstest.Script{
		Interpreter: func(string) string {
			return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"remind to water the plants"}]}`
		},
		Planner: func(user string) string {
			select {
			case <-gone:
			case <-time.After(30 * time.Second):
			}
			m := tomorrow.FindStringSubmatch(user)
			if m == nil {
				return `{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"no calendar in the context"}`
			}
			return fmt.Sprintf(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind the user to water the plants tomorrow at 08:00"},"steps":[{"key":"remind","capability":"reminder.create","input":{"text":"Water the plants","at":"%sT08:00:00"},"provenance":{"at":{"source":"user","confidence":1,"quote":"tomorrow at 8"}}}]}`, m[1])
		},
	})
	st := newStackWith(t, map[string]string{
		"ROBOTELOS_MODELS_OLLAMA_URL": url, "ROBOTELOS_MODELS_INTERPRETER": "fake", "ROBOTELOS_MODELS_NARRATOR": "fake", "ROBOTELOS_MODELS_PLANNER": "fake",
		"ROBOTELOS_ENGINE_ENVIRONMENT": "dev", "ROBOTELOS_ENGINE_NOTIFY_CHANNELS": "push=simulated", "ROBOTELOS_ENGINE_NOTIFY_INTERVAL": "50ms",
	})
	defer func() { _ = st.stop() }()
	if _, err := st.admin.ExecContext(t.Context(), `INSERT INTO robotelos_notification_destinations (destination_id, account_id, principal_id, channel, address, opted_in_at)
	      VALUES ('dst_phone', 'acct_dp', 'par_dp', 'push', 'device-dp-1', now())`); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	c, err := dial.Client(ctx, dial.Options{Transport: dial.WebSocket, URL: "ws://" + st.addr + "/v1/ws", Token: token})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		t.Fatal(err)
	}
	created, err := c.CreateConversation(ctx, protocol.NewID("cmd"), "concierge", "Plants")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	if _, err := c.Subscribe(ctx, created.ConversationID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendText(ctx, created.ConversationID, protocol.NewID("cmd"), "Remind me tomorrow at 8 to water the plants"); err != nil {
		t.Fatal(err)
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := st.admin.QueryRowContext(t.Context(), q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	eventually := func(what string, cond func() bool) {
		t.Helper()
		for deadline := time.Now().Add(40 * time.Second); !cond(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	eventually("the run to start", func() bool { return count(`SELECT count(*) FROM robotelos_engine_runs`) == 1 })
	_ = c.Close()
	eventually("the person to have left", func() bool {
		return count(`SELECT count(*) FROM robotelos_presence WHERE conversation_id = $1 AND lease_until > now()`, created.ConversationID) == 0
	})
	close(gone)

	eventually("the run to complete", func() bool {
		return count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	eventually("the result to be notified", func() bool {
		return count(`SELECT count(*) FROM robotelos_notifications WHERE destination_id = 'dst_phone' AND state = 'SENT'`) >= 1
	})
	time.Sleep(300 * time.Millisecond) // more ticks: nothing is sent twice
	if n := count(`SELECT count(*) FROM robotelos_notifications WHERE destination_id = 'dst_phone' AND state = 'SENT'`); n != 1 {
		var states string
		_ = st.admin.QueryRowContext(t.Context(), `SELECT string_agg(state || ':' || COALESCE(reason, ''), ',') FROM robotelos_notifications`).Scan(&states)
		t.Errorf("%d notifications sent (%s), want the result once", n, states)
	}
	if n := count(`SELECT count(*) FROM robotelos_notifications WHERE receipt LIKE 'sim_%'`); n != 1 {
		t.Errorf("%d receipts of the simulated channel, want 1", n)
	}
}
