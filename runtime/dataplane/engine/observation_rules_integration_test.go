//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// An observation or a delivery that breaks the rules is the sender's mistake and is refused before anything is stored; a database
// that cannot be reached is the system's, and is reported as such.
func TestAnObservationThatBreaksTheRulesIsRefused(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	eng, app := pgtest.OpenDB(t, sch.Engine, 2), pgtest.OpenDB(t, sch.App, 2)
	good := Observation{AccountID: "acct_1", Key: "permit/42", Version: 1, Source: "office"}
	bad := map[string]func(*Observation){
		"no account":    func(o *Observation) { o.AccountID = "" },
		"no key":        func(o *Observation) { o.Key = "" },
		"a long key":    func(o *Observation) { o.Key = strings.Repeat("k", 201) },
		"a nul in it":   func(o *Observation) { o.Key = "a\x00b" },
		"a negative":    func(o *Observation) { o.Version = -1 },
		"a large value": func(o *Observation) { o.Value = json.RawMessage(`"` + strings.Repeat("v", MaxObservationValue) + `"`) },
		"no JSON":       func(o *Observation) { o.Value = json.RawMessage(`{`) },
	}
	for name, spoil := range bad {
		o := good
		spoil(&o)
		if _, err := Observe(ctx, eng, o); !errors.Is(err, ErrBadObservation) {
			t.Errorf("observe %s: %v, want refused", name, err)
		}
		if _, err := Receive(ctx, app, Delivery{Observation: o, ID: "d1"}); !errors.Is(err, ErrBadObservation) {
			t.Errorf("receive %s: %v, want refused", name, err)
		}
	}
	for name, d := range map[string]Delivery{
		"no source":   {Observation: Observation{AccountID: "acct_1", Key: "k", Version: 1}, ID: "d1"},
		"no id":       {Observation: good},
		"a long id":   {Observation: good, ID: strings.Repeat("d", 201)},
		"a nul in it": {Observation: good, ID: "d\x001"},
	} {
		if _, err := Receive(ctx, app, d); !errors.Is(err, ErrBadObservation) {
			t.Errorf("receive %s: %v, want refused", name, err)
		}
	}
	if got, err := Observe(ctx, eng, good); err != nil || got.Applied {
		t.Errorf("an observation nobody watches: %+v %v, want dropped", got, err)
	}
	if stored, err := Receive(ctx, app, Delivery{Observation: good, ID: "d1"}); err != nil || !stored {
		t.Errorf("a good delivery: %v %v", stored, err)
	}
	closedEng, closedApp := pgtest.OpenDB(t, sch.Engine, 1), pgtest.OpenDB(t, sch.App, 1)
	_ = closedEng.Close()
	_ = closedApp.Close()
	if _, err := Observe(ctx, closedEng, good); err == nil || errors.Is(err, ErrBadObservation) {
		t.Errorf("observe on a closed database: %v, want the system's error", err)
	}
	if _, err := Receive(ctx, closedApp, Delivery{Observation: good, ID: "d2"}); err == nil || errors.Is(err, ErrBadObservation) {
		t.Errorf("receive on a closed database: %v, want the system's error", err)
	}
}
