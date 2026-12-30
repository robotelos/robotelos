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

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// found is a provider that has a result under every key.
type found struct{ result string }

func (f found) Invoke(context.Context, Call) (json.RawMessage, error) {
	return json.RawMessage(f.result), nil
}

func (f found) Lookup(context.Context, Call) (json.RawMessage, bool, error) {
	return json.RawMessage(f.result), true, nil
}

// What a source marks as private is told to the person alone, in work they started. With others in the conversation, with nobody known, or
// in a round of a schedule, it is counted; when nobody can say who reads along, or the result cannot be read, nothing is told.
func TestThePrivateEntriesOfAResultAreToldOnlyToThePersonAlone(t *testing.T) {
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	ctx := context.Background()
	if _, err := Stand(ctx, pgtest.OpenDB(t, sch.App, 2), Standing{ID: "std_1", AgentID: "agent", AccountID: "acct_1", ConversationID: "conv_1", Text: "List the photos", Every: time.Hour, Until: time.Now().Add(24 * time.Hour), Origin: Origin{Principal: "par_ann"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := pgtest.OpenDB(t, sch.Admin, 1).ExecContext(ctx, `
		INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision, run_id) VALUES ('std_1', 1, 'acct_1', now(), 'SPAWNED', 'run_round')`); err != nil {
		t.Fatal(err)
	}
	catalog, err := taskplanner.NewRegistry(taskplanner.CapabilityDef{
		ID: "photos.list", Version: "1", Description: "Lists photos.", Kind: taskplanner.KindQuery, RetrySafe: true,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		Outputs:     []string{"photos", "count", "own_count"}, OptionalOutputs: []string{"own_count"},
		Outcome: &taskplanner.Outcome{Field: "count", Op: "exists"},
		Private: &taskplanner.Private{Member: "own", Hidden: "own_count", Lists: []taskplanner.PrivateList{{Output: "photos", Count: "count"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	reads := func(alone bool, err error) func(context.Context, string, string, string) (bool, error) {
		return func(_ context.Context, account, conversation, subject string) (bool, error) {
			asked++
			if account != "acct_1" || conversation != "conv_1" || subject != "par_ann" {
				t.Errorf("asked about %s %s %s", account, conversation, subject)
			}
			return alone, err
		}
	}
	const marked, public = `{"photos":[{"t":"party"},{"t":"xray","own":true}]}`, `{"photos":[{"t":"party"}]}`
	down := errors.New("store down")
	for _, c := range []struct {
		name, run, subject, result string
		alone                      func(context.Context, string, string, string) (bool, error)
		told, counted              bool
		err                        error
		asked                      int
	}{
		{name: "alone", run: "run_1", subject: "par_ann", result: marked, alone: reads(true, nil), told: true, asked: 1},
		{name: "others read along", run: "run_1", subject: "par_ann", result: marked, alone: reads(false, nil), counted: true, asked: 1},
		{name: "a round of a schedule", run: "run_round", subject: "par_ann", result: marked, alone: reads(true, nil), counted: true, asked: 1},
		{name: "no person", run: "run_1", result: marked, alone: reads(true, nil), counted: true},
		{name: "no way to tell", run: "run_1", subject: "par_ann", result: marked, counted: true},
		{name: "nothing private", run: "run_1", subject: "par_ann", result: public, alone: reads(false, nil)},
		{name: "the store is down", run: "run_1", subject: "par_ann", result: marked, alone: reads(false, down), err: down, asked: 1},
		{name: "a result that cannot be read", run: "run_1", subject: "par_ann", result: `{"photos":"xray"}`, alone: reads(true, nil), err: ErrUnreadable},
	} {
		e := &Engine{cfg: Config{DB: pgtest.OpenDB(t, sch.Engine, 2), Catalog: catalog, Alone: c.alone}}
		st := &runState{ID: c.run, Account: "acct_1", Request: Request{ConversationID: "conv_1", Origin: Origin{Principal: c.subject}}}
		asked = 0
		got, err := e.told(ctx, st, "photos.list", json.RawMessage(c.result))
		if !errors.Is(err, c.err) || (c.err != nil && (got != nil || strings.Contains(err.Error(), "xray"))) {
			t.Errorf("%s: %s, %v; want the error %v", c.name, got, err, c.err)
		}
		if asked != c.asked {
			t.Errorf("%s: asked who reads along %d times, want %d", c.name, asked, c.asked)
		}
		if told, counted := strings.Contains(string(got), "xray"), strings.Contains(string(got), `"own_count":1`); told != c.told || counted != c.counted {
			t.Errorf("%s: %s", c.name, got)
		}
		// The evidence of an earlier attempt is a result like any other.
		evidence, ok, lerr := e.lookup(ctx, st, found{c.result}, op{Capability: "photos.list"}, 1)
		if string(evidence) != string(got) || ok != (err == nil) || !errors.Is(lerr, c.err) {
			t.Errorf("%s: the evidence is %s, %v, %v; want %s", c.name, evidence, ok, lerr, got)
		}
	}
}
