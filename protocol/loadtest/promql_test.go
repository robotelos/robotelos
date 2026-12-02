// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const oneProm = `[{"uid":"p1","type":"prometheus"},{"uid":"t1","type":"tempo"}]`

// fakeGrafana answers the datasource list and, for the query "bad", a query error.
func fakeGrafana(t *testing.T, list string, listStatus, queryStatus int) (*httptest.Server, *atomic.Value) {
	t.Helper()
	seen := &atomic.Value{}
	count := readFile(t, "testdata/prometheus/count.json")
	bad := readFile(t, "testdata/prometheus/error.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/datasources":
			w.WriteHeader(listStatus)
			_, _ = io.WriteString(w, list)
		case "/api/datasources/proxy/uid/p1/api/v1/query":
			seen.Store(r.URL.Query().Get("time") + " " + r.Header.Get("Authorization"))
			status, body := queryStatus, count
			if r.URL.Query().Get("query") == "bad" {
				status, body = http.StatusBadRequest, bad
			}
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, seen
}

func ask(g Grafana, exprs ...string) map[string]Answer {
	m := map[string]string{}
	for _, e := range exprs {
		m[e] = e
	}
	return g.Query(context.Background(), m, time.Unix(1700000000, 500_000_000))
}

func TestQueriesAreAskedThroughThePrometheusDatasource(t *testing.T) {
	srv, seen := fakeGrafana(t, oneProm, 200, 200)
	got := ask(Grafana{URL: srv.URL + "/", Token: "glsa_token"}, "events")
	if a := got["events"]; a.Error != "" || a.Unreachable || len(a.Samples) != 1 || a.Samples[0].Value != 120 {
		t.Fatalf("%+v", a)
	}
	if s := seen.Load(); s != "1700000000.500 Bearer glsa_token" {
		t.Errorf("time and token: %q", s)
	}
	if a := ask(Grafana{URL: srv.URL}, "bad")["bad"]; a.Unreachable || !strings.Contains(a.Error, "parse error") {
		t.Errorf("a query error: %+v", a)
	}
	if s := seen.Load(); s != "1700000000.500 " {
		t.Errorf("no token must send no login: %q", s)
	}
}

func TestWhatCannotBeAskedIsAnErrorOrUnreachable(t *testing.T) {
	two := `[{"uid":"p1","type":"prometheus"},{"uid":"p2","type":"prometheus"}]`
	for name, c := range map[string]struct {
		list              string
		listStatus, query int
		unreachable       bool
		text              string
	}{
		"two datasources":  {two, 200, 200, false, "2 Prometheus datasources"},
		"no datasource":    {`[]`, 200, 200, false, "no Prometheus datasource"},
		"list fails":       {`no`, 500, 200, true, "500"},
		"list not JSON":    {`<html>`, 200, 200, true, "datasources"},
		"list redirects":   {``, 302, 200, true, "302"},
		"proxy down":       {oneProm, 200, 502, true, "502"},
		"query refused":    {oneProm, 200, 401, false, "401"},
		"query redirected": {oneProm, 200, 302, false, "302"},
	} {
		srv, _ := fakeGrafana(t, c.list, c.listStatus, c.query)
		for q, a := range ask(Grafana{URL: srv.URL}, "a", "b") {
			if a.Unreachable != c.unreachable || !strings.Contains(a.Error, c.text) || len(a.Samples) != 0 {
				t.Errorf("%s %s: %+v", name, q, a)
			}
		}
	}
	srv, _ := fakeGrafana(t, oneProm, 200, 200)
	srv.Close()
	if a := ask(Grafana{URL: srv.URL}, "a")["a"]; !a.Unreachable {
		t.Errorf("a closed server: %+v", a)
	}
	for _, g := range []Grafana{{URL: "http://grafana.example.com", Token: "glsa_token"}, {URL: "ftp://x"}, {URL: "http://u:p@127.0.0.1"}} {
		a := ask(g, "a")["a"]
		if a.Error == "" || strings.Contains(a.Error, "glsa_token") || strings.Contains(a.Error, "u:p") {
			t.Errorf("%s: %+v", g.URL, a)
		}
		if g.Token != "" && !strings.Contains(a.Error, "https") {
			t.Errorf("a token in plain text to another host: %+v", a)
		}
	}
}
