// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

type annotations struct {
	mu   sync.Mutex
	got  [][]string // the tags of each annotation
	auth []string
	srv  *httptest.Server
}

func newAnnotations(t *testing.T, status int) *annotations {
	t.Helper()
	a := &annotations{}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Tags []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.got = append(a.got, body.Tags)
		a.auth = append(a.auth, r.Header.Get("Authorization"))
		w.WriteHeader(status)
	}))
	t.Cleanup(a.srv.Close)
	return a
}

// With --grafana-url a run and a suite are marked at their start and end; the token comes from the
// environment and is printed nowhere.
func TestGrafanaAnnotationsMarkTheRun(t *testing.T) {
	t.Setenv("ROBOTELOS_GRAFANA_TOKEN", "glsa_secret")
	for suite, args := range map[string][]string{
		"fanout": smallRun,
		"smoke":  {"--suite", "smoke", "--runs", "3", "--out", t.TempDir()},
	} {
		a := newAnnotations(t, http.StatusOK)
		var out, errb bytes.Buffer
		if code := run(append(slices.Clone(args), "--grafana-url", a.srv.URL), &out, &errb); code != 0 && (suite != "smoke" || code != 3) {
			t.Fatalf("%s: exit %d: %s", suite, code, errb.String())
		}
		if want := map[string]int{"fanout": 2, "smoke": 8}[suite]; len(a.got) != want || !slices.Contains(a.got[0], "phase:start") || !slices.Contains(a.got[1], "phase:end") {
			t.Fatalf("%s: annotations %v", suite, a.got)
		}
		for _, tags := range a.got {
			if !slices.Contains(tags, "suite:"+suite) {
				t.Errorf("%s: %v", suite, tags)
			}
		}
		if a.auth[0] != "Bearer glsa_secret" || a.auth[1] != "Bearer glsa_secret" {
			t.Errorf("%s: the token is not sent", suite)
		}
		if strings.Contains(out.String()+errb.String(), "glsa_secret") {
			t.Errorf("%s: the token is printed", suite)
		}
	}
}

// A Grafana that refuses the start annotation ends the command before the load is run: an
// unmarked run was not asked for.
func TestARefusedStartAnnotationEndsTheRunBeforeItStarts(t *testing.T) {
	a := newAnnotations(t, http.StatusForbidden)
	var out, errb bytes.Buffer
	if code := run(append(slices.Clone(smallRun), "--grafana-url", a.srv.URL), &out, &errb); code != 1 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if out.Len() != 0 || len(a.got) != 1 || !strings.Contains(errb.String(), "annotation") {
		t.Errorf("stdout %q, %d requests, stderr %q", out.String(), len(a.got), errb.String())
	}
}

// The target of an annotation is a host, never a credential that was part of the --url.
func TestTheTargetOfAnAnnotationHoldsNoCredential(t *testing.T) {
	for address, want := range map[string]string{
		"":                                      "in-process",
		"ws://user:pw@10.0.0.5:8080/ws?token=x": "10.0.0.5:8080",
		"localhost:9000":                        "localhost:9000",
		"127.0.0.1:9000":                        "127.0.0.1:9000",
	} {
		if got := targetName(address); got != want {
			t.Errorf("%q: %q, want %q", address, got, want)
		}
	}
}
