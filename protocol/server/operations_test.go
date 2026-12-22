// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/transport"
)

// echo answers with who asked and what they sent.
func echo(_ context.Context, p Principal, body json.RawMessage) (any, *protocol.Error) {
	return map[string]any{"principal": p.ID, "account": p.Account, "body": body}, nil
}

// A registered operation is answered for the principal of the connection, with the body as sent, and its
// feature is advertised once, beside the protocol's own, however many operations share it.
func TestARegisteredOperationIsAnsweredForTheConnectionsPrincipal(t *testing.T) {
	srv, err := New(limitCfg(func(c *Config) {
		c.Operations = map[string]Operation{
			"list_things":  {Handle: echo, Feature: "things"},
			"change_thing": {Handle: echo, Feature: "things"},
			"plain":        {Handle: func(context.Context, Principal, json.RawMessage) (any, *protocol.Error) { return nil, nil }},
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	c, err := dial(t, srv, Principal{ID: "par_a", Account: "acct_1"})
	if err != nil {
		t.Fatal(err)
	}
	feats := c.ServerFeatures()
	if n := strings.Count(strings.Join(feats, ","), "things"); n != 1 {
		t.Errorf("features %v: want things advertised once", feats)
	}
	if !slices.Contains(feats, protocol.FeatureEphemeralFrames) {
		t.Errorf("features %v: the protocol's own are gone", feats)
	}
	var got struct {
		Principal, Account string
		Body               map[string]any
	}
	if err := c.Call(t.Context(), "change_thing", map[string]any{"id": "x1"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Principal != "par_a" || got.Account != "acct_1" || got.Body["id"] != "x1" {
		t.Errorf("answer %+v, want the connection's principal and the body as sent", got)
	}
	got.Body = nil
	if err := c.Call(t.Context(), "list_things", nil, &got); err != nil || len(got.Body) != 0 {
		t.Errorf("no body: %+v, %v, want an empty object", got.Body, err)
	}
	var empty map[string]any
	if err := c.Call(t.Context(), "plain", nil, &empty); err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("nil result: %v, %v, want an empty object", empty, err)
	}
	if slices.Contains(c.ServerFeatures(), "") {
		t.Error("an operation without a feature advertised an empty one")
	}
	if err := c.Call(t.Context(), "list_others", nil, nil); code(err) != protocol.CodeInvalidCommand {
		t.Errorf("an operation nobody registered: %v, want invalid_command", err)
	}
}

// What the handler refuses reaches the client as it was said; a panic is an internal error of that request
// and the connection goes on; a handler past its time is cut off and the answer says to try again.
func TestAnOperationsRefusalPanicAndTimeoutAreAnswers(t *testing.T) {
	srv, err := New(limitCfg(func(c *Config) {
		c.Operations = map[string]Operation{
			"refuse": {Handle: func(context.Context, Principal, json.RawMessage) (any, *protocol.Error) {
				return nil, &protocol.Error{Code: protocol.CodeNotAuthorized, Message: "not yours"}
			}},
			"boom": {Handle: func(context.Context, Principal, json.RawMessage) (any, *protocol.Error) { panic("boom") }},
			"slow": {Timeout: 50 * time.Millisecond, Handle: func(ctx context.Context, _ Principal, _ json.RawMessage) (any, *protocol.Error) {
				<-ctx.Done()
				return "late", nil
			}},
			"ok": {Handle: echo},
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	c, err := dial(t, srv, Principal{ID: "par_a", Account: "acct_1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Call(t.Context(), "refuse", nil, nil); code(err) != protocol.CodeNotAuthorized || !strings.Contains(err.Error(), "not yours") {
		t.Errorf("refusal: %v, want not_authorized with the handler's words", err)
	}
	if err := c.Call(t.Context(), "boom", nil, nil); code(err) != protocol.CodeInternal {
		t.Errorf("panic: %v, want internal", err)
	}
	err = c.Call(t.Context(), "slow", nil, nil)
	if pe, ok := errors.AsType[*protocol.Error](err); !ok || pe.Code != protocol.CodeInternal || !pe.Retryable {
		t.Errorf("timeout: %v, want a retryable internal error", err)
	}
	if err := c.Call(t.Context(), "ok", nil, nil); err != nil {
		t.Errorf("the connection after a panic and a timeout: %v", err)
	}
}

// Operations share the principal's command budget, so they cannot be used to get around it.
func TestOperationsShareTheCommandBudget(t *testing.T) {
	var calls atomic.Int32
	srv, err := New(limitCfg(func(c *Config) {
		c.CommandRate, c.CommandBurst = 0.001, 2
		c.Operations = map[string]Operation{"count": {Handle: func(context.Context, Principal, json.RawMessage) (any, *protocol.Error) {
			calls.Add(1)
			return nil, nil
		}}}
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	c, err := dial(t, srv, Principal{ID: "par_a", Account: "acct_1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateConversation(t.Context(), "c1", "mock", "t"); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(t.Context(), "count", nil, nil); err != nil {
		t.Fatal(err)
	}
	err = c.Call(t.Context(), "count", nil, nil)
	if pe, ok := errors.AsType[*protocol.Error](err); !ok || pe.Code != protocol.CodeRateLimited || !pe.Retryable || pe.RetryAfterMs <= 0 {
		t.Errorf("past the budget: %v, want rate_limited with a wait", err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("the handler ran %d times, want once: a refused request must not reach it", n)
	}
}

// A registered operation cannot take a protocol operation's name, needs a handler and a plain name.
func TestOperationsAreCheckedWhenTheServerIsMade(t *testing.T) {
	for name, ops := range map[string]map[string]Operation{
		"a protocol name": {protocol.OpCommand: {Handle: echo}},
		"no handler":      {"things": {}},
		"upper case":      {"Things": {Handle: echo}},
		"a dot":           {"robotelos.things": {Handle: echo}},
		"empty":           {"": {Handle: echo}},
	} {
		t.Run(name, func(t *testing.T) {
			if srv, err := New(limitCfg(func(c *Config) { c.Operations = ops })); err == nil {
				srv.Close()
				t.Fatal("accepted")
			}
		})
	}
}

// A request without a body reaches the handler as an empty object, so a handler never has to tell the two apart.
func TestARequestWithoutABodyReachesTheOperationAsAnEmptyObject(t *testing.T) {
	var got atomic.Value
	srv, err := New(limitCfg(func(c *Config) {
		c.Operations = map[string]Operation{"look": {Handle: func(_ context.Context, _ Principal, body json.RawMessage) (any, *protocol.Error) {
			got.Store(string(body))
			return nil, nil
		}}}
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, Principal{ID: "par_a", Account: "acct_1"}) }()
	t.Cleanup(func() { _ = a.Close() })
	send := func(raw string) protocol.Envelope {
		if err := a.Send(t.Context(), []byte(raw)); err != nil {
			t.Fatal(err)
		}
		for {
			m, err := a.Recv(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			var env protocol.Envelope
			if json.Unmarshal(m, &env) == nil && env.Kind() == "response" {
				return env
			}
		}
	}
	send(`{"id":"i","op":"initialize","body":{"protocol_versions":["1"]}}`)
	if env := send(`{"id":"l","op":"look"}`); env.Error != nil {
		t.Fatalf("look: %+v", env.Error)
	}
	if b, _ := got.Load().(string); b != "{}" {
		t.Errorf("body %q, want {}", b)
	}
}
