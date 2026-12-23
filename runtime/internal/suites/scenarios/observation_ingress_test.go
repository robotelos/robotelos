//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/observeingress"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Signed observation ingress (ADR 0052 decision 3, robotelos/robotelos#834, plan 3.25). A source signs each delivery with its secret
// for one account; the ingress checks it, refuses an old or a future timestamp, and puts the event in the engine's inbox for the
// account the secret belongs to, on the application role. The engine takes it from there and wakes the runs that watch the key. A
// forged, tampered, replayed, expired or cross-account delivery wakes nothing. Two unrelated sources: a shop and a permit office.

const (
	shopSecret   = "shop-secret-for-alice-0123456789abcdef"
	permitSecret = "permit-secret-for-alice-0123456789abcdef"
	otherSecret  = "shop-secret-for-another-account-0123456789"
)

// staticKeys are the secrets of the sources per account, and the keys each may report.
type staticKeys map[[2]string]observeingress.Grant

func (k staticKeys) Grant(source, account string) (observeingress.Grant, error) {
	return k[[2]string{source, account}], nil
}

// ingress serves the signed door as the gateway does: engine.Receive on the application role.
func (w *world) ingress() *httptest.Server {
	w.t.Helper()
	app := pgtest.OpenDB(w.t, w.sch.App, 4)
	keys := staticKeys{
		{"shop", alice.Account}:        {Secrets: [][]byte{[]byte(shopSecret)}, Prefixes: []string{"price/"}},
		{"permits", alice.Account}:     {Secrets: [][]byte{[]byte(permitSecret)}, Prefixes: []string{"permit/"}},
		{"shop", "acct_other_account"}: {Secrets: [][]byte{[]byte(otherSecret)}, Prefixes: []string{"price/"}},
	}
	srv := httptest.NewServer(observeingress.Handler(keys, func(ctx context.Context, d engine.Delivery) (bool, error) {
		return engine.Receive(ctx, app, d)
	}, nil, nil))
	w.t.Cleanup(srv.Close)
	return srv
}

// deliver posts a delivery signed with secret and answers the status code.
func deliver(t *testing.T, srv *httptest.Server, source, account, delivery, secret string, at time.Time, body string) int {
	t.Helper()
	stamp := strconv.FormatInt(at.Unix(), 10)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+observeingress.Path+source+"/"+account, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(observeingress.HeaderTimestamp, stamp)
	req.Header.Set(observeingress.HeaderDelivery, delivery)
	req.Header.Set(observeingress.HeaderSignature, observeingress.Sign([]byte(secret), stamp, source, account, delivery, []byte(body)))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestI1_ASignedDeliveryWakesTheWatchOnceAndNothingElseDoes(t *testing.T) {
	for _, c := range []struct {
		name, source, secret, key string
		world                     func(t *testing.T) (*world, *Source, string)
	}{
		{"shop", "shop", shopSecret, "price/camera", func(t *testing.T) (*world, *Source, string) {
			t.Helper()
			shop := &Source{Answers: prices(900, 900, 780)}
			return watchWorld(t, keyedPrice(), shop), shop, "Tell me when the camera costs less than 800"
		}},
		{"permit office", "permits", permitSecret, "permit/42", func(t *testing.T) (*world, *Source, string) {
			t.Helper()
			office := &Source{Answers: []string{`{"status":"pending"}`, `{"status":"pending"}`, `{"status":"granted"}`}}
			plan := slowly(itemWatch("the permit", `"field":"status","op":"eq","value":"granted","keys":["permit/42"],"gapSeconds":2`, inSeconds(120)), 30)
			w := newWorld(t, plan)
			w.catalog = watchCatalog(t)
			w.providers = itemProviders(w, office)
			w.interp.On("Tell me when the permit is granted", InterpretWork)
			return w, office, "Tell me when the permit is granted"
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, src, ask := c.world(t)
			w.start(w.engine("engine-1", engine.Hooks{}))
			conv, err := w.client.Start(w.ctx, "concierge", "Watch")
			if err != nil {
				t.Fatal(err)
			}
			if err := conv.Send(w.ctx, ask); err != nil {
				t.Fatal(err)
			}
			w.eventually("the first reading", func() bool { return src.Reads() >= 1 })
			srv := w.ingress()
			now := time.Now()
			body := func(v int) string { return fmt.Sprintf(`{"key":%q,"version":%d,"value":{"changed":true}}`, c.key, v) }
			nothing := func(what string) {
				t.Helper()
				time.Sleep(1500 * time.Millisecond) // a wake would show as a reading now: the watch reads every 30 s
				if src.Reads() != 1 {
					t.Fatalf("%s: %d readings, want still 1", what, src.Reads())
				}
			}

			// What must wake nothing: each is refused at the door, and nothing reaches the inbox.
			for _, bad := range []struct {
				what, account, secret string
				at                    time.Time
				code                  int
			}{
				{"a forged signature", alice.Account, "not-the-secret-of-this-source-at-all", now, http.StatusUnauthorized},
				{"the secret of another account", alice.Account, otherSecret, now, http.StatusUnauthorized},
				{"an expired timestamp", alice.Account, c.secret, now.Add(-observeingress.Window - time.Minute), http.StatusUnauthorized},
				{"a timestamp in the future", alice.Account, c.secret, now.Add(observeingress.Window + time.Minute), http.StatusUnauthorized},
				{"a pair nobody named", "acct_nobody", c.secret, now, http.StatusUnauthorized},
			} {
				if code := deliver(t, srv, c.source, bad.account, "d-bad", bad.secret, bad.at, body(1)); code != bad.code {
					t.Errorf("%s: %d, want %d", bad.what, code, bad.code)
				}
			}
			if c.source == "shop" { // the other account's own, valid secret: it reaches that account's inbox and wakes nothing of alice
				if code := deliver(t, srv, "shop", "acct_other_account", "d-other", otherSecret, now, body(1)); code != http.StatusAccepted {
					t.Errorf("a valid delivery of another account: %d", code)
				}
			}
			// A body changed after it was signed.
			stamp := strconv.FormatInt(now.Unix(), 10)
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+observeingress.Path+c.source+"/"+alice.Account, bytes.NewBufferString(body(99)))
			req.Header.Set(observeingress.HeaderTimestamp, stamp)
			req.Header.Set(observeingress.HeaderDelivery, "d-tampered")
			req.Header.Set(observeingress.HeaderSignature, observeingress.Sign([]byte(c.secret), stamp, c.source, alice.Account, "d-tampered", []byte(body(1))))
			if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusUnauthorized {
				t.Errorf("a tampered body: %v %v", res, err)
			} else {
				_ = res.Body.Close()
			}
			if n := w.count(`SELECT count(*) FROM robotelos_observation_inbox WHERE account_id = $1`, alice.Account); n != 0 {
				t.Fatalf("%d refused deliveries reached the inbox", n)
			}
			nothing("refused deliveries")

			// The signed delivery wakes the watch once; the same delivery again is a duplicate and stored once.
			if code := deliver(t, srv, c.source, alice.Account, "d-1", c.secret, now, body(1)); code != http.StatusAccepted {
				t.Fatalf("the signed delivery: %d, want 202", code)
			}
			w.eventually("the woken reading", func() bool { return src.Reads() == 2 })
			if code := deliver(t, srv, c.source, alice.Account, "d-1", c.secret, now, body(1)); code != http.StatusOK {
				t.Errorf("the replayed delivery: %d, want 200 (duplicate)", code)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_observation_inbox WHERE account_id = $1 AND source = $2`, alice.Account, c.source); n != 1 {
				t.Errorf("%d rows for one delivery, want 1", n)
			}
			time.Sleep(3 * time.Second) // longer than the gap of the watch: a second wake would read now
			if src.Reads() != 2 {
				t.Fatalf("%d readings after the replay, want 2", src.Reads())
			}
			if n := w.count(`SELECT count(*) FROM robotelos_observations WHERE account_id = $1 AND key = $2 AND source = $3`, alice.Account, c.key, c.source); n != 1 {
				t.Errorf("the event is not recorded for alice from %s", c.source)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_observation_inbox WHERE taken_at IS NULL`); n != 0 {
				t.Errorf("%d deliveries were not taken by the engine", n)
			}
			// A new delivery with a newer version wakes it again, and the goal is reached.
			if code := deliver(t, srv, c.source, alice.Account, "d-2", c.secret, time.Now(), body(2)); code != http.StatusAccepted {
				t.Fatalf("the second delivery: %d", code)
			}
			w.eventually("the goal to be achieved", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
			})
		})
	}
}

// I2: the application role puts a delivery only into the inbox of the account it is bound to, and cannot read the inbox or write an
// observation; the engine forgets a taken delivery after the retention, and keeps one that waits.
func TestI2_TheInboxIsBoundToTheAccountAndForgetsOldDeliveries(t *testing.T) {
	w := newWorld(t)
	app := pgtest.OpenDB(t, w.sch.App, 2)
	tx, err := app.BeginTx(w.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(w.ctx, `SELECT set_config('robotelos.account_id', $1, true)`, alice.Account); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(w.ctx, `INSERT INTO robotelos_observation_inbox (account_id, source, delivery_id, key, version) VALUES ('acct_other', 's', 'd', 'k', 1)`); err == nil {
		t.Error("the application role wrote a delivery of another account")
	}
	_ = tx.Rollback()
	if _, err := app.ExecContext(w.ctx, `SELECT count(*) FROM robotelos_observation_inbox`); err == nil {
		t.Error("the application role read the inbox")
	}
	if stored, err := engine.Receive(w.ctx, app, engine.Delivery{AccountID: alice.Account, Key: "k", Version: 1, Source: "s", ID: "old"}); err != nil || !stored {
		t.Fatalf("receive: %v %v", stored, err)
	}
	if stored, err := engine.Receive(w.ctx, app, engine.Delivery{AccountID: alice.Account, Key: "k", Version: 2, Source: "s", ID: "waiting"}); err != nil || !stored {
		t.Fatalf("receive: %v %v", stored, err)
	}
	if _, err := engine.Receive(w.ctx, app, engine.Delivery{AccountID: alice.Account, Key: "k", Version: 1, Source: "", ID: "x"}); err == nil {
		t.Error("a delivery without a source was stored")
	}
	w.exec(`UPDATE robotelos_observation_inbox SET received_at = now() - interval '25 hours', taken_at = now() - interval '25 hours' WHERE delivery_id = 'old'`)
	e := w.engine("engine-1", engine.Hooks{})
	if took, err := e.TakeObservations(w.ctx); err != nil || !took {
		t.Fatalf("the pass: %v %v", took, err)
	}
	if took, err := e.TakeObservations(w.ctx); err != nil || took {
		t.Errorf("a second pass took a delivery again: %v %v", took, err)
	}
	if got := w.str(`SELECT string_agg(delivery_id || ':' || (taken_at IS NOT NULL)::text, ',' ORDER BY delivery_id) FROM robotelos_observation_inbox`); got != "waiting:true" {
		t.Errorf("the inbox holds %q, want only the waiting delivery, now taken", got)
	}
}
