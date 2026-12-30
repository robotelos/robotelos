// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// conn is a Control API that answers every method with a canned message.
type conn struct {
	method string
	asked  []byte
	reply  string
	err    error
}

func (c *conn) Invoke(_ context.Context, method string, args, reply any, _ ...grpc.CallOption) error {
	c.method = method
	c.asked, _ = protojson.Marshal(args.(proto.Message))
	if c.err != nil {
		return c.err
	}
	if err := protojson.Unmarshal([]byte(c.reply), reply.(proto.Message)); err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	return nil
}

func (c *conn) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, errors.New("no streams")
}

const person = "par_8a1f3c52-1d0e-4b7a-9c63-0f2e5a7b9d11"

func call(capability, input string) engine.Call {
	return engine.Call{RunID: "run_1", AccountID: "acct_1", OpKey: "m1", Capability: capability, Input: json.RawMessage(input), IdempotencyKey: "run_1/c/h/s", Principal: person}
}

// The account of the call is the account of the run; the model cannot name another. Only the listed outputs come back.
func TestAReadCallsTheControlAPIForTheAccountOfTheRunAndReturnsOnlyTheListedOutputs(t *testing.T) {
	c := &conn{reply: `{"id":"m1","name":"standard","provider":"ollama","authConfig":{"url":"http://secret"},"secretRef":"vault/x","isActive":true}`}
	var scope string
	p, err := New(c, WithCallOptions(func(_ engine.Call, s string) ([]grpc.CallOption, error) { scope = s; return nil, nil }))
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Invoke(t.Context(), call("platform.models.get", `{"modelId":"m1","accountId":"acct_other"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.method != "/robotelos.controlplane.v1.Models/GetModel" || scope != "models:read" {
		t.Errorf("method %q, scope %q", c.method, scope)
	}
	var asked map[string]any
	_ = json.Unmarshal(c.asked, &asked)
	if asked["accountId"] != "acct_1" || asked["modelId"] != "m1" {
		t.Errorf("the request was %v: the account is the run, never the model", asked)
	}
	var out map[string]any
	if err := json.Unmarshal(got, &out); err != nil {
		t.Fatal(err)
	}
	if out["name"] != "standard" || out["id"] != "m1" {
		t.Errorf("result = %v", out)
	}
	for _, secret := range []string{"authConfig", "secretRef"} {
		if _, has := out[secret]; has {
			t.Errorf("%s left with the result: %v", secret, out)
		}
	}
}

func TestACapabilityThatIsNotACatalogOperationIsRefusedBeforeAnyCall(t *testing.T) {
	c := &conn{}
	p, _ := New(c)
	if _, err := p.Invoke(t.Context(), call("platform.nothing", `{}`)); !errors.Is(err, engine.ErrRefused) || c.method != "" {
		t.Errorf("err = %v, method called = %q", err, c.method)
	}
}

// An answer of the API that says no is a refusal of this call, not an error to retry; an API that is down is an error to retry.
func TestARefusalOfTheAPIIsARefusalAndAnOutageIsNot(t *testing.T) {
	for name, tc := range map[string]struct {
		code    codes.Code
		refused bool
	}{
		"not found":         {codes.NotFound, true},
		"permission denied": {codes.PermissionDenied, true},
		"invalid argument":  {codes.InvalidArgument, true},
		"unavailable":       {codes.Unavailable, false},
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := New(&conn{err: status.Error(tc.code, "x")})
			_, err := p.Invoke(t.Context(), call("platform.models.get", `{"modelId":"m1"}`))
			if err == nil || errors.Is(err, engine.ErrRefused) != tc.refused {
				t.Errorf("err = %v, want refused = %v", err, tc.refused)
			}
		})
	}
}

// A read has nothing to look up: the engine asks again.
func TestAReadHasNoRecordOfAnEarlierAttempt(t *testing.T) {
	p, _ := New(&conn{})
	if _, found, err := p.Lookup(t.Context(), call("platform.models.list", `{}`)); found || err != nil {
		t.Errorf("found = %v, err = %v", found, err)
	}
}

// A list returns whole messages, so the outputs alone do not keep a configuration or a reference to a secret away from the model: inside every
// listed element, whatever its depth, a field that names a secret, a credential, a password or a token is removed. The flags that only say
// that a credential exists, and the token of the next page, stay.
func TestASecretInsideAListedElementNeverLeaves(t *testing.T) {
	c := &conn{reply: `{"models":[{"id":"m1","name":"standard","authConfig":{"url":"http://x","apiKey":"k"},"secretRef":"vault/x","hasCredential":true,
		"labels":{"password":"p","env":"keep"}}],"nextPageToken":"page-2","totalSize":1}`}
	p, _ := New(c)
	got, err := p.Invoke(t.Context(), call("platform.models.list", `{}`))
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	for _, leaked := range []string{"authConfig", "secretRef", "apiKey", "vault/x", "password", "http://x"} {
		if strings.Contains(text, leaked) {
			t.Errorf("%q left with the result: %s", leaked, text)
		}
	}
	for _, kept := range []string{`"name":"standard"`, `"hasCredential":true`, `"nextPageToken":"page-2"`, `"env":"keep"`} {
		if !strings.Contains(text, kept) {
			t.Errorf("%s was removed: %s", kept, text)
		}
	}
}

// The model cannot switch off the fence or turn a publication into a preview: the fields that are not offered are removed from the input
// before the call, even if the model writes them.
func TestAWriteNeverCarriesTheFieldsThatAreNotOffered(t *testing.T) {
	c := &conn{reply: `{"id":"a1","name":"renamed","version":3}`}
	p, _ := New(c)
	if _, err := p.Invoke(t.Context(), call("platform.agents.update", `{"agentId":"a1","name":"renamed","expectedVersion":2,"force":true}`)); err != nil {
		t.Fatal(err)
	}
	var asked map[string]any
	_ = json.Unmarshal(c.asked, &asked)
	if _, forced := asked["force"]; forced || asked["expectedVersion"] != float64(2) || asked["agentId"] != "a1" {
		t.Errorf("the request was %v", asked)
	}
}

// A version that is not the current one changes nothing: it is a refusal of this call, and so is a name that is taken.
func TestAConflictOfTheAPIIsARefusal(t *testing.T) {
	for _, code := range []codes.Code{codes.Aborted, codes.AlreadyExists, codes.FailedPrecondition} {
		p, _ := New(&conn{err: status.Error(code, "stale")})
		if _, err := p.Invoke(t.Context(), call("platform.agents.update", `{"agentId":"a1","expectedVersion":1}`)); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%v: %v", code, err)
		}
	}
}
