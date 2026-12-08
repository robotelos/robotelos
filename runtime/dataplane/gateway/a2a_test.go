// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func a2aEnv() map[string]string {
	m := valid()
	m["ROBOTELOS_GATEWAY_A2A"] = "true"
	m["ROBOTELOS_GATEWAY_DATA_URL"] = "postgres://app@db/robotelos_data"
	m["ROBOTELOS_GATEWAY_ENVIRONMENT"] = "prod"
	m["ROBOTELOS_GATEWAY_PUBLIC_URL"] = "https://gw.example.test"
	return m
}

func TestA2AIsOffUnlessAskedAndMustBeABoolean(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.A2A {
		t.Fatalf("it is off by default: %+v %v", cfg, err)
	}
	if cfg, err = LoadConfig(env(a2aEnv())); err != nil || !cfg.A2A {
		t.Fatalf("%+v %v", cfg, err)
	}
	m := a2aEnv()
	m["ROBOTELOS_GATEWAY_A2A"] = "maybe"
	if _, err = LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_A2A") {
		t.Errorf("a malformed value is named: %v", err)
	}
}

func TestA2ANeedsWhatItServesFrom(t *testing.T) {
	cases := map[string]struct {
		drop string
		set  map[string]string
		want string
	}{
		"the data database":      {drop: "ROBOTELOS_GATEWAY_DATA_URL", want: "ROBOTELOS_GATEWAY_DATA_URL"},
		"the public url":         {drop: "ROBOTELOS_GATEWAY_PUBLIC_URL", want: "ROBOTELOS_GATEWAY_PUBLIC_URL"},
		"an environment":         {drop: "ROBOTELOS_GATEWAY_ENVIRONMENT", want: "ROBOTELOS_GATEWAY_ENVIRONMENT"},
		"a released environment": {set: map[string]string{"ROBOTELOS_GATEWAY_ENVIRONMENT": "local"}, want: "dev, stg or prod"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			m := a2aEnv()
			if c.drop != "" {
				delete(m, c.drop)
			}
			maps.Copy(m, c.set)
			_, err := LoadConfig(env(m))
			if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_A2A") || !strings.Contains(err.Error(), c.want) {
				t.Errorf("want a problem naming ROBOTELOS_GATEWAY_A2A and %q: %v", c.want, err)
			}
		})
	}
}

var nilMiddleware func(http.Handler) http.Handler

func TestMiddlewaresAreAppliedOutsideInInTheOrderGiven(t *testing.T) {
	var order []string
	tag := func(name string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name)
				next.ServeHTTP(w, r)
			})
		}
	}
	h := chain(tag("first"), nilMiddleware, tag("second"))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		order = append(order, "end")
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody))
	if strings.Join(order, ",") != "first,second,end" {
		t.Errorf("order %v", order)
	}
	if chain() != nil || chain(nilMiddleware) != nil {
		t.Error("nothing to chain is nil, so serve.Config keeps its default")
	}
}
