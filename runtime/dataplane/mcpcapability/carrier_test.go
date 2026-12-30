// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpcapability_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpcapability"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpconn"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

type keyCaller struct {
	keys  []mcpconn.Key
	tools []string
}

func (k *keyCaller) CallTool(_ context.Context, key mcpconn.Key, tool string, _ map[string]any, _ string) (mcpclient.CallResult, error) {
	k.keys, k.tools = append(k.keys, key), append(k.tools, tool)
	return mcpclient.CallResult{Structured: map[string]any{"data": map[string]any{"events": []any{}}}}, nil
}

func carried() *engine.Carried {
	return &engine.Carried{AgentID: "concierge", ReleaseDigest: "sha256:rel", EffectiveRevision: "sha256:rev", Pin: engine.Pin{
		Capability: "calendar.busy", ContractVersion: "1", ServerID: "srv_1", Tool: "freebusy", Access: "read", ReadOnlyHint: true,
		Input:  map[string]string{"from": "start", "to": "end"},
		Output: map[string]string{"busy": "data.events", "busy.start": "data.events.begin", "busy.end": "data.events.until"},
	}}
}

func carriedCall(c *engine.Carried) engine.Call {
	return engine.Call{
		AccountID: "11111111-1111-4111-8111-111111111111", Capability: "calendar.busy", Principal: "alice", IdempotencyKey: "k",
		Input: []byte(`{"on":"2026-12-01T10:00:00"}`), Carried: c,
	}
}

// The connection of a call is the one its release and its pin name, in the environment of the process: nothing of it is the provider's.
func TestTheCarrierCallsTheToolOfThePinOverTheConnectionOfTheRelease(t *testing.T) {
	caller := &keyCaller{}
	c, err := mcpcapability.NewCarrier("dev", time.UTC, caller)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Invoke(context.Background(), carriedCall(carried())); err != nil {
		t.Fatal(err)
	}
	want := mcpconn.Key{AccountID: "11111111-1111-4111-8111-111111111111", AgentID: "concierge", Environment: "dev", ReleaseDigest: "sha256:rel", ServerID: "srv_1", EffectiveRevision: "sha256:rev"}
	if len(caller.keys) != 1 || caller.keys[0] != want || caller.tools[0] != "freebusy" {
		t.Errorf("called %v of %v, want freebusy of %v", caller.tools, caller.keys, want)
	}
}

// A call without a pin, or with a pin the contract refuses, is not sent, and says so.
func TestTheCarrierSendsNothingWithoutAUsablePin(t *testing.T) {
	write := carried()
	write.Pin.Access = "write"
	noHint := carried()
	noHint.Pin.ReadOnlyHint = false
	otherVersion := carried()
	otherVersion.Pin.ContractVersion = "2"
	noServer := carried()
	noServer.Pin.ServerID = ""
	for name, cd := range map[string]*engine.Carried{"no pin": nil, "a write tool": write, "no read-only hint": noHint, "another contract version": otherVersion, "no server": noServer} {
		t.Run(name, func(t *testing.T) {
			caller := &keyCaller{}
			c, err := mcpcapability.NewCarrier("dev", time.UTC, caller)
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.Invoke(context.Background(), carriedCall(cd))
			if !errors.Is(err, engine.ErrNotSent) {
				t.Errorf("the error is %v, want one that says the call was not sent", err)
			}
			if len(caller.keys) != 0 {
				t.Errorf("the tool was called %d times", len(caller.keys))
			}
		})
	}
}
