// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package observeingress_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/observeingress"
)

var (
	clock  = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	secret = []byte("a-secret-of-the-shop-for-acct-1-0123456789")
	newer  = []byte("the-new-secret-of-the-shop-for-acct-1-98765")
)

type keys map[[2]string][][]byte

func (k keys) Grant(source, account string) (observeingress.Grant, error) {
	return observeingress.Grant{Secrets: k[[2]string{source, account}], Prefixes: []string{"price/"}}, nil
}

type brokenKeys struct{}

func (brokenKeys) Grant(string, string) (observeingress.Grant, error) {
	return observeingress.Grant{}, errors.New("the file is gone")
}

type inbox struct {
	got    []engine.Delivery
	stored bool
	err    error
}

func (i *inbox) receive(_ context.Context, d engine.Delivery) (bool, error) {
	i.got = append(i.got, d)
	return i.stored, i.err
}

type delivery struct {
	source, account, id, body string
	at                        time.Time
	sign                      func(stamp string) string // nil signs with secret
	headers                   map[string]string         // overrides
}

func post(t *testing.T, k observeingress.Keys, in *inbox, d delivery) *httptest.ResponseRecorder {
	t.Helper()
	if d.source == "" {
		d.source = "shop"
	}
	if d.account == "" {
		d.account = "acct_1"
	}
	if d.id == "" {
		d.id = "d-1"
	}
	if d.body == "" {
		d.body = `{"key":"price/camera","version":3,"value":{"price":780}}`
	}
	if d.at.IsZero() {
		d.at = clock
	}
	stamp := strconv.FormatInt(d.at.Unix(), 10)
	sig := observeingress.Sign(secret, stamp, d.source, d.account, d.id, []byte(d.body))
	if d.sign != nil {
		sig = d.sign(stamp)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, observeingress.Path+d.source+"/"+d.account, bytes.NewBufferString(d.body))
	req.Header.Set(observeingress.HeaderTimestamp, stamp)
	req.Header.Set(observeingress.HeaderDelivery, d.id)
	req.Header.Set(observeingress.HeaderSignature, sig)
	for h, v := range d.headers {
		req.Header.Set(h, v)
	}
	rec := httptest.NewRecorder()
	observeingress.Handler(k, in.receive, func() time.Time { return clock }, nil).ServeHTTP(rec, req)
	return rec
}

func shopKeys() keys { return keys{{"shop", "acct_1"}: {secret}} }

func TestASignedDeliveryIsStoredForTheAccountOfItsSecret(t *testing.T) {
	in := &inbox{stored: true}
	rec := post(t, shopKeys(), in, delivery{})
	if rec.Code != http.StatusAccepted || len(in.got) != 1 {
		t.Fatalf("%d %s, %d stored", rec.Code, rec.Body, len(in.got))
	}
	d := in.got[0]
	if d.AccountID != "acct_1" || d.Source != "shop" || d.ID != "d-1" || d.Key != "price/camera" || d.Version != 3 || string(d.Value) != `{"price":780}` {
		t.Errorf("stored %+v", d)
	}
	in.stored = false
	if rec := post(t, shopKeys(), in, delivery{}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "duplicate") {
		t.Errorf("a replay: %d %s", rec.Code, rec.Body)
	}
}

func TestADeliveryThatIsNotProvenIsRefusedAndNotStored(t *testing.T) {
	other := []byte("the-secret-of-the-shop-for-acct-2-0123456789")
	k := keys{{"shop", "acct_1"}: {secret}, {"shop", "acct_2"}: {other}}
	for _, c := range []struct {
		name string
		d    delivery
		code int
	}{
		{"a wrong secret", delivery{sign: func(s string) string {
			return observeingress.Sign([]byte("wrong-secret-wrong-secret-wrong-secret"), s, "shop", "acct_1", "d-1", []byte(`{"key":"price/camera","version":3,"value":{"price":780}}`))
		}}, http.StatusUnauthorized},
		{"another account's path with this account's secret", delivery{account: "acct_2"}, http.StatusUnauthorized},
		{"this account's path with another account's secret", delivery{sign: func(s string) string {
			return observeingress.Sign(other, s, "shop", "acct_1", "d-1", []byte(`{"key":"price/camera","version":3,"value":{"price":780}}`))
		}}, http.StatusUnauthorized},
		{"a signature of another delivery id", delivery{sign: func(s string) string {
			return observeingress.Sign(secret, s, "shop", "acct_1", "d-2", []byte(`{"key":"price/camera","version":3,"value":{"price":780}}`))
		}}, http.StatusUnauthorized},
		{"a signature of another source", delivery{source: "permits"}, http.StatusUnauthorized},
		{"a changed body", delivery{sign: func(s string) string {
			return observeingress.Sign(secret, s, "shop", "acct_1", "d-1", []byte(`{"key":"price/camera","version":3,"value":{"price":1}}`))
		}}, http.StatusUnauthorized},
		{"a changed timestamp", delivery{headers: map[string]string{observeingress.HeaderTimestamp: strconv.FormatInt(clock.Unix()+1, 10)}}, http.StatusUnauthorized},
		{"no signature", delivery{sign: func(string) string { return "" }}, http.StatusUnauthorized},
		{"a signature that is not hex", delivery{sign: func(string) string { return "v1=zz" }}, http.StatusUnauthorized},
		{"an unknown scheme", delivery{sign: func(s string) string {
			return strings.Replace(observeingress.Sign(secret, s, "shop", "acct_1", "d-1", []byte(`{"key":"price/camera","version":3,"value":{"price":780}}`)), "v1=", "v0=", 1)
		}}, http.StatusUnauthorized},
		{"too old", delivery{at: clock.Add(-observeingress.Window - time.Second)}, http.StatusUnauthorized},
		{"too far ahead", delivery{at: clock.Add(observeingress.Window + time.Second)}, http.StatusUnauthorized},
		{"no delivery id", delivery{headers: map[string]string{observeingress.HeaderDelivery: ""}}, http.StatusBadRequest},
		{"no timestamp", delivery{headers: map[string]string{observeingress.HeaderTimestamp: "soon"}}, http.StatusBadRequest},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := &inbox{stored: true}
			if rec := post(t, k, in, c.d); rec.Code != c.code || len(in.got) != 0 {
				t.Errorf("%d %s and %d stored, want %d and none", rec.Code, rec.Body, len(in.got), c.code)
			}
		})
	}
}

func TestTheEdgesOfTheWindowAreAccepted(t *testing.T) {
	for _, at := range []time.Time{clock.Add(-observeingress.Window), clock.Add(observeingress.Window)} {
		if rec := post(t, shopKeys(), &inbox{stored: true}, delivery{at: at}); rec.Code != http.StatusAccepted {
			t.Errorf("%v: %d", at.Sub(clock), rec.Code)
		}
	}
}

func TestWhileASecretRotatesEitherSignatureIsAccepted(t *testing.T) {
	k := keys{{"shop", "acct_1"}: {secret, newer}}
	body := `{"key":"price/camera","version":3,"value":{"price":780}}`
	for _, sign := range []func(string) string{
		func(s string) string { return observeingress.Sign(newer, s, "shop", "acct_1", "d-1", []byte(body)) },
		func(s string) string {
			return "v1=00ff, " + observeingress.Sign(newer, s, "shop", "acct_1", "d-1", []byte(body))
		},
	} {
		if rec := post(t, k, &inbox{stored: true}, delivery{sign: sign}); rec.Code != http.StatusAccepted {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	}
}

func TestABodyThatBreaksTheContractIsRefused(t *testing.T) {
	for _, body := range []string{`not json`, `{"key":"k"}`, `{"key":"k","version":1,"extra":1}`} {
		in := &inbox{stored: true}
		if rec := post(t, shopKeys(), in, delivery{body: body}); rec.Code != http.StatusBadRequest || len(in.got) != 0 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
	in := &inbox{err: fmt.Errorf("%w: the key is too long", engine.ErrBadObservation)}
	if rec := post(t, shopKeys(), in, delivery{}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "too long") {
		t.Errorf("a delivery the engine refuses: %d %s", rec.Code, rec.Body)
	}
	big := `{"key":"k","version":1,"value":{"x":"` + strings.Repeat("a", observeingress.MaxBody) + `"}}`
	if rec := post(t, shopKeys(), &inbox{stored: true}, delivery{body: big}); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a body that is too large: %d", rec.Code)
	}
}

func TestWhenTheKeysOrTheInboxFailTheSourceIsToldToSendAgain(t *testing.T) {
	if rec := post(t, brokenKeys{}, &inbox{stored: true}, delivery{}); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("keys that cannot be read: %d", rec.Code)
	}
	if rec := post(t, shopKeys(), &inbox{err: errors.New("the database is down")}, delivery{}); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("an inbox that cannot store: %d", rec.Code)
	}
}

func TestOnlyAPostOfTheRouteIsServed(t *testing.T) {
	h := observeingress.Handler(shopKeys(), (&inbox{}).receive, nil, nil)
	for _, r := range []*http.Request{
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, observeingress.Path+"shop/acct_1", http.NoBody),
		httptest.NewRequestWithContext(t.Context(), http.MethodPost, observeingress.Path+"shop", http.NoBody),
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code == http.StatusAccepted || rec.Code == http.StatusOK {
			t.Errorf("%s %s: %d", r.Method, r.URL.Path, rec.Code)
		}
	}
}

// A source reports only the keys it was given: a signed report of another source's key is refused and nothing is stored.
func TestASourceReportsOnlyItsOwnKeys(t *testing.T) {
	for _, key := range []string{"booking/R-1", "pricelist/camera", "price", " price/camera"} {
		in := &inbox{stored: true}
		rec := post(t, shopKeys(), in, delivery{body: `{"key":"` + key + `","version":3,"value":{"status":"cancelled"}}`})
		if rec.Code != http.StatusForbidden || len(in.got) != 0 {
			t.Errorf("%q: %d %s, %d stored, want it refused", key, rec.Code, rec.Body, len(in.got))
		}
	}
	if (observeingress.Grant{}).Covers("price/camera") {
		t.Error("a grant without a key covers one")
	}
}

func TestTheKeysFileIsReadAgainWhenItChangesAndFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		// A new modification time, also on a file system with a coarse clock.
		next := time.Now().Add(time.Duration(len(content)) * time.Second)
		if err := os.Chtimes(path, next, next); err != nil {
			t.Fatal(err)
		}
	}
	k := &observeingress.FileKeys{Path: path}
	write(`{"sources":[{"source":"shop","account":"acct_1","secrets":["` + string(secret) + `"],"keys":["price/"]}]}`)
	if got, err := k.Grant("shop", "acct_1"); err != nil || len(got.Secrets) != 1 || !bytes.Equal(got.Secrets[0], secret) || !got.Covers("price/camera") || got.Covers("booking/R-1") {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := k.Grant("shop", "acct_2"); err != nil || len(got.Secrets) != 0 || got.Covers("price/camera") {
		t.Errorf("an unknown pair: %+v %v", got, err)
	}
	write(`{"sources":[{"source":"shop","account":"acct_1","secrets":["` + string(secret) + `","` + string(newer) + `"],"keys":["price/"]}]}`)
	if got, _ := k.Grant("shop", "acct_1"); len(got.Secrets) != 2 {
		t.Errorf("the rotated file was not read again: %d secrets", len(got.Secrets))
	}
	for _, bad := range []string{
		`not json`,
		`{"sources":[{"source":"shop","account":"acct_1","secrets":["` + string(secret) + `"]}]}`,
		`{"sources":[{"source":"shop","account":"acct_1","secrets":["` + string(secret) + `"],"keys":[""]}]}`,
		`{"sources":[{"source":"shop","account":"acct_1","secrets":["short"],"keys":["price/"]}]}`,
		`{"sources":[{"source":"","account":"acct_1","secrets":["` + string(secret) + `"],"keys":["price/"]}]}`,
		`{"sources":[{"source":"shop","account":"acct_1","secrets":["` + string(secret) + `"],"keys":["price/"]},{"source":"shop","account":"acct_1","secrets":["` + string(newer) + `"],"keys":["price/"]}]}`,
	} {
		write(bad)
		if _, err := k.Grant("shop", "acct_1"); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Grant("shop", "acct_1"); err == nil {
		t.Error("a missing file was accepted")
	}
}

// The account and the source are signed: where an operator gives one secret to two accounts or two sources, a delivery signed for
// one cannot be replayed onto the other.
func TestTheSignatureBindsTheAccountAndTheSource(t *testing.T) {
	k := keys{{"shop", "acct_1"}: {secret}, {"shop", "acct_2"}: {secret}, {"permits", "acct_1"}: {secret}}
	body := `{"key":"price/camera","version":3,"value":{"price":780}}`
	forAcct1 := func(s string) string { return observeingress.Sign(secret, s, "shop", "acct_1", "d-1", []byte(body)) }
	for _, d := range []delivery{{account: "acct_2", sign: forAcct1}, {source: "permits", sign: forAcct1}} {
		in := &inbox{stored: true}
		if rec := post(t, k, in, d); rec.Code != http.StatusUnauthorized || len(in.got) != 0 {
			t.Errorf("%s/%s: %d", d.source, d.account, rec.Code)
		}
	}
}
