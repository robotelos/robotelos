//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/providerstub"
	"github.com/robotelos/robotelos/internal/modelstest"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

var tomorrow = regexp.MustCompile(`tomorrow: (\d{4}-\d{2}-\d{2})`)

// The whole goal path in the production processes: the gateway role serves the goal agent, the
// engine role plans and runs, and a person talks to it over a real transport. Only the model is a
// script; the processes, the transport, the database, the roles and the capability are the real ones.
func TestAPersonAsksForAReminderOverTheNetworkAndGetsIt(t *testing.T) {
	url, calls := modelstest.Server(t, modelstest.Script{
		Interpreter: func(string) string {
			return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"remind to call Anna"}]}`
		},
		// The plan reads tomorrow's date from the context the engine froze into the call.
		Planner: func(user string) string {
			m := tomorrow.FindStringSubmatch(user)
			if m == nil {
				return `{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"no calendar in the context"}`
			}
			return fmt.Sprintf(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind the user to call Anna tomorrow at 09:00"},"steps":[{"key":"remind","capability":"reminder.create","input":{"text":"Call Anna","at":"%sT09:00:00"},"provenance":{"at":{"source":"user","confidence":1,"quote":"tomorrow at 9"}}}]}`, m[1])
		},
	})
	said := reminderPath(t, url, "fake", 40*time.Second)
	if len(said) < 2 || !strings.Contains(said[0], "On it") || !strings.Contains(said[len(said)-1], "Done:") {
		t.Errorf("the agent must acknowledge at once and report at the end: %v", said)
	}
	if i, p, n := calls.Counts(); i != 1 || p != 1 || n < 2 {
		t.Errorf("model calls: interpreter %d planner %d narrator %d", i, p, n)
	}
}

// The same path with a real model on Ollama. It skips unless ROBOTELOS_EVAL_OLLAMA_URL is set. It
// checks what must hold whatever the model writes: one reminder at tomorrow 09:00, for the right
// account, the Goal achieved and the run completed. The words are only logged.
func TestLiveAPersonAsksForAReminderAndARealModelPlansIt(t *testing.T) {
	url := os.Getenv("ROBOTELOS_EVAL_OLLAMA_URL")
	if url == "" {
		t.Skip("set ROBOTELOS_EVAL_OLLAMA_URL to run the goal path with a real model")
	}
	name := os.Getenv("ROBOTELOS_EVAL_MODEL")
	if name == "" {
		name = "qwen3:8b"
	}
	said := reminderPath(t, url, name, 150*time.Second)
	for i, m := range said {
		t.Logf("agent message %d: %s", i+1, m)
	}
}

// reminderPath starts the data plane with the gateway and the engine role on a fresh schema, asks
// for a reminder over WebSocket, waits for the run to complete and checks the effect. It returns
// what the agent said.
func reminderPath(t *testing.T, modelURL, model string, wait time.Duration) []string {
	t.Helper()
	st := newStack(t, modelURL, model)
	admin, addr, stop := st.admin, st.addr, st.stop

	ctx := t.Context()
	c, err := dial.Client(ctx, dial.Options{Transport: dial.WebSocket, URL: "ws://" + addr + "/v1/ws", Token: token})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	return reminderConversation(t, c, ctx, admin, stop, wait)
}

// stack is the data plane of the goal path, running on a fresh schema: the gateway role and the
// engine role in this process, the models at modelURL.
type stack struct {
	addr      string // host:port of the gateway
	effectURL string // independent provider read-back
	admin     *sql.DB
	stop      func() error
}

func newStack(t *testing.T, modelURL, model string) stack {
	t.Helper()
	return newStackWith(t, map[string]string{
		"ROBOTELOS_MODELS_OLLAMA_URL":  modelURL,
		"ROBOTELOS_MODELS_INTERPRETER": model,
		"ROBOTELOS_MODELS_NARRATOR":    model,
		"ROBOTELOS_MODELS_PLANNER":     model,
	})
}

// liveModels says which real model the environment names for a live run: an Azure deployment
// (ROBOTELOS_MODELS_PROVIDER=azure with an endpoint and a key, and the deployment in
// ROBOTELOS_EVAL_MODEL) or an Ollama server (ROBOTELOS_EVAL_OLLAMA_URL, model ROBOTELOS_EVAL_MODEL or
// qwen3:8b). It returns the settings of the data plane and a label for the log, which never
// holds the key. ok is false when the environment names no model.
func liveModels(getenv func(string) string) (env map[string]string, label string, ok bool) {
	model := getenv("ROBOTELOS_EVAL_MODEL")
	roles := func(m string) map[string]string {
		return map[string]string{"ROBOTELOS_MODELS_INTERPRETER": m, "ROBOTELOS_MODELS_NARRATOR": m, "ROBOTELOS_MODELS_PLANNER": m}
	}
	if strings.EqualFold(getenv("ROBOTELOS_MODELS_PROVIDER"), "azure") {
		endpoint, key := getenv("ROBOTELOS_MODELS_AZURE_ENDPOINT"), getenv("ROBOTELOS_MODELS_AZURE_API_KEY")
		if endpoint == "" || key == "" || model == "" {
			return nil, "", false
		}
		env = roles(model)
		env["ROBOTELOS_MODELS_PROVIDER"] = "azure"
		env["ROBOTELOS_MODELS_AZURE_ENDPOINT"] = endpoint
		env["ROBOTELOS_MODELS_AZURE_API_KEY"] = key
		if v := getenv("ROBOTELOS_MODELS_AZURE_API_VERSION"); v != "" {
			env["ROBOTELOS_MODELS_AZURE_API_VERSION"] = v
		}
		return env, "azure deployment " + model, true
	}
	url := getenv("ROBOTELOS_EVAL_OLLAMA_URL")
	if url == "" {
		return nil, "", false
	}
	if model == "" {
		model = "qwen3:8b"
	}
	env = roles(model)
	env["ROBOTELOS_MODELS_OLLAMA_URL"] = url
	return env, "ollama model " + model, true
}

// newStackWith starts the data plane with the given model settings.
func newStackWith(t *testing.T, modelEnv map[string]string) stack {
	t.Helper()
	provider := providerstub.NewServer()
	if err := providerstub.RegisterRestaurant(provider, providerstub.RestaurantConfirm); err != nil {
		t.Fatal(err)
	}
	providerHTTP := httptest.NewServer(provider)
	t.Cleanup(providerHTTP.Close)
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sd.Admin, 2)

	tokens := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(tokens, tokensFile(), 0o600); err != nil {
		t.Fatal(err)
	}
	addr := freeAddr(t)
	env := map[string]string{
		"ROBOTELOS_DATAPLANE_ROLES":             "gateway,engine",
		"ROBOTELOS_GATEWAY_DATABASE_URL":        sd.App,
		"ROBOTELOS_GATEWAY_WORKER_DATABASE_URL": sd.Worker,
		"ROBOTELOS_GATEWAY_TOKENS_FILE":         tokens,
		"ROBOTELOS_GATEWAY_HTTP_ADDR":           addr,
		"ROBOTELOS_GATEWAY_GRPC_ADDR":           "off",
		"ROBOTELOS_GATEWAY_MAX_CONNS":           "10",
		"ROBOTELOS_GATEWAY_INSPECT":             "true", // the end-to-end suite counts what the conversation set in motion
		"ROBOTELOS_ENGINE_DATABASE_URL":         sd.Engine,
		"ROBOTELOS_ENGINE_APP_DATABASE_URL":     sd.App,
		"ROBOTELOS_ENGINE_ZONE":                 "Europe/Berlin",
		"ROBOTELOS_ENGINE_POLL":                 "25ms",
		"ROBOTELOS_ENGINE_TEST_CAPABILITIES":    "true", // test.hold: something that takes time and can be stopped
		"ROBOTELOS_ENGINE_RESTAURANT_URL":       providerHTTP.URL,
	}
	maps.Copy(env, modelEnv)
	stop := start(t, env)
	waitFor(t, "http://"+addr+"/readyz")
	return stack{addr: addr, effectURL: providerHTTP.URL, admin: admin, stop: stop}
}

// reminderConversation asks for a reminder on an open connection, waits for the run to complete
// and checks the effect. It returns what the agent said.
func reminderConversation(t *testing.T, c *client.Client, ctx context.Context, admin *sql.DB, stop func() error, wait time.Duration) []string { //nolint:revive // the context follows the client the caller opened
	t.Helper()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		t.Fatal(err)
	}
	created, err := c.CreateConversation(ctx, protocol.NewID("cmd"), "concierge", "Reminders")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	sub, err := c.Subscribe(ctx, created.ConversationID, nil)
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu   sync.Mutex
		said []string
	)
	go func() {
		for {
			f, err := sub.Next(ctx)
			if err != nil {
				return
			}
			if f.Event.Type == protocol.TypeMessage && f.Event.Sender != "par_dp" {
				mu.Lock()
				said = append(said, string(f.Event.Content))
				mu.Unlock()
			}
		}
	}()
	if _, err := c.SendText(ctx, created.ConversationID, protocol.NewID("cmd"), "Remind me tomorrow at 9 to call Anna"); err != nil {
		t.Fatal(err)
	}

	// The run completes when the report has been posted.
	deadline := time.Now().Add(wait)
	for {
		var n int
		if err := admin.QueryRow(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			break
		}
		var paused string
		_ = admin.QueryRow(`SELECT coalesce(max(pause_reason), '') FROM robotelos_engine_runs WHERE status = 'PAUSED'`).Scan(&paused)
		if paused != "" {
			t.Fatalf("the run paused: %s", paused)
		}
		if time.Now().After(deadline) {
			mu.Lock()
			defer mu.Unlock()
			t.Fatalf("the run did not complete in %v; the agent said %v", wait, said)
		}
		time.Sleep(100 * time.Millisecond)
	}
	// The last message is on its way to the subscription: give it a moment.
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		mu.Lock()
		done := len(said) > 0 && strings.Contains(said[len(said)-1], "Done")
		mu.Unlock()
		if done {
			break
		}
	}

	// The effect happened once, for the right account, at tomorrow 09:00 in the engine's zone.
	var n int
	var account, text string
	var at time.Time
	if err := admin.QueryRow(`SELECT count(*), max(account_id), max(text), max(remind_at) FROM robotelos_reminders`).Scan(&n, &account, &text, &at); err != nil || n != 1 || account != "acct_dp" {
		t.Fatalf("reminders: %d for %q (%v)", n, account, err)
	}
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no time zone data")
	}
	if got, want := at.In(berlin), time.Now().In(berlin).AddDate(0, 0, 1); got.Hour() != 9 || got.Minute() != 0 || got.YearDay() != want.YearDay() {
		t.Errorf("the reminder is at %v, want tomorrow 09:00 in Berlin", got)
	}
	t.Logf("the reminder: %q at %v", text, at.In(berlin))
	var goal string
	if err := admin.QueryRow(`SELECT status FROM robotelos_goals`).Scan(&goal); err != nil || goal != "ACHIEVED" {
		t.Errorf("goal %q (%v)", goal, err)
	}
	if err := stop(); err != nil {
		t.Fatalf("a clean stop returned %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), said...)
}

// The interpreter runs in the gateway and is told what the engine offers: an engine without a source for web search, offers, venues or
// taxis offers none of them (robotelos/robotelos#886).
func TestTheInterpreterIsToldWhatTheEngineOffers(t *testing.T) {
	prompts := make(chan string, 8)
	url, _ := modelstest.Server(t, modelstest.Script{
		Interpreter: func(user string) string {
			prompts <- user
			return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`
		},
	})
	st := newStack(t, url, "fake")
	defer func() { _ = st.stop() }()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	for n := 0; n == 0; time.Sleep(50 * time.Millisecond) {
		if err := st.admin.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_engine_offer`).Scan(&n); err != nil {
			t.Fatal(err)
		}
	}
	c, err := dial.Client(ctx, dial.Options{Transport: dial.WebSocket, URL: "ws://" + st.addr + "/v1/ws", Token: token})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		t.Fatal(err)
	}
	created, err := c.CreateConversation(ctx, protocol.NewID("cmd"), "concierge", "Hello")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendText(ctx, created.ConversationID, protocol.NewID("cmd"), "Hello there"); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-prompts:
		_, rest, _ := strings.Cut(p, "<capabilities>")
		offered, _, _ := strings.Cut(rest, "</capabilities>")
		ids := strings.Split(offered, ", ")
		for id, want := range map[string]bool{
			"reminder.create": true, "schedule.list": true, "restaurant.reserve": true, // the stack has a restaurant
			"web.search": false, "offers.compare": false, "restaurant.search": false, "taxi.book": false,
		} {
			if slices.Contains(ids, id) != want {
				t.Errorf("the interpreter is told %q; %s offered: want %v", offered, id, want)
			}
		}
	case <-ctx.Done():
		t.Fatal("the interpreter was not asked")
	}
}

// people are the tokens of further persons of the test account: the end-to-end runs speak one each (e2e.Target.People), because work
// belongs to the person who asked for it in all of their conversations, and every spec starts as a person with nothing open.
var people = func() []string {
	p := make([]string, 64)
	for i := range p {
		p[i] = fmt.Sprintf("%s-person-%02d", token, i+1)
	}
	return p
}()

// tokensFile is the gateway's token file: the test token and the people.
func tokensFile() []byte {
	m := map[string]any{token: map[string]string{"id": "par_dp", "account": "acct_dp", "display": "DP"}}
	for i, p := range people {
		m[p] = map[string]string{"id": fmt.Sprintf("par_dp_%02d", i+1), "account": "acct_dp", "display": fmt.Sprintf("DP %02d", i+1)}
	}
	b, err := json.Marshal(map[string]any{"tokens": m})
	if err != nil {
		panic(err)
	}
	return b
}
