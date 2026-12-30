// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseagent

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/puddle/v2"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/configprovider"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

const (
	account = "0b5a2c6e-3a55-4d5b-9d0e-7a1f6c1e2b11"
	convID  = "conv-1"
)

type fakeAdmitter struct {
	adm   configprovider.Admission
	err   error
	calls atomic.Int32
	got   struct {
		account, agent, env string
		conv                split.Conversation
	}
}

func (f *fakeAdmitter) Admit(_ context.Context, accountID, agentID, environment string, c split.Conversation) (configprovider.Admission, error) {
	f.calls.Add(1)
	f.got.account, f.got.agent, f.got.env, f.got.conv = accountID, agentID, environment, c
	return f.adm, f.err
}

type fakeCompleter struct {
	calls                atomic.Int32
	provider, name, inst string
	msgs                 []models.Message
	text                 string
	err                  error
	block                bool
}

func (f *fakeCompleter) Complete(ctx context.Context, provider string, spec models.Spec, instructions string, messages []models.Message) (string, error) {
	f.calls.Add(1)
	f.provider, f.name, f.inst, f.msgs = provider, spec.Name, instructions, messages
	if f.block {
		<-ctx.Done()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("models: send the request: %w: %w", models.ErrProviderUnavailable, ctx.Err())
		}
		return "", fmt.Errorf("models: send the request: %w", ctx.Err())
	}
	return f.text, f.err
}

func goodAdmission() configprovider.Admission {
	return configprovider.Admission{Config: configprovider.Config{
		Strategy:     "goal_task",
		Model:        configprovider.Model{Provider: "ollama", Name: "qwen3:8b"},
		Instructions: "Be brief.",
		Personality:  "warm and plain",
	}}
}

type env struct {
	a  *Agent
	ad *fakeAdmitter
	co *fakeCompleter
}

func seed(t *testing.T, homeAccount string) store.Store {
	t.Helper()
	return seedKind(t, homeAccount, "direct")
}

// seedKind is seed for a conversation of the kind.
func seedKind(t *testing.T, homeAccount, kind string) store.Store {
	t.Helper()
	st := memstore.New()
	body, err := json.Marshal(protocol.ConversationContent{
		Kind: kind, ConversationVersion: 1, HomeAccount: homeAccount,
		Channel: "ws", CallerClass: "gateway", Labels: map[string]string{"tier": "gold"},
	})
	if err != nil {
		t.Fatal(err)
	}
	key := ""
	// The store keeps the conversation in an account; the event may name none (the refusal under test).
	if _, err := st.Create(store.WithAccount(context.Background(), "acct_seed"), store.ReceiptKey{Sender: "s", CommandID: "c"}, convID, func(tx store.Tx) error {
		_, err := tx.Append("s", "c", []protocol.Event{{
			EventID: "c_c", ConversationID: convID, Type: protocol.TypeConversation, Sender: "s",
			CreatedAt: "2026-01-01T00:00:00Z", Content: body, StateKey: &key,
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

func setup(t *testing.T, homeAccount string) env {
	t.Helper()
	ad := &fakeAdmitter{adm: goodAdmission()}
	co := &fakeCompleter{text: "hello there"}
	a, err := New(Config{Admitter: ad, Completer: co, Conversations: seed(t, homeAccount), Environment: "dev", AgentID: "agent-1"})
	if err != nil {
		t.Fatal(err)
	}
	return env{a, ad, co}
}

func msg(sender, text string, agent bool) protocol.Event {
	c := protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(text)}}
	if agent {
		c.Agent = &protocol.AgentRef{AgentID: "agent-1"}
	}
	b, _ := json.Marshal(c)
	return protocol.Event{EventID: "e-" + text, ConversationID: convID, Type: protocol.TypeMessage, Sender: sender, Content: b}
}

func history() []protocol.Event {
	return []protocol.Event{msg("alice", "hi", false), msg("agent-1", "hello", true), msg("alice", "what now?", false)}
}

func text(t *testing.T, turn protocol.AgentTurn) string {
	t.Helper()
	if len(turn.Parts) != 1 || turn.Parts[0].Text == nil {
		t.Fatalf("want one text part, got %+v", turn.Parts)
	}
	return *turn.Parts[0].Text
}

func TestReplyBuildsTheModelRequestFromTheRelease(t *testing.T) {
	e := setup(t, account)
	turn, err := e.a.Reply(context.Background(), history())
	if err != nil {
		t.Fatal(err)
	}
	if got := text(t, turn); got != "hello there" || turn.Outcome == "failed" {
		t.Fatalf("turn = %q outcome %q", got, turn.Outcome)
	}
	if e.co.provider != "ollama" || e.co.name != "qwen3:8b" {
		t.Errorf("provider/model = %q/%q", e.co.provider, e.co.name)
	}
	i, p := strings.Index(e.co.inst, "Be brief."), strings.Index(e.co.inst, "warm and plain")
	if i != 0 || p <= i {
		t.Errorf("instructions %q must hold the instructions first, then the personality", e.co.inst)
	}
	want := []models.Message{{Role: models.RoleUser, Text: "hi"}, {Role: models.RoleModel, Text: "hello"}, {Role: models.RoleUser, Text: "what now?"}}
	if fmt.Sprint(e.co.msgs) != fmt.Sprint(want) {
		t.Errorf("messages = %v, want %v", e.co.msgs, want)
	}
}

func TestReplyAdmitsWithTheConversationAccountAndOrigin(t *testing.T) {
	e := setup(t, account)
	for range 2 {
		if _, err := e.a.Reply(context.Background(), history()); err != nil {
			t.Fatal(err)
		}
		g := e.ad.got
		if g.account != account || g.agent != "agent-1" || g.env != "dev" || g.conv.ID != convID {
			t.Errorf("admit got %+v", g)
		}
		at := g.conv.Attributes
		if at.Channel != "ws" || at.CallerClass != "gateway" || at.Labels["tier"] != "gold" || at.Principal != "alice" || at.Follows {
			t.Errorf("attributes = %+v", at)
		}
	}
	if e.ad.calls.Load() != 2 {
		t.Errorf("admit calls = %d", e.ad.calls.Load())
	}
}

// A personal agent's conversation follows the eligible release (ADR 0063 decision 1): the agent says so at admission.
func TestAPersonalAgentAdmitsItsConversationToFollowTheRelease(t *testing.T) {
	e := setup(t, account)
	e.a.cfg.Personal = true
	if _, err := e.a.Reply(context.Background(), history()); err != nil {
		t.Fatal(err)
	}
	if !e.ad.got.conv.Attributes.Follows {
		t.Errorf("attributes = %+v, want Follows", e.ad.got.conv.Attributes)
	}
}

// A personal agent places the whole assistant in one rollout cohort (ADR 0063 decision 3): its instance, the environment, the
// agent and the person, never the conversation. Another agent has no cohort.
func TestAPersonalAgentAdmitsItsConversationInTheCohortOfItsInstance(t *testing.T) {
	e := setup(t, account)
	if _, err := e.a.Reply(context.Background(), history()); err != nil {
		t.Fatal(err)
	}
	if c := e.ad.got.conv.Attributes.Cohort; c != "" {
		t.Fatalf("an agent that is not personal has cohort %q", c)
	}
	e.a.cfg.Personal = true
	if _, err := e.a.Reply(context.Background(), history()); err != nil {
		t.Fatal(err)
	}
	got := e.ad.got.conv.Attributes
	if got.Cohort != Cohort("dev", "agent-1", got.Principal) || got.Principal == "" {
		t.Fatalf("attributes = %+v, want the cohort of the instance", got)
	}
	distinct := map[string]bool{
		Cohort("dev", "agent-1", "alice"): true, Cohort("prod", "agent-1", "alice"): true,
		Cohort("dev", "agent-2", "alice"): true, Cohort("dev", "agent-1", "bob"): true,
	}
	if len(distinct) != 4 {
		t.Fatalf("instances share a cohort: %v", distinct)
	}
	if len(Cohort("dev", "a", "b")) != 64 {
		t.Fatal("a cohort is not a fixed-length digest of its instance")
	}
}

// A group conversation of a personal agent is ordinary (ADR 0063 decision 4): it keeps its first pin and is placed by its own
// id, whoever speaks, so its variant does not change with the speaker.
func TestAGroupConversationOfAPersonalAgentIsOrdinary(t *testing.T) {
	ad := &fakeAdmitter{adm: goodAdmission()}
	a, err := New(Config{
		Admitter: ad, Completer: &fakeCompleter{text: "hi"}, Conversations: seedKind(t, account, "group"),
		Environment: "dev", AgentID: "agent-1", Personal: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Reply(context.Background(), history()); err != nil {
		t.Fatal(err)
	}
	if at := ad.got.conv.Attributes; at.Follows || at.Cohort != "" {
		t.Fatalf("a group conversation was admitted with %+v", at)
	}
}

func TestRefusalsAreFailedTurnsWithoutAnErrorOrAModelCall(t *testing.T) {
	withCfg := func(f func(*configprovider.Config)) *configprovider.Admission {
		a := goodAdmission()
		f(&a.Config)
		return &a
	}
	cases := []struct {
		name    string
		account string
		adm     *configprovider.Admission
		err     error
		wantMsg string
		noAdmit bool
	}{
		{name: "not active", account: account, err: fmt.Errorf("route: %w", releasestore.ErrNotActive), wantMsg: "not deployed here"},
		{name: "strategy", account: account, err: fmt.Errorf("%w: x", configprovider.ErrUnsupportedStrategy), wantMsg: "cannot run"},
		{name: "fleet strategy", account: account, err: fmt.Errorf("%w: x", fleet.ErrUnsupportedStrategy), wantMsg: "cannot run"},
		{name: "schema through pinned", account: account, err: fmt.Errorf("the pinned release cannot run: %w", fleet.ErrUnsupportedSchema), wantMsg: "cannot run"},
		{name: "subject", account: account, err: configprovider.ErrPrincipalNotAllowed, wantMsg: "not allowed"},
		{name: "invalid conversation", account: account, err: fmt.Errorf("x: %w", split.ErrInvalidConversation), wantMsg: "cannot be used"},
		{name: "digest", account: account, err: fmt.Errorf("x: %w", releasestore.ErrDigestMismatch), wantMsg: "integrity"},
		{name: "unreadable", account: account, adm: withCfg(func(c *configprovider.Config) { c.Unreadable = []string{"tools[0]"} }), wantMsg: "settings"},
		{name: "secret ref on azure", account: account, adm: withCfg(func(c *configprovider.Config) {
			c.Model.Provider = models.ProviderAzure
			c.Model.SecretRef = "secret://models/m1"
		}), wantMsg: "model of this release"},
		{name: "unknown provider", account: account, adm: withCfg(func(c *configprovider.Config) { c.Model.Provider = "Ollama" }), wantMsg: "model of this release"},
		{name: "empty provider", account: account, adm: withCfg(func(c *configprovider.Config) { c.Model.Provider = "" }), wantMsg: "model of this release"},
		{name: "dev account", account: "acct_1", wantMsg: "account", noAdmit: true},
		{name: "no account", account: "", wantMsg: "account", noAdmit: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t, c.account)
			if c.adm != nil {
				e.ad.adm = *c.adm
			}
			e.ad.err = c.err
			turn, err := e.a.Reply(context.Background(), history())
			if err != nil {
				t.Fatalf("error = %v, want a failed turn", err)
			}
			if turn.Outcome != "failed" || !strings.Contains(text(t, turn), c.wantMsg) {
				t.Errorf("turn = %+v, want failed with %q", turn, c.wantMsg)
			}
			if e.co.calls.Load() != 0 {
				t.Error("the model was called")
			}
			if c.noAdmit && e.ad.calls.Load() != 0 {
				t.Error("Admit was called")
			}
		})
	}
}

func TestASecretRefOfAnOllamaModelIsIgnored(t *testing.T) {
	e := setup(t, account)
	adm := goodAdmission()
	adm.Config.Model.SecretRef = "secret://models/m1"
	e.ad.adm = adm
	turn, err := e.a.Reply(context.Background(), history())
	if err != nil || turn.Outcome == "failed" || text(t, turn) != "hello there" {
		t.Fatalf("turn %+v err %v", turn, err)
	}
	if e.co.calls.Load() != 1 || e.co.provider != "ollama" {
		t.Errorf("model calls = %d provider %q", e.co.calls.Load(), e.co.provider)
	}
}

func TestAModelNotServedIsRefused(t *testing.T) {
	e := setup(t, account)
	e.co.err = fmt.Errorf("models: x: %w", models.ErrModelNotServed)
	turn, err := e.a.Reply(context.Background(), history())
	if err != nil || turn.Outcome != "failed" || !strings.Contains(text(t, turn), "model of this release") {
		t.Fatalf("turn %+v err %v", turn, err)
	}
}

func TestALiveOutageIsUnavailableAndStaysAnOutage(t *testing.T) {
	e := setup(t, account)
	e.co.err = fmt.Errorf("models: the model server answered 503: %w", models.ErrProviderUnavailable)
	_, err := e.a.Reply(context.Background(), history())
	if !errors.Is(err, server.ErrAgentUnavailable) || !models.IsOutage(err) {
		t.Fatalf("err = %v, want unavailable and outage", err)
	}
}

func TestADeadlineIsAnOutageForTheBreakerButNotUnavailable(t *testing.T) {
	e := setup(t, account)
	e.co.block = true
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := e.a.Reply(ctx, history())
	if errors.Is(err, server.ErrAgentUnavailable) || !models.IsOutage(err) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestACancelIsAPlainError(t *testing.T) {
	e := setup(t, account)
	e.co.block = true
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	_, err := e.a.Reply(ctx, history())
	if err == nil || errors.Is(err, server.ErrAgentUnavailable) || models.IsOutage(err) || !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

// acquireError is what a real pgx pool returns for a pool that is closed or whose server is not there.
func acquireError(t *testing.T, closed bool) error {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), "postgres://u:p@127.0.0.1:1/db?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	if closed {
		pool.Close()
	} else {
		defer pool.Close()
	}
	_, err = pool.Acquire(context.Background())
	if err == nil {
		t.Fatal("acquire must fail")
	}
	return fmt.Errorf("acquire: %w", err)
}

func TestDataPoolFailures(t *testing.T) {
	opErr := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"net error", opErr, true},
		{"connect error", &pgconn.ConnectError{}, true},
		{"pg connection class", &pgconn.PgError{Code: "08006"}, true},
		{"pg shutdown", &pgconn.PgError{Code: "57P01"}, true},
		{"pg too many connections", &pgconn.PgError{Code: "53300"}, true},
		{"closed pool", puddle.ErrClosedPool, true},
		{"connection closed under a transaction", fmt.Errorf("transaction: %w", pgconn.ErrConnClosed), true},
		{"acquire from a closed pgx pool", acquireError(t, true), true},
		{"acquire with no server", acquireError(t, false), true},
		{"eof", io.ErrUnexpectedEOF, true},
		{"bad conn", driver.ErrBadConn, true},
		{"permission denied", &pgconn.PgError{Code: "42501"}, false},
		{"plain", errors.New("boom"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t, account)
			e.ad.err = fmt.Errorf("route the conversation: %w", c.err)
			_, err := e.a.Reply(context.Background(), history())
			if err == nil {
				t.Fatal("want an error")
			}
			if got := errors.Is(err, server.ErrAgentUnavailable); got != c.want {
				t.Errorf("unavailable = %v, want %v (%v)", got, c.want, err)
			}
			if !errors.Is(err, c.err) {
				t.Errorf("the cause is lost: %v", err)
			}
			// the same failure on a dead context is never a requeue
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err = e.a.Reply(ctx, history())
			if errors.Is(err, server.ErrAgentUnavailable) {
				t.Errorf("a dead context must not requeue: %v", err)
			}
		})
	}
}

func TestResumeRefuses(t *testing.T) {
	e := setup(t, account)
	turn, err := e.a.Resume(context.Background(), history(), protocol.ApprovalRequest{}, true)
	if err != nil || turn.Outcome != "failed" || len(turn.Parts) != 1 {
		t.Fatalf("turn %+v err %v", turn, err)
	}
	if e.co.calls.Load() != 0 {
		t.Error("the model was called")
	}
}

func TestNewValidates(t *testing.T) {
	ok := Config{Admitter: &fakeAdmitter{}, Completer: &fakeCompleter{}, Conversations: memstore.New(), Environment: "dev", AgentID: "a"}
	if _, err := New(ok); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*Config){
		"admitter":  func(c *Config) { c.Admitter = nil },
		"completer": func(c *Config) { c.Completer = nil },
		"store":     func(c *Config) { c.Conversations = nil },
		"env":       func(c *Config) { c.Environment = "" },
		"agent":     func(c *Config) { c.AgentID = "" },
	} {
		c := ok
		mut(&c)
		if _, err := New(c); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestReplyWithoutAConversationEventOrMessagesIsAPlainError(t *testing.T) {
	e := setup(t, account)
	if _, err := e.a.Reply(context.Background(), nil); err == nil {
		t.Error("empty history: want an error")
	}
	other := history()
	for i := range other {
		other[i].ConversationID = "missing"
	}
	if _, err := e.a.Reply(context.Background(), other); err == nil || errors.Is(err, server.ErrAgentUnavailable) {
		t.Errorf("missing conversation: err = %v", err)
	}
}
